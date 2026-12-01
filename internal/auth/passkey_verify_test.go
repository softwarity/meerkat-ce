package auth

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/softwarity/meerkat/internal/store"
)

// A passkey stands for both factors only if its authenticator checked who
// holds it. Registration asks for that, and an authenticator that answers
// without it is refused with a sentence the person can act on.
func TestAPasskeyMustVerifyItsUser(t *testing.T) {
	mux, _, st := setupAll(t)
	sc := sessionCookieOf(postLogin(t, mux, url.Values{"username": {"admin"}, "password": {"s3cret"}}))
	key := newSoftKey(t)

	id, challenge, opts := ceremonyStart(t, mux, "/profile/passkeys/register/start", sc)
	if sel, _ := opts["authenticatorSelection"].(map[string]any); sel["userVerification"] != "required" {
		t.Fatalf("registration does not require user verification: %v", opts["authenticatorSelection"])
	}
	rec := ceremonyFinish(t, mux, "/profile/passkeys/register/finish?challenge="+id, key.register(t, challenge, false, 0), sc)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "PIN") {
		t.Fatalf("an unverifying authenticator: %d %s", rec.Code, rec.Body.String())
	}
	if keys, _ := st.ListPasskeys(context.Background(), "u1"); len(keys) > 0 {
		t.Fatal("a passkey that cannot verify its user was stored")
	}

	id, challenge, _ = ceremonyStart(t, mux, "/profile/passkeys/register/start", sc)
	if rec := ceremonyFinish(t, mux, "/profile/passkeys/register/finish?challenge="+id, key.register(t, challenge, true, 0), sc); rec.Code != http.StatusNoContent {
		t.Fatalf("a verifying authenticator: %d %s", rec.Code, rec.Body.String())
	}
	_, _, login := ceremonyStart(t, mux, "/login/passkey/start", nil)
	if login["userVerification"] != "required" {
		t.Fatalf("the sign-in does not require user verification: %v", login["userVerification"])
	}
}

// A signature counter that goes backwards says two copies of the key exist:
// the sign-in is refused and the trail says so. The genuine key, counting
// on, still signs in.
func TestAClonedPasskeyIsRefused(t *testing.T) {
	mux, _, st := setupAll(t)
	ctx := context.Background()
	sc := sessionCookieOf(postLogin(t, mux, url.Values{"username": {"admin"}, "password": {"s3cret"}}))
	key := newSoftKey(t)
	id, challenge, _ := ceremonyStart(t, mux, "/profile/passkeys/register/start", sc)
	if rec := ceremonyFinish(t, mux, "/profile/passkeys/register/finish?challenge="+id, key.register(t, challenge, true, 5), sc); rec.Code != http.StatusNoContent {
		t.Fatalf("register: %d %s", rec.Code, rec.Body.String())
	}
	signIn := func(counter uint32) int {
		id, challenge, _ := ceremonyStart(t, mux, "/login/passkey/start", nil)
		return ceremonyFinish(t, mux, "/login/passkey/finish?challenge="+id, key.assert(t, challenge, "u1", counter), nil).Code
	}
	if code := signIn(7); code != http.StatusSeeOther {
		t.Fatalf("the genuine key, counting on: %d", code)
	}
	if code := signIn(3); code != http.StatusUnauthorized {
		t.Fatalf("a counter gone backwards: %d, want 401", code)
	}
	evs, err := st.ListAuditEvents(ctx, store.AuditFilter{Kind: store.AuditKindSecurity})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range evs {
		found = found || e.Action == secPasskeyClone
	}
	if !found {
		t.Fatal("the refused copy left no line in the security trail")
	}
	if code := signIn(8); code != http.StatusSeeOther {
		t.Fatalf("the genuine key after the copy was refused: %d", code)
	}
}
