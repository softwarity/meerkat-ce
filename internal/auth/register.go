package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html/template"
	"log/slog"
	"math"
	"net/http"
	netmail "net/mail"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/softwarity/meerkat/internal/captcha"
	"github.com/softwarity/meerkat/internal/filters"
	"github.com/softwarity/meerkat/internal/mail"
	"github.com/softwarity/meerkat/internal/store"
)

// Self-registration (AUTH-12): an OPT-IN policy. The account is created
// disabled-for-login until its address is confirmed through a one-shot mailed
// link; once confirmed, the app-admins are notified and the user waits on
// /account-pending until someone (or a mapping rule, later) grants access.
//
// Anti-enumeration: the outcome page is the same whether the account was
// created or the username/address was already taken.

const confirmPurpose = "confirm"

// selfRegisterOpen reports whether /register is reachable: the policy must be
// on, the gateway must be able to send the confirmation e-mail, AND a local
// password must still open the data plane (AUTH-24).
//
// That last condition is what stops a dead end: signing up mints a LOCAL
// account with a local password, and where such a password is refused the
// person would confirm their address, choose a password, and land on a form
// that will never accept it.
func (h *Handler) selfRegisterOpen(ctx context.Context) bool {
	local, err := h.st.GetAuthProvider(ctx, store.LocalProviderID)
	return err == nil && !h.adminPlane &&
		local.Enabled && h.st.SelfRegistrationAllowed(ctx, local) &&
		h.st.GetSMTP(ctx).Configured()
}

// captchaRequired: the anti-robot check rides /register unless the local
// authority turned it off. It lives THERE because it guards that authority's
// public form, and nothing else.
func (h *Handler) captchaRequired(ctx context.Context) bool {
	local, err := h.st.GetAuthProvider(ctx, store.LocalProviderID)
	return err != nil || local.Captcha
}

const captchaPrefix = "captcha:" // challenge ids are namespaced per purpose

// newCaptcha mints a code, stores its HASH as a 10-minute one-shot challenge,
// and hands the template the id + inline PNG.
func (h *Handler) newCaptcha(ctx context.Context) (id string, img template.URL, err error) {
	code, png, err := captcha.Generate()
	if err != nil {
		return "", "", err
	}
	id = randomID()
	if err := h.st.PutChallenge(ctx, captchaPrefix+id, hashTrust(code),
		time.Now().Add(10*time.Minute).Unix()); err != nil {
		return "", "", err
	}
	//nolint:gosec // a data: URI of our own freshly encoded PNG
	return id, template.URL("data:image/png;base64," + base64.StdEncoding.EncodeToString(png)), nil
}

// checkCaptcha consumes the challenge (one shot, right or wrong) and compares
// the visitor's answer to the stored hash.
func (h *Handler) checkCaptcha(ctx context.Context, id, answer string) bool {
	if id == "" {
		return false
	}
	want, err := h.st.TakeChallenge(ctx, captchaPrefix+id, time.Now().Unix())
	if err != nil {
		return false
	}
	return want == hashTrust(strings.TrimSpace(answer))
}

func (h *Handler) sendMail(ctx context.Context, msg mail.Message) error {
	if h.Mailer == nil {
		return fmt.Errorf("mail: SMTP is not configured")
	}
	return h.Mailer(ctx, msg)
}

// rateLimiter is a sliding-window attempt counter (SEC-10, AUTH-11), kept in
// the database so every gateway counts the same attempts - see
// internal/store/attempts.go for why that is not a map any more.
//
// Recording and clearing are best effort. COUNTING FAILS CLOSED: a count the
// database will not give is answered as "over every limit", so the throttle
// refuses rather than lets everything through. Answering 0 there turned any
// trouble reading the counters - a lock, a full disk - into an unlimited
// password guesser, which is exactly the moment somebody is hammering.
type rateLimiter struct{ st *store.Store }

// countUnknown is what count answers when the database would not count: more
// than any limit a policy can name.
const countUnknown = math.MaxInt32

func newRateLimiter(st *store.Store) *rateLimiter { return &rateLimiter{st: st} }

// hit records one attempt for key.
func (l *rateLimiter) hit(ctx context.Context, key string) {
	if err := l.st.RecordAttempt(ctx, key); err != nil {
		slog.Warn("attempt not counted", "err", err)
	}
}

