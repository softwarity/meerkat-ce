package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/softwarity/meerkat/internal/idp"
	"github.com/softwarity/meerkat/internal/mail"
	"github.com/softwarity/meerkat/internal/mfa"
	"github.com/softwarity/meerkat/internal/session"
	"github.com/softwarity/meerkat/internal/store"
	"github.com/softwarity/meerkat/internal/store/dbtest"
)

// linkFixture: the root account (admin@example.com), an authority exempt from
// Meerkat's second factor, and a relay when relay says so.
func linkFixture(t *testing.T, relay bool) (*Handler, *http.ServeMux, *store.Store, *[]mail.Message) {
	t.Helper()
	st, err := store.OpenAt(t.TempDir(), dbtest.URL(t))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	if err := st.CreateUser(ctx, store.User{
		ID: "u1", Username: "admin", PasswordHash: "x", Email: "admin@example.com", Root: true, Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveAuthProvider(ctx, store.AuthProvider{
		ID: "acme", Kind: store.ProviderOIDC, Name: "Acme SSO", Enabled: true, MFAExempt: true,
		AutoCreate: store.PolicyYes, Config: map[string]any{"issuer": "https://issuer.test", "clientId": "meerkat"},
	}); err != nil {
		t.Fatal(err)
	}
	var sent []mail.Message
	h := New(st, session.NewManager(st))
	if relay {
		if err := st.SetSetting(ctx, store.SettingSMTP, mail.Config{Host: "smtp.example.com", Port: 587, From: "gw@example.com"}); err != nil {
			t.Fatal(err)
		}
		h.Mailer = func(_ context.Context, m mail.Message) error { sent = append(sent, m); return nil }
	}
	mux := http.NewServeMux()
	h.Register(mux)
	return h, mux, st, &sent
}

// arrive is a sign-in through the authority whose verified address is the
// root's.
func arrive(t *testing.T, h *Handler) *httptest.ResponseRecorder {
	t.Helper()
	p, err := h.st.GetAuthProvider(context.Background(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.completeExternal(rec, httptest.NewRequest("GET", "/login/acme/callback", nil), p, idp.Identity{
		Subject: "sub-root", Username: "someone", Email: "Admin@Example.com", EmailVerified: true,
	}, "/app")
	return rec
}

func linked(st *store.Store) bool {
	u, err := st.UserByIdentity(context.Background(), "acme", "sub-root")
	return err == nil && u.ID == "u1"
}

// Without a relay nothing can prove the address: nothing is joined, no
// session is opened, and the page says how to connect from the profile.
func TestALinkWithoutARelayIsRefused(t *testing.T) {
	h, _, st, _ := linkFixture(t, false)
	rec := arrive(t, h)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "Acme SSO") ||
		!strings.Contains(rec.Body.String(), "admin@example.com") {
		t.Fatalf("no relay: %d\n%.600s", rec.Code, rec.Body.String())
	}
	if linked(st) {
		t.Fatal("an address was joined with no way to prove it")
	}
	if sessionCookieOf(rec) != nil {
		t.Fatal("a session was opened for an unproved link")
	}
}

// With a relay, the account proves its address with a mailed code; with no
// second factor of its own, that is enough: joined, and signed in.
func TestALinkIsJoinedOnceTheAddressIsProved(t *testing.T) {
	h, mux, st, sent := linkFixture(t, true)
	rec := arrive(t, h)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `action="/link-account"`) {
		t.Fatalf("with a relay: %d\n%.600s", rec.Code, rec.Body.String())
	}
	if linked(st) || sessionCookieOf(rec) != nil {
		t.Fatal("joined, or signed in, before the code")
	}
	if len(*sent) != 1 || strings.Join((*sent)[0].To, ",") != "admin@example.com" {
		t.Fatalf("the code must go to the LOCAL account's address: %+v", *sent)
	}
	binding := cookieNamed(rec, mailCodeCookie)
	if binding == nil {
		t.Fatal("the code is bound to no browser")
	}
	code := digitsOf(t, (*sent)[0].Text)
	if bad := do(t, mux, "POST", "/link-account", url.Values{"code": {"000000"}}, binding); bad.Code != http.StatusUnauthorized || linked(st) {
		t.Fatalf("a wrong code: %d, linked %v", bad.Code, linked(st))
	}
	// Another browser, the right code: nothing.
	if other := do(t, mux, "POST", "/link-account", url.Values{"code": {code}}, nil); other.Code != http.StatusSeeOther ||
		other.Header().Get("Location") != "/login" || linked(st) {
		t.Fatalf("a code from another browser: %d %q", other.Code, other.Header().Get("Location"))
	}
	ok := do(t, mux, "POST", "/link-account", url.Values{"code": {code}}, binding)
	if ok.Code != http.StatusSeeOther || !linked(st) || sessionCookieOf(ok) == nil {
		t.Fatalf("the right code: %d %q, linked %v", ok.Code, ok.Header().Get("Location"), linked(st))
	}
	// The account's own address is told a sign-in was joined to it.
	if len(*sent) != 2 || strings.Join((*sent)[1].To, ",") != "admin@example.com" || !strings.Contains(strings.ToLower((*sent)[1].Text), "admin@example.com") {
		t.Fatalf("the account was not told of the join: %+v", *sent)
	}
	// Next time, the link is the stable answer: no code, and nothing to tell.
	if again := arrive(t, h); again.Code != http.StatusSeeOther || len(*sent) != 2 {
		t.Fatalf("the second sign-in through the joined authority: %d, %d mails", again.Code, len(*sent))
	}
}

// An account with a second factor gives it as well, even when the authority
// is exempt from Meerkat's: the identity is joined only then.
func TestALinkAsksTheAccountsSecondFactor(t *testing.T) {
	h, mux, st, sent := linkFixture(t, true)
	secret, err := mfa.NewSecret()
	if err != nil {
		t.Fatal(err)
	}
	if err := st.EnableUserTOTP(context.Background(), "u1", secret, nil); err != nil {
		t.Fatal(err)
	}
	rec := arrive(t, h)
	binding := cookieNamed(rec, mailCodeCookie)
	ok := do(t, mux, "POST", "/link-account", url.Values{"code": {digitsOf(t, (*sent)[0].Text)}}, binding)
	if ok.Code != http.StatusSeeOther || ok.Header().Get("Location") != "/"+stepVerify {
		t.Fatalf("the right code with a factor owed: %d %q", ok.Code, ok.Header().Get("Location"))
	}
	if linked(st) {
		t.Fatal("joined before the second factor")
	}
	half := sessionCookieOf(ok)
	if half == nil {
		t.Fatal("no half sign-in to carry the step")
	}
	// The half sign-in reaches nothing but its step.
	if code := do(t, mux, "GET", "/profile", nil, half).Code; code != http.StatusSeeOther {
		t.Fatalf("the profile answered %d to a half sign-in", code)
	}
	page := bodyString(do(t, mux, "GET", "/"+stepVerify, nil, half))
	if !strings.Contains(page, `name="code"`) || !strings.Contains(page, "Acme SSO") {
		t.Fatalf("the step does not ask for the code:\n%.800s", page)
	}
	if strings.Contains(page, `value="password"`) || strings.Contains(page, "mail-send") {
		t.Fatal("the step offers what is not a second factor")
	}
	if bad := do(t, mux, "POST", "/"+stepVerify, url.Values{"way": {"totp"}, "code": {"000000"}}, half); bad.Code != http.StatusUnprocessableEntity || linked(st) {
		t.Fatalf("a wrong code: %d, linked %v", bad.Code, linked(st))
	}
	code, _ := mfa.Code(secret, time.Now())
	done := do(t, mux, "POST", "/"+stepVerify, url.Values{"way": {"totp"}, "code": {code}}, half)
	if done.Code != http.StatusSeeOther || !linked(st) {
		t.Fatalf("the factor given: %d %q, linked %v", done.Code, done.Header().Get("Location"), linked(st))
	}
	if code := do(t, mux, "GET", "/profile", nil, half).Code; code != http.StatusOK {
		t.Fatalf("signed in after the factor: /profile answered %d", code)
	}
}
