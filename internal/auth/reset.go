package auth

import (
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/softwarity/meerkat/internal/mail"
	"github.com/softwarity/meerkat/internal/store"
	"golang.org/x/crypto/bcrypt"
)

// Forgot password (AUTH-21): a one-shot mailed link, 1 hour, that lets the
// user set a new password. Anti-enumeration throughout (the outcome page
// never says whether the address exists), rate-limited per IP, and a
// successful reset REVOKES every session of the account - an intruder's
// stolen session dies with the old password.

const resetPurpose = "reset"

var (
	forgotPage     = flowPage("forgot-password", forgotBody)
	forgotSentPage = flowPage("forgot-sent", forgotSentBody)
	forgotCodePage = flowPage("forgot-code", forgotCodeBody)
	resetPage      = flowPage("reset-password", resetBody)
	resetDonePage  = flowPage("reset-done", resetDoneBody)
)

type forgotData struct {
	flowChrome
	Error string
	// Code says what the page will send: a code when the gateway cannot
	// vouch for a link's address (mailcode.go), a link otherwise. The page
	// promised a link in both cases, and a code arrived for someone who had
	// already closed the page it is typed into.
	Code bool
}

const forgotBody = `    <form method="post" action="/forgot-password">
      <h2 class="lead">{{.T.forgotLead}}</h2>
      {{if .Error}}<p class="error" role="alert">{{.Error}}</p>{{end}}
      <p class="hint">{{if .Code}}{{.T.forgotHintCode}}{{else}}{{.T.forgotHint}}{{end}}</p>
      <label class="field">
        <span>{{.T.email}}</span>
        <input name="email" type="email" autocomplete="email" autofocus required>
      </label>
      <button type="submit">{{if .Code}}{{.T.forgotCtaCode}}{{else}}{{.T.forgotCta}}{{end}}</button>
    </form>
    <p class="back"><a href="/login">{{.T.backToLogin}}</a></p>
`

const forgotSentBody = `    <form onsubmit="return false">
      <h2 class="lead">{{.T.registerSentLead}}</h2>
      ` + sentToLine + `
      <p class="hint">{{.T.forgotSentHint}}</p>
    </form>
    {{if .SentTo}}<form method="post" action="/forgot-password" class="leave resend">
      <p class="hint">{{.T.nothingReceived}}</p>
      <input type="hidden" name="email" value="{{.SentTo}}">
      <button type="submit">{{.T.sendAgain}}</button>
    </form>{{end}}
    <p class="back"><a href="/forgot-password">{{.T.useAnotherAddress}}</a></p>
    <p class="back"><a href="/login">{{.T.backToLogin}}</a></p>
`

// The same outcome when the mail carries a code rather than a link
// (mailcode.go): the page waits for it, in this browser.
const forgotCodeBody = `    <form method="post" action="/reset-password/code">
      <h2 class="lead">{{.T.registerSentLead}}</h2>
      {{if .Error}}<p class="error" role="alert">{{.Error}}</p>{{end}}
      ` + sentToLine + `
      <p class="hint">{{.Hint}}</p>
      <label class="field">
        <span>{{.T.authCode}}</span>
        <input name="code" inputmode="numeric" autocomplete="one-time-code" autofocus required>
      </label>
      <input type="hidden" name="email" value="{{.SentTo}}">
      <button type="submit">{{.T.mailResetCta}}</button>
    </form>
    {{if .SentTo}}<form method="post" action="/forgot-password" class="leave resend">
      <p class="hint">{{.T.nothingReceived}}</p>
      <input type="hidden" name="email" value="{{.SentTo}}">
      <button type="submit">{{.T.sendAgain}}</button>
    </form>{{end}}
    <p class="back"><a href="/forgot-password">{{.T.useAnotherAddress}}</a></p>
    <p class="back"><a href="/login">{{.T.backToLogin}}</a></p>
`

// sentData is a "check your inbox" page that waits for nothing: the address
// said back, and the way to ask again.
type sentData struct {
	flowChrome
	SentTo string
}

// sentToLine says where the mail went, on every page that waits for one.
const sentToLine = `{{if .SentTo}}<p class="sent-to">{{.T.sentTo}} <strong>{{.SentTo}}</strong></p>{{end}}`

type codeData struct {
	flowChrome
	// SentTo: see signinSentData.
	SentTo string
	Hint   string
	Error  string
}

