package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	netmail "net/mail"
	"net/url"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/softwarity/meerkat/internal/mail"
	"github.com/softwarity/meerkat/internal/store"
)

// The other addresses of an account, managed by the person (AUTH-26).
//
// An other address RECOGNISES: an arrival through an authority that vouches
// for it names this account. One the person confirmed does so with no further
// proof, so adding one is adding a way into the account, and it is guarded
// like one:
//
//   - nothing is held until the address is PROVED. A code, or a link, goes to
//     the new address; until it comes back the address belongs to nobody, and
//     typing somebody else's reserves nothing. What was asked is only noted on
//     the account, so the profile shows it awaiting confirmation and lets the
//     person take it back: the confirmation then finds nothing to confirm;
//   - the confirmation is made SIGNED IN to the account. A link opened by
//     whoever reads the mailbox proves the mailbox, not that its reader holds
//     this account: an administrator's typo would otherwise hand the account
//     to a stranger who clicked;
//   - the current password is asked before an address is added or removed,
//     where the account has one;
//   - the account's own address is told of every addition asked for and every
//     removal, and that address stays the only one a reset or a sign-in code
//     is ever sent to;
//   - the answer to an addition is the same whether the address is free or
//     taken, and an account holds a handful of them at most.
//
// All of it needs a relay: without one nothing can be proved, and the profile
// offers nothing - an administrator still types addresses on the account.

const (
	otherEmailPurpose     = "other-email"
	otherEmailCodePurpose = "other-email-code"
	// How many confirmations one account may ask for in an hour.
	otherEmailAsks = 5
)

var otherEmailCodePage = flowPage("other-email-code", otherEmailCodeBody)

const otherEmailCodeBody = `    <form method="post" action="/profile/emails/code">
      <h2 class="lead">{{.T.registerSentLead}}</h2>
      {{if .Error}}<p class="error" role="alert">{{.Error}}</p>{{end}}
      ` + sentToLine + `
      <p class="hint">{{.Hint}}</p>
      <label class="field">
        <span>{{.T.authCode}}</span>
        <input name="code" inputmode="numeric" autocomplete="one-time-code" autofocus required>
      </label>
      <input type="hidden" name="email" value="{{.SentTo}}">
      <button type="submit">{{.T.mailEmailChangeCta}}</button>
    </form>
    <p class="back"><a href="/profile">{{.T.backToProfile}}</a></p>
`

// profileSession is the signed-in session a profile write needs, or the
// redirect that answered.
func (h *Handler) profileSession(w http.ResponseWriter, r *http.Request) (store.Session, bool) {
	sess, err := h.browserSession(r)
	if err != nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return store.Session{}, false
	}
	if sess.Pending != "" {
		http.Redirect(w, r, "/"+sess.Pending, http.StatusSeeOther)
		return store.Session{}, false
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return store.Session{}, false
	}
	return sess, true
}

// currentPasswordGiven checks the password typed with a profile write, where
// the account has one. Bounded like a sign-in, on the counter the address
// change uses, so a session cannot be turned into a password oracle. False
// when the profile was rendered with the refusal.
func (h *Handler) currentPasswordGiven(w http.ResponseWriter, r *http.Request, sess store.Session) bool {
	u, err := h.st.GetUserByID(r.Context(), sess.UserID)
	if err != nil || u.PasswordHash == "" {
		return err == nil
	}
	key := "pwcheck|" + sess.UserID
	if h.regLimit.count(r.Context(), key, 15*time.Minute) >= 5 {
		h.renderProfile(w, r, sess, h.tr(r, "errTooManyAttempts"), http.StatusTooManyRequests)
		return false
	}
	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(r.PostFormValue("current"))) != nil {
		h.regLimit.hit(r.Context(), key)
		h.renderProfile(w, r, sess, h.tr(r, "errPwCurrentWrong"), http.StatusUnprocessableEntity)
		return false
	}
	h.regLimit.reset(r.Context(), key)
	return true
}

