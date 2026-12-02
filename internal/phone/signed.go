package phone

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"crypto/x509"
	"database/sql"
	"encoding/asn1"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strconv"
	"time"

	"github.com/softwarity/meerkat/internal/store"
)

// A device proves itself by signing each request with its own key, made in
// its secure hardware when it scanned (PROTOCOL.md, section 2):
//
//	X-Meerkat-Pairing:   <pairing id>
//	X-Meerkat-Time:      <unix seconds>
//	X-Meerkat-Signature: <base64 DER ECDSA-SHA256>
//
// over METHOD\npath with its query\nunix seconds\nhex SHA-256 of the body.

const maxSignedBody = 64 << 10

// ParseDeviceKey reads a device key's public half: base64 of its SPKI DER,
// a P-256 key and nothing else.
func ParseDeviceKey(b64 string) (*ecdsa.PublicKey, error) {
	der, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return nil, errors.New("publicKey is not base64")
	}
	key, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return nil, errors.New("publicKey is not a SubjectPublicKeyInfo (DER)")
	}
	ec, ok := key.(*ecdsa.PublicKey)
	if !ok || ec.Curve != elliptic.P256() {
		return nil, errors.New("publicKey must be an ECDSA P-256 key")
	}
	return ec, nil
}

// Canonical is what a device signs.
func Canonical(method, path string, unix string, body []byte) []byte {
	sum := sha256.Sum256(body)
	return []byte(method + "\n" + path + "\n" + unix + "\n" + hex.EncodeToString(sum[:]))
}

// Failure is a refusal with its status, and the gateway's clock when
// the device's is off.
type Failure struct {
	status     int
	msg        string
	serverTime int64
}

func (f *Failure) Error() string { return f.msg }

// Refused is a refusal of a signed request for another reason than its
// signature: its status and what to do.
func Refused(status int, msg string) *Failure { return &Failure{status: status, msg: msg} }

func (f *Failure) Write(w http.ResponseWriter) {
	body := map[string]any{"error": f.msg}
	if f.serverTime != 0 {
		body["serverTime"] = f.serverTime
	}
	writeJSON(w, f.status, body)
}

// Signed reads a signed request: its pairing, its body, or why not. A
// pairing the gateway no longer knows answers 410, so the app offers to
// scan again (PROTOCOL.md, section 6).
func (c *Core) Signed(r *http.Request) (store.MobilePairing, []byte, *Failure) {
	return c.signedWithin(r, clockSkew)
}

// signedWithin is Signed with the age a signed time may have: the inbox's
// messages come days late, an answer at once.
func (c *Core) signedWithin(r *http.Request, maxAge time.Duration) (store.MobilePairing, []byte, *Failure) {
	id := r.Header.Get("X-Meerkat-Pairing")
	unix := r.Header.Get("X-Meerkat-Time")
	sig := r.Header.Get("X-Meerkat-Signature")
	if id == "" || unix == "" || sig == "" {
		return store.MobilePairing{}, nil, &Failure{status: http.StatusUnauthorized,
			msg: "sign the request: X-Meerkat-Pairing, X-Meerkat-Time and X-Meerkat-Signature are required"}
	}
	now := c.now()
	at, err := strconv.ParseInt(unix, 10, 64)
	if err != nil {
		return store.MobilePairing{}, nil, &Failure{status: http.StatusUnauthorized,
			msg: "X-Meerkat-Time must be unix seconds"}
	}
	if d := now.Sub(time.Unix(at, 0)); d > maxAge || d < -clockSkew {
		return store.MobilePairing{}, nil, &Failure{status: http.StatusUnauthorized, serverTime: now.Unix(),
			msg: fmt.Sprintf("the device's clock is %s off the gateway's, and %s is the most allowed: set the device's time automatically",
				d.Round(time.Second), maxAge)}
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxSignedBody+1))
	if err != nil || len(body) > maxSignedBody {
		return store.MobilePairing{}, nil, &Failure{status: http.StatusRequestEntityTooLarge,
			msg: fmt.Sprintf("the body is over %d bytes", maxSignedBody)}
	}
	pr, err := c.st.GetMobilePairing(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && pr.State == store.MobileCancelled) {
		return store.MobilePairing{}, nil, &Failure{status: http.StatusGone,
			msg: "this device is no longer paired with this gateway: scan the QR code of your profile again"}
	}
	if err != nil {
		return store.MobilePairing{}, nil, &Failure{status: http.StatusInternalServerError, msg: "the pairing could not be read"}
	}
	key, err := ParseDeviceKey(pr.PublicKey)
	if err != nil {
		return store.MobilePairing{}, nil, &Failure{status: http.StatusInternalServerError, msg: "the device key stored is unreadable"}
	}
	raw, err := base64.StdEncoding.DecodeString(sig)
	if err != nil {
		return store.MobilePairing{}, nil, &Failure{status: http.StatusUnauthorized, msg: "X-Meerkat-Signature is not base64"}
	}
	path := r.RequestURI
	if path == "" {
		path = r.URL.RequestURI()
	}
	digest := sha256.Sum256(Canonical(r.Method, path, unix, body))
	if !ecdsa.VerifyASN1(key, digest[:], raw) {
		return store.MobilePairing{}, nil, &Failure{status: http.StatusUnauthorized,
			msg: "the signature does not match this request signed by this device's key"}
	}
	// Once only, on every node: a request captured on the way would
	// otherwise open a web session, or call an action, as often as it is
	// sent again within the clock's window.
	if fail := c.spend(r, pr.ID, digest[:], raw, now.Add(maxAge+clockSkew)); fail != nil {
		return store.MobilePairing{}, nil, fail
	}
	return pr, body, nil
}

// spend records a verified request, and refuses one already received. The
// request is named by its pairing, what was signed and the signature's r: an
// ECDSA signature (r, s) has a twin (r, n-s) that verifies as well, so a
// replay that flips s is still the same request. A device that sends the
// same thing again signs it again, with a fresh r. The row lives twice the
// skew allowed: past that, the signed time is refused anyway.
func (c *Core) spend(r *http.Request, pairingID string, digest, sig []byte, until time.Time) *Failure {
	var parsed struct{ R, S *big.Int }
	if rest, err := asn1.Unmarshal(sig, &parsed); err != nil || len(rest) != 0 || parsed.R == nil {
		return &Failure{status: http.StatusUnauthorized, msg: "X-Meerkat-Signature is not a DER ECDSA signature"}
	}
	id := HashOf(pairingID + "\n" + hex.EncodeToString(digest) + "\n" + parsed.R.Text(16))
	first, err := c.st.SpendMobileRequest(r.Context(), id, until.Unix())
	if err != nil {
		return &Failure{status: http.StatusInternalServerError, msg: "the signed request could not be recorded"}
	}
	if !first {
		return &Failure{status: http.StatusUnauthorized,
			msg: "this signed request was already received: a request is accepted once, sign it again with the current time to send it again"}
	}
	return nil
}
