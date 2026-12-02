package phone

import (
	"context"
	"crypto/ecdsa"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/softwarity/meerkat/internal/auth"
	"github.com/softwarity/meerkat/internal/events"
	"github.com/softwarity/meerkat/internal/store"
)

// Approving a sign-in on the paired phone (MOBILE-06), as PROTOCOL.md tells
// it (section 9):
//
//	app      PUT  pairings/self/approval-key  the approval key: this device approves
//	browser  GET  /phone-approval             two digits; the request pushed to the devices
//	app      GET  approvals/pending           the request, when the push did not come
//	app      POST approvals/{id}              the number typed, signed by the approval key
//
// The approval key is a second key of the device, made with the person's
// presence required (biometrics or the device's code): the hardware refuses
// to sign an answer without them, whatever the app does. It is not the
// device key, which signs every request without asking anyone.

const (
	// approvalTTL is how long a request waits for the phone.
	approvalTTL = 2 * time.Minute
	// approvalStrikes refusals in a row pause the approval for the account
	// for approvalPause; the other ways in stay open.
	approvalStrikes = 3
	approvalPause   = 15 * time.Minute
	// withdrawLife is how long a sealed withdrawal is good for from the
	// time it carries (its exp), as a notification's.
	withdrawLife = 24 * time.Hour
)

// The answers the app gives.
const (
	decisionApprove = "approve"
	decisionDeny    = "deny"
)

// approvalCanonical is what the approval key signs.
func approvalCanonical(id, number, decision string) []byte {
	return []byte("meerkat-approval/v1\n" + id + "\n" + number + "\n" + decision)
}

// approvalKeyCanonical is what a new approval key signs when the app hands
// it over: the proof the device holds it, for this pairing. publicKey is the
// value exactly as sent.
func approvalKeyCanonical(pairingID, publicKey string) []byte {
	return []byte("meerkat-approval-key/v1\n" + pairingID + "\n" + publicKey)
}

// reachable leaves out the devices paired through a phone test address
// (MOBILE-08) that has closed since, unless their app answers through the
// relay (relayanswer.go): the only address they know the gateway by leads
// nowhere, so a request pushed to them could never be answered. An account
// whose devices are all such is not enrolled: its sign-in goes to the code,
// or, when the phone was its only second factor, to setting up an
// authenticator app (phonewithdrawn.go still counts them), never to a page
// that waits two minutes for nothing.
func (c *Core) reachable(list []store.MobilePairing) []store.MobilePairing {
	out := list[:0:0]
	for _, d := range list {
		if d.TestClosed == 0 || d.RelayAnswers {
			out = append(out, d)
		}
	}
	return out
}

// approver is the step's other half, for internal/auth.
type approver struct{ c *Core }

// Enrolled answers an error when it cannot tell: the sign-in then stops.
// Answering "no device" there let a password alone through for an account
// whose only second factor is its phone.
func (a approver) Enrolled(ctx context.Context, userID string) (bool, error) {
	c := a.c
	list, err := c.st.ApprovalPairings(ctx, userID)
	if err != nil {
		return false, err
	}
	if len(c.reachable(list)) == 0 {
		return false, nil
	}
	var on bool
	if err := c.st.SettingIfSet(ctx, store.SettingMFAPhoneApproval, &on); err != nil {
		return false, err
	}
	return on, nil
}

