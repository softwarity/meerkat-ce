package auth

import (
	"context"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/softwarity/meerkat/internal/store"
)

// The maintenance page's "back" link comes from the Referer, which the
// visitor writes. A path of "//evil.example/x" is still a path, and the
// browser reads the link as another host.
func TestBackLinkNeverLeavesTheSite(t *testing.T) {
	for ref, want := range map[string]string{
		"http://gw.example//evil.example/x": "",
		"http://gw.example/\\evil.example":  "",
		"http://gw.example/app/page?x=1":    "/app/page?x=1",
		"http://other.example/app":          "",
	} {
		r := httptest.NewRequest("GET", "http://gw.example/down", nil)
		r.Header.Set("Referer", ref)
		if got := backFromReferer(r); got != want {
			t.Errorf("Referer %q: back=%q, want %q", ref, got, want)
		}
	}
}

// An account without a local password (external, passkey-only) skipped the
// hash comparison, and answered in a fraction of the time an unknown name
// takes: the stopwatch named the accounts that sign in elsewhere.
func TestAnAccountWithoutPasswordTakesAsLongAsAnUnknownOne(t *testing.T) {
	mux, st := setupWithStore(t)
	if err := st.CreateUser(context.Background(), store.User{ID: "ext", Username: "ext", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	timed := func(name string) time.Duration {
		best := time.Hour
		for range 3 {
			start := time.Now()
			postLogin(t, mux, url.Values{"username": {name}, "password": {"guess"}})
			if d := time.Since(start); d < best {
				best = d
			}
		}
		return best
	}
	unknown, hashless := timed("nobody-here"), timed("ext")
	if hashless < unknown/4 {
		t.Fatalf("an account without a password answered in %v, an unknown one in %v", hashless, unknown)
	}
}
