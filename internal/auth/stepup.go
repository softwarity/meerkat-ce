package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"golang.org/x/crypto/bcrypt"

	"github.com/softwarity/meerkat/internal/idp"
	"github.com/softwarity/meerkat/internal/mail"
	"github.com/softwarity/meerkat/internal/store"
)

// "Prove it is you" (step-up): a FRESH proof, asked of somebody who is signed
// in, or half signed in, before something that hands out a way into the
// account - pairing a phone, connecting an authority, joining an external
// sign-in to an account that holds its address.
//
// A session proves somebody signed in, some time ago, in some browser. It
// does not prove that the person in front of that browser now is the one who
// did: a session left open on a shared screen, or lifted from a machine, is
// enough to read a profile, and must not be enough to add a door that outlives
// it. So these few actions ask again, and let the person choose with what:
//
//   - a code from their authenticator app (or a backup code);
//   - one of their passkeys, verifying its user;
//   - a six-digit code mailed to their address (only with a relay; ten
//     minutes, single use, bound to this session, so a code read out over the
//     telephone opens nothing elsewhere);
//   - their password, when the account has a local one and it still opens
//     the door;
//   - signing in again at an authority linked to the account.
//
// Joining an external sign-in to a local account (external.go) asks a second
// factor only - the address was just proved by a mailed code - and there the
// phone that approves the account's sign-ins counts too.
//
// What is asked for, and what was proved, is kept server-side, keyed by the
// session's token: nothing in the browser says "proved", and a proof is for
// one session, one purpose, ten minutes, and spent once.

const (
	// stepVerify is the half-signed-in step: the session waits on the page
	// until the account's second factor is given.
	stepVerify = "verify-identity"
	// What the rows in email_tokens stand for: the step-up itself, and the
	// code mailed for it.
	stepUpPurpose     = "stepup"
	stepUpCodePurpose = "stepup-code"
	// How long a step-up is asked, and how long a proof stays fresh: long
	// enough to read a mail or go round an authority, short enough that a
	// proof left behind is worth little.
	stepUpTTL = 10 * time.Minute
	// The floor between two mailed codes for one account.
	stepUpResend = 45 * time.Second
	// Wrong mailed codes one session may type before the code is dead.
	stepUpMaxTries = 5
)

// What a step-up is for.
const (
	// StepUpPair confirms a phone pairing (MOBILE-02): the Enterprise mobile
	// plane spends the proof when the code the device shows is confirmed.
	StepUpPair = "pair"
	// stepUpConnect connects an authority from the profile (connect.go).
	stepUpConnect = "connect"
	// StepUpFactor adds a phone that approves the account's sign-ins
	// (internal/phone) to an account that has a second factor already: it
	// asks for that factor, as replacing an authenticator does (P0-03). A
	// password or a mailed code would let a session alone add a way around
	// the factor the account has.
	StepUpFactor = "factor"
	// stepUpLink joins an external sign-in to the local account that holds
	// its address (external.go).
	stepUpLink = "link"
)

// stepUp is one step-up, asked or proved.
type stepUp struct {
	For string `json:"for"`
	// Back is where a signed-in person goes once proved.
	Back   string `json:"back,omitempty"`
	Proved bool   `json:"proved,omitempty"`
	// The authority concerned: connected (connect), or whose identity waits
	// to be joined (link), with what it said.
	Provider string   `json:"provider,omitempty"`
	Subject  string   `json:"subject,omitempty"`
	Groups   []string `json:"groups,omitempty"`
	// Email is the address the authority vouched for, when that is what
	// named the account (link).
	Email string `json:"email,omitempty"`
}

var stepUpPage = flowPage("verify-identity", stepUpBody)

// stepUpKey is the row of the session whose token hashes to sessHash.
func stepUpKey(sessHash string) string { return hashTrust("stepup:" + sessHash) }

// saveStepUp records the step-up of a session, replacing the one before.
func (h *Handler) saveStepUp(ctx context.Context, sessHash, userID string, s stepUp) error {
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	key := stepUpKey(sessHash)
	_, _, _ = h.st.TakeEmailTokenPayload(ctx, key, stepUpPurpose, 0)
	return h.st.PutEmailTokenWith(ctx, key, userID, stepUpPurpose, string(raw), time.Now().Add(stepUpTTL).Unix())
}