type resetData struct {
	flowChrome
	Token string
	Error string
}

const resetBody = `    <form method="post" action="/reset-password">
      <h2 class="lead">{{.T.resetLead}}</h2>
      {{if .Error}}<p class="error" role="alert">{{.Error}}</p>{{end}}
      <label class="field">
        <span>{{.T.newPassword}}</span>
        <input name="password" type="password" autocomplete="new-password" autofocus required>
      </label>
` + pwRulesBlock + `      <label class="field">
        <span>{{.T.confirmPassword}}</span>
        <input name="confirm" type="password" autocomplete="new-password" required>
      </label>
      <input type="hidden" name="token" value="{{.Token}}">
      <button type="submit">{{.T.resetCta}}</button>
    </form>
`

const resetDoneBody = `    <form onsubmit="return false">
      <h2 class="lead">{{.T.resetDoneLead}}</h2>
      <p class="hint">{{.T.resetDoneHint}}</p>
      <a class="primary" href="/login">{{.T.signIn}}</a>
    </form>
`

func (h *Handler) showForgot(w http.ResponseWriter, r *http.Request) {
	if !h.forgotOpen(r) {
		http.NotFound(w, r)
		return
	}
	writeFlow(w, forgotPage, forgotData{flowChrome: h.flowData(r, "titleForgot"), Code: h.linkOrigin(r) == ""}, http.StatusOK)
}

// forgotOpen: the reset flow needs working outbound mail, and a local password
// that still opens something (AUTH-24). Resetting a password the data plane
// refuses is a journey that succeeds at every step and helps nobody.
func (h *Handler) forgotOpen(r *http.Request) bool {
	return h.Mailer != nil && h.st.GetSMTP(r.Context()).Configured() &&
		h.localPasswordAllowed(r.Context())
}

