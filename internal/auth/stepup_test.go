package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"github.com/softwarity/meerkat/internal/mail"
	"github.com/softwarity/meerkat/internal/session"
	"github.com/softwarity/meerkat/internal/store"
	"github.com/softwarity/meerkat/internal/store/dbtest"
)

// stepUpFixture: an account with a password and an address, a relay, and the
// handler itself for the questions other packages ask it.
func stepUpFixture(t *testing.T) (*Handler, *http.ServeMux, *store.Store, *[]mail.Message) {
	t.Helper()
	st, err := store.OpenAt(t.TempDir(), dbtest.URL(t))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	hash, _ := bcrypt.GenerateFromPassword([]byte("s3cret"), bcrypt.MinCost)
	if err := st.CreateUser(ctx, store.User{ID: "u1", Username: "admin", PasswordHash: string(hash),
		Email: "admin@example.com", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSetting(ctx, store.SettingSMTP, mail.Config{Host: "smtp.example.com", Port: 587, From: "gw@example.com"}); err != nil {
		t.Fatal(err)
	}
	h := New(st, session.NewManager(st))
	var sent []mail.Message
	h.Mailer = func(_ context.Context, m mail.Message) error { sent = append(sent, m); return nil }
	mux := http.NewServeMux()
	h.Register(mux)
	return h, mux, st, &sent
}

func withCookie(path string, c *http.Cookie) *http.Request {
	r := httptest.NewRequest("GET", path, nil)
	if c != nil {
		r.AddCookie(c)
	}
	return r
}

// The pairing's proof by mailed code: asked for, given, then held fresh for
// the session until it is spent, once.
func TestAStepUpByMailedCode(t *testing.T) {
	h, mux, _, sent := stepUpFixture(t)
	sc := sessionCookieOf(postLogin(t, mux, url.Values{"username": {"admin"}, "password": {"s3cret"}}))
	if proved, possible := h.StepUpProved(withCookie("/", sc), StepUpPair); proved || !possible {
		t.Fatalf("before: proved %v possible %v", proved, possible)
	}
	page := do(t, mux, "GET", StepUpPath(StepUpPair, "/m/profile"), nil, sc)
	body := bodyString(page)
	if page.Code != http.StatusOK || !strings.Contains(body, `value="mail-send"`) || !strings.Contains(body, "way=password") {
		t.Fatalf("the ways: %d\n%.800s", page.Code, body)
	}
	if rec := do(t, mux, "POST", "/"+stepVerify, url.Values{"way": {"mail-send"}}, sc); rec.Code != http.StatusOK ||
		!strings.Contains(bodyString(rec), "admin@example.com") {
		t.Fatalf("asking for the code: %d", rec.Code)
	}
	if len(*sent) != 1 {
		t.Fatalf("want one mail, got %d", len(*sent))
	}
	code := digitsOf(t, (*sent)[0].Text)
	// The code is for THIS session: another one of the same account, asking
	// for its own proof, cannot use it.
	other := sessionCookieOf(postLogin(t, mux, url.Values{"username": {"admin"}, "password": {"s3cret"}}))
	do(t, mux, "GET", StepUpPath(StepUpPair, "/m/profile"), nil, other)
	if rec := do(t, mux, "POST", "/"+stepVerify, url.Values{"way": {"mail"}, "code": {code}}, other); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("a code mailed for another session: %d", rec.Code)
	}
	if rec := do(t, mux, "POST", "/"+stepVerify, url.Values{"way": {"mail"}, "code": {"000000"}}, sc); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("a wrong code: %d", rec.Code)
	}
	done := do(t, mux, "POST", "/"+stepVerify, url.Values{"way": {"mail"}, "code": {code}}, sc)
	if done.Code != http.StatusSeeOther || done.Header().Get("Location") != "/m/profile" {
		t.Fatalf("the right code: %d %q", done.Code, done.Header().Get("Location"))
	}
	if proved, _ := h.StepUpProved(withCookie("/", sc), StepUpPair); !proved {
		t.Fatal("the proof is not held")
	}
	if proved, _ := h.StepUpProved(withCookie("/", other), StepUpPair); proved {
		t.Fatal("the proof of one session counts for another")
	}
	if !h.SpendStepUp(withCookie("/", sc), StepUpPair) {
		t.Fatal("the proof could not be spent")
	}
	if h.SpendStepUp(withCookie("/", sc), StepUpPair) {
		t.Fatal("a proof was spent twice")
	}
}

