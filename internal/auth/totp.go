package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/softwarity/meerkat/internal/filters"
	"github.com/softwarity/meerkat/internal/mfa"
	"github.com/softwarity/meerkat/internal/session"
	"github.com/softwarity/meerkat/internal/store"
	"github.com/softwarity/meerkat/internal/useragent"
)

// trustCookieName() carries the opaque trusted-browser token (MFA-03) - a factor
// entirely separate from the session cookie; only its hash is stored.
// Suffixed per installation: a trusted browser is trusted by ONE gateway.
func trustCookieName() string { return session.Suffixed("MEERKAT_TRUST") }

func hashTrust(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func trustTokenOf(r *http.Request) string {
	if c, err := r.Cookie(session.ForScheme(trustCookieName(), r)); err == nil {
		return c.Value
	}
	return ""
}

func randToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// browserTrusted reports whether this request rides a live trusted browser for
// the user AND the policy currently allows skipping the challenge (MFA-03).
func (h *Handler) browserTrusted(ctx context.Context, userID, token string) bool {
	if token == "" {
		return false
	}
	pol, err := h.st.GetTrustedBrowserPolicy(ctx)
	if err != nil || !pol.Allowed {
		return false
	}
	ok, err := h.st.IsBrowserTrusted(ctx, userID, hashTrust(token), time.Now().Unix())
	return err == nil && ok
}

// issueTrust remembers this browser (if the policy allows) so the next login
// skips the TOTP challenge until the trust expires. Best-effort: on any failure
// no cookie is set and the user is simply challenged next time.
func (h *Handler) issueTrust(w http.ResponseWriter, r *http.Request, userID string) {
	pol, err := h.st.GetTrustedBrowserPolicy(r.Context())
	if err != nil || !pol.Allowed {
		return
	}
	d, err := store.ParseISODuration(pol.TTL)
	if err != nil || d <= 0 {
		return
	}
	token, err := randToken()
	if err != nil {
		return
	}
	id, err := randToken()
	if err != nil {
		return
	}
	if err := h.st.AddTrustedBrowser(r.Context(), id, userID, hashTrust(token), browserLabel(r), time.Now().Add(d).Unix()); err != nil {
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     session.ForScheme(trustCookieName(), r),
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   filters.Secure(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(d.Seconds()),
	})
}

// browserLabel is a human hint for the trusted-browser list: "Chrome - macOS"
// style, derived from the User-Agent with a light sniff - no parsing library
// (offline-first); an unrecognized UA falls back to its head, trimmed.
func browserLabel(r *http.Request) string {
	return useragent.Label(r.UserAgent())
}

// ttlDays renders an ISO-8601 trust duration as a whole number of days for the
// checkbox label ("Trust this browser for N days").
func ttlDays(iso string) int {
	d, err := store.ParseISODuration(iso)
	if err != nil {
		return 0
	}
	days := int(d.Hours() / 24)
	if days < 1 {
		days = 1
	}
	return days
}

// The second factor (MFA-01) as flow pages: a login-time challenge for an
// enrolled user, forced enrolment when MFA is mandatory, and self-service
// management from the profile. Everything renders through the shared chrome and
// the enrolment QR is produced locally (internal/mfa) - no external request, so
// it works on an air-gapped gateway.

var (
	totpChallengePage    = flowPage("Two-factor - Meerkat", totpChallengeBody)
	totpEnrollPage       = flowPage("Set up two-factor - Meerkat", totpEnrollBody)
	profileMFAManagePage = flowPage("Two-factor - Meerkat", profileMFAManageBody)
)

// scratchCodeCount is how many single-use backup codes an enrolment mints.
const scratchCodeCount = 10

type totpChallengeData struct {
	flowChrome
	Error      string
	AllowTrust bool   // policy permits "remember this browser" (MFA-03)
	TrustLabel string // localized "Trust this browser for N days"
	// EmailOTP shows the "send me a code by e-mail" fallback (MFA-02); Sent
	// switches the page to the just-mailed variant.
	EmailOTP bool
	Sent     bool
}

type totpEnrollData struct {
	flowChrome
	Error     string
	QR        template.URL // data: URI of the enrolment QR (empty -> manual entry only)
	Secret    string       // base32, for manual key entry
	Scratch   []string     // set -> show the backup-codes view (shown once)
	Mandatory bool         // forced enrolment (no way out) vs opt-in
	Action    string       // absolute path the forms post to
	Cancel    string       // absolute path for the cancel link ("" -> no cancel)
}

type profileMFAManageData struct {
	flowChrome
	Error       string
	Required    bool   // mandatory here -> cannot be turned off
	StatusLine  string // localized "Enabled - N backup codes left"
	ScratchLeft int
	AllowTrust  bool          // trusted browsers permitted by policy
	Trusted     []trustedView // the user's remembered browsers
}

// trustedView is a trusted browser prepared for display (date pre-formatted -
// html/template has no date helper).
type trustedView struct {
	ID         string
	Label      string
	UntilLabel template.HTML // localized "until YYYY-MM-DD", the date a <time> (when.go)
	// Current marks the trust THIS browser carries (its cookie's hash).
	Current bool
}

// ---- login-flow challenge (enrolled users) ----

func (h *Handler) showTOTP(w http.ResponseWriter, r *http.Request) {
	sess, err := h.browserSession(r)
	if err != nil {
		http.Redirect(w, r, "/login?next="+url.QueryEscape(r.URL.String()), http.StatusSeeOther)
		return
	}
	if sess.Pending != stepTOTP {
		http.Redirect(w, r, stepDest(sess), http.StatusSeeOther)
		return
	}
	h.renderChallenge(w, r, "", http.StatusOK)
}

func (h *Handler) doTOTP(w http.ResponseWriter, r *http.Request) {
	sess, err := h.browserSession(r)
	if err != nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if sess.Pending != stepTOTP {
		http.Error(w, "no second factor is pending on this session", http.StatusForbidden)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	// A 6-digit code brute-forces fast (SEC-10): after N wrong codes the
	// challenge refuses until the window slides; a right code forgives.
	pol := h.st.GetRateLimitPolicy(r.Context())
	window := 15 * time.Minute
	if d, err := store.ParseISODuration(pol.LoginWindow); err == nil && d > 0 {
		window = d
	}
	totpKey := "totp|" + sess.UserID
	if pol.TotpAttempts > 0 && h.regLimit.count(r.Context(), totpKey, window) >= pol.TotpAttempts {
		h.renderChallenge(w, r, h.tr(r, "errTooManyAttempts"), http.StatusTooManyRequests)
		return
	}
	if !h.verifySecondFactor(r, sess.UserID, r.PostFormValue("code")) {
		h.regLimit.hit(r.Context(), totpKey)
		// A wrong second factor is the line that matters most: whoever typed
		// it already had the password. Bounded like the password's: the code
		// that trips the throttle says so, the ones after it write nothing.
		h.securityOf(r, secSigninRefused, sess.UserID, refusedCode)
		if pol.TotpAttempts > 0 && h.regLimit.count(r.Context(), totpKey, window) == pol.TotpAttempts {
			h.securityOf(r, secSigninLocked, sess.UserID, refusedCode)
		}
		h.renderChallenge(w, r, h.tr(r, "errBadCode"), http.StatusUnprocessableEntity)
		return
	}
	h.regLimit.reset(r.Context(), totpKey)
	h.clearMFAEmail(r.Context(), sess.UserID)
	// "Remember this browser" (MFA-03) - best-effort; issueTrust re-checks policy.
	if r.PostFormValue("trust") != "" {
		h.issueTrust(w, r, sess.UserID)
	}
	h.finishFlow(w, r, sess)
}

// verifySecondFactor accepts either a live TOTP or a single-use backup code
// (the latter is burned on success - MFA-01).
func (h *Handler) verifySecondFactor(r *http.Request, userID, code string) bool {
	totp, err := h.st.GetUserTOTP(r.Context(), userID)
	if err != nil {
		return false
	}
	if step, ok := mfa.ValidateStep(totp.Secret, code, time.Now()); ok {
		// Once per step: a code is good for its whole window, and whoever saw
		// it typed must not be able to type it again.
		claimed, err := h.st.ClaimTOTPStep(r.Context(), userID, step)
		if err != nil {
			slog.Error("second factor: the code's step could not be recorded", "user", userID, "err", err)
			return false
		}
		return claimed
	}
	if ok, err := h.st.ConsumeScratch(r.Context(), userID, code); err == nil && ok {
		return true
	}
	// A code we mailed (MFA-02): tried last, and only when the fallback is open.
	return h.emailOTPOffered(r.Context(), userID) && h.verifyEmailOTP(r.Context(), userID, code)
}

func (h *Handler) renderChallenge(w http.ResponseWriter, r *http.Request, errMsg string, status int) {
	h.renderChallengeWith(w, r, errMsg, status, false)
}

// renderChallengeSent is the challenge after a code was mailed: the same form,
// with the fallback link replaced by a line saying to check the inbox.
func (h *Handler) renderChallengeSent(w http.ResponseWriter, r *http.Request) {
	h.renderChallengeWith(w, r, "", http.StatusOK, true)
}

func (h *Handler) renderChallengeWith(w http.ResponseWriter, r *http.Request, errMsg string, status int, sent bool) {
	data := totpChallengeData{flowChrome: h.flowData(r, "titleTwoFactor"), Error: errMsg, Sent: sent}
	if pol, err := h.st.GetTrustedBrowserPolicy(r.Context()); err == nil && pol.Allowed {
		data.AllowTrust = true
		data.TrustLabel = fmt.Sprintf(data.T["trustDays"], ttlDays(pol.TTL))
	}
	if sess, err := h.browserSession(r); err == nil {
		data.EmailOTP = h.emailOTPOffered(r.Context(), sess.UserID)
	}
	writeFlow(w, totpChallengePage, data, status)
}

// ---- login-flow forced enrolment (MFA mandatory, not yet enrolled) ----

func (h *Handler) showTOTPEnroll(w http.ResponseWriter, r *http.Request) {
	sess, err := h.browserSession(r)
	if err != nil {
		http.Redirect(w, r, "/login?next="+url.QueryEscape(r.URL.String()), http.StatusSeeOther)
		return
	}
	if sess.Pending != stepTOTPEnroll {
		http.Redirect(w, r, stepDest(sess), http.StatusSeeOther)
		return
	}
	// Reload after a completed enrolment (backup codes already shown): just move
	// on - the codes are never re-displayed.
	if totp, err := h.st.GetUserTOTP(r.Context(), sess.UserID); err == nil && totp.Enrolled {
		h.finishFlow(w, r, sess)
		return
	}
	h.renderEnrollSetup(w, r, sess.UserID, "/totp-enroll", "", true, "", http.StatusOK)
}

func (h *Handler) doTOTPEnroll(w http.ResponseWriter, r *http.Request) {
	sess, err := h.browserSession(r)
	if err != nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if sess.Pending != stepTOTPEnroll {
		http.Error(w, "no enrolment is pending on this session", http.StatusForbidden)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	switch r.PostFormValue("step") {
	case "ack":
		// The user acknowledged their backup codes -> the flow may proceed.
		if totp, err := h.st.GetUserTOTP(r.Context(), sess.UserID); err != nil || !totp.Enrolled {
			http.Redirect(w, r, "/totp-enroll", http.StatusSeeOther)
			return
		}
		h.finishFlow(w, r, sess)
	default: // "confirm"
		scratch, ok := h.confirmEnrolment(w, r, sess.UserID, "/totp-enroll", "", true)
		if !ok {
			return
		}
		writeFlow(w, totpEnrollPage, totpEnrollData{
			flowChrome: h.flowData(r, "titleSetupTwoFactor"),
			Scratch:    scratch, Action: "/totp-enroll", Mandatory: true,
		}, http.StatusOK)
	}
}

// ---- self-service management (profile) ----

func (h *Handler) showProfileMFA(w http.ResponseWriter, r *http.Request) {
	sess, err := h.browserSession(r)
	if err != nil {
		http.Redirect(w, r, "/login?next="+url.QueryEscape(r.URL.String()), http.StatusSeeOther)
		return
	}
	if sess.Pending != "" {
		http.Redirect(w, r, "/"+sess.Pending, http.StatusSeeOther)
		return
	}
	totp, err := h.st.GetUserTOTP(r.Context(), sess.UserID)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	required, _ := h.st.MFARequiredForUser(r.Context(), sess.UserID)
	if totp.Enrolled {
		pol, _ := h.st.GetTrustedBrowserPolicy(r.Context())
		h.renderMFAManage(w, r, profileMFAManageData{
			Required: required, ScratchLeft: len(totp.Scratch),
			AllowTrust: pol.Allowed, Trusted: h.trustedViews(r, sess.UserID),
		}, http.StatusOK)
		return
	}
	h.renderEnrollSetup(w, r, sess.UserID, "/profile/mfa", "/profile", required, "", http.StatusOK)
}

// factorProved checks the code typed on the management page, and answers the
// page again with the refusal when it is wrong.
func (h *Handler) factorProved(w http.ResponseWriter, r *http.Request, userID string, required bool) bool {
	pol := h.st.GetRateLimitPolicy(r.Context())
	window := 15 * time.Minute
	if d, err := store.ParseISODuration(pol.LoginWindow); err == nil && d > 0 {
		window = d
	}
	again := func(key string, status int) {
		totp, _ := h.st.GetUserTOTP(r.Context(), userID)
		trust, _ := h.st.GetTrustedBrowserPolicy(r.Context())
		h.renderMFAManage(w, r, profileMFAManageData{
			Required: required, ScratchLeft: len(totp.Scratch), Error: h.tr(r, key),
			AllowTrust: trust.Allowed, Trusted: h.trustedViews(r, userID),
		}, status)
	}
	key := "totp|" + userID
	if pol.TotpAttempts > 0 && h.regLimit.count(r.Context(), key, window) >= pol.TotpAttempts {
		again("errTooManyAttempts", http.StatusTooManyRequests)
		return false
	}
	if !h.verifySecondFactor(r, userID, strings.TrimSpace(r.PostFormValue("code"))) {
		h.regLimit.hit(r.Context(), key)
		again("errBadCode", http.StatusUnprocessableEntity)
		return false
	}
	h.regLimit.reset(r.Context(), key)
	return true
}

// trustedViews loads the user's trusted browsers ready for display.
func (h *Handler) trustedViews(r *http.Request, userID string) []trustedView {
	list, err := h.st.ListTrustedBrowsers(r.Context(), userID)
	if err != nil {
		return nil
	}
	until := h.tr(r, "untilDate")
	loc := h.readerZone(r.Context(), userID)
	current := ""
	if token := trustTokenOf(r); token != "" {
		current, _ = h.st.TrustedBrowserIDByHash(r.Context(), userID, hashTrust(token), time.Now().Unix())
	}
	out := make([]trustedView, 0, len(list))
	for _, b := range list {
		isCurrent := b.ID == current
		label := b.Label
		if isCurrent {
			// We ARE this browser: no need to name the browser/OS.
			label = h.tr(r, "thisBrowser")
		}
		out = append(out, trustedView{
			ID: b.ID, Label: label,
			UntilLabel: dayOf(b.ExpiresAt, loc).In(until),
			Current:    isCurrent,
		})
	}
	return out
}

func (h *Handler) doProfileMFA(w http.ResponseWriter, r *http.Request) {
	sess, err := h.browserSession(r)
	if err != nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if sess.Pending != "" {
		http.Redirect(w, r, "/"+sess.Pending, http.StatusSeeOther)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	// Whether the factor may be turned off hangs on this: a policy that cannot
	// be read is not a policy that allows it.
	required, err := h.st.MFARequiredForUser(r.Context(), sess.UserID)
	if err != nil {
		slog.Error("profile MFA: the MFA policy could not be read", "user", sess.UserID, "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	// Replacing the authenticator, minting new backup codes and turning the
	// factor off each TAKE the second factor, so each asks for it first: a
	// current code, or a backup code for whoever lost the phone (audit P0-03).
	// A session alone - a borrowed laptop, a stolen cookie - used to be enough
	// to point the factor at the thief's own phone. Bounded like the
	// challenge: the same per-account counter.
	switch r.PostFormValue("step") {
	case "renew", "regen", "disable":
		if !h.factorProved(w, r, sess.UserID, required) {
			return
		}
	}
	switch r.PostFormValue("step") {
	case "renew":
		// Start a fresh enrolment; the current secret stays active until a new
		// code confirms it.
		secret, err := mfa.NewSecret()
		if err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		// Bound to this session, the one that just proved the current factor:
		// only it may see the new secret and confirm it.
		if err := h.st.SetUserTOTPPending(r.Context(), sess.UserID, secret, h.sm.CurrentID(r)); err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		h.renderEnrollSetup(w, r, sess.UserID, "/profile/mfa", "/profile", required, "", http.StatusOK)
	case "confirm":
		scratch, ok := h.confirmEnrolment(w, r, sess.UserID, "/profile/mfa", "/profile", required)
		if !ok {
			return
		}
		writeFlow(w, totpEnrollPage, totpEnrollData{
			flowChrome: h.flowData(r, "titleSetupTwoFactor"),
			Scratch:    scratch, Action: "/profile/mfa", Cancel: "/profile",
		}, http.StatusOK)
	case "regen":
		totp, err := h.st.GetUserTOTP(r.Context(), sess.UserID)
		if err != nil || !totp.Enrolled {
			http.Redirect(w, r, "/profile/mfa", http.StatusSeeOther)
			return
		}
		plain, hashes, err := mfa.NewScratchCodes(scratchCodeCount)
		if err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		if err := h.st.EnableUserTOTP(r.Context(), sess.UserID, totp.Secret, hashes); err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		h.securityOf(r, secMFAEnroll, sess.UserID, "")
		writeFlow(w, totpEnrollPage, totpEnrollData{
			flowChrome: h.flowData(r, "titleSetupTwoFactor"),
			Scratch:    plain, Action: "/profile/mfa", Cancel: "/profile",
		}, http.StatusOK)
	case "disable":
		if required {
			h.renderMFAManage(w, r, profileMFAManageData{
				Required: true, Error: h.tr(r, "errMfaRequiredOff"),
			}, http.StatusForbidden)
			return
		}
		if err := h.st.DisableUserTOTP(r.Context(), sess.UserID); err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		h.securityOf(r, secMFARemove, sess.UserID, "")
		_ = h.st.RevokeAllTrustedBrowsers(r.Context(), sess.UserID)
		http.Redirect(w, r, "/profile", http.StatusSeeOther)
	case "revoke":
		if _, err := h.st.RevokeTrustedBrowser(r.Context(), sess.UserID, r.PostFormValue("id")); err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		http.Redirect(w, r, "/profile/mfa", http.StatusSeeOther)
	case "revoke-all":
		if err := h.st.RevokeAllTrustedBrowsers(r.Context(), sess.UserID); err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		http.Redirect(w, r, "/profile/mfa", http.StatusSeeOther)
	default: // "ack" or unknown -> back to the profile
		http.Redirect(w, r, "/profile", http.StatusSeeOther)
	}
}

// ---- shared enrolment rendering ----

// renderEnrollSetup shows the QR + confirm form, minting a pending secret the
// first time. action/cancel/mandatory tailor it to the forced-login vs
// self-service context.
//
// A pending secret is shown only to the session that started it. An account
// that already has a factor gets a new one only through "renew", which proves
// the current factor first; anything else goes back to action. An account
// without one gets a fresh secret of its own.
func (h *Handler) renderEnrollSetup(w http.ResponseWriter, r *http.Request, userID, action, cancel string, mandatory bool, errMsg string, status int) {
	totp, err := h.st.GetUserTOTP(r.Context(), userID)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	current := h.sm.CurrentID(r)
	secret := totp.Pending
	if !ownsPending(totp, current) {
		secret = ""
	}
	if secret == "" && totp.Enrolled {
		http.Redirect(w, r, action, http.StatusSeeOther)
		return
	}
	if secret == "" {
		secret, err = mfa.NewSecret()
		if err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		if err := h.st.SetUserTOTPPending(r.Context(), userID, secret, current); err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
	}
	chrome := h.flowData(r, "titleSetupTwoFactor")
	qr := h.enrolQR(chrome.Brand, h.accountLabel(r, userID), secret)
	writeFlow(w, totpEnrollPage, totpEnrollData{
		flowChrome: chrome, QR: qr, Secret: secret,
		Action: action, Cancel: cancel, Mandatory: mandatory, Error: errMsg,
	}, status)
}

// ownsPending says the pending secret was started by the session whose public
// id is current. A request without a session cookie owns nothing.
func ownsPending(totp store.TOTPState, current string) bool {
	return totp.Pending != "" && current != "" && totp.PendingBy == current
}

// confirmEnrolment validates the submitted code against the pending secret and,
// on success, commits the secret + fresh backup codes and returns the plaintext
// codes (shown once). On failure it re-renders the setup and returns ok=false.
func (h *Handler) confirmEnrolment(w http.ResponseWriter, r *http.Request, userID, action, cancel string, mandatory bool) ([]string, bool) {
	totp, err := h.st.GetUserTOTP(r.Context(), userID)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return nil, false
	}
	// A secret this session did not start is not its to confirm: on an
	// enrolled account that would replace the factor without the factor.
	if !ownsPending(totp, h.sm.CurrentID(r)) {
		http.Redirect(w, r, action, http.StatusSeeOther)
		return nil, false
	}
	step, ok := mfa.ValidateStep(totp.Pending, r.PostFormValue("code"), time.Now())
	if !ok {
		h.renderEnrollSetup(w, r, userID, action, cancel, mandatory, h.tr(r, "errBadCodeRetry"), http.StatusUnprocessableEntity)
		return nil, false
	}
	plain, hashes, err := mfa.NewScratchCodes(scratchCodeCount)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return nil, false
	}
	if err := h.st.EnableUserTOTP(r.Context(), userID, totp.Pending, hashes); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return nil, false
	}
	// The code that confirmed the new authenticator is spent too: it must not
	// open the next sign-in. Best effort - refused only when a later step was
	// already recorded, which leaves this code refused anyway.
	if _, err := h.st.ClaimTOTPStep(r.Context(), userID, step); err != nil {
		slog.Warn("second factor: the confirming code's step was not recorded", "user", userID, "err", err)
	}
	h.securityOf(r, secMFAEnroll, userID, "")
	// Replacing the authenticator invalidates every remembered browser: old
	// trust must not skip the new factor (no-op on a first enrolment).
	_ = h.st.RevokeAllTrustedBrowsers(r.Context(), userID)
	return plain, true
}

func (h *Handler) renderMFAManage(w http.ResponseWriter, r *http.Request, data profileMFAManageData, status int) {
	data.flowChrome = h.flowData(r, "titleTwoFactor")
	// Spell the backup-code count out against its total ("7 of 10") - a bare
	// "10 left" reads like noise when you never knew there were 10.
	data.StatusLine = fmt.Sprintf(data.T["mfaStatus"], data.ScratchLeft, scratchCodeCount)
	writeFlow(w, profileMFAManagePage, data, status)
}

// enrolQR renders the otpauth:// provisioning QR locally; on failure it returns
// an empty URL so the page falls back to manual key entry.
func (h *Handler) enrolQR(brand brandView, account, secret string) template.URL {
	issuer := brand.AppName
	if issuer == "" {
		issuer = "Meerkat"
	}
	data, err := mfa.QRDataURI(mfa.ProvisioningURI(issuer, account, secret))
	if err != nil {
		return ""
	}
	return template.URL(data)
}

// accountLabel is the human name shown in the authenticator entry (the user's
// username, falling back to the id).
func (h *Handler) accountLabel(r *http.Request, userID string) string {
	if u, err := h.st.GetUserByID(r.Context(), userID); err == nil && u.Username != "" {
		return u.Username
	}
	return userID
}

// stepDest is where to send a request that landed on the wrong step: the step it
// actually owes, or its final destination if the flow is complete.
func stepDest(sess store.Session) string {
	if sess.Pending != "" {
		return "/" + sess.Pending
	}
	return safeNext(sess.Next)
}

func writeFlow(w http.ResponseWriter, page *template.Template, data any, status int) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = page.Execute(w, data)
}

const totpChallengeBody = `    <form method="post" action="/totp">
      <h2 class="lead">{{.T.twoFactor}}</h2>
      {{if .Error}}<p class="error" role="alert">{{.Error}}</p>{{end}}
      <p class="hint">{{.T.challengeHint}}</p>
      <label class="field">
        <span>{{.T.authCode}}</span>
        <input name="code" autocomplete="one-time-code" autocapitalize="off" spellcheck="false" autofocus required>
      </label>
      {{if .AllowTrust}}
      <label class="trust">
        <input type="checkbox" name="trust" value="1">
        <span>{{.TrustLabel}}</span>
      </label>
      {{end}}
      <button type="submit">{{.T.verify}}</button>
      {{/* The other way to get a code, in the SAME card: its own form made a
           second card, and a third one held a sign-out the foot already
           offers. formaction sends it elsewhere; formnovalidate lets it go
           without the code it is there to replace. */}}
      {{if .EmailOTP}}{{if .Sent}}
      <p class="hint sent">{{.T.otpSent}}</p>
      {{else}}
      <button class="choice" type="submit" formaction="/totp/email" formnovalidate>{{.T.otpSendByEmail}}</button>
      {{end}}{{end}}
    </form>
    <style>
      .hint { margin: 0; font-size: .82rem; color: var(--mk-on-surface-variant); }
      .hint.sent { color: var(--mk-tertiary); }
      .trust { display: flex; align-items: center; gap: 9px; font-size: .82rem; color: var(--mk-on-surface-variant); cursor: pointer; }
      .trust input { width: auto; margin: 0; accent-color: var(--mk-secondary); }
    </style>
    <form method="post" action="logout" class="leave">
      <button type="submit">{{.T.signOut}}</button>
    </form>
`

const totpEnrollBody = `    <style>
      .hint { margin: 0; font-size: .82rem; color: var(--mk-on-surface-variant); }
      .qr {
        display: block; margin: 4px auto; width: 208px; height: 208px;
        border-radius: var(--mk-radius-small); background: #fff; padding: 10px;
      }
      .secret {
        margin: 0; padding: 8px 42px; text-align: center; font-family: var(--mk-mono); font-size: .8rem;
        letter-spacing: .12em; word-break: break-all; color: var(--mk-on-tertiary-container);
        background: var(--mk-tertiary-container);
        border-radius: var(--mk-radius-small);
      }
      .codes {
        margin: 4px 0; padding: 14px 16px; list-style: none;
        display: grid; grid-template-columns: 1fr 1fr; gap: 8px 18px;
        background: var(--mk-tertiary-container);
        color: var(--mk-on-tertiary-container);
        border: 1px solid color-mix(in srgb, var(--mk-tertiary) 30%, transparent);
        border-radius: var(--mk-radius-small);
        font-family: var(--mk-mono); font-size: .9rem; letter-spacing: .06em;
      }
      .back { margin-top: 2px; text-align: center; font-size: .8rem; color: var(--mk-on-surface-variant); }
      .back a { color: var(--mk-primary); text-decoration: none; }
      .enroll { display: flex; flex-wrap: wrap; justify-content: center; align-items: center; gap: 16px 32px; }
      .enroll .qr { flex: 0 0 auto; margin: 0; }
      .enroll-side { flex: 1 1 260px; min-width: 0; display: grid; gap: 16px; }
    </style>
    {{if .Scratch}}
    <form method="post" action="{{.Action}}">
      <h2 class="lead">{{.T.saveBackupCodes}}</h2>
      <p class="hint">{{.T.backupHint}}</p>
      <ul class="codes" data-copy>{{range .Scratch}}<li>{{.}}</li>{{end}}</ul>
      <input type="hidden" name="step" value="ack">
      <button type="submit">{{.T.savedContinue}}</button>
    </form>
    {{else}}
    <form method="post" action="{{.Action}}">
      <h2 class="lead">{{if .Mandatory}}{{.T.mfaRequiredLead}}{{else}}{{.T.setupLead}}{{end}}</h2>
      {{if .Error}}<p class="error" role="alert">{{.Error}}</p>{{end}}
      <p class="hint">{{.T.scanHint}}</p>
      {{/* The code to scan beside what to do with it, when the card has the
           room (the account's own page); one under the other otherwise. */}}
      <div class="enroll">
        {{if .QR}}<img class="qr" src="{{.QR}}" alt="{{.T.qrAlt}}" width="200" height="200">{{end}}
        <div class="enroll-side">
          <p class="secret" data-copy aria-label="{{.T.setupKey}}">{{.Secret}}</p>
          <label class="field">
            <span>{{.T.sixDigitCode}}</span>
            <input name="code" inputmode="numeric" autocomplete="one-time-code" pattern="[0-9]*" autofocus required>
          </label>
          <input type="hidden" name="step" value="confirm">
          <button type="submit">{{.T.confirm}}</button>
        </div>
      </div>
    </form>
    {{if .Cancel}}<p class="back"><a href="{{.Cancel}}">{{.T.cancel}}</a></p>
    {{else}}
    <form method="post" action="logout" class="leave">
      <button type="submit">{{.T.signOut}}</button>
    </form>
    {{end}}
    {{end}}
`

const profileMFAManageBody = `    <style>
      .hint { margin: 0; font-size: .82rem; color: var(--mk-on-surface-variant); }
      .status {
        margin: 0 0 4px; padding: 9px 12px; border-radius: var(--mk-radius-small);
        color: var(--mk-on-tertiary-container); font-size: .84rem; font-weight: 600;
        background: var(--mk-tertiary-container);
        border: 1px solid color-mix(in srgb, var(--mk-tertiary) 30%, transparent);
      }
      form.mfa-action { margin: 0; }
      /* The second factor on the left, the browsers it trusts on the right. */
      .mfa-cols > .trusted { margin: 0; }
      button.danger {
        background: color-mix(in srgb, var(--mk-error) 14%, transparent);
        color: var(--mk-error); border-color: color-mix(in srgb, var(--mk-error) 34%, transparent);
      }
      button.danger:hover { border-color: var(--mk-error); }
      .back { margin: 6px 0 0; text-align: center; font-size: .8rem; }
      .back a { color: var(--mk-primary); text-decoration: none; }
      /* width is pinned to the column: the wrap centers CHILDREN (not
         stretch), so an unconstrained panel would grow to its longest
         nowrap label and overflow off-center. */
      .trusted { margin: 8px 0 0; display: grid; gap: 8px; width: 100%; min-width: 0; }
      .tb-panel { min-width: 0; }
      /* the section title lives INSIDE the panel, like the 2FA card's lead */
      .trusted h2 {
        margin: 0; padding: 12px 0 2px; text-align: start;
        font-family: var(--mk-display, var(--mk-mono)); font-size: .62rem; letter-spacing: .16em;
        text-transform: uppercase; color: var(--mk-primary); font-weight: 600;
      }
      /* the list lives in a PANEL, same family as the option blocks */
      .tb-panel {
        padding: 2px 16px; position: relative;
        background: var(--mk-surface-container-high);
        border: 1px solid var(--mk-outline); border-radius: var(--mk-radius-small);
      }
      /* same hairline mint accent as the flow card's top edge */
      .tb-panel::before {
        content: ''; position: absolute; inset: 0 0 auto 0; height: 2px;
        border-radius: var(--mk-radius-small) var(--mk-radius-small) 0 0;
        background: linear-gradient(90deg, transparent, var(--mk-primary-container), transparent);
        opacity: calc(.85 * var(--mk-glow, 1));
      }
      .tb {
        display: flex; align-items: center; gap: 10px; padding: 10px 0;
      }
      .tb + .tb { border-top: 1px solid color-mix(in srgb, var(--mk-outline) 45%, transparent); }
      .tb .tb-label { flex: 1; min-width: 0; font-size: .85rem; text-align: start; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
      .tb .tb-label.here { color: var(--mk-tertiary); font-weight: 500; }
      .tb .tb-exp { font-family: var(--mk-mono); font-size: .62rem; letter-spacing: .1em; color: var(--mk-on-surface-variant); }
      .tb-this {
        font-family: var(--mk-mono); font-size: .58rem; letter-spacing: .12em;
        text-transform: uppercase; color: var(--mk-on-tertiary-container);
        padding: 2px 8px; border-radius: 999px;
        background: var(--mk-tertiary-container);
      }
      /* the row's form must NOT be the flow card: strip it entirely */
      .tb form {
        margin: 0; padding: 0; width: auto; display: inline-grid;
        background: none; border: 0; box-shadow: none; backdrop-filter: none;
        animation: none;
      }
      .tb form::before { display: none; }
      /* small round revoke, same family as the scheme pills */
      .tb .tb-x {
        margin: 0; padding: 0; width: 28px; height: 28px;
        border: 1px solid transparent; border-radius: 50%;
        background: none; box-shadow: none; color: var(--mk-on-surface-variant);
        cursor: pointer; display: grid; place-items: center;
      }
      .tb .tb-x svg { display: block; }
      .tb .tb-x:hover {
        color: var(--mk-error); border-color: var(--mk-outline);
        background: var(--mk-surface-container); filter: none; box-shadow: none;
      }
      .tb .tb-x:active { transform: none; }
      /* revoke-all closes the panel: an inline form, NOT the flow card */
      .tb-ra {
        margin: 0; padding: 10px 0; width: auto; display: grid;
        background: none; border: 0; box-shadow: none; backdrop-filter: none;
        animation: none; border-top: 1px solid var(--mk-outline); border-radius: 0;
      }
      .tb-ra::before { display: none; }
    </style>
    <div class="cols mfa-cols">
    <form class="mfa-action" method="post" action="/profile/mfa">
      <h2 class="lead">{{.T.twoFactor}}</h2>
      {{if .Error}}<p class="error" role="alert">{{.Error}}</p>{{end}}
      <p class="status">{{.StatusLine}}</p>
      <p class="hint">{{.T.mfaManageCodeHint}}</p>
      <label class="field">
        <span>{{.T.authCode}}</span>
        <input name="code" autocomplete="one-time-code" autocapitalize="off" spellcheck="false" required>
      </label>
      <button class="choice" type="submit" name="step" value="renew">{{.T.replaceAuth}}</button>
      <button class="choice" type="submit" name="step" value="regen">{{.T.regenCodes}}</button>
      {{if not .Required}}<button class="choice danger" type="submit" name="step" value="disable">{{.T.turnOffMfa}}</button>{{end}}
      {{if .Required}}<p class="hint">{{.T.mfaRequiredNote}}</p>{{end}}
    </form>
    {{if .Trusted}}
    <div class="trusted">
      <div class="tb-panel">
        <h2>{{.T.trustedBrowsers}}</h2>
        {{range .Trusted}}
        <div class="tb">
          <span class="tb-label{{if .Current}} here{{end}}" title="{{.Label}}">{{.Label}}</span>
          <span class="tb-exp">{{.UntilLabel}}</span>
          <form method="post" action="/profile/mfa">
            <input type="hidden" name="step" value="revoke">
            <input type="hidden" name="id" value="{{.ID}}">
            <button class="tb-x" type="submit" title="{{$.T.revoke}}" aria-label="{{$.T.revoke}}"><svg viewBox="0 -960 960 960" width="15" height="15" fill="currentColor" aria-hidden="true"><path d="m256-200-56-56 224-224-224-224 56-56 224 224 224-224 56 56-224 224 224 224-56 56-224-224-224 224Z"/></svg></button>
          </form>
        </div>
        {{end}}
        <form class="tb-ra" method="post" action="/profile/mfa">
          <input type="hidden" name="step" value="revoke-all">
          <button class="choice danger" type="submit">{{.T.revokeAll}}</button>
        </form>
      </div>
    </div>
    {{end}}
    </div>
    <p class="back"><a href="/profile/security">{{.T.back}}</a></p>
`