// loadStepUp reads the session's step-up without spending it.
func (h *Handler) loadStepUp(ctx context.Context, sessHash, userID string) (stepUp, bool) {
	if sessHash == "" {
		return stepUp{}, false
	}
	uid, payload, err := h.st.PeekEmailTokenPayload(ctx, stepUpKey(sessHash), stepUpPurpose, time.Now().Unix())
	if err != nil || uid != userID {
		return stepUp{}, false
	}
	var s stepUp
	if json.Unmarshal([]byte(payload), &s) != nil {
		return stepUp{}, false
	}
	return s, true
}

// spendStepUp reads the session's step-up and burns it.
func (h *Handler) spendStepUp(ctx context.Context, sessHash, userID string) (stepUp, bool) {
	if sessHash == "" {
		return stepUp{}, false
	}
	uid, payload, err := h.st.TakeEmailTokenPayload(ctx, stepUpKey(sessHash), stepUpPurpose, time.Now().Unix())
	if err != nil || uid != userID {
		return stepUp{}, false
	}
	var s stepUp
	if json.Unmarshal([]byte(payload), &s) != nil {
		return stepUp{}, false
	}
	return s, true
}

// stepUpWays is what one account can prove itself with, here and now.
type stepUpWays struct {
	TOTP, Passkey, Mail, Password, Phone bool
	Providers                            []externalProvider
}

func (w stepUpWays) count() int {
	n := len(w.Providers)
	for _, b := range []bool{w.TOTP, w.Passkey, w.Mail, w.Password, w.Phone} {
		if b {
			n++
		}
	}
	return n
}

// stepUpWaysFor lists the proofs an account has. factorOnly keeps the second
// factors alone (TOTP, passkey, the phone): what joining an external sign-in
// asks once the address is proved.
func (h *Handler) stepUpWaysFor(ctx context.Context, u store.User, factorOnly bool) stepUpWays {
	var w stepUpWays
	if totp, err := h.st.GetUserTOTP(ctx, u.ID); err == nil && totp.Enrolled {
		w.TOTP = true
	}
	if h.passkeysOffered(ctx) {
		if keys, err := h.st.PasskeyBlobs(ctx, u.ID); err == nil && len(keys) > 0 {
			w.Passkey = true
		}
	}
	if factorOnly {
		phone, err := phoneEnrolled(ctx, u.ID)
		if err != nil {
			slog.Error("step-up: whether the account approves on a phone could not be read", "user", u.Username, "err", err)
		}
		w.Phone = phone
		return w
	}
	w.Mail = h.Mailer != nil && u.Email != "" && (!u.SelfRegistered || u.EmailVerified) &&
		h.st.GetSMTP(ctx).Configured()
	w.Password = u.PasswordHash != "" && h.localPasswordAllowed(ctx)
	links, err := h.st.IdentitiesOfUser(ctx, u.ID)
	if err != nil {
		slog.Error("step-up: the account's authorities could not be read", "user", u.Username, "err", err)
		return w
	}
	for _, p := range h.redirectProviders(ctx) {
		if slices.ContainsFunc(links, func(l store.Identity) bool { return l.ProviderID == p.ID }) {
			w.Providers = append(w.Providers, p)
		}
	}
	return w
}

// factorOnly says a purpose asks for a second factor alone.
func factorOnly(purpose string) bool { return purpose == stepUpLink || purpose == StepUpFactor }

// HasSecondFactor says whether the account behind r has a second factor (an
// authenticator, a passkey, a phone that approves): adding a phone that
// approves then asks for it (StepUpFactor), and a first one asks nothing
// more than the session, as a first authenticator does.
func (h *Handler) HasSecondFactor(r *http.Request) bool {
	sess, err := h.browserSession(r)
	if err != nil {
		return false
	}
	u, err := h.st.GetUserByID(r.Context(), sess.UserID)
	if err != nil {
		return true
	}
	return h.hasSecondFactor(r.Context(), u)
}

