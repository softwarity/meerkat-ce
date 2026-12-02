package phone

import (
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/softwarity/meerkat/internal/auth"
	"github.com/softwarity/meerkat/internal/filters"
	"github.com/softwarity/meerkat/internal/mfa"
	"github.com/softwarity/meerkat/internal/store"
)

// Pairing an approval device through the relay (PROTOCOL.md, section 11).
//
// The profile draws a QR carrying no address of the gateway: the relay, a
// box the gateway waits on, the public half of an ephemeral P-256 key made
// for this QR, and a one-use token. The app makes its own ephemeral key; both
// derive the pairing key (ECDH, then HKDF-SHA256 salted with the token), and
// every exchange until the pairing is confirmed is sealed under it. The
// gateway's half reaches the phone through the screen, never through the
// relay: a relay that put its own key in the app's place would talk to the
// gateway alone, and could not make the person's phone show a code.
//
//	app      box b   the scan: its keys, the approval key's proof, its push token
//	gateway  box b   the pairing's id, a six-digit code, and the box w to wait in
//	browser          the person types the code in their profile, after a proof
//	gateway  box w   the notification key, the gateway's instance id: paired

const (
	// pairInfo is HKDF's info for the pairing key, and the prefix of the
	// additional data of what the app deposits.
	pairInfo = "meerkat-pair/v2"
	aadPair  = "meerkat-pair/v2\n"
	aadReply = "meerkat-pair-reply/v2\n"
	// approvalKeyV2 is what the approval key signs at the scan: the token
	// stands for the pairing id, which does not exist yet.
	approvalKeyV2 = "meerkat-approval-key/v2\n"
	// maxQRs is how many QRs one account may have waiting at once.
	maxQRs = 3
)

// pendingQR is a QR shown, waited on by this node until it expires.
type pendingQR struct {
	token  string
	box    string
	key    *ecdh.PrivateKey
	userID string
}

// qrAnswer is what the profile page draws.
type qrAnswer struct {
	QR        string `json:"qr"`
	URL       string `json:"url"`
	Link      string `json:"link"`
	ExpiresAt string `json:"expiresAt"`
	ExpiresIn int    `json:"expiresIn"`
}

// webSession resolves the person behind the profile page, refusing a write
// from another site: the cookie rides every request to this origin.
func (c *Core) webSession(w http.ResponseWriter, r *http.Request, write bool) (store.Session, bool) {
	if write && filters.CrossSiteWrite(r) {
		refuse(w, http.StatusForbidden, "a write from another site is refused")
		return store.Session{}, false
	}
	sess, err := c.sm.Resolve(r.Context(), r)
	if err != nil || sess.TokenID != "" || sess.Pending != "" {
		refuse(w, http.StatusUnauthorized, "sign in first")
		return store.Session{}, false
	}
	if !c.offered(r.Context()) {
		refuse(w, http.StatusNotFound, "approving sign-ins on a phone is off on this gateway: an administrator turns it on, Security")
		return store.Session{}, false
	}
	return sess, true
}

// newQR draws a QR and waits on its box, on this node, while it lives.
func (c *Core) newQR(w http.ResponseWriter, r *http.Request) {
	sess, ok := c.webSession(w, r, true)
	if !ok {
		return
	}
	// The QR adds a way around the account's second factor when it has one:
	// it is drawn only once that factor was given again (the code is
	// confirmed with that same proof). A first second factor asks nothing
	// more than the session, as a first authenticator does.
	if c.proofNeeded(r) {
		if proved, _ := c.pages.StepUpProved(r, auth.StepUpFactor); !proved {
			c.askFactor(w)
			return
		}
	}
	ctx := r.Context()
	// A few QRs at once per account: the page shows one and renews it; more
	// would only keep this node and the relay waiting on boxes nobody scans.
	c.qrMu.Lock()
	mine := 0
	for _, q := range c.qrs {
		if q.userID == sess.UserID {
			mine++
		}
	}
	c.qrMu.Unlock()
	if mine >= maxQRs {
		refuse(w, http.StatusTooManyRequests, fmt.Sprintf("%d codes are already waiting to be scanned: scan one, or wait two minutes", maxQRs))
		return
	}
	now := c.now()
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		refuse(w, http.StatusInternalServerError, "the pairing key could not be made")
		return
	}
	token := RandomToken(24)
	t := store.MobilePairingToken{Hash: HashOf(token), UserID: sess.UserID, ExpiresAt: now.Add(tokenTTL).Unix()}
	if err := c.st.CreateMobilePairingToken(ctx, t, now.Unix()); err != nil {
		refuse(w, http.StatusInternalServerError, "the pairing code could not be made")
		return
	}
	q := &pendingQR{token: token, box: newBox(), key: key, userID: sess.UserID}
	c.qrMu.Lock()
	c.qrs[q.box] = q
	c.qrMu.Unlock()
	go c.listenScan(context.WithoutCancel(ctx), q, now.Add(tokenTTL))

	fields := url.Values{}
	fields.Set("r", c.relayURL)
	fields.Set("b", q.box)
	fields.Set("e", base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()))
	fields.Set("t", token)
	fields.Set("v", "2")
	enc := fields.Encode()
	page := c.relayURL + "/a#" + enc
	png, err := mfa.QRDataURI(page)
	if err != nil {
		refuse(w, http.StatusInternalServerError, "the QR code could not be drawn")
		return
	}
	writeJSON(w, http.StatusOK, qrAnswer{QR: png, URL: page, Link: "meerkat://approve?" + enc,
		ExpiresAt: time.Unix(t.ExpiresAt, 0).UTC().Format(time.RFC3339), ExpiresIn: int(tokenTTL.Seconds())})
}