// doProfileEmailAdd asks to add an address: a confirmation goes to it, and
// the account's own address is told.
func (h *Handler) doProfileEmailAdd(w http.ResponseWriter, r *http.Request) {
	sess, ok := h.profileSession(w, r)
	if !ok {
		return
	}
	if !h.mailRelayed(r.Context()) {
		http.NotFound(w, r)
		return
	}
	email := strings.ToLower(strings.TrimSpace(r.PostFormValue("email")))
	if a, err := netmail.ParseAddress(email); err != nil || a.Address != email {
		h.renderProfile(w, r, sess, h.tr(r, "errBadEmail"), http.StatusUnprocessableEntity)
		return
	}
	if !h.currentPasswordGiven(w, r, sess) {
		return
	}
	if rows := h.otherEmailsOf(r.Context(), sess.UserID); len(rows) >= store.MaxOtherEmails {
		h.renderProfile(w, r, sess, fmt.Sprintf(h.tr(r, "errTooManyEmails"), store.MaxOtherEmails), http.StatusUnprocessableEntity)
		return
	}
	// Noted whether the address is free or taken: the profile shows the same
	// line either way.
	if u, err := h.st.GetUserByID(r.Context(), sess.UserID); err != nil || !strings.EqualFold(u.Email, email) {
		if err := h.st.AskUserEmail(r.Context(), sess.UserID, email); err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
	}
	h.askOtherEmail(w, r, sess, email, true)
}

// otherEmailsOf lists what the profile shows under the account's address: the
// other addresses it holds, then the ones the person asked for and has not
// proved, which wait like the ones an administrator typed.
func (h *Handler) otherEmailsOf(ctx context.Context, userID string) []store.OtherEmail {
	rows, _ := h.st.UserEmailRows(ctx, userID)
	asked, _ := h.st.UserEmailAsks(ctx, userID)
	for _, e := range asked {
		held := false
		for _, row := range rows {
			held = held || row.Email == e
		}
		if !held {
			rows = append(rows, store.OtherEmail{Email: e})
		}
	}
	return rows
}

// awaitsProof reports whether the account waits for the proof of an address:
// one it asked for - whoever holds the address meanwhile, which is not said
// here - or one an administrator typed.
func (h *Handler) awaitsProof(ctx context.Context, userID, email string) bool {
	asked, _ := h.st.UserEmailAsks(ctx, userID)
	for _, e := range asked {
		if e == email {
			return true
		}
	}
	uid, own, confirmed, err := h.st.EmailHolder(ctx, email)
	return err == nil && uid == userID && !own && !confirmed
}

// doProfileEmailConfirm sends again the confirmation of an address the
// account waits on: one the person asked for, or one an administrator typed.
func (h *Handler) doProfileEmailConfirm(w http.ResponseWriter, r *http.Request) {
	sess, ok := h.profileSession(w, r)
	if !ok {
		return
	}
	if !h.mailRelayed(r.Context()) {
		http.NotFound(w, r)
		return
	}
	email := strings.ToLower(strings.TrimSpace(r.PostFormValue("email")))
	if !h.awaitsProof(r.Context(), sess.UserID, email) {
		http.Redirect(w, r, "/profile", http.StatusSeeOther)
		return
	}
	h.askOtherEmail(w, r, sess, email, false)
}

// askOtherEmail mails the confirmation and answers. The answer is the same
// whether the address can be added or another account holds it: nothing is
// sent in the second case, and nothing says so.
func (h *Handler) askOtherEmail(w http.ResponseWriter, r *http.Request, sess store.Session, email string, tellOwn bool) {
	ctx := r.Context()
	key := "otheremail|" + sess.UserID
	if h.regLimit.count(ctx, key, time.Hour) >= otherEmailAsks {
		h.renderProfile(w, r, sess, h.tr(r, "errTooManyAttempts"), http.StatusTooManyRequests)
		return
	}
	h.regLimit.hit(ctx, key)
	origin, reqID := h.linkOrigin(r), ""
	if origin == "" {
		var err error
		if reqID, err = h.bindBrowser(w, r); err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
	}
	uid, own, _, err := h.st.EmailHolder(ctx, email)
	free := err != nil || (uid == sess.UserID && !own)
	if free {
		u, err := h.st.GetUserByID(ctx, sess.UserID)
		if err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		if err := h.mailOtherEmail(r, u, email, origin, reqID, tellOwn); err != nil {
			slog.Error("address confirmation mail failed", "user", u.Username, "err", err)
		}
		h.securityOf(r, secEmailAddAsked, sess.UserID, email)
	}
	if origin == "" {
		h.renderOtherEmailCode(w, r, email, "", http.StatusOK)
		return
	}
	h.renderProfileNotice(w, r, sess, fmt.Sprintf(h.tr(r, "otherEmailSent"), email))
}

