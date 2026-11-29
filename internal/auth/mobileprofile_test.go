package auth

import (
	"context"
	"net/url"
	"strings"
	"testing"
)

// The profile links the companion app's page only when the Enterprise code
// says it is offered: never in the community image, which registers nothing.
func TestTheProfileOffersTheMobilePageOnlyWhenItExists(t *testing.T) {
	mux, _ := setupWithStore(t)
	sc := sessionCookieOf(postLogin(t, mux, url.Values{"username": {"admin"}, "password": {"s3cret"}}))
	if sc == nil {
		t.Fatal("no session cookie")
	}
	was := mobileProfile
	t.Cleanup(func() { mobileProfile = was })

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
}