// RecentStrongSignIn says the session behind r was opened less than within
// ago, in this browser, by a sign-in that gave a second factor (or a passkey,
// both at once). Such a sign-in is a fresh proof already: pairing the app
// right after it asks nothing more.
func (h *Handler) RecentStrongSignIn(r *http.Request, within time.Duration) bool {
	sess, err := h.browserSession(r)
	if err != nil || sess.Pending != "" || sess.CreatedAt == 0 || time.Since(time.Unix(sess.CreatedAt, 0)) > within {
		return false
	}
	token := browserTokenOf(r)
	if token == "" {
		return false
	}
	events, err := h.st.ListLoginEvents(r.Context(), sess.UserID)
	if err != nil {
		return false
	}
	hash := hashTrust(token)
	for _, e := range events {
		if e.Method == store.LoginMethodTenant || e.BrowserHash != hash {
			continue
		}
		// The sign-in that opened this session: the newest of this browser,
		// not older than the session.
		return e.At >= sess.CreatedAt-60 && strongSignIn(e.Method)
	}
	return false
}

// strongSignIn says a sign-in's method gave a second factor.
func strongSignIn(method string) bool {
	switch method {
	case loginMethodTOTP, loginMethodExternalTOTP, loginMethodPasskeyTOTP, loginMethodEmailCodeTOTP,
		loginMethodPhone, loginMethodExternalPhone, loginMethodPasskeyPhone, loginMethodEmailCodePhone,
		loginMethodPasskey:
		return true
	}
	return false
}

// hasSecondFactor says the account has a factor a step-up can ask for: what
// decides whether joining an external sign-in asks for one.
func (h *Handler) hasSecondFactor(ctx context.Context, u store.User) bool {
	return h.stepUpWaysFor(ctx, u, true).count() > 0
}

// For the pages of other packages (the mobile plane)

// StepUpProved says whether the signed-in session behind r holds a fresh
// proof for purpose, and whether its account could give one at all.
func (h *Handler) StepUpProved(r *http.Request, purpose string) (proved, possible bool) {
	sess, err := h.browserSession(r)
	if err != nil || sess.Pending != "" {
		return false, false
	}
	if s, ok := h.loadStepUp(r.Context(), h.sm.CurrentHash(r), sess.UserID); ok && s.For == purpose && s.Proved {
		return true, true
	}
	u, err := h.st.GetUserByID(r.Context(), sess.UserID)
	if err != nil {
		return false, false
	}
	return false, h.stepUpWaysFor(r.Context(), u, false).count() > 0
}

// SpendStepUp uses the session's fresh proof for purpose, once. False when
// there is none: the action is then refused.
func (h *Handler) SpendStepUp(r *http.Request, purpose string) bool {
	sess, err := h.browserSession(r)
	if err != nil || sess.Pending != "" {
		return false
	}
	hash := h.sm.CurrentHash(r)
	s, ok := h.loadStepUp(r.Context(), hash, sess.UserID)
	if !ok || s.For != purpose || !s.Proved {
		return false
	}
	_, ok = h.spendStepUp(r.Context(), hash, sess.UserID)
	return ok
}

// StepUpPath is the page that asks for a proof for purpose, and comes back to
// back once it is given.
func StepUpPath(purpose, back string) string {
	return "/" + stepVerify + "?for=" + url.QueryEscape(purpose) + "&back=" + url.QueryEscape(back)
}