func (h *Handler) doForgot(w http.ResponseWriter, r *http.Request) {
	if !h.forgotOpen(r) {
		http.NotFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	email := strings.TrimSpace(r.PostFormValue("email"))
	if email == "" {
		writeFlow(w, forgotPage, forgotData{
			flowChrome: h.flowData(r, "titleForgot"), Error: h.tr(r, "errBadEmail"),
		}, http.StatusUnprocessableEntity)
		return
	}
	if !h.forgotAllow(r) {
		writeFlow(w, forgotPage, forgotData{
			flowChrome: h.flowData(r, "titleForgot"), Error: h.tr(r, "errTooManyAttempts"),
		}, http.StatusTooManyRequests)
		return
	}
	// A link only where the gateway can vouch for its address; a code
	// otherwise, bound to this browser - bound BEFORE the address is looked
	// up, so the answer is the same whether an account matched.
	origin, reqID := h.linkOrigin(r), ""
	if origin == "" {
		var err error
		if reqID, err = h.bindBrowser(w, r); err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
	}
	// Whatever happens next, the SAME outcome page: no address enumeration.
	if userID, err := h.st.UserIDByEmail(r.Context(), email); err == nil {
		// An account born at an authority (OIDC, LDAP, GitHub) has no local
		// password: a link to set one would open a second door the authority
		// knows nothing about, which is what a federated account is meant not
		// to have. Same outcome page all the same - nothing is enumerated.
		if u, err := h.st.GetUserByID(r.Context(), userID); err == nil &&
			u.Enabled && (!u.SelfRegistered || u.EmailVerified) && u.PasswordHash != "" &&
			h.localPasswordAllowed(r.Context()) {
			if err := h.sendReset(r, u.ID, u.Email, u.Locale, origin, reqID); err != nil {
				slog.Error("reset e-mail failed", "user", u.Username, "err", err)
			}
			h.security(r, secPasswordForgot, u, "")
		}
	}
	if origin == "" {
		h.renderForgotCode(w, r, "", http.StatusOK)
		return
	}
	writeFlow(w, forgotSentPage, sentData{flowChrome: h.flowData(r, "titleForgot"), SentTo: email}, http.StatusOK)
}

func (h *Handler) renderForgotCode(w http.ResponseWriter, r *http.Request, errMsg string, status int) {
	data := codeData{flowChrome: h.flowData(r, "titleForgot"), Error: errMsg, SentTo: strings.TrimSpace(r.PostFormValue("email"))}
	data.Hint = fmt.Sprintf(data.T["signinCodeSentHint"], minutesLabel(data.T, signinCodeTTL))
	writeFlow(w, forgotCodePage, data, status)
}

// sendReset mails a link rooted at origin, or - origin empty - a code bound
// to the browser reqID names.
func (h *Handler) sendReset(r *http.Request, userID, email, locale, origin, reqID string) error {
	if locale == "" {
		locale = prefsOf(r, h.offeredLanguages()).Lang
	}
	t := messagesFor(locale)
	_, brand, _ := h.chrome()
	if origin == "" {
		code, err := h.putMailCode(r, reqID, userID, resetCodePurpose, "")
		if err != nil {
			return err
		}
		return h.sendMail(r.Context(), h.buildMail(r.Context(), email, mail.Spec{
			Subject:   fmt.Sprintf(t["mailResetSubject"], brand.AppName),
			Preheader: t["mailResetHeading"],
			Heading:   t["mailResetHeading"],
			Intro:     []string{fmt.Sprintf(t["mailResetCodeIntro"], brand.AppName)},
			Code:      code,
			CodeNote:  fmt.Sprintf(t["mailOtpNote"], minutesLabel(t, signinCodeTTL)),
			Outro:     []string{t["mailResetOutro"]},
		}))
	}
	token, err := randToken()
	if err != nil {
		return err
	}
	if err := h.st.PutEmailToken(r.Context(), hashTrust(token), userID, resetPurpose,
		time.Now().Add(time.Hour).Unix()); err != nil {
		return err
	}
	link := origin + "/reset-password?token=" + token
	return h.sendMail(r.Context(), h.buildMail(r.Context(), email, mail.Spec{
		Subject:   fmt.Sprintf(t["mailResetSubject"], brand.AppName),
		Preheader: t["mailResetHeading"],
		Heading:   t["mailResetHeading"],
		Intro:     []string{fmt.Sprintf(t["mailResetIntro"], brand.AppName)},
		Button:    &mail.Button{Label: t["mailResetCta"], URL: link},
		Outro:     []string{t["mailResetOutro"]},
	}))
}

// doResetCode takes the code typed in the browser that asked, and opens the
// new-password form exactly as the link would: with a reset token, short-lived,
// that the form's POST spends.
func (h *Handler) doResetCode(w http.ResponseWriter, r *http.Request) {
	if !h.forgotOpen(r) {
		http.NotFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	userID, _, out := h.takeMailCode(w, r, resetCodePurpose)
	switch out {
	case codeNoBinding:
		http.Redirect(w, r, "/forgot-password", http.StatusSeeOther)
		return
	case codeTooMany:
		h.renderForgotCode(w, r, h.tr(r, "errTooManyAttempts"), http.StatusTooManyRequests)
		return
	case codeWrong:
		h.renderForgotCode(w, r, h.tr(r, "errSigninCode"), http.StatusUnauthorized)
		return
	}
	token, err := randToken()
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if err := h.st.PutEmailToken(r.Context(), hashTrust(token), userID, resetPurpose,
		time.Now().Add(signinCodeTTL).Unix()); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	writeFlow(w, resetPage, resetData{
		flowChrome: h.withPasswordRules(r.Context(), h.flowData(r, "titleReset")), Token: token,
	}, http.StatusOK)
}

// showReset displays the new-password form. The token is only PEEKED here:
// mail scanners prefetch links, a consuming GET would kill them for the
// human. Consumption happens on the POST.
func (h *Handler) showReset(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	if token == "" {
		http.NotFound(w, r)
		return
	}
	if _, err := h.st.PeekEmailToken(r.Context(), hashTrust(token), resetPurpose, time.Now().Unix()); err != nil {
		h.renderLinkDead(w, r, "titleReset", "errResetExpired", "/forgot-password", "askNewLink", http.StatusUnprocessableEntity)
		return
	}
	writeFlow(w, resetPage, resetData{
		flowChrome: h.withPasswordRules(r.Context(), h.flowData(r, "titleReset")), Token: token,
	}, http.StatusOK)
}

func (h *Handler) doReset(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	token := r.PostFormValue("token")
	password := r.PostFormValue("password")
	renderErr := func(key string, status int) {
		writeFlow(w, resetPage, resetData{
			flowChrome: h.withPasswordRules(r.Context(), h.flowData(r, "titleReset")), Token: token, Error: h.tr(r, key),
		}, status)
	}
	switch {
	case token == "":
		http.NotFound(w, r)
		return
	case !h.passwordPolicy(r.Context()).Accepts(password):
		renderErr("errPwPolicy", http.StatusUnprocessableEntity)
		return
	case password != r.PostFormValue("confirm"):
		renderErr("errPwMismatch", http.StatusUnprocessableEntity)
		return
	}
	userID, err := h.st.TakeEmailToken(r.Context(), hashTrust(token), resetPurpose, time.Now().Unix())
	if err != nil {
		h.renderLinkDead(w, r, "titleReset", "errResetExpired", "/forgot-password", "askNewLink", http.StatusUnprocessableEntity)
		return
	}
	// The reuse rule applies here too - a reset is where someone reaches for
	// the password they know best, which is the one being replaced. Checked
	// AFTER the token is spent: a refusal here means asking for a new link,
	// which is the honest cost of a one-time token.
	if u, err := h.st.GetUserByID(r.Context(), userID); err == nil &&
		h.passwordReused(r.Context(), u, password) {
		renderErr("errPwReused", http.StatusUnprocessableEntity)
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), passwordCost)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if err := h.st.SetUserPassword(r.Context(), userID, string(hash), false); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			h.renderLinkDead(w, r, "titleReset", "errResetExpired", "/forgot-password", "askNewLink", http.StatusUnprocessableEntity)
			return
		}
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	// The new password KILLS every live session of the account: whoever held
	// one (including a possible intruder) signs in again or is out.
	//
	// The rows go, and then the caches: Resolve answers from memory for a few
	// seconds, so without this the intruder keeps their page for that long -
	// on every gateway, including the ones that heard nothing.
	h.securityOf(r, secPasswordReset, userID, "")
	if _, err := h.st.DeleteSessionsForUser(r.Context(), userID); err != nil {
		slog.Warn("session revocation after reset failed", "err", err)
	}
	h.sm.Revoked(userID)
	// And every OTHER way back in that the old password could have minted: the
	// remembered browsers, which skip the second factor, and the API tokens,
	// which outlive any password. A reset is often the answer to "somebody else
	// had it", and a door they opened with it must close with it.
	if err := h.st.RevokeAllTrustedBrowsers(r.Context(), userID); err != nil {
		slog.Warn("trusted browsers not revoked after reset", "err", err)
	}
	if ids, err := h.st.RevokeAllAPITokens(r.Context(), userID); err != nil {
		slog.Warn("tokens not revoked after reset", "err", err)
	} else {
		for _, id := range ids {
			h.sm.TokenChanged(id)
		}
	}
	// And the paired phones: one paired by whoever had the password opens
	// sessions, reads the notifications and approves sign-ins on its own key,
	// whatever the password became. Its pending approvals go with it.
	if err := h.st.ForgetDevices(r.Context(), userID); err != nil {
		slog.Warn("paired devices not dropped after reset", "err", err)
	}
	// Tell the owner (best-effort): an unexpected reset is worth an alarm.
	if u, err := h.st.GetUserByID(r.Context(), userID); err == nil && u.Email != "" {
		t := messagesFor(u.Locale)
		_, brand, _ := h.chrome()
		if err := h.sendMail(r.Context(), h.buildMail(r.Context(), u.Email, mail.Spec{
			Subject:   fmt.Sprintf(t["mailPwChangedSubject"], brand.AppName),
			Preheader: fmt.Sprintf(t["mailPwChangedSubject"], brand.AppName),
			Heading:   fmt.Sprintf(t["mailPwChangedSubject"], brand.AppName),
			Intro:     []string{fmt.Sprintf(t["mailPwChangedBody"], brand.AppName)},
		})); err != nil {
			slog.Warn("password-changed notice failed", "user", u.Username, "err", err)
		}
	}
	writeFlow(w, resetDonePage, struct{ flowChrome }{h.flowData(r, "titleReset")}, http.StatusOK)
}

// forgotAllow bounds reset requests per address, on a counter of their own
// (AUTH-21) - no longer the registration's: a busy sign-up page used to
// throttle resets, and a flood of reset requests closed registration.
func (h *Handler) forgotAllow(r *http.Request) bool {
	pol := h.st.GetRateLimitPolicy(r.Context())
	window := 15 * time.Minute
	if d, err := store.ParseISODuration(pol.LoginWindow); err == nil && d > 0 {
		window = d
	}
	return h.regLimit.allow(r.Context(), "forgot|"+clientIP(r), pol.ResetAttempts, window)
}
