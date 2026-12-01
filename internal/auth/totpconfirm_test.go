package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/softwarity/meerkat/internal/mfa"
)

// A code is good for its whole window, so whoever saw it typed could sign in
// with it until the window closed. Each step is accepted once.
func TestATOTPCodeOpensOneSignIn(t *testing.T) {
	mux, _, st := mfaSetup(t)
	secret, _ := enrol(t, st)
	code, _ := mfa.Code(secret, time.Now())
	signIn := func() int {
		rec := postLogin(t, mux, url.Values{"username": {"admin"}, "password": {"s3cret"}, "next": {"/app"}})
		return do(t, mux, "POST", "/totp", url.Values{"code": {code}}, rec.Result().Cookies()[0]).Code
	}
	if got := signIn(); got != http.StatusSeeOther {
		t.Fatalf("first use of the code: %d, want 303", got)
	}
	if got := signIn(); got != http.StatusUnprocessableEntity {
		t.Fatalf("the same code again: %d, want 422", got)
	}
}

// Replacing an enrolled authenticator takes the current factor. "renew" asked
// for it, "confirm" did not: a session that never proved the factor could
// post confirm, read the owner's half-enrolled secret on the refusal page,
// then confirm it from its own phone.
func TestConfirmingANewAuthenticatorTakesTheSessionThatProvedTheFactor(t *testing.T) {
	mux, sm, st := mfaSetup(t)
	ctx := context.Background()
	oldSecret, backup := enrol(t, st)
	issue := func() *http.Cookie {
		rec := httptest.NewRecorder()
		if _, err := sm.Issue(ctx, rec, httptest.NewRequest("POST", "/login", nil), "u1"); err != nil {
			t.Fatal(err)
		}
		return rec.Result().Cookies()[0]
	}
	owner, intruder := issue(), issue()

	// The owner starts a replacement, proving the factor with a backup code.
	if rec := do(t, mux, "POST", "/profile/mfa", url.Values{"step": {"renew"}, "code": {backup}}, owner); rec.Code != http.StatusOK {
		t.Fatalf("renew: code=%d", rec.Code)
	}
	pending, _ := st.GetUserTOTP(ctx, "u1")
	if pending.Pending == "" {
		t.Fatal("renew left no pending secret")
	}

	// The intruder's wrong code must not print it.
	bad := do(t, mux, "POST", "/profile/mfa", url.Values{"step": {"confirm"}, "code": {"000000"}}, intruder)
	if strings.Contains(bodyString(bad), pending.Pending) {
		t.Fatal("the pending secret was shown to a session that did not start it")
	}
	// Nor may a right one replace the factor.
	code, _ := mfa.Code(pending.Pending, time.Now())
	if rec := do(t, mux, "POST", "/profile/mfa", url.Values{"step": {"confirm"}, "code": {code}}, intruder); rec.Code != http.StatusSeeOther {
		t.Fatalf("intruder confirm: code=%d, want a redirect", rec.Code)
	}
	if s, _ := st.GetUserTOTP(ctx, "u1"); s.Secret != oldSecret {
		t.Fatal("a session that never proved the factor replaced it")
	}

	// The owner's session confirms it.
	if rec := do(t, mux, "POST", "/profile/mfa", url.Values{"step": {"confirm"}, "code": {code}}, owner); rec.Code != http.StatusOK {
		t.Fatalf("owner confirm: code=%d", rec.Code)
	}
	if s, _ := st.GetUserTOTP(ctx, "u1"); s.Secret != pending.Pending {
		t.Fatal("the owner's confirmation did not replace the factor")
	}
}