// count reports the live attempts for key within window.
func (l *rateLimiter) count(ctx context.Context, key string, window time.Duration) int {
	n, err := l.st.CountAttempts(ctx, key, time.Now().Add(-window))
	if err != nil {
		slog.Warn("attempts not counted: refusing as if over the limit", "key", keyKind(key), "err", err)
		return countUnknown
	}
	return n
}

// keyKind is the part of a counter key that names the counter ("totp",
// "reg"...), for a log line that should not carry the address or the name.
func keyKind(key string) string {
	kind, _, _ := strings.Cut(key, "|")
	return kind
}

// reset clears the key (a successful sign-in forgives the failures).
func (l *rateLimiter) reset(ctx context.Context, key string) {
	if err := l.st.ClearAttempts(ctx, key); err != nil {
		slog.Warn("attempts not cleared", "err", err)
	}
}

// allow counts THIS attempt against the limit (register-style: every try
// costs, success or not).
//
// Reading then writing is not atomic across nodes, so a burst arriving on
// several gateways at the same instant can land one or two over the limit.
// That is the accepted precision of a throttle: what it exists to stop is a
// thousand tries, not the sixth.
func (l *rateLimiter) allow(ctx context.Context, key string, limit int, window time.Duration) bool {
	if l.count(ctx, key, window) >= limit {
		return false
	}
	l.hit(ctx, key)
	return true
}

// registerAllow is the fixed policy of the unauthenticated WRITE endpoints
// (/register, /forgot-password): 5 tries per IP per 15 minutes.
func (h *Handler) registerAllow(ctx context.Context, ip string) bool {
	return h.regLimit.allow(ctx, "reg|"+ip, 5, 15*time.Minute)
}

// ---- pages ----

var (
	registerPage     = flowPage("register", registerBody)
	registerSentPage = flowPage("register-sent", registerSentBody)
	registerCodePage = flowPage("register-code", registerCodeBody)
	confirmedPage    = flowPage("confirmed", confirmedBody)
	pendingPage      = flowPage("account-pending", pendingBody)
	linkDeadPage     = flowPage("link-dead", linkDeadBody)
)

type registerData struct {
	flowChrome
	Error    string
	Username string
	Email    string
	Fullname string
	// The home-grown captcha (empty id = check disabled by policy).
	CaptchaID  string
	CaptchaImg template.URL
}

// captchaField is the picture code as a form shows it, for /register and - once
// an account has collected too many failures - /login. One block, so the two
// pages draw the same thing; refresh is the endpoint its button asks for a new
// image, which is the one difference between them.
func captchaField(refresh string) string {
	return `      {{if .CaptchaID}}
      <style>
      .captcha-row { display: flex; align-items: center; gap: 10px; }
      .captcha-row img {
        border: 1px solid var(--mk-outline); border-radius: var(--mk-radius-small);
        max-width: calc(100% - 46px); height: auto;
      }
      /* small round refresh, same family as the scheme pills */
      .captcha-new {
        margin: 0; padding: 0; width: 32px; height: 32px; flex: none;
        border: 1px solid transparent; border-radius: 50%;
        background: none; box-shadow: none; color: var(--mk-on-surface-variant);
        font-size: 1.1rem; line-height: 1; cursor: pointer;
        display: grid; place-items: center;
      }
      .captcha-new:hover {
        color: var(--mk-secondary); border-color: var(--mk-outline);
        background: var(--mk-surface-container); filter: none; box-shadow: none;
      }
      .captcha-new:active { transform: none; }
      </style>
      <label class="field">
        <span>{{.T.captchaLabel}}</span>
        <div class="captcha-row">
          <img id="cap-img" src="{{.CaptchaImg}}" alt="{{.T.captchaAlt}}">
          <button type="button" class="captcha-new" id="cap-new" title="{{.T.captchaNew}}" aria-label="{{.T.captchaNew}}">&#8635;</button>
        </div>
        <input name="captcha" inputmode="numeric" autocomplete="off" required>
        <input type="hidden" name="captcha_id" id="cap-id" value="{{.CaptchaID}}">
      </label>
      <script>
      (() => {
        const btn = document.getElementById('cap-new');
        if (!btn) return;
        btn.addEventListener('click', async () => {
          try {
            const c = await fetch('` + refresh + `', { method: 'POST' }).then((r) => r.json());
            document.getElementById('cap-img').src = c.img;
            document.getElementById('cap-id').value = c.id;
          } catch (e) { /* keep the current image */ }
        });
      })();
      </script>
      {{end}}
`
}