// listenScan waits on a QR's box for the app's scan, until the QR expires.
func (c *Core) listenScan(ctx context.Context, q *pendingQR, until time.Time) {
	defer func() {
		c.qrMu.Lock()
		delete(c.qrs, q.box)
		c.qrMu.Unlock()
	}()
	ctx, cancel := context.WithDeadline(ctx, until.Add(30*time.Second))
	defer cancel()
	in, ok := c.awaitDeposit(ctx, q.box)
	if !ok {
		return
	}
	reply := c.scanned(ctx, q, in)
	c.reply(ctx, q.box, aadReply, c.pairingKey(q, in.P), reply)
}

// awaitDeposit waits on a box for what a phone deposits.
func (c *Core) awaitDeposit(ctx context.Context, box string) (Sealed, bool) {
	for ctx.Err() == nil {
		status, raw, err := c.relayCall(ctx, http.MethodGet, relayBoxes+box, nil)
		switch {
		case err != nil || status == http.StatusTooManyRequests || status >= 500:
			select {
			case <-ctx.Done():
				return Sealed{}, false
			case <-time.After(relayRetry):
			}
		case status == http.StatusNoContent:
		case status == http.StatusOK:
			var in Sealed
			if err := json.Unmarshal(raw, &in); err != nil {
				return Sealed{}, false
			}
			return in, true
		default:
			slog.Warn("phone pairing: the relay refused a box", "status", status, "answer", string(raw))
			return Sealed{}, false
		}
	}
	return Sealed{}, false
}

// pairingKey derives the pairing key from the app's ephemeral key: nil when
// that is not a P-256 point.
func (c *Core) pairingKey(q *pendingQR, appKey string) []byte {
	raw, err := base64.RawURLEncoding.DecodeString(appKey)
	if err != nil {
		return nil
	}
	pub, err := ecdh.P256().NewPublicKey(raw)
	if err != nil {
		return nil
	}
	shared, err := q.key.ECDH(pub)
	if err != nil {
		return nil
	}
	key, err := hkdf.Key(sha256.New, shared, []byte(q.token), pairInfo, 32)
	if err != nil {
		return nil
	}
	return key
}

// scanRequest is what the app sends when it scanned.
type scanRequest struct {
	V                 int    `json:"v"`
	Token             string `json:"token"`
	Platform          string `json:"platform"`
	Format            string `json:"format"`
	Name              string `json:"name"`
	Model             string `json:"model"`
	App               string `json:"app"`
	PublicKey         string `json:"publicKey"`
	ApprovalKey       string `json:"approvalKey"`
	ApprovalSignature string `json:"approvalSignature"`
	Push              *struct {
		Token string `json:"token"`
		Env   string `json:"env"`
	} `json:"push"`
}

var tokenShape = regexp.MustCompile(`^[A-Za-z0-9_-]{16,128}$`)

