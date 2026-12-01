package auth

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/softwarity/meerkat/internal/events"
	"github.com/softwarity/meerkat/internal/mail"
	"github.com/softwarity/meerkat/internal/store"
)

// Approving a sign-in on the paired phone (MOBILE-06): a second factor beside
// the code. The page shows two digits; the phone, told by a push or opened by
// hand, asks for them, and its biometrics sign the answer. The page learns it
// on the live channel and goes on.
//
// The flow step lives here, with the others; what the phone speaks, the
// request kept in the database and the push are Enterprise code (ee/mobile),
// registered through PhoneApprover. The community image has no approver: the
// step is never chosen, and its pages send whoever reaches them to the step
// they owe.

// stepPhone is the step: approve on the paired phone.
const stepPhone = "phone-approval"

// PhoneApprover is what ee/mobile does for the step.
type PhoneApprover interface {
	// Enrolled says the account has a device that approves its sign-ins,
	// and the gateway lets it: the approval is on, the app is offered. An
	// error when that cannot be told: the sign-in then stops, it never goes
	// on without the factor.
	Enrolled(ctx context.Context, userID string) (bool, error)
	// Ask opens the account's request for this sign-in, closing the one
	// before, and pushes it to the account's devices. A *PhonePaused when
	// the approval is paused for the account.
	Ask(ctx context.Context, ask PhoneAsk) (PhoneRequest, error)
	// Read answers a request, for the session it was made for only.
	Read(ctx context.Context, id, sessionID string) (PhoneRequest, error)
	// Spend uses an approved request once, for its session. It says whether
	// there was one.
	Spend(ctx context.Context, id, sessionID string) bool
	// Withdraw closes a request its browser no longer waits for.
	Withdraw(ctx context.Context, id, sessionID string)
}

// PhoneAsk is one sign-in to approve.
type PhoneAsk struct {
	UserID    string
	SessionID string
	// Browser and IP are what the phone shows of the sign-in.
	Browser string
	IP      string
}

// PhoneRequest is a request as the page sees it: never who answered.
type PhoneRequest struct {
	ID string
	// Number is the two digits the page shows.
	Number    string
	State     string
	ExpiresAt time.Time
}

// PhonePaused is Ask's refusal while the approval is paused for the account,
// after refusals in a row.
type PhonePaused struct{ Until time.Time }

func (p *PhonePaused) Error() string {
	return "approval on the phone is paused until " + p.Until.UTC().Format(time.RFC3339)
}

var phoneApprover PhoneApprover

// RegisterPhoneApprover is how ee/mobile adds the step.
func RegisterPhoneApprover(a PhoneApprover) { phoneApprover = a }

// PhoneTopic is the live channel's room of one request: its page listens
// there, and the answer is published there (EventPhone).
func PhoneTopic(id string) string { return "login-approval:" + id }

// EventPhone is the message type an answer is published with; its data is
// {"state": ...}.
const EventPhone = "login-approval"

// phoneEnrolled says the step is owed rather than the code's.
func phoneEnrolled(ctx context.Context, userID string) (bool, error) {
	if phoneApprover == nil {
		return false, nil
	}
	return phoneApprover.Enrolled(ctx, userID)
}

// phoneAskWindow and phoneAsks bound how many requests one account may
// open: each one is a push to the phone, and a password someone else holds
// must not become a way to ring it all night.
const (
	phoneAskWindow = 15 * time.Minute
	phoneAsks      = 10
)

var phoneChallengePage = flowPage("Approve on your phone - Meerkat", phoneChallengeBody)

type phoneChallengeData struct {
	flowChrome
	ID         string
	Number     string
	Expires    int64 // unix milliseconds, for the page's own clock
	NumberLine string
	// Notice replaces the number: paused, too many requests, refused...
	Notice     template.HTML
	Error      bool
	AllowTrust bool
	TrustLabel string
	// Code offers the code instead: the account has one.
	Code bool
}