// A passkey of the account proves it too, verifying its user.
func TestAStepUpByPasskey(t *testing.T) {
	h, mux, _, _ := stepUpFixture(t)
	sc := sessionCookieOf(postLogin(t, mux, url.Values{"username": {"admin"}, "password": {"s3cret"}}))
	key := newSoftKey(t)
	id, challenge, _ := ceremonyStart(t, mux, "/profile/passkeys/register/start", sc)
	if rec := ceremonyFinish(t, mux, "/profile/passkeys/register/finish?challenge="+id, key.register(t, challenge, true, 1), sc); rec.Code != http.StatusNoContent {
		t.Fatalf("register: %d %s", rec.Code, rec.Body.String())
	}
	do(t, mux, "GET", StepUpPath(StepUpPair, "/m/profile"), nil, sc)
	id, challenge, opts := ceremonyStart(t, mux, "/"+stepVerify+"/passkey/start", sc)
	if opts["userVerification"] != "required" {
		t.Fatalf("the step-up does not require user verification: %v", opts["userVerification"])
	}
	rec := ceremonyFinish(t, mux, "/"+stepVerify+"/passkey/finish?challenge="+id, key.assert(t, challenge, "u1", 2), sc)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/m/profile" {
		t.Fatalf("the passkey: %d %q %s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
	}
	if proved, _ := h.StepUpProved(withCookie("/", sc), StepUpPair); !proved {
		t.Fatal("the passkey proved nothing")
	}
}

// An account with nothing to prove itself with is told so, and cannot get a
// proof by any door.
func TestAStepUpWithNoWay(t *testing.T) {
	h, mux, st, _ := stepUpFixture(t)
	ctx := context.Background()
	if err := st.CreateUser(ctx, store.User{ID: "u2", Username: "bare", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	if _, err := h.sm.Issue(ctx, rec, httptest.NewRequest("POST", "/login", nil), "u2"); err != nil {
		t.Fatal(err)
	}
	sc := sessionCookieOf(rec)
	if _, possible := h.StepUpProved(withCookie("/", sc), StepUpPair); possible {
		t.Fatal("an account with no way is said to have one")
	}
	page := bodyString(do(t, mux, "GET", StepUpPath(StepUpPair, "/m/profile"), nil, sc))
	if !strings.Contains(page, "no way to prove") {
		t.Fatalf("the page does not say so:\n%.800s", page)
	}
	for _, way := range []string{"password", "mail-send", "totp", "phone"} {
		if rec := do(t, mux, "POST", "/"+stepVerify, url.Values{"way": {way}, "password": {""}}, sc); rec.Code == http.StatusSeeOther {
			t.Fatalf("way %s proved an account that has none", way)
		}
	}
	if proved, _ := h.StepUpProved(withCookie("/", sc), StepUpPair); proved {
		t.Fatal("proved with no way")
	}
}

// Back is a path of this gateway, never another site.
func TestAStepUpGoesBackHomeOnly(t *testing.T) {
	_, mux, _, _ := stepUpFixture(t)
	sc := sessionCookieOf(postLogin(t, mux, url.Values{"username": {"admin"}, "password": {"s3cret"}}))
	do(t, mux, "GET", StepUpPath(StepUpPair, "https://evil.example/x"), nil, sc)
	done := do(t, mux, "POST", "/"+stepVerify, url.Values{"way": {"password"}, "password": {"s3cret"}}, sc)
	if loc := done.Header().Get("Location"); done.Code != http.StatusSeeOther || strings.Contains(loc, "evil") {
		t.Fatalf("went back to %q (%d)", loc, done.Code)
	}
}
