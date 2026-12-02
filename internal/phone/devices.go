package phone

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/softwarity/meerkat/internal/auth"
	"github.com/softwarity/meerkat/internal/store"
)

// The profile's phones: those that approve the account's sign-ins, whichever
// way they were paired (an approval device, or the companion app with its
// approval key), and the one waiting for its code.

// deviceView is a phone as the profile lists it.
type deviceView struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Model     string `json:"model,omitempty"`
	Platform  string `json:"platform"`
	Kind      string `json:"kind"`
	State     string `json:"state"`
	CreatedAt string `json:"createdAt"`
	SeenAt    string `json:"seenAt,omitempty"`
}

func viewOfDevice(p store.MobilePairing) deviceView {
	v := deviceView{ID: p.ID, Name: p.Name, Model: p.Model, Platform: p.Platform, Kind: p.Kind, State: p.State,
		CreatedAt: time.Unix(p.CreatedAt, 0).UTC().Format(time.RFC3339)}
	if p.SeenAt > 0 {
		v.SeenAt = time.Unix(p.SeenAt, 0).UTC().Format(time.RFC3339)
	}
	return v
}

// devices lists the account's phones that approve, and the one waiting.
func (c *Core) devices(w http.ResponseWriter, r *http.Request) {
	sess, ok := c.webSession(w, r, false)
	if !ok {
		return
	}
	list, err := c.st.ListMobilePairings(r.Context(), sess.UserID, c.now().Unix())
	if err != nil {
		refuse(w, http.StatusInternalServerError, "your phones could not be read")
		return
	}
	out := []deviceView{}
	for _, p := range list {
		if p.Approves || (p.Kind == store.MobileKindApproval && p.State == store.MobilePending) {
			out = append(out, viewOfDevice(p))
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"devices": out})
}

// confirm takes the code the phone shows: the pairing is active, once the
// person proved it is them (the same proof the QR was drawn with).
func (c *Core) confirm(w http.ResponseWriter, r *http.Request) {
	sess, ok := c.webSession(w, r, true)
	if !ok {
		return
	}
	ctx := r.Context()
	var body struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&body); err != nil {
		refuse(w, http.StatusBadRequest, `the body must be {"code": "<the six digits the phone shows>"}`)
		return
	}
	pr, err := c.st.GetMobilePairing(ctx, r.PathValue("id"))
	if err != nil || pr.UserID != sess.UserID || pr.Kind != store.MobileKindApproval {
		refuse(w, http.StatusNotFound, "no such phone among yours")
		return
	}
	if c.pages != nil {
		if proved, _ := c.pages.StepUpProved(r, auth.StepUpPair); !proved {
			writeJSON(w, http.StatusForbidden, map[string]any{
				"error":  "confirm it is you first, at the address in stepUp",
				"stepUp": auth.StepUpPath(auth.StepUpPair, ProfilePage)})
			return
		}
	}
	if pr.State != store.MobilePending || pr.ExpiresAt < c.now().Unix() {
		refuse(w, http.StatusGone, "this phone is no longer waiting for its code: scan the QR code again")
		return
	}
	code := strings.TrimSpace(body.Code)
	if subtle.ConstantTimeCompare([]byte(CodeHash(pr.ID, code)), []byte(pr.CodeHash)) != 1 {
		left, err := c.st.FailMobilePairingCode(ctx, pr.ID)
		if err != nil {
			refuse(w, http.StatusInternalServerError, "the code could not be checked")
			return
		}
		c.Record(ctx, "mobile.pairing.failed", sess.UserID, "", pr, "wrong code")
		if left == 0 {
			c.Tell(pr.UserID, DeviceEvent{ID: pr.ID, State: "cancelled", Name: pr.Name})
			refuse(w, http.StatusGone, fmt.Sprintf("%d wrong codes: the pairing is cancelled, scan the QR code again", store.MobileMaxFailures))
			return
		}
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"error": fmt.Sprintf("wrong code: %d tries left", left), "left": left})
		return
	}
	// The proof is spent with the phone it allowed: the next one asks again.
	if c.pages != nil && !c.pages.SpendStepUp(r, auth.StepUpPair) {
		writeJSON(w, http.StatusForbidden, map[string]any{
			"error":  "confirm it is you first, at the address in stepUp",
			"stepUp": auth.StepUpPath(auth.StepUpPair, ProfilePage)})
		return
	}
	if err := c.st.ConfirmMobilePairing(ctx, pr.ID, "", c.now().Unix()); err != nil {
		refuse(w, http.StatusGone, "this phone is no longer waiting for its code: scan the QR code again")
		return
	}
	c.Record(ctx, "mobile.pairing.confirmed", sess.UserID, "", pr, pr.Platform+", approval")
	c.Record(ctx, "mobile.approval.enabled", sess.UserID, "", pr, "paired through the relay")
	c.Tell(pr.UserID, DeviceEvent{ID: pr.ID, State: "added", Name: pr.Name, Model: pr.Model, Platform: pr.Platform})
	w.WriteHeader(http.StatusNoContent)
}