var registerBody = `    <form method="post" action="/register">
      <h2 class="lead">{{.T.registerLead}}</h2>
      {{if .Error}}<p class="error" role="alert">{{.Error}}</p>{{end}}
      <label class="field">
        <span>{{.T.username}}</span>
        <input name="username" autocomplete="username" value="{{.Username}}" autofocus required>
      </label>
      <label class="field">
        <span>{{.T.email}}</span>
        <input name="email" type="email" autocomplete="email" value="{{.Email}}" required>
      </label>
      <label class="field">
        <span>{{.T.fullname}}</span>
        <input name="fullname" autocomplete="name" value="{{.Fullname}}">
      </label>
      <label class="field">
        <span>{{.T.password}}</span>
        <input name="password" type="password" autocomplete="new-password" required>
      </label>
` + pwRulesBlock + `      <label class="field">
        <span>{{.T.confirmPassword}}</span>
        <input name="confirm" type="password" autocomplete="new-password" required>
      </label>
` + captchaField("/register/captcha") + `      <button type="submit">{{.T.registerCta}}</button>
    </form>
    <p class="back"><a href="/login">{{.T.backToLogin}}</a></p>
`

// The link's lifetime is the policy's, said the way the mail says it: the
// page wrote "24 hours" whatever the policy gave.
type registerSentData struct {
	flowChrome
	SentTo   string
	Validity string
}

const registerSentBody = `    <form onsubmit="return false">
      <h2 class="lead">{{.T.registerSentLead}}</h2>
      ` + sentToLine + `
      <p class="hint">{{.T.registerSentLink}} {{.Validity}}</p>
    </form>
    <p class="back"><a href="/login">{{.T.backToLogin}}</a></p>
`

// The same outcome when the mail carries a code rather than a link
// (mailcode.go).
const registerCodeBody = `    <form method="post" action="/confirm/code">
      <h2 class="lead">{{.T.registerSentLead}}</h2>
      {{if .Error}}<p class="error" role="alert">{{.Error}}</p>{{end}}
      ` + sentToLine + `
      <p class="hint">{{.Hint}}</p>
      <label class="field">
        <span>{{.T.authCode}}</span>
        <input name="code" inputmode="numeric" autocomplete="one-time-code" autofocus required>
      </label>
      <input type="hidden" name="email" value="{{.SentTo}}">
      <button type="submit">{{.T.mailConfirmCta}}</button>
    </form>
    <p class="back"><a href="/login">{{.T.backToLogin}}</a></p>
`

const confirmedBody = `    <form onsubmit="return false">
      <h2 class="lead">{{.T.confirmedLead}}</h2>
      <p class="hint">{{.T.confirmedHint}}</p>
      <a class="primary" href="/login">{{.T.signIn}}</a>
    </form>
`

// The page a mailed link lands on when it cannot do its job: expired, spent,
// or - for an address change - the address taken meanwhile. It used to be
// http.Error, a naked line of text in a browser that had just left a themed
// mail, for someone who only clicked late. The sentence already says what to
// do next; the link under it goes there.
type linkDeadData struct {
	flowChrome
	Error string
	// Back is where the page sends on, as its one button: a new link asked
	// for, the sign-in, the profile.
	Back string
	// BackLabel is the button's text, already translated.
	BackLabel string
	// Used offers the sign-in beside it: a link already followed once is
	// spent, and whoever followed it may simply have nothing left to do.
	Used bool
}

// A link that aged is an ordinary thing, not an alarm: a title, the reason in
// the card's voice, and the one action that helps - not a red line in an
// empty card.
const linkDeadBody = `    <form onsubmit="return false">
      <h2 class="lead">{{.T.linkDeadLead}}</h2>
      <p class="hint">{{.Error}}</p>
      <a class="primary" href="{{.Back}}">{{.BackLabel}}</a>
    </form>
    {{if .Used}}<p class="back">{{.T.linkDeadUsed}} <a href="/login">{{.T.signIn}}</a></p>{{end}}
`

// renderLinkDead answers a mailed link that is no use any more, under the
// title of the journey it belonged to, with the status it always had.
func (h *Handler) renderLinkDead(w http.ResponseWriter, r *http.Request, title, errKey, back, backKey string, status int) {
	c := h.flowData(r, title)
	writeFlow(w, linkDeadPage, linkDeadData{
		flowChrome: c, Error: c.T[errKey], Back: back, BackLabel: c.T[backKey],
		Used: back != "/login" && back != "/profile",
	}, status)
}