// mailOtherEmail mails the confirmation to the address - a link rooted at
// origin, or, origin empty, a code bound to the browser reqID names - and,
// when the person asked for the addition, the notice to the account's own.
func (h *Handler) mailOtherEmail(r *http.Request, u store.User, email, origin, reqID string, tellOwn bool) error {
	ctx := r.Context()
	t := messagesFor(u.Locale)
	_, brand, _ := h.chrome()
	var spec mail.Spec
	if origin == "" {
		code, err := h.putMailCode(r, reqID, u.ID, otherEmailCodePurpose, email)
		if err != nil {
			return err
		}
		spec = otherEmailSpec(t, brand.AppName, "", code, 0)
	} else {
		link, hours, err := otherEmailLink(ctx, h.st, u.ID, email, origin)
		if err != nil {
			return err
		}
		spec = otherEmailSpec(t, brand.AppName, link, "", hours)
	}
	if err := h.sendMail(ctx, h.buildMail(ctx, email, spec)); err != nil {
		return err
	}
	if tellOwn {
		h.tellEmails(ctx, u, "mailEmailAddingIntro", email)
	}
	return nil
}

// otherEmailLink stores the token of a confirmation link and returns the link
// with the hours it lives.
func otherEmailLink(ctx context.Context, st *store.Store, userID, email, origin string) (string, int, error) {
	token, err := randToken()
	if err != nil {
		return "", 0, err
	}
	hours := st.GetRegistrationPolicy(ctx).ConfirmHours
	if err := st.PutEmailTokenWith(ctx, hashTrust(token), userID, otherEmailPurpose, email,
		time.Now().Add(time.Duration(hours)*time.Hour).Unix()); err != nil {
		return "", 0, err
	}
	return origin + "/confirm-address?token=" + token, hours, nil
}

// otherEmailSpec words the confirmation: a link, or a code.
func otherEmailSpec(t map[string]string, app, link, code string, hours int) mail.Spec {
	spec := mail.Spec{
		Subject:   fmt.Sprintf(t["mailOtherEmailSubject"], app),
		Preheader: t["mailEmailChangeCta"],
		Heading:   t["mailEmailChangeCta"],
		Outro:     []string{t["mailOtherEmailOutro"]},
	}
	if code != "" {
		spec.Intro = []string{fmt.Sprintf(t["mailOtherEmailCodeIntro"], app)}
		spec.Code = code
		spec.CodeNote = fmt.Sprintf(t["mailOtpNote"], minutesLabel(t, signinCodeTTL))
		return spec
	}
	spec.Intro = []string{fmt.Sprintf(t["mailOtherEmailIntro"], app), linkValidity(t, hours)}
	spec.Button = &mail.Button{Label: t["mailEmailChangeCta"], URL: link}
	return spec
}

// OtherEmailMail is the confirmation an administrator's addition sends to the
// address typed (AUTH-26): a link to the page where the person, signed in to
// their account, confirms it is theirs. The link's token is stored here, the
// caller sends the message. The language is the account's own, else the one
// the administrator's browser asks for, else English.
func OtherEmailMail(ctx context.Context, st *store.Store, u store.User, email, origin, acceptLanguage string) (mail.Message, error) {
	link, hours, err := otherEmailLink(ctx, st, u.ID, email, origin)
	if err != nil {
		return mail.Message{}, err
	}
	locale := u.Locale
	if locale == "" {
		locale = matchAcceptLanguage(acceptLanguage, catalogueLanguages())
	}
	spec := otherEmailSpec(messagesFor(locale), sampleAppName(ctx, st), link, "", hours)
	return mail.Compose(email, sampleBrand(ctx, st), samplePalette(ctx, st), spec), nil
}

// tellEmails mails the account's own address that its addresses moved. Best
// effort: what was asked is held by the confirmation, or already done.
func (h *Handler) tellEmails(ctx context.Context, u store.User, introKey, email string) {
	if u.Email == "" || !h.mailRelayed(ctx) {
		return
	}
	t := messagesFor(u.Locale)
	_, brand, _ := h.chrome()
	subject := fmt.Sprintf(t["mailEmailsChangedSubject"], brand.AppName)
	if err := h.sendMail(ctx, h.buildMail(ctx, u.Email, mail.Spec{
		Subject: subject, Preheader: subject, Heading: subject,
		Intro: []string{fmt.Sprintf(t[introKey], brand.AppName, email)},
		Outro: []string{t["mailEmailChangingOutro"]},
	})); err != nil {
		slog.Warn("account not told of its addresses", "user", u.Username, "err", err)
	}
}

func (h *Handler) renderOtherEmailCode(w http.ResponseWriter, r *http.Request, sentTo, errMsg string, status int) {
	data := codeData{flowChrome: h.flowData(r, "titleProfile"), Error: errMsg, SentTo: sentTo}
	data.Hint = fmt.Sprintf(data.T["otherEmailCodeHint"], minutesLabel(data.T, signinCodeTTL))
	writeFlow(w, otherEmailCodePage, data, status)
}