// askStepUp records what is asked and sends the person to the page.
func (h *Handler) askStepUp(w http.ResponseWriter, r *http.Request, sess store.Session, s stepUp) {
	if err := h.saveStepUp(r.Context(), h.sm.CurrentHash(r), sess.UserID, s); err != nil {
		slog.Error("step-up could not be recorded", "user", sess.UserID, "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/"+stepVerify, http.StatusSeeOther)
}

// The page

type stepUpData struct {
	flowChrome
	Error string
	// Way is the proof being given: "" lists them, "totp", "password" and
	// "mail" ask for it.
	Way  string
	Ways stepUpWays
	// Many offers to go back to the list.
	Many bool
	// None: the account has no way to prove it is them.
	None bool
	// Link: joining an external sign-in, a second factor alone is asked.
	// LinkHint names the authority.
	Link     bool
	LinkHint string
	// The mailed code: where it went, and for how long.
	SentTo  string
	MailFor string
	// Cancel is where a signed-in person goes back to without proving.
	Cancel string
}

// stepUpContext resolves who is asking and what for. It answers the request
// itself (redirect, refusal) when there is nothing to prove.
func (h *Handler) stepUpContext(w http.ResponseWriter, r *http.Request) (store.Session, store.User, stepUp, bool) {
	sess, err := h.browserSession(r)
	if err != nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return sess, store.User{}, stepUp{}, false
	}
	if sess.Pending != "" && sess.Pending != stepVerify {
		http.Redirect(w, r, "/"+sess.Pending, http.StatusSeeOther)
		return sess, store.User{}, stepUp{}, false
	}
	u, err := h.st.GetUserByID(r.Context(), sess.UserID)
	if err != nil || !u.Enabled {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return sess, store.User{}, stepUp{}, false
	}
	hash := h.sm.CurrentHash(r)
	s, ok := h.loadStepUp(r.Context(), hash, u.ID)
	// A signed-in person asking from a page that names its purpose (the
	// phone pairing): a fresh request supersedes whatever was there.
	if want := r.URL.Query().Get("for"); sess.Pending == "" && r.Method == http.MethodGet &&
		(want == StepUpPair || want == StepUpFactor) && (!ok || s.For != want || !s.Proved) {
		s = stepUp{For: want, Back: safeNext(r.URL.Query().Get("back"))}
		if err := h.saveStepUp(r.Context(), hash, u.ID, s); err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return sess, u, s, false
		}
		ok = true
	}
	if !ok {
		if sess.Pending == stepVerify {
			// The half sign-in outlived what it was waiting for: it is over,
			// and the person starts again from the sign-in page.
			_ = h.sm.Destroy(r.Context(), w, r)
			h.render(w, r, "", h.tr(r, "errSignInExpired"), http.StatusBadRequest)
			return sess, u, s, false
		}
		http.Redirect(w, r, "/profile", http.StatusSeeOther)
		return sess, u, s, false
	}
	if s.Proved {
		http.Redirect(w, r, safeNext(s.Back), http.StatusSeeOther)
		return sess, u, s, false
	}
	return sess, u, s, true
}

func (h *Handler) showStepUp(w http.ResponseWriter, r *http.Request) {
	_, u, s, ok := h.stepUpContext(w, r)
	if !ok {
		return
	}
	way := r.URL.Query().Get("way")
	h.renderStepUp(w, r, u, s, way, "", http.StatusOK)
}

func (h *Handler) renderStepUp(w http.ResponseWriter, r *http.Request, u store.User, s stepUp, way, errMsg string, status int) {
	ways := h.stepUpWaysFor(r.Context(), u, factorOnly(s.For))
	data := stepUpData{
		flowChrome: h.flowData(r, "titleStepUp"), Error: errMsg, Ways: ways,
		Many: ways.count() > 1, None: ways.count() == 0, Link: s.For == stepUpLink,
	}
	if data.Link {
		name := s.Provider
		if p, err := h.st.GetAuthProvider(r.Context(), s.Provider); err == nil {
			name = p.Name
		}
		data.LinkHint = fmt.Sprintf(data.T["stepUpLinkHint"], name)
	} else {
		data.Cancel = safeNext(s.Back)
		if s.For == stepUpConnect {
			data.Cancel = "/profile/authorities"
		}
	}
	// A way the account has, or the list. The one proof an account has is
	// asked for at once when it is typed on this page.
	switch {
	case way == "totp" && ways.TOTP, way == "password" && ways.Password, way == "mail" && ways.Mail:
		data.Way = way
	case ways.count() == 1 && ways.TOTP:
		data.Way = "totp"
	case ways.count() == 1 && ways.Password:
		data.Way = "password"
	}
	if data.Way == "mail" {
		data.SentTo = u.Email
		data.MailFor = fmt.Sprintf(data.T["stepUpMailHint"], minutesLabel(data.T, stepUpTTL))
	}
	writeFlow(w, stepUpPage, data, status)
}