func (a approver) Ask(ctx context.Context, ask auth.PhoneAsk) (auth.PhoneRequest, error) {
	c := a.c
	now := c.now()
	n, last, err := c.st.LoginApprovalStrikes(ctx, ask.UserID, approvalStrikes)
	if err != nil {
		return auth.PhoneRequest{}, err
	}
	if until := time.Unix(last, 0).Add(approvalPause); n >= approvalStrikes && until.After(now) {
		return auth.PhoneRequest{}, &auth.PhonePaused{Until: until}
	}
	// A new push token left in the inbox reaches this request: read it
	// first, briefly (a relay down must not hold the sign-in page).
	soon, cancel := context.WithTimeout(ctx, 3*time.Second)
	c.readSoon(soon)
	cancel()
	devices, err := c.st.ApprovalPairings(ctx, ask.UserID)
	if err != nil {
		return auth.PhoneRequest{}, err
	}
	devices = c.reachable(devices)
	if len(devices) == 0 {
		return auth.PhoneRequest{}, errors.New("no device approves the sign-ins of this account")
	}
	req := store.LoginApproval{ID: "la_" + RandomToken(12), UserID: ask.UserID, SessionID: ask.SessionID,
		Number: twoDigits(), Browser: ask.Browser, IP: ask.IP, State: store.ApprovalPending, CreatedAt: now.Unix(),
		ExpiresAt: now.Add(approvalTTL).Unix()}
	closed, err := c.st.OpenLoginApproval(ctx, req, now.Unix())
	if err != nil {
		return auth.PhoneRequest{}, err
	}
	for _, id := range closed {
		c.tellPage(id, store.ApprovalReplaced)
	}
	c.recordApproval(ctx, "mobile.approval.requested", req, "", req.Browser+", "+req.IP)
	// Off the request: the page is drawn at once, the relay answers when it
	// does. A push lost is not a sign-in lost: the app shows the request
	// when it opens.
	//
	// An app that answers through the relay too gets a box to answer in,
	// and the gateway waits on it while the request does.
	box := ""
	if relayAnswering(devices) {
		box = newBox()
		go c.listenBox(context.WithoutCancel(ctx), req, box)
	}
	go c.pushApproval(context.WithoutCancel(ctx), req, devices, box)
	return auth.PhoneRequest{ID: req.ID, Number: req.Number, State: req.State,
		ExpiresAt: time.Unix(req.ExpiresAt, 0)}, nil
}

func (a approver) Read(ctx context.Context, id, sessionID string) (auth.PhoneRequest, error) {
	c := a.c
	req, err := c.st.GetLoginApproval(ctx, id)
	if err != nil {
		return auth.PhoneRequest{}, err
	}
	if req.SessionID != sessionID {
		return auth.PhoneRequest{}, sql.ErrNoRows
	}
	now := c.now()
	if req.State == store.ApprovalPending && req.ExpiresAt < now.Unix() {
		if closed, err := c.st.CloseLoginApproval(ctx, id, sessionID, store.ApprovalExpired, now.Unix()); err == nil && closed {
			c.recordApproval(ctx, "mobile.approval.expired", req, "", "")
			c.withdrawFrom(ctx, req, "")
		}
		req.State = store.ApprovalExpired
	}
	return auth.PhoneRequest{ID: req.ID, Number: req.Number, State: req.State,
		ExpiresAt: time.Unix(req.ExpiresAt, 0)}, nil
}

func (a approver) Spend(ctx context.Context, id, sessionID string) bool {
	ok, err := a.c.st.SpendLoginApproval(ctx, id, sessionID, a.c.now().Unix())
	return err == nil && ok
}

func (a approver) Withdraw(ctx context.Context, id, sessionID string) {
	c := a.c
	closed, err := c.st.CloseLoginApproval(ctx, id, sessionID, store.ApprovalWithdrawn, c.now().Unix())
	if err != nil || !closed {
		return
	}
	if req, err := c.st.GetLoginApproval(ctx, id); err == nil {
		c.withdrawFrom(ctx, req, "")
	}
}

// ---- what goes to the phone ----

// approvalPlain is the sealed content of a request, as PROTOCOL.md lists it:
// at is when it was sealed, exp the request's expiry, unix seconds.
type approvalPlain struct {
	V        int          `json:"v"`
	At       int64        `json:"at"`
	Exp      int64        `json:"exp"`
	Approval approvalView `json:"approval"`
	// Relay is the box the answer may come back through (relayanswer.go).
	Relay *relayPointer `json:"relay,omitempty"`
}

// withdrawPlain is the sealed content of a silent withdrawal: at when it was
// sealed, exp withdrawLife later.
type withdrawPlain struct {
	V        int    `json:"v"`
	At       int64  `json:"at"`
	Exp      int64  `json:"exp"`
	Withdraw string `json:"withdraw"`
}

