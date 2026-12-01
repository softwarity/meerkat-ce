package auth

import (
	"testing"

	"github.com/softwarity/meerkat/internal/session"
)

// Every cookie the sign-in flows set is in the gateway's list of its own,
// the list that keeps them from the applications behind it. A cookie added
// here and not there would reach every upstream.
func TestEverySignInCookieIsKeptFromApplications(t *testing.T) {
	for _, name := range []string{
		signinCookie, authStateCookie, mailCodeCookie, passkeyCookie,
		trustCookieName(), browserCookieName(),
	} {
		if !session.IsGatewayCookie(name) {
			t.Errorf("%s would reach the applications: add it to session's list", name)
		}
	}
	// The visitor's preferences are not credentials, and stay readable.
	for _, name := range []string{langCookie, schemeCookie} {
		if session.IsGatewayCookie(name) {
			t.Errorf("%s is a preference, not Meerkat's credential", name)
		}
	}
}
