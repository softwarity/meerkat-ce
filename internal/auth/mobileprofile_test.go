package auth

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/softwarity/meerkat/internal/store"
)

// The profile links the companion app's page only when the Enterprise code
// says it is offered: never in the community image, which registers nothing.
// A pairing is made in a tenant: a session in none is offered nothing.
func TestTheProfileOffersTheMobilePageOnlyWhenItExists(t *testing.T) {
	mux, st := setupWithStore(t)
	ctx := context.Background()
	if err := st.SaveTenant(ctx, store.Tenant{ID: "t1", Name: "acme", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	signIn := func() *http.Cookie {
		t.Helper()
		sc := sessionCookieOf(postLogin(t, mux, url.Values{"username": {"admin"}, "password": {"s3cret"}}))
		if sc == nil {
			t.Fatal("no session cookie")
		}
		return sc
	}
	outside := signIn()
	was := mobileProfile
	t.Cleanup(func() { mobileProfile = was })
	RegisterMobileProfile(func(context.Context) bool { return true })
	if page := bodyString(do(t, mux, "GET", "/profile", nil, outside)); strings.Contains(page, `href="/profile/mobile"`) {
		t.Fatal("a session in no tenant: no link")
	}
	if err := st.SaveMembership(ctx, store.Membership{UserID: "u1", TenantID: "t1", Type: "USER", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	sc := signIn()

	mobileProfile = nil
	if page := bodyString(do(t, mux, "GET", "/profile", nil, sc)); strings.Contains(page, `href="/profile/mobile"`) {
		t.Fatal("no Enterprise code registered: the profile must not link the Mobile app page")
	}
	RegisterMobileProfile(func(context.Context) bool { return false })
	if page := bodyString(do(t, mux, "GET", "/profile", nil, sc)); strings.Contains(page, `href="/profile/mobile"`) {
		t.Fatal("the mobile app off: no link")
	}
	RegisterMobileProfile(func(context.Context) bool { return true })
	if page := bodyString(do(t, mux, "GET", "/profile", nil, sc)); !strings.Contains(page, `href="/profile/mobile"`) {
		t.Fatal("the mobile app on: the profile links its page")
	}
	// Made a member since, the same session is in its tenant now.
	if page := bodyString(do(t, mux, "GET", "/profile", nil, outside)); !strings.Contains(page, `href="/profile/mobile"`) {
		t.Fatal("a member now: the link")
	}
}