// check names the first field that is wrong.
func (req *scanRequest) check() (string, error) {
	switch {
	case !tokenShape.MatchString(req.Token):
		return "token", errors.New("token: the t of the QR code is required")
	case req.Platform != "ios" && req.Platform != "android":
		return "platform", fmt.Errorf("platform %q: allowed are ios, android", req.Platform)
	case req.Format != "phone" && req.Format != "tablet":
		return "format", fmt.Errorf("format %q: allowed are phone, tablet", req.Format)
	case utf8.RuneCountInString(req.Name) > 100 || utf8.RuneCountInString(req.Model) > 100 || len(req.App) > 40:
		return "name", errors.New("name and model: 100 characters at most, app: 40")
	}
	if _, err := ParseDeviceKey(req.PublicKey); err != nil {
		return "publicKey", err
	}
	key, err := ParseDeviceKey(req.ApprovalKey)
	if err != nil {
		return "approvalKey", errors.New("approvalKey: " + err.Error())
	}
	if req.ApprovalKey == req.PublicKey {
		return "approvalKey", errors.New("approvalKey: a key of its own, made with the person's presence required, not the device key")
	}
	sig, err := base64.StdEncoding.DecodeString(req.ApprovalSignature)
	digest := sha256.Sum256([]byte(approvalKeyV2 + req.Token + "\n" + req.ApprovalKey))
	if err != nil || !ecdsa.VerifyASN1(key, digest[:], sig) {
		return "approvalSignature", errors.New(`approvalSignature: the approval key's signature of "meerkat-approval-key/v2", the token and the approvalKey, one per line`)
	}
	if req.Push != nil {
		if req.Push.Token == "" || len(req.Push.Token) > 4096 {
			return "push.token", errors.New("push.token: the device's push token, 4096 characters at most")
		}
		if req.Push.Env != "production" && req.Push.Env != "sandbox" {
			return "push.env", fmt.Errorf("push.env %q: allowed are production, sandbox", req.Push.Env)
		}
	}
	return "", nil
}

// scanned keeps the pairing a scan asks for, and answers what the app is
// told: its id, the code to type and the box to wait in, or why not.
func (c *Core) scanned(ctx context.Context, q *pendingQR, in Sealed) map[string]any {
	key := c.pairingKey(q, in.P)
	if key == nil {
		return nil
	}
	plain, err := Open(key, aadPair+q.box, in.M)
	if err != nil {
		slog.Warn("phone pairing: a scan does not open under the pairing key")
		return nil
	}
	lang := c.lang(ctx, q.userID)
	t := auth.Strings(lang)
	var req scanRequest
	if err := json.Unmarshal(plain, &req); err != nil || req.V != 2 {
		return map[string]any{"v": 2, "status": http.StatusUnprocessableEntity, "error": "the scan is not the pairing JSON of version 2"}
	}
	req.Name = strings.TrimSpace(req.Name)
	if field, err := req.check(); err != nil {
		return map[string]any{"v": 2, "status": http.StatusUnprocessableEntity, "error": err.Error(), "field": field}
	}
	if subtle.ConstantTimeCompare([]byte(req.Token), []byte(q.token)) != 1 {
		return map[string]any{"v": 2, "status": http.StatusGone, "error": t["phonePairExpired"]}
	}
	if !c.offered(ctx) {
		return map[string]any{"v": 2, "status": http.StatusConflict, "error": t["phonePairOff"]}
	}
	now := c.now()
	tok, err := c.st.TakeMobilePairingToken(ctx, HashOf(req.Token), now.Unix())
	if errors.Is(err, sql.ErrNoRows) || (err == nil && tok.UserID != q.userID) {
		return map[string]any{"v": 2, "status": http.StatusGone, "error": t["phonePairExpired"]}
	}
	if err != nil {
		return map[string]any{"v": 2, "status": http.StatusInternalServerError, "error": "the QR code could not be read"}
	}
	code := SixDigits()
	nk := make([]byte, 32)
	_, _ = rand.Read(nk)
	pr := store.MobilePairing{ID: "mp_" + RandomToken(12), UserID: tok.UserID, Kind: store.MobileKindApproval,
		Platform: req.Platform, Format: req.Format, Name: req.Name, Model: req.Model, PublicKey: req.PublicKey,
		ApprovalKey: req.ApprovalKey, AppVersion: req.App, RelayAnswers: true, CreatedAt: now.Unix(),
		ExpiresAt: now.Add(codeTTL).Unix()}
	if pr.Name == "" {
		pr.Name = req.Model
	}
	if req.Push != nil {
		pr.PushToken, pr.PushEnv = req.Push.Token, req.Push.Env
	}
	pr.CodeHash = CodeHash(pr.ID, code)
	if err := c.st.CreateMobilePairing(ctx, pr, nk); err != nil {
		return map[string]any{"v": 2, "status": http.StatusInternalServerError, "error": "the pairing could not be kept"}
	}
	wait := newBox()
	// The wait box is opened BEFORE the app is told its name: a deposit in a
	// box no gateway opened is refused.
	if status, _, err := c.relayCall(ctx, http.MethodGet, relayBoxes+wait+"?wait=0", nil); err != nil || status >= 400 {
		slog.Warn("phone pairing: the wait box could not be opened", "status", status, "err", err)
		_ = c.st.DeleteMobilePairing(ctx, pr.ID)
		return map[string]any{"v": 2, "status": http.StatusServiceUnavailable, "error": "the relay could not be reached: scan again"}
	}
	go c.listenWait(context.WithoutCancel(ctx), pr, wait, key)
	c.Record(ctx, "mobile.pairing.requested", pr.UserID, "", pr, req.Platform+" "+req.Format+", approval, through the relay")
	c.Tell(pr.UserID, DeviceEvent{ID: pr.ID, State: "scanned", Name: pr.Name, Model: pr.Model, Platform: pr.Platform,
		Format: pr.Format})
	return map[string]any{"v": 2, "status": http.StatusCreated, "id": pr.ID, "code": code,
		"expiresAt": time.Unix(pr.ExpiresAt, 0).UTC().Format(time.RFC3339), "wait": wait}
}