// doStepUp takes a proof typed on the page, or a choice that needs the server
// (mail a code, approve on the phone).
func (h *Handler) doStepUp(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	sess, u, s, ok := h.stepUpContext(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	ways := h.stepUpWaysFor(ctx, u, factorOnly(s.For))
	way := r.PostFormValue("way")
	refuse := func(key string, status int) {
		h.securityOf(r, secStepUpRefused, u.ID, s.For+" "+way)
		h.renderStepUp(w, r, u, s, way, h.tr(r, key), status)
	}
	switch {
	case way == "totp" && ways.TOTP:
		pol := h.st.GetRateLimitPolicy(ctx)
		window := 15 * time.Minute
		if d, err := store.ParseISODuration(pol.LoginWindow); err == nil && d > 0 {
			window = d
		}
		key := "totp|" + u.ID
		if pol.TotpAttempts > 0 && h.regLimit.count(ctx, key, window) >= pol.TotpAttempts {
			h.renderStepUp(w, r, u, s, way, h.tr(r, "errTooManyAttempts"), http.StatusTooManyRequests)
			return
		}
		if !h.verifySecondFactor(r, u.ID, strings.TrimSpace(r.PostFormValue("code"))) {
			h.regLimit.hit(ctx, key)
			refuse("errBadCode", http.StatusUnprocessableEntity)
			return
		}
		h.regLimit.reset(ctx, key)
		h.clearMFAEmail(ctx, u.ID)
		h.stepUpDone(w, r, sess, u, s, way)
	case way == "password" && ways.Password:
		key := "pwcheck|" + u.ID
		if h.regLimit.count(ctx, key, 15*time.Minute) >= 5 {
			h.renderStepUp(w, r, u, s, way, h.tr(r, "errTooManyAttempts"), http.StatusTooManyRequests)
			return
		}
		if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(r.PostFormValue("password"))) != nil {
			h.regLimit.hit(ctx, key)
			refuse("errPwCurrentWrong", http.StatusUnprocessableEntity)
			return
		}
		h.regLimit.reset(ctx, key)
		h.stepUpDone(w, r, sess, u, s, way)
	case way == "mail-send" && ways.Mail:
		// One send per window: a second click inside it shows the same page
		// and mails nothing, so a held-down button floods nobody.
		key := "stepupsend|" + u.ID
		if h.regLimit.count(ctx, key, stepUpResend) == 0 {
			if err := h.mailStepUpCode(r, u); err != nil {
				slog.Error("step-up code e-mail failed", "user", u.Username, "err", err)
			}
			h.regLimit.hit(ctx, key)
		}
		h.renderStepUp(w, r, u, s, "mail", "", http.StatusOK)
	case way == "mail" && ways.Mail:
		hash := h.sm.CurrentHash(r)
		tries := "stepuptry|" + hash
		if h.regLimit.count(ctx, tries, stepUpTTL) >= stepUpMaxTries {
			h.renderStepUp(w, r, u, s, way, h.tr(r, "errTooManyAttempts"), http.StatusTooManyRequests)
			return
		}
		code := strings.TrimSpace(r.PostFormValue("code"))
		got, err := h.st.TakeEmailToken(ctx, hashTrust(hash+":"+code), stepUpCodePurpose, time.Now().Unix())
		if err != nil || got != u.ID {
			h.regLimit.hit(ctx, tries)
			refuse("errSigninCode", http.StatusUnprocessableEntity)
			return
		}
		h.regLimit.reset(ctx, tries)
		_ = h.st.ClearEmailTokens(ctx, u.ID, stepUpCodePurpose)
		h.stepUpDone(w, r, sess, u, s, way)
	case way == "phone" && ways.Phone && sess.Pending == stepVerify:
		// The approval page of the sign-in, as it is: once approved, the
		// flow's end joins what waits (joinWaitingLink).
		if err := h.sm.SetPending(ctx, r, stepPhone); err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		http.Redirect(w, r, "/"+stepPhone, http.StatusSeeOther)
	default:
		h.renderStepUp(w, r, u, s, "", "", http.StatusOK)
	}
}

// mailStepUpCode mails a fresh code bound to this session.
func (h *Handler) mailStepUpCode(r *http.Request, u store.User) error {
	code, err := numericCode(6)
	if err != nil {
		return err
	}
	_ = h.st.ClearEmailTokens(r.Context(), u.ID, stepUpCodePurpose)
	if err := h.st.PutEmailToken(r.Context(), hashTrust(h.sm.CurrentHash(r)+":"+code), u.ID, stepUpCodePurpose,
		time.Now().Add(stepUpTTL).Unix()); err != nil {
		return err
	}
	locale := u.Locale
	if locale == "" {
		locale = prefsOf(r, h.offeredLanguages()).Lang
	}
	t := messagesFor(locale)
	_, brand, _ := h.chrome()
	return h.sendMail(r.Context(), h.buildMail(r.Context(), u.Email, stepUpCodeSpec(t, brand.AppName, code)))
}