type pendingData struct {
	flowChrome
	Public []publicLink
}

const pendingBody = `    <form onsubmit="return false">
      <h2 class="lead">{{.T.pendingLead}}</h2>
      <p class="hint">{{.T.pendingHint}}</p>
    </form>
    {{if .Brand.Contact}}<p class="back"><a href="{{.Brand.Contact}}">{{.T.contactAdmin}}</a></p>{{end}}
    {{if .Public}}<div class="public">
      <p class="eyebrow">{{.T.orOpenThese}}</p>
      <nav class="public-links">
        {{range .Public}}{{if .Head}}<span class="group">{{.Group}}</span>{{end}}<a href="{{.Href}}">{{.Name}}</a>{{end}}
      </nav>
    </div>{{end}}
    <p class="back"><a href="/profile">{{.T.backToProfile}}</a></p>
`

// ---- handlers ----

func (h *Handler) showRegister(w http.ResponseWriter, r *http.Request) {
	if !h.selfRegisterOpen(r.Context()) {
		http.NotFound(w, r)
		return
	}
	h.renderRegister(w, r, registerData{}, http.StatusOK)
}

func (h *Handler) renderRegister(w http.ResponseWriter, r *http.Request, data registerData, status int) {
	data.flowChrome = h.withPasswordRules(r.Context(), h.flowData(r, "titleRegister"))
	// Every render carries a FRESH captcha (the previous one, consumed or
	// not, never comes back).
	if h.captchaRequired(r.Context()) {
		id, img, err := h.newCaptcha(r.Context())
		if err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		data.CaptchaID, data.CaptchaImg = id, img
	}
	writeFlow(w, registerPage, data, status)
}

// doRegisterCaptcha hands the refresh button a fresh image (JSON, POST so it
// is never cached or prefetched).
func (h *Handler) doRegisterCaptcha(w http.ResponseWriter, r *http.Request) {
	if !h.selfRegisterOpen(r.Context()) || !h.captchaRequired(r.Context()) {
		http.NotFound(w, r)
		return
	}
	h.writeCaptcha(w, r)
}

// writeCaptcha answers a refresh button with a fresh challenge, as JSON.
func (h *Handler) writeCaptcha(w http.ResponseWriter, r *http.Request) {
	id, img, err := h.newCaptcha(r.Context())
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]string{"id": id, "img": string(img)})
}

