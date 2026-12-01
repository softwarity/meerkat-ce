package auth

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/softwarity/meerkat/internal/store"
)

// A mailed code replaces the LOCAL password: with the local authority
// disabled, the door is closed entirely, link and endpoints alike.
func TestEmailSigninClosesWithTheLocalAuthority(t *testing.T) {
	mux, st, sent := otpSetup(t)
	signinOn(t, st)
	local, err := st.GetAuthProvider(context.Background(), store.LocalProviderID)
	if err != nil {
		t.Fatal(err)
	}
	local.Enabled = false
	if err := st.SaveAuthProvider(context.Background(), local); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(bodyString(do(t, mux, "GET", "/login", nil, nil)), "/login/code") {
		t.Fatal("the mailed-code link showed with the local authority disabled")
	}
	for _, c := range [][2]string{{"GET", "/login/code"}, {"POST", "/login/code"}, {"POST", "/login/code/verify"}} {
		if rec := do(t, mux, c[0], c[1], url.Values{"email": {"admin@example.com"}}, nil); rec.Code != http.StatusNotFound {
			t.Fatalf("%s %s answered %d with the local authority disabled, want 404", c[0], c[1], rec.Code)
		}
	}
	if len(*sent) != 0 {
		t.Fatal("a code was mailed with the local authority disabled")
	}
}

// An account that exists only through an external authority (no password,
// an authority linked) gets no code, and the page says exactly what it says
// for an unknown address. A local account without a password (passkeys only)
// still gets one.
func TestEmailSigninRefusesAnExternalOnlyAccount(t *testing.T) {
	mux, st, sent := otpSetup(t)
	signinOn(t, st)
	ctx := context.Background()
	if err := st.SaveAuthProvider(ctx, store.AuthProvider{ID: "acme", Kind: store.ProviderOIDC, Name: "Acme SSO",
		Enabled: true, Config: map[string]any{"issuer": "https://issuer.test", "clientId": "meerkat"}}); err != nil {
		t.Fatal(err)
	}
	for _, u := range []store.User{
		{ID: "ext", Username: "ext", Email: "ext@example.com", Enabled: true},
		{ID: "keys", Username: "keys", Email: "keys@example.com", Enabled: true},
	} {
		if err := st.CreateUser(ctx, u); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.LinkIdentity(ctx, "acme", "sub-ext", "ext", nil); err != nil {
		t.Fatal(err)
	}
	external := do(t, mux, "POST", "/login/code", url.Values{"email": {"ext@example.com"}}, nil)
	unknown := do(t, mux, "POST", "/login/code", url.Values{"email": {"nobody@example.com"}}, nil)
	same := func(body, email string) string { return strings.ReplaceAll(body, email, "ADDRESS") }
	if external.Code != unknown.Code || same(bodyString(external), "ext@example.com") != same(bodyString(unknown), "nobody@example.com") {
		t.Fatal("the answer for an external-only account differs from an unknown address")
	}
	if len(*sent) != 0 {
		t.Fatalf("an external-only account was mailed a code")
	}
	askCode(t, mux, "keys@example.com")
	if len(*sent) != 1 {
		t.Fatal("a local account without a password got no code")
	}
}
