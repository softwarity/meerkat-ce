package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/softwarity/meerkat/internal/idp"
	"github.com/softwarity/meerkat/internal/mail"
	"github.com/softwarity/meerkat/internal/store"
)

// Joining an external sign-in to the local account that holds its address.
//
// An authority that vouches for an address says somebody over there once
// received a mail at it. It does not say that this person is the one who
// holds the account here - and an authority that lets anyone declare an
// address, or recycles them, would otherwise open every account it can name,
// the root's included. So nothing is joined on its word:
//
//   - with a relay, a code goes to the LOCAL account's address (six digits,
//     ten minutes, single use, bound to this browser), and this page asks for
//     it. The account's own second factor follows when it has one (an
//     authenticator app, a passkey, a paired phone): only then is the
//     identity joined and the sign-in finished;
//   - without one, nothing can prove the address: the page says to sign in
//     with the existing account and connect the authority from the profile,
//     where both halves are proved at the moment they are joined (connect.go).
//
// It holds for every account. There is no exception for an administrator: the
// root is precisely the account worth naming.

const (
	linkCodePurpose = "link-code"
	// The floor between two codes for one account: every arrival through
	// the authority would otherwise mail its holder.
	linkResend = 45 * time.Second
)

var (
	linkCodePage    = flowPage("link-code", linkCodeBody)
	linkRefusedPage = flowPage("link-refused", linkRefusedBody)
)

type linkData struct {
	flowChrome
	Error string
	// SentTo is the account's address: the person proved at the authority
	// that it is theirs, so saying it back tells them nothing new.
	SentTo   string
	Provider string
	Hint     string
}

// linkClaim is what waits, with the mailed code, to be joined.
type linkClaim struct {
	Provider string   `json:"provider"`
	Subject  string   `json:"subject"`
	Groups   []string `json:"groups,omitempty"`
	Next     string   `json:"next,omitempty"`
	// Email is the address the authority vouched for: what named the account.
	Email string `json:"email,omitempty"`
}

// mailRelayed says a message can leave the gateway.
func (h *Handler) mailRelayed(ctx context.Context) bool {
	return h.Mailer != nil && h.st.GetSMTP(ctx).Configured()
}

// askLinkProof answers an external sign-in whose verified address an account
// here holds: a code to that address, or the way round through the profile.
func (h *Handler) askLinkProof(w http.ResponseWriter, r *http.Request, p store.AuthProvider, id idp.Identity, u store.User, next string) {
	ctx := r.Context()
	if !u.Enabled {
		h.security(r, secSigninRefused, u, refusedDisabled)
		h.render(w, r, next, h.tr(r, "errInvalidCreds"), http.StatusUnauthorized)
		return
	}
	data := linkData{flowChrome: h.flowData(r, "titleLinkAccount"), SentTo: u.Email, Provider: p.Name}
	if !h.mailRelayed(ctx) {
		h.security(r, secSigninRefused, u, "link-unproved:"+p.ID)
		data.Hint = fmt.Sprintf(data.T["linkRefusedHint"], u.Email, p.Name)
		writeFlow(w, linkRefusedPage, data, http.StatusConflict)
		return
	}
	// Within the floor, nothing new: the browser keeps the binding of the
	// code it was mailed, which stays good.
	key := "linksend|" + u.ID
	if h.regLimit.count(ctx, key, linkResend) == 0 {
		if err := h.mailLinkCode(w, r, p, id, u, next); err != nil {
			slog.Error("link code e-mail failed", "user", u.Username, "provider", p.ID, "err", err)
		}
		h.regLimit.hit(ctx, key)
	}
	h.renderLinkCode(w, r, u.Email, p.Name, "", http.StatusOK)
}

// mailLinkCode binds this browser, keeps what waits with the code, and mails
// the code to the account's address.
func (h *Handler) mailLinkCode(w http.ResponseWriter, r *http.Request, p store.AuthProvider, id idp.Identity, u store.User, next string) error {
	reqID, err := h.bindBrowser(w, r)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(linkClaim{Provider: p.ID, Subject: id.Subject, Groups: id.Groups, Next: next, Email: id.Email})
	if err != nil {
		return err
	}
	code, err := h.putMailCode(r, reqID, u.ID, linkCodePurpose, string(raw))
	if err != nil {
		return err
	}
	locale := u.Locale
	if locale == "" {
		locale = prefsOf(r, h.offeredLanguages()).Lang
	}
	t := messagesFor(locale)
	_, brand, _ := h.chrome()
	return h.sendMail(r.Context(), h.buildMail(r.Context(), u.Email, linkCodeSpec(t, brand.AppName, p.Name, code)))
}