// stepUpCodeSpec is the mailed code, written once for the real mail and the
// relay screen's sample.
func stepUpCodeSpec(t map[string]string, app, code string) mail.Spec {
	return mail.Spec{
		Subject:   fmt.Sprintf(t["mailStepUpSubject"], app),
		Preheader: t["stepUpLead"],
		Heading:   t["stepUpLead"],
		Intro:     []string{fmt.Sprintf(t["mailStepUpIntro"], app)},
		Code:      code,
		CodeNote:  fmt.Sprintf(t["mailOtpNote"], minutesLabel(t, stepUpTTL)),
		Outro:     []string{t["mailStepUpOutro"]},
	}
}

// stepUpDone is a proof given. Joining an external sign-in completes it and
// ends the sign-in; anything else is marked proved, fresh for ten minutes,
// and the person goes back to what asked.
func (h *Handler) stepUpDone(w http.ResponseWriter, r *http.Request, sess store.Session, u store.User, s stepUp, way string) {
	h.securityOf(r, secStepUp, u.ID, s.For+" "+way)
	if s.For == stepUpLink {
		if !h.joinWaitingLink(w, r, sess) {
			return
		}
		h.finishFlow(w, r, sess)
		return
	}
	s.Proved = true
	if err := h.saveStepUp(r.Context(), h.sm.CurrentHash(r), u.ID, s); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, safeNext(s.Back), http.StatusSeeOther)
}

// A passkey

func (h *Handler) stepUpPasskeyStart(w http.ResponseWriter, r *http.Request) {
	_, u, s, ok := h.stepUpJSON(w, r)
	if !ok {
		return
	}
	if !h.stepUpWaysFor(r.Context(), u, factorOnly(s.For)).Passkey {
		http.Error(w, "this account has no passkey to confirm with", http.StatusForbidden)
		return
	}
	wa, err := h.webAuthnFor(r)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	creds, err := h.passkeyCredentials(r, u.ID)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	assertion, session, err := wa.BeginLogin(webauthnUser{u: u, creds: creds},
		webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	sessJSON, err := json.Marshal(session)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	id := randomID()
	if err := h.st.PutChallenge(r.Context(), id, string(sessJSON), time.Now().Add(5*time.Minute).Unix()); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{"challenge": id, "options": assertion})
}

func (h *Handler) stepUpPasskeyFinish(w http.ResponseWriter, r *http.Request) {
	sess, u, s, ok := h.stepUpJSON(w, r)
	if !ok {
		return
	}
	sessJSON, err := h.st.TakeChallenge(r.Context(), r.URL.Query().Get("challenge"), time.Now().Unix())
	if err != nil {
		http.Error(w, "challenge expired: start again", http.StatusUnprocessableEntity)
		return
	}
	var session webauthn.SessionData
	if err := json.Unmarshal([]byte(sessJSON), &session); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	// The ceremony was begun for THIS account: a challenge someone else's
	// page drew is not one this session may answer.
	if !bytes.Equal(session.UserID, []byte(u.ID)) {
		http.Error(w, "this challenge was drawn for another account", http.StatusForbidden)
		return
	}
	parsed, err := protocol.ParseCredentialRequestResponseBody(r.Body)
	if err != nil {
		http.Error(w, "malformed assertion: "+err.Error(), http.StatusBadRequest)
		return
	}
	wa, err := h.webAuthnFor(r)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	creds, err := h.passkeyCredentials(r, u.ID)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	cred, err := wa.ValidateLogin(webauthnUser{u: u, creds: creds}, session, parsed)
	if err != nil {
		slog.Info("step-up passkey refused", "user", u.Username, "err", err)
		h.securityOf(r, secStepUpRefused, u.ID, s.For+" passkey")
		http.Error(w, "the passkey could not be verified", http.StatusUnauthorized)
		return
	}
	if h.passkeyCloned(r, u, cred) {
		http.Error(w, "the passkey could not be verified", http.StatusUnauthorized)
		return
	}
	if blob, err := json.Marshal(cred); err == nil {
		_ = h.st.UpdatePasskeyData(r.Context(), protocol.URLEncodedBase64(cred.ID).String(), string(blob))
	}
	h.stepUpDone(w, r, sess, u, s, "passkey")
}