// approvalView is a request as the phone shows it: never the number.
type approvalView struct {
	ID        string `json:"id"`
	App       string `json:"app,omitempty"`
	Browser   string `json:"browser"`
	IP        string `json:"ip"`
	At        string `json:"at"`
	ExpiresAt string `json:"expiresAt"`
}

func (c *Core) viewOf(ctx context.Context, req store.LoginApproval) approvalView {
	app := c.appName(ctx)
	return approvalView{ID: req.ID, App: app, Browser: req.Browser, IP: req.IP,
		At:        time.Unix(req.CreatedAt, 0).UTC().Format(time.RFC3339),
		ExpiresAt: time.Unix(req.ExpiresAt, 0).UTC().Format(time.RFC3339)}
}

// lang is the account's language, for the relay's neutral line.
func (c *Core) lang(ctx context.Context, userID string) string {
	if u, err := c.st.GetUserByID(ctx, userID); err == nil && u.Locale != "" {
		return u.Locale
	}
	return "en"
}

// pushApproval pushes a request to the devices that approve the account's
// sign-ins, with the box its answer may come back through ("" for none).
func (c *Core) pushApproval(ctx context.Context, req store.LoginApproval, devices []store.MobilePairing, box string) {
	pl := approvalPlain{V: 1, At: c.now().Unix(), Exp: req.ExpiresAt, Approval: c.viewOf(ctx, req)}
	if box != "" {
		pl.Relay = &relayPointer{URL: c.relayURL, Box: box}
	}
	plain, err := json.Marshal(pl)
	if err != nil {
		return
	}
	lang := c.lang(ctx, req.UserID)
	pushes := make([]devicePush, len(devices))
	for i, d := range devices {
		pushes[i] = devicePush{pairing: d, id: req.ID, expiresAt: req.ExpiresAt, plain: plain, lang: lang}
	}
	c.push(ctx, pushes)
}

// withdrawFrom takes a closed request off the devices that showed it, but
// the one that answered it.
func (c *Core) withdrawFrom(ctx context.Context, req store.LoginApproval, answered string) {
	devices, err := c.st.ApprovalPairings(ctx, req.UserID)
	if err != nil {
		return
	}
	now := c.now()
	plain, _ := json.Marshal(withdrawPlain{V: 1, At: now.Unix(), Exp: now.Add(withdrawLife).Unix(), Withdraw: req.ID})
	var pushes []devicePush
	for _, d := range devices {
		if d.ID != answered {
			pushes = append(pushes, devicePush{pairing: d, id: req.ID, silent: true, plain: plain})
		}
	}
	if len(pushes) > 0 {
		go c.push(context.WithoutCancel(ctx), pushes)
	}
}

// tellPage publishes what a request became to the page waiting for it, on
// either plane: a console sign-in waits on the control plane's channel.
func (c *Core) tellPage(id, state string) {
	msg := events.Message{Type: auth.EventPhone, Data: map[string]string{"state": state}}
	for _, hub := range []*events.Hub{c.hub, c.adminHub} {
		if hub != nil {
			hub.Publish(auth.PhoneTopic(id), msg)
		}
	}
}

func (c *Core) recordApproval(ctx context.Context, action string, req store.LoginApproval, device, detail string) {
	if c.audit == nil {
		return
	}
	name := req.Browser
	if device != "" {
		name = device
	}
	c.audit(ctx, store.AuditEvent{At: c.now().Unix(), ActorID: req.UserID, Action: action, Target: "mobile",
		TargetID: req.ID, TargetName: name, Detail: detail})
}

// ---- the device's endpoints ----