// remove takes a phone off the account's approvers: an approval device is
// removed and told; the companion app only stops approving, its pairing
// stays (it is removed from the Mobile app page).
func (c *Core) remove(w http.ResponseWriter, r *http.Request) {
	sess, ok := c.webSession(w, r, true)
	if !ok {
		return
	}
	ctx := r.Context()
	pr, err := c.st.GetMobilePairing(ctx, r.PathValue("id"))
	if err != nil || pr.UserID != sess.UserID {
		refuse(w, http.StatusNotFound, "no such phone among yours")
		return
	}
	if pr.Kind != store.MobileKindApproval {
		if err := c.st.SetMobileApprovalKey(ctx, pr.ID, ""); err != nil {
			refuse(w, http.StatusInternalServerError, "the phone could not stop approving")
			return
		}
		c.Record(ctx, "mobile.approval.disabled", sess.UserID, pr.TenantID, pr, "from the profile")
		c.Tell(pr.UserID, DeviceEvent{ID: pr.ID, State: "approves-off", Name: pr.Name})
		w.WriteHeader(http.StatusNoContent)
		return
	}
	c.RemoveDevice(ctx, pr, "from the profile")
	w.WriteHeader(http.StatusNoContent)
}

// removedPlain is the silent push that tells a removed device.
type removedPlain struct {
	V       int    `json:"v"`
	At      int64  `json:"at"`
	Exp     int64  `json:"exp"`
	Removed string `json:"removed"`
}

// RemoveDevice removes an approval device, and tells it by a silent push
// sent before its keys go.
func (c *Core) RemoveDevice(ctx context.Context, pr store.MobilePairing, from string) {
	now := c.now()
	plain, _ := json.Marshal(removedPlain{V: 1, At: now.Unix(), Exp: now.Add(sealedLife).Unix(), Removed: pr.ID})
	c.push(ctx, []devicePush{{pairing: pr, id: "removed-" + pr.ID, silent: true, plain: plain}})
	if err := c.st.DeleteMobilePairing(ctx, pr.ID); err != nil {
		slog.Error("phone: a device could not be removed", "device", pr.ID, "err", err)
		return
	}
	c.Record(ctx, "mobile.pairing.removed", pr.UserID, pr.TenantID, pr, from)
	c.Tell(pr.UserID, DeviceEvent{ID: pr.ID, State: "removed", Name: pr.Name})
}

// ---- the inbox ----

// inboxEvery is how often the inbox is read when nothing asks it sooner.
const inboxEvery = 5 * time.Minute

// Upkeep reads the inbox and checks the relay, at most every inboxEvery:
// called each minute by the gateway's upkeep, on the node holding its lock.
// A gateway that does not approve sign-ins on phones calls nothing.
func (c *Core) Upkeep(ctx context.Context) {
	if c.st == nil || !c.offered(ctx) {
		return
	}
	c.inboxMu.Lock()
	due := c.now().Sub(c.lastInbox) >= inboxEvery
	if due {
		c.lastInbox = c.now()
	}
	c.inboxMu.Unlock()
	if !due {
		return
	}
	c.checkRelay(ctx)
	c.readInbox(ctx)
}

// readSoon reads the inbox before a request is pushed, when it was not read
// in the last half minute: a new push token reaches the request.
func (c *Core) readSoon(ctx context.Context) {
	c.inboxMu.Lock()
	due := c.now().Sub(c.lastInbox) >= 30*time.Second
	if due {
		c.lastInbox = c.now()
	}
	c.inboxMu.Unlock()
	if due {
		c.readInbox(ctx)
	}
}

// inboxMessage is one message of GET /v1/inbox.
type inboxMessage struct {
	ID string `json:"id"`
	P  string `json:"p"`
	M  string `json:"m"`
}

// inboxPages is how many pages of the inbox one reading empties at most: a
// flood of messages nobody signed must not leave a device's push token
// waiting behind it for long.
const inboxPages = 10

// readInbox serves what devices left at the relay, page after page.
func (c *Core) readInbox(ctx context.Context) {
	for range inboxPages {
		if !c.readInboxPage(ctx) {
			return
		}
	}
}

