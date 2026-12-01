package auth

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-webauthn/webauthn/protocol/webauthncbor"
	"github.com/go-webauthn/webauthn/protocol/webauthncose"
)

// softKey is an authenticator in software, for the ceremonies the tests run
// end to end: one P-256 key, a credential id, a "none" attestation. It speaks
// for the relying party httptest requests name (example.com, over http).
type softKey struct {
	id   []byte
	priv *ecdsa.PrivateKey
}

const softRP = "example.com"

func newSoftKey(t *testing.T) *softKey {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	id := make([]byte, 16)
	_, _ = rand.Read(id)
	return &softKey{id: id, priv: priv}
}

var b64u = base64.RawURLEncoding.EncodeToString

// The flags of authenticator data: user present, user verified, attested
// credential data included.
const (
	flagUP = 0x01
	flagUV = 0x04
	flagAT = 0x40
)

func (k *softKey) authData(flags byte, counter uint32, attested bool) []byte {
	rp := sha256.Sum256([]byte(softRP))
	out := append([]byte{}, rp[:]...)
	out = append(out, flags)
	out = binary.BigEndian.AppendUint32(out, counter)
	if !attested {
		return out
	}
	out = append(out, make([]byte, 16)...) // AAGUID: none
	out = binary.BigEndian.AppendUint16(out, uint16(len(k.id)))
	out = append(out, k.id...)
	pub := webauthncose.EC2PublicKeyData{
		PublicKeyData: webauthncose.PublicKeyData{KeyType: int64(webauthncose.EllipticKey), Algorithm: int64(webauthncose.AlgES256)},
		Curve:         1,
		XCoord:        k.priv.X.FillBytes(make([]byte, 32)),
		YCoord:        k.priv.Y.FillBytes(make([]byte, 32)),
	}
	cose, err := webauthncbor.Marshal(pub)
	if err != nil {
		panic(err)
	}
	return append(out, cose...)
}

// register answers a creation challenge. uv says whether the authenticator
// verified its user.
func (k *softKey) register(t *testing.T, challenge string, uv bool, counter uint32) []byte {
	t.Helper()
	flags := byte(flagUP | flagAT)
	if uv {
		flags |= flagUV
	}
	att, err := webauthncbor.Marshal(map[string]any{
		"fmt": "none", "attStmt": map[string]any{}, "authData": k.authData(flags, counter, true),
	})
	if err != nil {
		t.Fatal(err)
	}
	client, _ := json.Marshal(map[string]string{"type": "webauthn.create", "challenge": challenge, "origin": "http://" + softRP})
	body, _ := json.Marshal(map[string]any{
		"id": b64u(k.id), "rawId": b64u(k.id), "type": "public-key",
		"response": map[string]any{"attestationObject": b64u(att), "clientDataJSON": b64u(client)},
	})
	return body
}

// assert answers a request challenge, signed, with the counter given.
func (k *softKey) assert(t *testing.T, challenge, userHandle string, counter uint32) []byte {
	t.Helper()
	data := k.authData(flagUP|flagUV, counter, false)
	client, _ := json.Marshal(map[string]string{"type": "webauthn.get", "challenge": challenge, "origin": "http://" + softRP})
	sum := sha256.Sum256(client)
	digest := sha256.Sum256(append(append([]byte{}, data...), sum[:]...))
	sig, err := ecdsa.SignASN1(rand.Reader, k.priv, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{
		"id": b64u(k.id), "rawId": b64u(k.id), "type": "public-key",
		"response": map[string]any{
			"authenticatorData": b64u(data), "clientDataJSON": b64u(client),
			"signature": b64u(sig), "userHandle": b64u([]byte(userHandle)),
		},
	})
	return body
}

// ceremonyStart posts to a start endpoint and returns the challenge id and
// the challenge the authenticator must sign.
func ceremonyStart(t *testing.T, mux http.Handler, path string, cookie *http.Cookie) (id, challenge string, raw map[string]any) {
	t.Helper()
	req := httptest.NewRequest("POST", path, nil)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	var start struct {
		Challenge string         `json:"challenge"`
		Options   map[string]any `json:"options"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &start); err != nil {
		t.Fatalf("%s: %d %v %s", path, rec.Code, err, rec.Body.String())
	}
	pk, _ := start.Options["publicKey"].(map[string]any)
	ch, _ := pk["challenge"].(string)
	return start.Challenge, ch, pk
}

// ceremonyFinish posts the authenticator's answer.
func ceremonyFinish(t *testing.T, mux http.Handler, path string, body []byte, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest("POST", path, strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}