// ApprovalKey records the device's approval key: from now on it approves its
// account's sign-ins. The key signs its own hand-over (approvalKeyCanonical):
// a key the device does not hold, its public half copied from elsewhere,
// would otherwise be recorded as one that approves.
func (c *Core) ApprovalKey(w http.ResponseWriter, r *http.Request) {
	pr, body, fail := c.Signed(r)
	if fail != nil {
		fail.Write(w)
		return
	}
	ctx := r.Context()
	if pr.State != store.MobileActive {
		refuse(w, http.StatusConflict, "this device is not paired yet: type its code in your profile")
		return
	}
	// A device paired to approve got its approval key at the scan, proved
	// then: the device key alone never replaces it.
	if pr.Kind == store.MobileKindApproval {
		refuse(w, http.StatusConflict, "this device's approval key was set when it was paired: remove the phone "+
			"from your profile and pair it again to change it")
		return
	}
	if !c.st.PhoneApprovalEnabled(ctx) {
		refuse(w, http.StatusConflict, "approving sign-ins on a phone is off on this gateway: "+
			"an administrator turns it on in Security")
		return
	}
	var in struct {
		PublicKey string `json:"publicKey"`
		Signature string `json:"signature"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"error": `the body must be {"publicKey": "<base64 of the approval key's SubjectPublicKeyInfo>", ` +
				`"signature": "<base64 DER ECDSA-SHA256 by that key>"}`, "field": "publicKey"})
		return
	}
	key, err := ParseDeviceKey(in.PublicKey)
	if err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": err.Error(), "field": "publicKey"})
		return
	}
	if in.PublicKey == pr.PublicKey {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"field": "publicKey",
			"error": "the approval key must be a key of its own, made with the person's presence required, not the device key"})
		return
	}
	sig, err := base64.StdEncoding.DecodeString(in.Signature)
	digest := sha256.Sum256(approvalKeyCanonical(pr.ID, in.PublicKey))
	if in.Signature == "" || err != nil || !ecdsa.VerifyASN1(key, digest[:], sig) {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"field": "signature",
			"error": "signature: base64 of the DER ECDSA-SHA256 signature, by the approval key itself, of " +
				`"meerkat-approval-key/v1", the pairing id and the publicKey as sent, one per line`})
		return
	}
	if err := c.st.SetMobileApprovalKey(ctx, pr.ID, in.PublicKey); err != nil {
		refuse(w, http.StatusInternalServerError, "the approval key could not be kept")
		return
	}
	c.st.TouchMobilePairing(ctx, pr.ID, c.now().Unix())
	c.Record(ctx, "mobile.approval.enabled", pr.UserID, pr.TenantID, pr, "")
	c.Tell(pr.UserID, DeviceEvent{ID: pr.ID, State: "approves", Name: pr.Name})
	w.WriteHeader(http.StatusNoContent)
}

// ApprovalKeyOff forgets the approval key: the device no longer approves.
func (c *Core) ApprovalKeyOff(w http.ResponseWriter, r *http.Request) {
	pr, _, fail := c.Signed(r)
	if fail != nil {
		fail.Write(w)
		return
	}
	ctx := r.Context()
	if err := c.st.SetMobileApprovalKey(ctx, pr.ID, ""); err != nil && !errors.Is(err, sql.ErrNoRows) {
		refuse(w, http.StatusInternalServerError, "the approval key could not be forgotten")
		return
	}
	if pr.Approves {
		c.Record(ctx, "mobile.approval.disabled", pr.UserID, pr.TenantID, pr, "from the device")
		c.Tell(pr.UserID, DeviceEvent{ID: pr.ID, State: "approves-off", Name: pr.Name})
	}
	w.WriteHeader(http.StatusNoContent)
}

// approving reads a signed request from a device that approves sign-ins.
func (c *Core) approving(w http.ResponseWriter, r *http.Request) (store.MobilePairing, []byte, bool) {
	pr, body, fail := c.Signed(r)
	if fail != nil {
		fail.Write(w)
		return pr, nil, false
	}
	if pr.State != store.MobileActive {
		refuse(w, http.StatusConflict, "this device is not paired yet: type its code in your profile")
		return pr, nil, false
	}
	if !pr.Approves {
		refuse(w, http.StatusForbidden, "this device does not approve sign-ins: turn it on in the app first")
		return pr, nil, false
	}
	return pr, body, true
}

// PendingApproval is the account's request waiting, for an app opened
// without the push: 204 when there is none.
func (c *Core) PendingApproval(w http.ResponseWriter, r *http.Request) {
	pr, _, ok := c.approving(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	c.st.TouchMobilePairing(ctx, pr.ID, c.now().Unix())
	req, err := c.st.PendingLoginApproval(ctx, pr.UserID, c.now().Unix())
	if errors.Is(err, sql.ErrNoRows) {
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err != nil {
		refuse(w, http.StatusInternalServerError, "the sign-in waiting could not be read")
		return
	}
	writeJSON(w, http.StatusOK, c.viewOf(ctx, req))
}

// AnswerApproval takes the phone's answer: the number typed and approve, or
// deny ("Not me"), signed by the approval key.
func (c *Core) AnswerApproval(w http.ResponseWriter, r *http.Request) {
	pr, body, ok := c.approving(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	var in struct {
		Number    string `json:"number"`
		Decision  string `json:"decision"`
		Signature string `json:"signature"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": `the body must be ` +
			`{"number": "<the two digits typed>", "decision": "approve" or "deny", "signature": "<base64 DER>"}`})
		return
	}
	if in.Decision != decisionApprove && in.Decision != decisionDeny {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"field": "decision",
			"error": fmt.Sprintf("decision %q: allowed are approve, deny", in.Decision)})
		return
	}
	req, err := c.st.GetLoginApproval(ctx, r.PathValue("id"))
	if err != nil || req.UserID != pr.UserID {
		refuse(w, http.StatusNotFound, "no such sign-in waiting for this account")
		return
	}
	key, err := ParseDeviceKey(pr.ApprovalKey)
	if err != nil {
		refuse(w, http.StatusInternalServerError, "the approval key stored is unreadable")
		return
	}
	sig, err := base64.StdEncoding.DecodeString(in.Signature)
	digest := sha256.Sum256(approvalCanonical(req.ID, in.Number, in.Decision))
	if err != nil || !ecdsa.VerifyASN1(key, digest[:], sig) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"field": "signature",
			"error": "the signature does not match this answer signed by this device's approval key"})
		return
	}
	now := c.now()
	if req.State != store.ApprovalPending || req.ExpiresAt < now.Unix() {
		c.alreadyAnswered(w, req, now)
		return
	}
	state := store.ApprovalDenied
	if in.Decision == decisionApprove {
		state = store.ApprovalWrong
		if subtle.ConstantTimeCompare([]byte(in.Number), []byte(req.Number)) == 1 {
			state = store.ApprovalApproved
		}
	}
	if err := c.st.AnswerLoginApproval(ctx, req.ID, state, pr.ID, now.Unix()); err != nil {
		if again, err := c.st.GetLoginApproval(ctx, req.ID); err == nil {
			req = again
		}
		c.alreadyAnswered(w, req, now)
		return
	}
	c.st.TouchMobilePairing(ctx, pr.ID, now.Unix())
	c.recordApproval(ctx, "mobile.approval."+state, req, pr.Name, req.Browser+", "+req.IP)
	c.tellPage(req.ID, state)
	c.withdrawFrom(ctx, req, pr.ID)
	if state == store.ApprovalDenied && c.pages != nil {
		c.pages.AlertPhoneDenied(ctx, req.UserID, req.Browser, req.IP, time.Unix(req.CreatedAt, 0))
	}
	writeJSON(w, http.StatusOK, map[string]string{"state": state})
}

// alreadyAnswered is the 410 of a request no longer waiting: what it became,
// for the phone to say "already answered" or "expired".
func (c *Core) alreadyAnswered(w http.ResponseWriter, req store.LoginApproval, now time.Time) {
	state := req.State
	if state == store.ApprovalPending && req.ExpiresAt < now.Unix() {
		state = store.ApprovalExpired
	}
	writeJSON(w, http.StatusGone, map[string]string{"state": state,
		"error": "this sign-in is no longer waiting for an answer (" + state + ")"})
}

// appName is the product's name the phone shows a request with.
func (c *Core) appName(ctx context.Context) string {
	b := store.DefaultBranding()
	_ = c.st.GetSetting(ctx, store.SettingBranding, &b)
	return b.AppName
}