// doOtherEmailCode takes the code mailed to the address: typed in the
// browser, and the session, that asked.
func (h *Handler) doOtherEmailCode(w http.ResponseWriter, r *http.Request) {
	sess, ok := h.profileSession(w, r)
	if !ok {
		return
	}
	sentTo := strings.TrimSpace(r.PostFormValue("email"))
	userID, email, out := h.takeMailCode(w, r, otherEmailCodePurpose)
	switch {
	case out == codeNoBinding:
		http.Redirect(w, r, "/profile", http.StatusSeeOther)
		return
	case out == codeTooMany:
		h.renderOtherEmailCode(w, r, sentTo, h.tr(r, "errTooManyAttempts"), http.StatusTooManyRequests)
		return
	case out == codeWrong || userID != sess.UserID || email == "":
		h.renderOtherEmailCode(w, r, sentTo, h.tr(r, "errSigninCode"), http.StatusUnauthorized)
		return
	}
	h.applyOtherEmail(w, r, sess.UserID, email)
}

// doConfirmAddress makes the addition when the link comes back - opened
// signed in to the account it names. Somebody not signed in signs in first
// and comes back here; somebody signed in to another account is told the link
// is not theirs, and the token is left for its owner.
func (h *Handler) doConfirmAddress(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	if token == "" {
		http.NotFound(w, r)
		return
	}
	dead := func() {
		h.renderLinkDead(w, r, "titleProfile", "errOtherEmailExpired", "/profile", "backToProfile", http.StatusUnprocessableEntity)
	}
	now := time.Now().Unix()
	owner, email, err := h.st.PeekEmailTokenPayload(r.Context(), hashTrust(token), otherEmailPurpose, now)
	if err != nil || email == "" {
		dead()
		return
	}
	sess, err := h.browserSession(r)
	if err != nil || sess.Pending != "" {
		http.Redirect(w, r, "/login?next="+url.QueryEscape("/confirm-address?token="+token), http.StatusSeeOther)
		return
	}
	if sess.UserID != owner {
		dead()
		return
	}
	if _, _, err := h.st.TakeEmailTokenPayload(r.Context(), hashTrust(token), otherEmailPurpose, now); err != nil {
		dead()
		return
	}
	h.applyOtherEmail(w, r, owner, email)
}

// applyOtherEmail records the address once proved. It is checked again, since
// somebody may have taken it while the message sat in an inbox.
func (h *Handler) applyOtherEmail(w http.ResponseWriter, r *http.Request, userID, email string) {
	// Taken back from the profile, or off the account, since the message left.
	if !h.awaitsProof(r.Context(), userID, email) {
		h.renderLinkDead(w, r, "titleProfile", "errOtherEmailExpired", "/profile", "backToProfile", http.StatusUnprocessableEntity)
		return
	}
	err := h.st.ConfirmUserEmail(r.Context(), userID, email)
	switch {
	case errors.Is(err, store.ErrEmailTaken):
		h.renderLinkDead(w, r, "titleProfile", "errEmailTaken", "/profile", "backToProfile", http.StatusConflict)
		return
	case err != nil:
		slog.Warn("address not added", "user", userID, "err", err)
		h.renderLinkDead(w, r, "titleProfile", "errOtherEmailExpired", "/profile", "backToProfile", http.StatusUnprocessableEntity)
		return
	}
	h.securityOf(r, secEmailAdd, userID, email)
	http.Redirect(w, r, "/profile?email=confirmed", http.StatusSeeOther)
}

// doProfileEmailRemove takes an address off the account, and tells its own.
func (h *Handler) doProfileEmailRemove(w http.ResponseWriter, r *http.Request) {
	sess, ok := h.profileSession(w, r)
	if !ok {
		return
	}
	if !h.currentPasswordGiven(w, r, sess) {
		return
	}
	email := strings.ToLower(strings.TrimSpace(r.PostFormValue("email")))
	removed, err := h.st.RemoveUserEmail(r.Context(), sess.UserID, email)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	// An addition asked for and not proved is forgotten with it: nothing was
	// held, so nothing is told.
	if _, err := h.st.DropUserEmailAsk(r.Context(), sess.UserID, email); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if removed {
		h.securityOf(r, secEmailRemove, sess.UserID, email)
		if u, err := h.st.GetUserByID(r.Context(), sess.UserID); err == nil {
			h.tellEmails(r.Context(), u, "mailEmailRemovedIntro", email)
		}
	}
	http.Redirect(w, r, "/profile", http.StatusSeeOther)
}