// reply seals what a box's deposit is answered, and hands it to the relay.
func (c *Core) reply(ctx context.Context, box, aad string, key []byte, answer map[string]any) {
	if key == nil || answer == nil {
		return
	}
	plain, _ := json.Marshal(answer)
	m, err := Seal(key, aad+box, plain)
	if err != nil {
		return
	}
	p, _ := answer["id"].(string)
	if p == "" {
		p = "-"
	}
	out, _ := json.Marshal(Sealed{P: p, M: m})
	if status, raw, err := c.relayCall(ctx, http.MethodPost, relayBoxes+box+"/reply", out); err != nil || status != http.StatusNoContent {
		slog.Info("phone pairing: the reply did not reach the phone", "status", status, "err", err, "answer", string(raw))
	}
}

// listenWait waits for the app in its wait box, then for the code to be
// typed in the profile, and tells the app it is paired.
func (c *Core) listenWait(ctx context.Context, pr store.MobilePairing, box string, key []byte) {
	ctx, cancel := context.WithDeadline(ctx, time.Unix(pr.ExpiresAt, 0).Add(30*time.Second))
	defer cancel()
	in, ok := c.awaitDeposit(ctx, box)
	if !ok || in.P != pr.ID {
		return
	}
	if _, err := Open(key, aadPair+box, in.M); err != nil {
		return
	}
	state := c.awaitConfirmed(ctx, pr.ID, time.Unix(pr.ExpiresAt, 0))
	if state != store.MobileActive {
		c.reply(ctx, box, aadReply, key, map[string]any{"v": 2, "status": http.StatusGone, "id": pr.ID})
		return
	}
	nk, err := c.st.MobileNotificationKey(ctx, pr.ID)
	if err != nil {
		return
	}
	instance, err := c.st.EnsurePushInstanceKey(ctx)
	if err != nil {
		return
	}
	u := map[string]string{}
	if user, err := c.st.GetUserByID(ctx, pr.UserID); err == nil {
		u["username"] = user.Username
		if user.Fullname != "" {
			u["name"] = user.Fullname
		}
	}
	c.reply(ctx, box, aadReply, key, map[string]any{"v": 2, "status": http.StatusOK, "id": pr.ID,
		"notificationKey": encode(nk), "instance": InstanceID(instance.Public().(ed25519.PublicKey)),
		"gateway": map[string]string{"name": c.appName(ctx)}, "user": u})
}

// awaitConfirmed waits for a pending pairing to be confirmed, cancelled or
// to expire, and says which: listening on its topic, reading it again now and
// then (the confirmation may land on another node).
func (c *Core) awaitConfirmed(ctx context.Context, id string, until time.Time) string {
	for {
		pr, err := c.st.GetMobilePairing(ctx, id)
		if err != nil {
			return store.MobileCancelled
		}
		if pr.State != store.MobilePending {
			return pr.State
		}
		if c.now().After(until) || ctx.Err() != nil {
			return store.MobileCancelled
		}
		wait := 5 * time.Second
		if c.hub == nil {
			select {
			case <-ctx.Done():
			case <-time.After(wait):
			}
			continue
		}
		sub, err := c.hub.Subscribe(PairTopic(id))
		if err != nil {
			select {
			case <-ctx.Done():
			case <-time.After(wait):
			}
			continue
		}
		select {
		case <-sub.Events():
		case <-ctx.Done():
		case <-time.After(wait):
		}
		sub.Close()
	}
}

// proofNeeded says adding a phone asks for the account's second factor: it
// has one already (an authenticator, a passkey, a phone that approves).
func (c *Core) proofNeeded(r *http.Request) bool {
	return c.pages != nil && c.pages.HasSecondFactor(r)
}

// askFactor refuses without a fresh proof of the second factor, and names
// the page that asks for it.
func (c *Core) askFactor(w http.ResponseWriter) {
	writeJSON(w, http.StatusForbidden, map[string]any{
		"error":  "give your second factor first, at the address in stepUp: this account has one, and a phone that approves adds a way around it",
		"stepUp": auth.StepUpPath(auth.StepUpFactor, ProfilePage)})
}