func (h *Handler) doRegister(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !h.selfRegisterOpen(ctx) {
		http.NotFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	data := registerData{
		Username: strings.TrimSpace(r.PostFormValue("username")),
		Email:    strings.TrimSpace(r.PostFormValue("email")),
		Fullname: strings.TrimSpace(r.PostFormValue("fullname")),
	}
	password := r.PostFormValue("password")
	switch {
	case data.Username == "" || data.Email == "":
		h.renderRegister(w, r, withErr(data, h.tr(r, "errRegisterMissing")), http.StatusUnprocessableEntity)
		return
	case !h.passwordPolicy(r.Context()).Accepts(password):
		h.renderRegister(w, r, withErr(data, h.tr(r, "errPwPolicy")), http.StatusUnprocessableEntity)
		return
	case password != r.PostFormValue("confirm"):
		h.renderRegister(w, r, withErr(data, h.tr(r, "errPwMismatch")), http.StatusUnprocessableEntity)
		return
	}
	if _, err := netmail.ParseAddress(data.Email); err != nil {
		h.renderRegister(w, r, withErr(data, h.tr(r, "errBadEmail")), http.StatusUnprocessableEntity)
		return
	}
	if !h.registerAllow(r.Context(), clientIP(r)) {
		h.renderRegister(w, r, withErr(data, h.tr(r, "errTooManyAttempts")), http.StatusTooManyRequests)
		return
	}
	// The anti-robot check consumes its challenge whatever the outcome - a
	// wrong copy means solving a brand-new image.
	if h.captchaRequired(ctx) && !h.checkCaptcha(ctx, r.PostFormValue("captcha_id"), r.PostFormValue("captcha")) {
		h.renderRegister(w, r, withErr(data, h.tr(r, "errCaptcha")), http.StatusUnprocessableEntity)
		return
	}

	// Taken username or address: SAME outcome page, nothing created, nothing
	// revealed (SEC-09 spirit).
	var created *store.User
	taken := false
	if _, err := h.st.GetUserByUsername(ctx, data.Username); err == nil {
		taken = true
	}
	if _, err := h.st.UserIDByAnyEmail(ctx, data.Email); err == nil {
		taken = true
	}
	if !taken {
		hash, err := bcrypt.GenerateFromPassword([]byte(password), passwordCost)
		if err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		u := store.User{
			ID: randomID(), Username: data.Username, PasswordHash: string(hash),
			Email: data.Email, Fullname: data.Fullname, Enabled: true,
			Locale: prefsOf(r, h.offeredLanguages()).Lang,
			// The whole point: unusable until the address is confirmed.
			EmailVerified: false, SelfRegistered: true,
		}
		if err := h.st.CreateUser(ctx, u); err != nil {
			// A race on uniqueness lands here: still the neutral outcome.
			slog.Warn("self-registration create failed", "err", err)
		} else {
			h.security(r, secRegister, u, "")
			created = &u
		}
	}
	h.mailConfirmation(w, r, created)
}

// mailConfirmation mails u the confirmation of its address, and answers the
// page that says so. u is nil when nothing was created: the page is the same,
// and the browser is bound all the same - nothing tells a taken address from
// a free one.
func (h *Handler) mailConfirmation(w http.ResponseWriter, r *http.Request, u *store.User) {
	origin, reqID := h.linkOrigin(r), ""
	if origin == "" {
		var err error
		if reqID, err = h.bindBrowser(w, r); err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
	}
	if u != nil {
		if err := h.sendConfirmation(r, *u, origin, reqID); err != nil {
			slog.Error("confirmation e-mail failed", "user", u.Username, "err", err)
		}
	}
	if origin == "" {
		h.renderRegisterCode(w, r, "", http.StatusOK)
		return
	}
	sent := registerSentData{flowChrome: h.flowData(r, "titleRegister"), SentTo: strings.TrimSpace(r.PostFormValue("email"))}
	sent.Validity = linkValidity(sent.T, h.st.GetRegistrationPolicy(r.Context()).ConfirmHours)
	writeFlow(w, registerSentPage, sent, http.StatusOK)
}

func (h *Handler) renderRegisterCode(w http.ResponseWriter, r *http.Request, errMsg string, status int) {
	data := codeData{flowChrome: h.flowData(r, "titleRegister"), Error: errMsg, SentTo: strings.TrimSpace(r.PostFormValue("email"))}
	data.Hint = fmt.Sprintf(data.T["registerCodeHint"], minutesLabel(data.T, signinCodeTTL))
	writeFlow(w, registerCodePage, data, status)
}

func withErr(d registerData, msg string) registerData { d.Error = msg; return d }

// sendConfirmation mints the one-shot token and mails the /confirm link
// rooted at origin, in the user's language - or, origin empty, a code bound to
// the browser reqID names.
func (h *Handler) sendConfirmation(r *http.Request, u store.User, origin, reqID string) error {
	t := messagesFor(u.Locale)
	_, brand, _ := h.chrome()
	if origin == "" {
		code, err := h.putMailCode(r, reqID, u.ID, confirmCodePurpose, "")
		if err != nil {
			return err
		}
		return h.sendMail(r.Context(), h.buildMail(r.Context(), u.Email, mail.Spec{
			Subject:   fmt.Sprintf(t["mailConfirmSubject"], brand.AppName),
			Preheader: fmt.Sprintf(t["mailConfirmHeading"], brand.AppName),
			Heading:   fmt.Sprintf(t["mailConfirmHeading"], brand.AppName),
			Intro:     []string{t["mailConfirmCodeIntro"]},
			Code:      code,
			CodeNote:  fmt.Sprintf(t["mailOtpNote"], minutesLabel(t, signinCodeTTL)),
			Outro:     []string{t["mailConfirmOutro"]},
		}))
	}
	token, err := randToken()
	if err != nil {
		return err
	}
	hours := h.st.GetRegistrationPolicy(r.Context()).ConfirmHours
	if err := h.st.PutEmailToken(r.Context(), hashTrust(token), u.ID, confirmPurpose,
		time.Now().Add(time.Duration(hours)*time.Hour).Unix()); err != nil {
		return err
	}
	link := origin + "/confirm?token=" + token
	return h.sendMail(r.Context(), h.buildMail(r.Context(), u.Email, mail.Spec{
		Subject:   fmt.Sprintf(t["mailConfirmSubject"], brand.AppName),
		Preheader: fmt.Sprintf(t["mailConfirmHeading"], brand.AppName),
		Heading:   fmt.Sprintf(t["mailConfirmHeading"], brand.AppName),
		Intro:     []string{t["mailConfirmIntro"], linkValidity(t, hours)},
		Button:    &mail.Button{Label: t["mailConfirmCta"], URL: link},
		Outro:     []string{t["mailConfirmOutro"]},
	}))
}

// externalURL rebuilds the address this request was reached on. NOT for a
// mailed link: the Host is the caller's to write (see linkOrigin). Only for
// an address handed straight back to the browser or to an authority that
// checks it against what it registered (the external callback).
func (h *Handler) externalURL(r *http.Request) string {
	scheme := "http"
	if filters.Secure(r) {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

func (h *Handler) doConfirm(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	if token == "" {
		http.NotFound(w, r)
		return
	}
	userID, err := h.st.TakeEmailToken(r.Context(), hashTrust(token), confirmPurpose, time.Now().Unix())
	if err != nil {
		h.renderLinkDead(w, r, "titleRegister", "errConfirmExpired", "/login", "signIn", http.StatusUnprocessableEntity)
		return
	}
	h.confirmed(w, r, userID)
}

// doConfirmCode is the link's twin for a mail that carried a code: typed in
// the browser that registered.
func (h *Handler) doConfirmCode(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	userID, _, out := h.takeMailCode(w, r, confirmCodePurpose)
	switch out {
	case codeNoBinding:
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	case codeTooMany:
		h.renderRegisterCode(w, r, h.tr(r, "errTooManyAttempts"), http.StatusTooManyRequests)
		return
	case codeWrong:
		h.renderRegisterCode(w, r, h.tr(r, "errSigninCode"), http.StatusUnauthorized)
		return
	}
	h.confirmed(w, r, userID)
}

// confirmed makes an address proved, whichever way the proof came back.
func (h *Handler) confirmed(w http.ResponseWriter, r *http.Request, userID string) {
	if err := h.st.MarkEmailVerified(r.Context(), userID); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if u, err := h.st.GetUserByID(r.Context(), userID); err == nil {
		h.security(r, secRegisterConfirm, u, "")
		h.notifyAdminsNewAccount(r.Context(), u)
	}
	writeFlow(w, confirmedPage, struct{ flowChrome }{h.flowData(r, "titleConfirmed")}, http.StatusOK)
}

// notifyAdminsNewAccount tells every app-admin (and root) that a confirmed
// account waits for access - each in their own language. Best-effort.
func (h *Handler) notifyAdminsNewAccount(ctx context.Context, u store.User) {
	admins, err := h.st.ListNotifiableAdmins(ctx)
	if err != nil {
		slog.Warn("admin notification failed", "err", err)
		return
	}
	_, brand, _ := h.chrome()
	for _, a := range admins {
		t := messagesFor(a.Locale)
		msg := mail.Message{
			To:      []string{a.Email},
			Subject: fmt.Sprintf(t["mailNewAccountSubject"], brand.AppName),
			Text:    fmt.Sprintf(t["mailNewAccountBody"], u.Username, u.Email, brand.AppName),
		}
		if err := h.sendMail(ctx, msg); err != nil {
			slog.Warn("admin notification failed", "admin", a.Username, "err", err)
		}
	}
}

// showAccountPending is the waiting room (AUTH-12): signed in, confirmed, but
// no access granted yet - offer the public routes meanwhile.
func (h *Handler) showAccountPending(w http.ResponseWriter, r *http.Request) {
	sess, err := h.browserSession(r)
	if err != nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if sess.Pending != "" {
		http.Redirect(w, r, "/"+sess.Pending, http.StatusSeeOther)
		return
	}
	// The waiting room offers whatever THIS session may already open - the
	// public routes at least, plus the authenticated ones.
	writeFlow(w, pendingPage, pendingData{
		flowChrome: h.flowData(r, "titlePending"),
		Public:     h.reachableLinks(r.Context(), sess),
	}, http.StatusOK)
}

// waitingRoom reports whether a fresh session has nothing to reach: no
// membership, no capability - the default landing would only hit the traps.
func waitingRoom(user store.User, memberships int) bool {
	return memberships == 0 && !user.Root && !user.InfraAdmin && !user.AppAdmin &&
		!user.Dev && !user.TenantCreator
}

// messagesFor picks a mail catalogue by stored locale, falling back to en -
// the installation's own strings over the embedded ones (see catalogue).
func messagesFor(locale string) map[string]string {
	return catalogue(locale)
}