// readInboxPage serves one page of the inbox, then drops it, and says
// whether it was full (there may be more).
func (c *Core) readInboxPage(ctx context.Context) bool {
	status, raw, err := c.relayCall(ctx, http.MethodGet, "/v1/inbox", nil)
	if err != nil || status != http.StatusOK {
		slog.Debug("phone: the inbox could not be read", "status", status, "err", err)
		return false
	}
	var page struct {
		Messages []inboxMessage `json:"messages"`
	}
	if json.Unmarshal(raw, &page) != nil || len(page.Messages) == 0 {
		return false
	}
	ids := make([]string, 0, len(page.Messages))
	for _, m := range page.Messages {
		ids = append(ids, m.ID)
		c.serveInbox(ctx, m)
	}
	body, _ := json.Marshal(map[string]any{"ids": ids})
	if status, _, err := c.relayCall(ctx, http.MethodPost, "/v1/inbox/ack", body); err != nil || status != http.StatusNoContent {
		slog.Info("phone: the inbox was read but not emptied; its messages come again and are refused as replays",
			"status", status, "err", err)
		return false
	}
	return len(page.Messages) >= 100
}

// serveInbox serves one message: a new push token, or the device's removal.
// Anything else is dropped. Each is a request the device signed, checked as
// one received directly, its time allowed inboxAge late.
func (c *Core) serveInbox(ctx context.Context, m inboxMessage) {
	pr, err := c.st.GetMobilePairing(ctx, m.P)
	if err != nil {
		return
	}
	r, _, ok := c.openRelayed(ctx, pr, aadInbox, m.M)
	if !ok {
		slog.Warn("phone: an inbox message does not open under its device's key", "device", pr.ID)
		return
	}
	hr := c.rebuild(ctx, pr.ID, r)
	if hr == nil {
		return
	}
	rec := &replyRecorder{header: http.Header{}, status: http.StatusOK}
	switch {
	case r.Method == http.MethodPut && r.Path == Prefix+"/pairings/self/push-token":
		c.inboxPushToken(rec, hr)
	case r.Method == http.MethodDelete && r.Path == Prefix+"/pairings/self":
		c.inboxRemove(rec, hr)
	default:
		slog.Warn("phone: an inbox message asks what the inbox does not carry", "device", pr.ID,
			"method", r.Method, "path", r.Path)
		return
	}
	if rec.status >= 300 {
		slog.Info("phone: an inbox message was refused", "device", pr.ID, "status", rec.status, "answer", rec.body.String())
	}
}

// inboxPushToken takes a device's new push token.
func (c *Core) inboxPushToken(w http.ResponseWriter, r *http.Request) {
	pr, body, fail := c.signedWithin(r, inboxAge)
	if fail != nil {
		fail.Write(w)
		return
	}
	var in struct {
		Token string `json:"token"`
		Env   string `json:"env"`
		Relay bool   `json:"relay"`
	}
	if err := json.Unmarshal(body, &in); err != nil || in.Token == "" || len(in.Token) > 4096 ||
		(in.Env != "production" && in.Env != "sandbox") {
		refuse(w, http.StatusUnprocessableEntity, `the body must be {"token": "<push token>", "env": "production" or "sandbox", "relay": true}`)
		return
	}
	if err := c.st.SetMobilePushToken(r.Context(), pr.ID, in.Token, in.Env, in.Relay); err != nil {
		refuse(w, http.StatusInternalServerError, "the push token could not be kept")
		return
	}
	c.st.TouchMobilePairing(r.Context(), pr.ID, c.now().Unix())
	w.WriteHeader(http.StatusNoContent)
}

// inboxRemove removes a device the person removed from the app.
func (c *Core) inboxRemove(w http.ResponseWriter, r *http.Request) {
	pr, _, fail := c.signedWithin(r, inboxAge)
	if fail != nil {
		fail.Write(w)
		return
	}
	if err := c.st.DeleteMobilePairing(r.Context(), pr.ID); err != nil {
		refuse(w, http.StatusInternalServerError, "the device could not be removed")
		return
	}
	// The web sessions an app pairing may have opened end with it.
	if c.sm != nil {
		if err := c.sm.RevokePairing(r.Context(), pr.ID); err != nil {
			slog.Error("phone: the sessions of a removed device were not ended", "device", pr.ID, "err", err)
		}
	}
	c.Record(r.Context(), "mobile.pairing.removed", pr.UserID, pr.TenantID, pr, "from the device, through the relay")
	c.Tell(pr.UserID, DeviceEvent{ID: pr.ID, State: "removed", Name: pr.Name})
	w.WriteHeader(http.StatusNoContent)
}