// stepUpJSON is stepUpContext for the passkey endpoints, which answer JSON
// and plain errors rather than pages.
func (h *Handler) stepUpJSON(w http.ResponseWriter, r *http.Request) (store.Session, store.User, stepUp, bool) {
	sess, err := h.browserSession(r)
	if err != nil || (sess.Pending != "" && sess.Pending != stepVerify) {
		http.Error(w, "authentication required", http.StatusUnauthorized)
		return sess, store.User{}, stepUp{}, false
	}
	u, err := h.st.GetUserByID(r.Context(), sess.UserID)
	if err != nil || !u.Enabled {
		http.Error(w, "authentication required", http.StatusUnauthorized)
		return sess, store.User{}, stepUp{}, false
	}
	s, ok := h.loadStepUp(r.Context(), h.sm.CurrentHash(r), u.ID)
	if !ok || s.Proved {
		http.Error(w, "nothing is waiting for a proof on this session: start again", http.StatusConflict)
		return sess, u, s, false
	}
	return sess, u, s, true
}

// Signing in again at a linked authority

// stepUpProvider sends the person to an authority linked to their account.
// Its answer comes back through the ordinary callback, marked as a step-up in
// the attempt's state, and is accepted only if the authority names the very
// account this session belongs to.
func (h *Handler) stepUpProvider(w http.ResponseWriter, r *http.Request) {
	_, u, s, ok := h.stepUpContext(w, r)
	if !ok {
		return
	}
	id := r.PathValue("provider")
	ways := h.stepUpWaysFor(r.Context(), u, factorOnly(s.For))
	if !slices.ContainsFunc(ways.Providers, func(p externalProvider) bool { return p.ID == id }) {
		h.renderStepUp(w, r, u, s, "", "", http.StatusNotFound)
		return
	}
	driver, _, err := h.driverFor(r.Context(), id)
	if err != nil {
		slog.Error("step-up authority unavailable", "provider", id, "err", err)
		h.renderStepUp(w, r, u, s, "", h.tr(r, "errSignInUnavailable"), http.StatusBadGateway)
		return
	}
	redirect, ok := driver.(idp.Redirect)
	if !ok {
		h.renderStepUp(w, r, u, s, "", h.tr(r, "errSignInUnavailable"), http.StatusBadRequest)
		return
	}
	req := idp.AuthRequest{
		State: randToken32(), Nonce: randToken32(), Verifier: randToken32(),
		RedirectURI: h.callbackURL(r, id), ProviderID: id,
	}
	target, err := redirect.AuthURL(req)
	if err != nil {
		slog.Error("authorization URL failed", "provider", id, "err", err)
		h.renderStepUp(w, r, u, s, "", h.tr(r, "errSignInUnavailable"), http.StatusBadGateway)
		return
	}
	h.setAuthState(w, r, authState{Req: req, Next: "/" + stepVerify, StepUp: true})
	http.Redirect(w, r, target, http.StatusSeeOther)
}

// completeStepUpExternal is the authority's answer to a step-up.
func (h *Handler) completeStepUpExternal(w http.ResponseWriter, r *http.Request, p store.AuthProvider, identity idp.Identity) {
	sess, u, s, ok := h.stepUpContext(w, r)
	if !ok {
		return
	}
	other, err := h.st.UserByIdentity(r.Context(), p.ID, identity.Subject)
	if err != nil || other.ID != u.ID || identity.Subject == "" {
		h.securityOf(r, secStepUpRefused, u.ID, s.For+" provider:"+p.ID)
		h.renderStepUp(w, r, u, s, "", h.tr(r, "errStepUpOtherAccount"), http.StatusForbidden)
		return
	}
	h.stepUpDone(w, r, sess, u, s, "provider:"+p.ID)
}