func (h *Handler) showPhone(w http.ResponseWriter, r *http.Request) {
	sess, err := h.browserSession(r)
	if err != nil {
		http.Redirect(w, r, "/login?next="+url.QueryEscape(r.URL.String()), http.StatusSeeOther)
		return
	}
	if sess.Pending != stepPhone {
		http.Redirect(w, r, stepDest(sess), http.StatusSeeOther)
		return
	}
	ctx := r.Context()
	// The device was removed, or the approval turned off, since the password:
	// the step owed is decided again, as if the password had just been typed.
	enrolled, err := phoneEnrolled(ctx, sess.UserID)
	if err != nil {
		slog.Error("sign-in approval: whether the account approves on a phone could not be read", "user", sess.UserID, "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if !enrolled {
		h.redecide(w, r, sess)
		return
	}
	data := h.phoneData(r, sess.UserID)
	// allow counts this request: one ask, one count.
	if !h.regLimit.allow(ctx, "phone|"+sess.UserID, phoneAsks, phoneAskWindow) {
		data.Notice, data.Error = text(h.tr(r, "errTooManyAttempts")), true
		writeFlow(w, phoneChallengePage, data, http.StatusTooManyRequests)
		return
	}
	req, err := phoneApprover.Ask(ctx, PhoneAsk{UserID: sess.UserID, SessionID: h.sm.CurrentID(r),
		Browser: browserLabel(r), IP: clientIP(r)})
	var paused *PhonePaused
	switch {
	case errors.As(err, &paused):
		data.Notice = momentOf(paused.Until.Unix(), h.readerZone(ctx, sess.UserID)).In(h.tr(r, "phonePaused"))
		data.Error = true
		writeFlow(w, phoneChallengePage, data, http.StatusTooManyRequests)
		return
	case err != nil:
		slog.Error("a sign-in approval could not be asked", "user", sess.UserID, "err", err)
		data.Notice, data.Error = text(h.tr(r, "phoneUnavailable")), true
		writeFlow(w, phoneChallengePage, data, http.StatusServiceUnavailable)
		return
	}
	data.ID, data.Number, data.Expires = req.ID, req.Number, req.ExpiresAt.UnixMilli()
	data.NumberLine = fmt.Sprintf(h.tr(r, "phoneNumberHint"), req.Number)
	writeFlow(w, phoneChallengePage, data, http.StatusOK)
}

// phoneData is the page's frame: the trust box and the way out to the code.
func (h *Handler) phoneData(r *http.Request, userID string) phoneChallengeData {
	data := phoneChallengeData{flowChrome: h.flowData(r, "titlePhoneApproval")}
	if pol, err := h.st.GetTrustedBrowserPolicy(r.Context()); err == nil && pol.Allowed {
		data.AllowTrust = true
		data.TrustLabel = fmt.Sprintf(data.T["trustDays"], ttlDays(pol.TTL))
	}
	if totp, err := h.st.GetUserTOTP(r.Context(), userID); err == nil && totp.Enrolled {
		data.Code = true
	}
	return data
}

// text is a sentence of the catalogue, escaped for the page.
func text(s string) template.HTML {
	return template.HTML(template.HTMLEscapeString(s)) //nolint:gosec // escaped here
}

// redecide moves a session to the second factor its account owes NOW.
func (h *Handler) redecide(w http.ResponseWriter, r *http.Request, sess store.Session) {
	// Joining an external identity waits for a second factor, and the phone
	// is gone: back to the choice of another one, never to the end of the
	// sign-in without it.
	if s, ok := h.loadStepUp(r.Context(), h.sm.CurrentHash(r), sess.UserID); ok && s.For == stepUpLink {
		if err := h.sm.SetPending(r.Context(), r, stepVerify); err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		http.Redirect(w, r, "/"+stepVerify, http.StatusSeeOther)
		return
	}
	step, err := h.nextStepAfterPassword(r.Context(), sess.UserID, trustTokenOf(r))
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if step == "" {
		// Nothing owed any more (the approval was the only factor, and is
		// gone): the sign-in completes as it would have, had the password
		// been typed now.
		h.finishFlow(w, r, sess)
		return
	}
	if step == stepPhone {
		// The phone is owed after all (a device paired in between): the
		// approval page, never the end of the sign-in without it.
		http.Redirect(w, r, "/"+stepPhone, http.StatusSeeOther)
		return
	}
	if err := h.sm.SetPending(r.Context(), r, step); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/"+step, http.StatusSeeOther)
}

// doPhone is the page's form: go on once approved, or take the code.
func (h *Handler) doPhone(w http.ResponseWriter, r *http.Request) {
	sess, err := h.browserSession(r)
	if err != nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if sess.Pending != stepPhone {
		http.Error(w, "no approval on the phone is pending on this session", http.StatusForbidden)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	id, sid := r.PostFormValue("id"), h.sm.CurrentID(r)
	if r.PostFormValue("way") == "code" {
		if phoneApprover != nil && id != "" {
			phoneApprover.Withdraw(ctx, id, sid)
		}
		if totp, err := h.st.GetUserTOTP(ctx, sess.UserID); err != nil || !totp.Enrolled {
			http.Redirect(w, r, "/"+stepPhone, http.StatusSeeOther)
			return
		}
		if err := h.sm.SetPending(ctx, r, stepTOTP); err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		http.Redirect(w, r, "/"+stepTOTP, http.StatusSeeOther)
		return
	}
	if phoneApprover == nil || id == "" || !phoneApprover.Spend(ctx, id, sid) {
		// Not approved: what the request became is said, and a new one may
		// be sent from there.
		data := h.phoneData(r, sess.UserID)
		data.Notice, data.Error = text(h.tr(r, "phoneNotApproved")), true
		if phoneApprover != nil && id != "" {
			if req, err := phoneApprover.Read(ctx, id, sid); err == nil {
				data.Notice = text(h.tr(r, phoneStateKey(req.State)))
			}
		}
		writeFlow(w, phoneChallengePage, data, http.StatusUnprocessableEntity)
		return
	}
	h.regLimit.reset(ctx, "phone|"+sess.UserID)
	if r.PostFormValue("trust") != "" {
		h.issueTrust(w, r, sess.UserID)
	}
	h.finishFlow(w, r, sess)
}

// phoneStateKey is what the page says of a request that did not approve.
func phoneStateKey(state string) string {
	switch state {
	case store.ApprovalDenied:
		return "phoneDenied"
	case store.ApprovalWrong:
		return "phoneWrong"
	case store.ApprovalExpired:
		return "phoneExpired"
	case store.ApprovalReplaced, store.ApprovalWithdrawn:
		return "phoneReplaced"
	}
	return "phoneNotApproved"
}

// phoneEvents is the page's live channel: the room of its own request, on
// the plane it was opened on. An answer already given when the page connects
// is told at once.
func (h *Handler) phoneEvents(w http.ResponseWriter, r *http.Request) {
	sess, err := h.browserSession(r)
	if err != nil || sess.Pending != stepPhone || phoneApprover == nil || h.hub == nil {
		http.Error(w, "no approval on the phone is pending on this session", http.StatusForbidden)
		return
	}
	id := r.URL.Query().Get("r")
	req, err := phoneApprover.Read(r.Context(), id, h.sm.CurrentID(r))
	if err != nil {
		http.Error(w, "no such request for this session", http.StatusNotFound)
		return
	}
	sub, err := h.hub.Subscribe(PhoneTopic(id))
	if err != nil {
		http.Error(w, "the live channel is at capacity", http.StatusServiceUnavailable)
		return
	}
	// Read again once listening: an answer landing in between is then
	// heard, not lost.
	if again, err := phoneApprover.Read(r.Context(), id, h.sm.CurrentID(r)); err == nil {
		req = again
	}
	if req.State != store.ApprovalPending {
		h.hub.Deliver(PhoneTopic(id), phoneMessage(req.State))
	}
	if err := events.Serve(w, r, sub); err != nil && !errors.Is(err, events.ErrNotWebSocket) {
		slog.Debug("sign-in approval channel ended", "err", err)
	}
}

func phoneMessage(state string) []byte {
	return []byte(`{"type":"` + EventPhone + `","data":{"state":"` + state + `"}}`)
}

// AlertPhoneDenied mails the account that it answered "Not me" to a sign-in:
// whoever tried it holds the password (AUTH-23). Off the caller, best-effort.
func (h *Handler) AlertPhoneDenied(ctx context.Context, userID, browser, ip string, at time.Time) {
	u, err := h.st.GetUserByID(ctx, userID)
	if err != nil || u.Email == "" || !u.Enabled || (u.SelfRegistered && !u.EmailVerified) || h.Mailer == nil {
		return
	}
	ctx = context.WithoutCancel(ctx)
	h.pending.Add(1)
	go func() {
		defer h.pending.Done()
		ctx, cancel := context.WithTimeout(ctx, time.Minute)
		defer cancel()
		if !h.st.GetSMTP(ctx).Configured() {
			return
		}
		t := messagesFor(u.Locale)
		_, brand, _ := h.chrome()
		when := at.UTC().Format("2006-01-02 15:04") + " UTC"
		if loc := h.readerZone(ctx, u.ID); loc != nil {
			when = at.In(loc).Format("2006-01-02 15:04 MST")
		}
		msg := h.buildMail(ctx, u.Email, phoneDeniedSpec(t, brand.AppName, browser, ip, when))
		if err := h.sendMail(ctx, msg); err != nil {
			slog.Warn("refused sign-in notice not sent", "user", u.Username, "err", err)
		}
	}()
}

// phoneDeniedSpec is the notice, written once for the real mail and the
// relay screen's sample.
func phoneDeniedSpec(t map[string]string, app, browser, ip, when string) mail.Spec {
	subject := fmt.Sprintf(t["mailPhoneDeniedSubject"], app)
	return mail.Spec{
		Subject:   subject,
		Preheader: subject,
		Heading:   subject,
		Intro: []string{
			fmt.Sprintf(t["mailPhoneDeniedIntro"], app),
			fmt.Sprintf(t["mailPhoneDeniedWhen"], when),
			fmt.Sprintf(t["mailPhoneDeniedFrom"], browser, ip),
		},
		Outro: []string{t["mailPhoneDeniedOutro"]},
	}
}

const phoneChallengeBody = `    <form method="post" action="/phone-approval" id="ph" data-id="{{.ID}}" data-expires="{{.Expires}}"
      data-denied="{{.T.phoneDenied}}" data-wrong="{{.T.phoneWrong}}" data-expired="{{.T.phoneExpired}}"
      data-replaced="{{.T.phoneReplaced}}" data-approved="{{.T.phoneApproved}}">
      <h2 class="lead">{{.T.phoneApproveLead}}</h2>
      {{if .Number}}
      <p class="ph-number" data-approval-number="{{.Number}}" aria-describedby="ph-line">{{.Number}}</p>
      <p class="hint" id="ph-line">{{.NumberLine}}</p>
      {{end}}
      <p class="{{if .Error}}error{{else}}hint ph-said{{end}}" id="ph-say" role="status"{{if not .Notice}} hidden{{end}}>{{.Notice}}</p>
      <input type="hidden" name="id" value="{{.ID}}">
      {{if .AllowTrust}}
      <label class="trust">
        <input type="checkbox" name="trust" value="1">
        <span>{{.TrustLabel}}</span>
      </label>
      {{end}}
      <a class="choice ph-again" href="/phone-approval" id="ph-again"{{if .Number}} hidden{{end}}>{{.T.phoneSendAgain}}</a>
      {{if .Code}}<button class="choice" type="submit" name="way" value="code" formnovalidate>{{.T.phoneUseCode}}</button>{{end}}
    </form>
    <style>
      .hint { margin: 0; font-size: .82rem; color: var(--mk-on-surface-variant); }
      .ph-number {
        margin: 4px 0; text-align: center; font-family: var(--mk-mono); font-size: 3rem; font-weight: 600;
        letter-spacing: .12em; color: var(--mk-primary);
      }
      .ph-again { text-align: center; }
      .ph-again[hidden], .ph-number[hidden], #ph-line[hidden] { display: none; }
      .trust { display: flex; align-items: center; gap: 9px; font-size: .82rem; color: var(--mk-on-surface-variant); cursor: pointer; }
      .trust input { width: auto; margin: 0; accent-color: var(--mk-secondary); }
    </style>
    <form method="post" action="logout" class="leave">
      <button type="submit">{{.T.signOut}}</button>
    </form>
    <script>
    (function () {
      var form = document.getElementById('ph');
      var id = form.dataset.id;
      if (!id) return;
      var say = document.getElementById('ph-say');
      var again = document.getElementById('ph-again');
      var done = false;
      // The request's end, on the page's own clock: past it, the page says
      // so and offers a new one. A deadline, not a poll.
      function closed(text) {
        if (done) return;
        done = true;
        var n = document.querySelector('.ph-number');
        if (n) n.hidden = true;
        var line = document.getElementById('ph-line');
        if (line) line.hidden = true;
        say.textContent = text; say.className = 'error'; say.hidden = false;
        again.hidden = false;
      }
      var left = Number(form.dataset.expires) - Date.now();
      setTimeout(function () { closed(form.dataset.expired); }, Math.max(0, left));
      var ws = new WebSocket((location.protocol === 'https:' ? 'wss://' : 'ws://') + location.host +
        '/phone-approval/events?r=' + encodeURIComponent(id));
      ws.onmessage = function (e) {
        var m; try { m = JSON.parse(e.data); } catch (x) { return; }
        if (!m || m.type !== 'login-approval' || done) return;
        var s = m.data && m.data.state;
        if (s === 'approved') {
          done = true;
          say.textContent = form.dataset.approved; say.className = 'hint ph-said'; say.hidden = false;
          form.requestSubmit();
        } else if (s === 'denied') closed(form.dataset.denied);
        else if (s === 'wrong') closed(form.dataset.wrong);
        else if (s === 'expired') closed(form.dataset.expired);
        else if (s === 'replaced' || s === 'withdrawn') closed(form.dataset.replaced);
      };
    })();
    </script>
`