// linkCodeSpec is the mail, written once for the real one and the relay
// screen's sample.
func linkCodeSpec(t map[string]string, app, provider, code string) mail.Spec {
	subject := fmt.Sprintf(t["mailLinkSubject"], app)
	return mail.Spec{
		Subject:   subject,
		Preheader: subject,
		Heading:   subject,
		Intro:     []string{fmt.Sprintf(t["mailLinkIntro"], provider, app)},
		Code:      code,
		CodeNote:  fmt.Sprintf(t["mailOtpNote"], minutesLabel(t, signinCodeTTL)),
		Outro:     []string{t["mailLinkOutro"]},
	}
}

func (h *Handler) renderLinkCode(w http.ResponseWriter, r *http.Request, sentTo, provider, errMsg string, status int) {
	data := linkData{flowChrome: h.flowData(r, "titleLinkAccount"), SentTo: sentTo, Provider: provider, Error: errMsg}
	data.Hint = fmt.Sprintf(data.T["linkCodeHint"], provider, minutesLabel(data.T, signinCodeTTL))
	writeFlow(w, linkCodePage, data, status)
}

// doLinkAccount takes the mailed code. Right, the account has proved its
// address: its second factor is asked next when it has one, and the identity
// is joined only once that is given; without one, it is joined now and the
// sign-in goes on as through the authority.
func (h *Handler) doLinkAccount(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	sentTo, provider := r.PostFormValue("email"), r.PostFormValue("provider")
	userID, payload, out := h.takeMailCode(w, r, linkCodePurpose)
	switch out {
	case codeNoBinding:
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	case codeTooMany:
		h.renderLinkCode(w, r, sentTo, provider, h.tr(r, "errTooManyAttempts"), http.StatusTooManyRequests)
		return
	case codeWrong:
		h.security(r, secSigninRefused, store.User{}, refusedCode)
		h.renderLinkCode(w, r, sentTo, provider, h.tr(r, "errSigninCode"), http.StatusUnauthorized)
		return
	}
	var c linkClaim
	if err := json.Unmarshal([]byte(payload), &c); err != nil || c.Subject == "" {
		h.render(w, r, "", h.tr(r, "errSignInExpired"), http.StatusBadRequest)
		return
	}
	p, err := h.st.GetAuthProvider(ctx, c.Provider)
	if err != nil || !p.Enabled {
		h.render(w, r, c.Next, h.tr(r, "errSignInUnavailable"), http.StatusBadRequest)
		return
	}
	u, err := h.st.GetUserByID(ctx, userID)
	if err != nil {
		h.security(r, secSigninRefused, u, refusedDisabled)
		h.render(w, r, c.Next, h.tr(r, "errInvalidCreds"), http.StatusUnauthorized)
		return
	}
	h.joinProved(w, r, u, p, c)
}

