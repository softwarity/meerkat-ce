package session

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// withSuffix runs a test as an installation with that cookie suffix, and puts
// the bare names back afterwards (the names are package state).
func withSuffix(t *testing.T, suffix string) {
	t.Helper()
	SetCookieSuffix(suffix)
	t.Cleanup(func() { SetCookieSuffix("") })
}

func TestMeerkatsCookiesAreKnownOnEitherScheme(t *testing.T) {
	withSuffix(t, "inst1")
	for _, name := range []string{
		"MEERKAT_SESSION_inst1", "MEERKAT_ADMIN_SESSION_inst1",
		"MEERKAT_UNTIL_inst1", "MEERKAT_ADMIN_UNTIL_inst1",
		"MEERKAT_TRUST_inst1", "MEERKAT_BROWSER_inst1",
		"MEERKAT_UISIM_0123456789ab_inst1", "MEERKAT_UISIM_0123456789ab",
		"MEERKAT_SIGNIN", "MEERKAT_AUTH", "MEERKAT_MAILCODE", "MEERKAT_PASSKEY",
		"meerkat_maintenance_bypass",
		// The bare names an older version set are this gateway's too.
		"MEERKAT_SESSION", "MEERKAT_TRUST",
	} {
		if !IsGatewayCookie(name) {
			t.Errorf("%s: not recognised as Meerkat's", name)
		}
		if !IsGatewayCookie(SecurePrefix + name) {
			t.Errorf("%s%s: not recognised as Meerkat's", SecurePrefix, name)
		}
	}
	for _, name := range []string{
		// The visitor's preferences are theirs, and the application's.
		"MEERKAT_LANG", "MEERKAT_SCHEME",
		// Another installation behind a route keeps its own session.
		"MEERKAT_SESSION_other", "MEERKAT_UISIM_0123456789ab_other",
		// The application's own cookies.
		"JSESSIONID", "session", "__Host-csrf", "MEERKAT", "meerkat",
	} {
		if IsGatewayCookie(name) {
			t.Errorf("%s: taken for Meerkat's", name)
		}
	}
}

func TestStrippingKeepsTheApplicationsCookiesAsWritten(t *testing.T) {
	withSuffix(t, "inst1")
	h := http.Header{}
	h.Add("Cookie", `JSESSIONID=abc; __Host-MEERKAT_SESSION_inst1=s1; odd="a b"; MEERKAT_LANG=fr`)
	h.Add("Cookie", "MEERKAT_SIGNIN=x; meerkat_maintenance_bypass=y; theme=dark")
	if !HasGatewayCookie(h) {
		t.Fatal("the session cookie went unseen")
	}
	StripGatewayCookies(h)
	if got, want := h.Values("Cookie"), []string{`JSESSIONID=abc; odd="a b"; MEERKAT_LANG=fr; theme=dark`}; len(got) != 1 || got[0] != want[0] {
		t.Fatalf("Cookie after stripping = %q, want %q", got, want)
	}
	if HasGatewayCookie(h) {
		t.Fatal("still carries one of Meerkat's cookies")
	}

	only := http.Header{"Cookie": {"MEERKAT_SESSION_inst1=s1"}}
	StripGatewayCookies(only)
	if _, present := only["Cookie"]; present {
		t.Fatalf("an empty Cookie header was left: %q", only.Values("Cookie"))
	}

	none := http.Header{"Cookie": {"MEERKAT_LANG=fr; app=1"}}
	if HasGatewayCookie(none) {
		t.Fatal("preferences and the application's cookies taken for Meerkat's")
	}
}

func TestHasAPIToken(t *testing.T) {
	for v, want := range map[string]bool{
		"Bearer mk_abc":   true,
		"Bearer  mk_abc":  true,
		"Bearer eyJhbGci": false,
		"Basic bWtfOg==":  false,
		"mk_abc":          false,
		"":                false,
	} {
		r, _ := http.NewRequest(http.MethodGet, "/", nil)
		if v != "" {
			r.Header.Set("Authorization", v)
		}
		if got := HasAPIToken(r); got != want {
			t.Errorf("HasAPIToken(%q) = %v, want %v", v, got, want)
		}
	}
}

// A value shaped like a minted token is Meerkat's, live or not; anything else
// in the Authorization header is the application's own.
func TestAMeerkatShapedTokenIsMeerkats(t *testing.T) {
	minted := "mk_" + strings.Repeat("aZ0-_", 8) + "abc" // 43 characters after the prefix
	cases := []struct {
		header string
		want   bool
	}{
		{"Bearer " + minted, true},
		{"Bearer  " + minted + " ", true},
		{"Bearer mk_short", false},
		{"Bearer " + minted + "x", false},
		{"Bearer mk_" + strings.Repeat("a", 42) + "=", false},
		{"Bearer app-own-token", false},
		{"Basic " + minted, false},
		{"", false},
	}
	for _, c := range cases {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		if c.header != "" {
			r.Header.Set("Authorization", c.header)
		}
		if got := HasMeerkatToken(r); got != c.want {
			t.Errorf("%q: HasMeerkatToken = %v, want %v", c.header, got, c.want)
		}
	}
}