const stepUpBody = `    <form method="post" action="/verify-identity" class="su">
      <h2 class="lead">{{.T.stepUpLead}}</h2>
      {{if .Error}}<p class="error" role="alert">{{.Error}}</p>{{end}}
      {{if .None}}
      <p class="hint">{{.T.stepUpNone}}</p>
      {{else if eq .Way "totp"}}
      <p class="hint">{{if .Link}}{{.LinkHint}}{{else}}{{.T.stepUpHint}}{{end}}</p>
      <label class="field">
        <span>{{.T.authCode}}</span>
        <input name="code" autocomplete="one-time-code" autocapitalize="off" spellcheck="false" autofocus required>
      </label>
      <input type="hidden" name="way" value="totp">
      <button type="submit">{{.T.verify}}</button>
      {{else if eq .Way "password"}}
      <p class="hint">{{.T.stepUpHint}}</p>
      <label class="field">
        <span>{{.T.password}}</span>
        <input name="password" type="password" autocomplete="current-password" autofocus required>
      </label>
      <input type="hidden" name="way" value="password">
      <button type="submit">{{.T.verify}}</button>
      {{else if eq .Way "mail"}}
      ` + sentToLine + `
      <p class="hint">{{.MailFor}}</p>
      <label class="field">
        <span>{{.T.authCode}}</span>
        <input name="code" inputmode="numeric" autocomplete="one-time-code" autofocus required>
      </label>
      <input type="hidden" name="way" value="mail">
      <button type="submit">{{.T.verify}}</button>
      <button class="choice" type="submit" name="way" value="mail-send" formnovalidate>{{.T.sendAgain}}</button>
      {{else}}
      <p class="hint">{{if .Link}}{{.LinkHint}}{{else}}{{.T.stepUpHint}}{{end}}</p>
      <div class="su-ways">
        {{if .Ways.TOTP}}<a class="choice" href="/verify-identity?way=totp">{{.T.stepUpWayTotp}}</a>{{end}}
        {{if .Ways.Passkey}}<button class="choice" type="button" id="su-pk" hidden>{{.T.stepUpWayPasskey}}</button>{{end}}
        {{if .Ways.Phone}}<button class="choice" type="submit" name="way" value="phone" formnovalidate>{{.T.stepUpWayPhone}}</button>{{end}}
        {{if .Ways.Password}}<a class="choice" href="/verify-identity?way=password">{{.T.stepUpWayPassword}}</a>{{end}}
        {{if .Ways.Mail}}<button class="choice" type="submit" name="way" value="mail-send" formnovalidate>{{.T.otpSendByEmail}}</button>{{end}}
        {{range .Ways.Providers}}<a class="choice" href="/verify-identity/provider/{{.ID}}">{{printf $.T.stepUpWayProvider .Name}}</a>{{end}}
      </div>
      {{end}}
    </form>
    {{if and .Many .Way}}<p class="back"><a href="/verify-identity">{{.T.stepUpOtherWays}}</a></p>{{end}}
    {{if .Cancel}}<p class="back"><a href="{{.Cancel}}">{{.T.cancel}}</a></p>{{else}}<form method="post" action="/logout" class="leave">
      <button type="submit">{{.T.signOut}}</button>
    </form>{{end}}
    <style>
      .su-ways { display: grid; gap: 8px; width: 100%; }
      .su-ways > a.choice + a.choice { margin-top: 0; }
      .su-ways > [hidden] { display: none; }
      .su button.choice { width: 100%; justify-content: center; }
    </style>
    {{if .Ways.Passkey}}{{if not .Way}}
    <script>
    (() => {
      const b64d = (s) => Uint8Array.from(atob(s.replace(/-/g, '+').replace(/_/g, '/')), (c) => c.charCodeAt(0));
      const b64e = (b) => btoa(String.fromCharCode(...new Uint8Array(b))).replace(/[+]/g, '-').replace(/[/]/g, '_').replace(/=+$/, '');
      const btn = document.getElementById('su-pk');
      if (!btn || !window.PublicKeyCredential) return;
      btn.hidden = false;
      btn.addEventListener('click', async () => {
        try {
          const start = await fetch('/verify-identity/passkey/start', { method: 'POST' }).then((r) => r.json());
          const pk = start.options.publicKey;
          pk.challenge = b64d(pk.challenge);
          (pk.allowCredentials || []).forEach((c) => { c.id = b64d(c.id); });
          const cred = await navigator.credentials.get({ publicKey: pk });
          const body = {
            id: cred.id, rawId: b64e(cred.rawId), type: cred.type,
            response: {
              authenticatorData: b64e(cred.response.authenticatorData),
              clientDataJSON: b64e(cred.response.clientDataJSON),
              signature: b64e(cred.response.signature),
              userHandle: cred.response.userHandle ? b64e(cred.response.userHandle) : null,
            },
          };
          const fin = await fetch('/verify-identity/passkey/finish?challenge=' + start.challenge, {
            method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
          });
          if (fin.redirected) { location.href = fin.url; return; }
          if (fin.ok) { location.reload(); return; }
          throw new Error(await fin.text());
        } catch (e) {
          let err = document.querySelector('.su .error');
          if (!err) {
            err = document.createElement('p');
            err.className = 'error';
            err.setAttribute('role', 'alert');
            document.querySelector('.su .lead').after(err);
          }
          err.textContent = {{.T.errPasskey}};
        }
      });
    })();
    </script>
    {{end}}{{end}}
`