// joinProved is what follows the proof that the account is theirs - the code
// just typed, or an address the person confirmed beforehand: the account's
// second factor when it has one, and the identity is joined only once that is
// given; without one, it is joined now and the sign-in goes on as through
// the authority.
func (h *Handler) joinProved(w http.ResponseWriter, r *http.Request, u store.User, p store.AuthProvider, c linkClaim) {
	ctx := r.Context()
	if !u.Enabled {
		h.security(r, secSigninRefused, u, refusedDisabled)
		h.render(w, r, c.Next, h.tr(r, "errInvalidCreds"), http.StatusUnauthorized)
		return
	}
	if other, err := h.st.UserByIdentity(ctx, p.ID, c.Subject); err == nil && other.ID != u.ID {
		h.render(w, r, c.Next, h.tr(r, "errIdentityTaken"), http.StatusConflict)
		return
	}
	if h.hasSecondFactor(ctx, u) {
		h.askLinkFactor(w, r, u, p, c)
		return
	}
	if err := h.joinIdentity(r, u.ID, p.ID, c.Subject, c.Groups, c.Email); err != nil {
		slog.Error("identity link failed", "provider", p.ID, "user", u.Username, "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	h.enterThrough(w, r, p, u, c.Groups, c.Next, false)
}

// askLinkFactor opens the half sign-in that waits for the account's second
// factor, with what is to be joined kept server-side against its session.
func (h *Handler) askLinkFactor(w http.ResponseWriter, r *http.Request, u store.User, p store.AuthProvider, c linkClaim) {
	ctx := r.Context()
	ttl := 30 * time.Minute
	if iso, err := h.st.ResolveSessionTTL(ctx, u.ID, ""); err == nil {
		if d, err := store.ParseISODuration(iso); err == nil {
			ttl = d
		}
	}
	token, err := h.sm.IssueWith(ctx, w, r, u.ID, "", "", ttl, stepVerify, safeNext(c.Next), loginMethodExternal)
	if err != nil {
		slog.Error("session issue failed", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if err := h.saveStepUp(ctx, hashTrust(token), u.ID, stepUp{
		For: stepUpLink, Provider: p.ID, Subject: c.Subject, Groups: c.Groups, Email: c.Email,
	}); err != nil {
		slog.Error("step-up could not be recorded", "user", u.Username, "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/"+stepVerify, http.StatusSeeOther)
}

// joinIdentity records the link, and says so in the account's trail. email is
// the address the authority vouched for when that is what named the account:
// the proof just given is the proof of that address too, so an other address
// an administrator typed is confirmed by it; and the account's own address is
// told, since a new way into the account now exists.
func (h *Handler) joinIdentity(r *http.Request, userID, providerID, subject string, groups []string, email string) error {
	ctx := r.Context()
	if err := h.st.LinkIdentity(ctx, providerID, subject, userID, groups); err != nil {
		return err
	}
	h.securityOf(r, secIdentityLink, userID, providerID)
	slog.Info("authority joined to an account", "provider", providerID, "user", userID)
	if email == "" {
		return nil
	}
	if err := h.st.MarkUserEmailConfirmed(ctx, userID, email); err != nil {
		slog.Warn("address not marked confirmed after the join", "user", userID, "err", err)
	}
	h.tellJoined(r, userID, providerID, email)
	return nil
}

// tellJoined mails the account's own address that a sign-in was joined to it.
// Best effort: the join is made, and the trail holds it whatever happens here.
func (h *Handler) tellJoined(r *http.Request, userID, providerID, email string) {
	ctx := r.Context()
	if !h.mailRelayed(ctx) {
		return
	}
	u, err := h.st.GetUserByID(ctx, userID)
	if err != nil || u.Email == "" {
		return
	}
	name := providerID
	if p, err := h.st.GetAuthProvider(ctx, providerID); err == nil && p.Name != "" {
		name = p.Name
	}
	t := messagesFor(u.Locale)
	_, brand, _ := h.chrome()
	subject := fmt.Sprintf(t["mailLinkedSubject"], brand.AppName)
	if err := h.sendMail(ctx, h.buildMail(ctx, u.Email, mail.Spec{
		Subject: subject, Preheader: subject, Heading: subject,
		Intro: []string{fmt.Sprintf(t["mailLinkedIntro"], brand.AppName, name, email)},
		Outro: []string{t["mailEmailChangingOutro"]},
	})); err != nil {
		slog.Warn("account not told of the joined sign-in", "user", u.Username, "err", err)
	}
}

// joinWaitingLink joins the identity that waits on this half sign-in, once
// its second factor was given. True when the sign-in may go on (nothing
// waited, or it is joined); false when it was answered here.
func (h *Handler) joinWaitingLink(w http.ResponseWriter, r *http.Request, sess store.Session) bool {
	ctx := r.Context()
	hash := h.sm.CurrentHash(r)
	if s, ok := h.loadStepUp(ctx, hash, sess.UserID); !ok || s.For != stepUpLink {
		return true
	}
	s, ok := h.spendStepUp(ctx, hash, sess.UserID)
	if !ok {
		return true
	}
	stop := func(key string, status int) bool {
		_ = h.sm.Destroy(ctx, w, r)
		h.render(w, r, "", h.tr(r, key), status)
		return false
	}
	p, err := h.st.GetAuthProvider(ctx, s.Provider)
	if err != nil || !p.Enabled {
		return stop("errSignInUnavailable", http.StatusBadRequest)
	}
	if other, err := h.st.UserByIdentity(ctx, p.ID, s.Subject); err == nil && other.ID != sess.UserID {
		return stop("errIdentityTaken", http.StatusConflict)
	}
	if err := h.joinIdentity(r, sess.UserID, p.ID, s.Subject, s.Groups, s.Email); err != nil {
		slog.Error("identity link failed", "provider", p.ID, "user", sess.UserID, "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return false
	}
	if _, err := h.st.SyncMappedGroups(ctx, sess.UserID, p.ID, s.Groups); err != nil {
		slog.Error("group rules could not be applied", "provider", p.ID, "user", sess.UserID, "err", err)
	}
	return true
}

// showLinkAccount: the page is only ever the answer to a sign-in, never a
// place to go to.
func (h *Handler) showLinkAccount(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

const linkCodeBody = `    <form method="post" action="/link-account">
      <h2 class="lead">{{.T.linkLead}}</h2>
      {{if .Error}}<p class="error" role="alert">{{.Error}}</p>{{end}}
      ` + sentToLine + `
      <p class="hint">{{.Hint}}</p>
      <label class="field">
        <span>{{.T.authCode}}</span>
        <input name="code" inputmode="numeric" autocomplete="one-time-code" autofocus required>
      </label>
      <input type="hidden" name="email" value="{{.SentTo}}">
      <input type="hidden" name="provider" value="{{.Provider}}">
      <button type="submit">{{.T.linkCta}}</button>
    </form>
    <p class="back"><a href="/login">{{.T.backToLogin}}</a></p>
`

const linkRefusedBody = `    <form onsubmit="return false">
      <h2 class="lead">{{.T.linkLead}}</h2>
      <p class="hint">{{.Hint}}</p>
    </form>
    <p class="back"><a href="/login">{{.T.backToLogin}}</a></p>
`
