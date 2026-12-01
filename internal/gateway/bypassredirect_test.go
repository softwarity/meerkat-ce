package gateway

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/softwarity/meerkat/internal/store"
)

// The maintenance door's redirect used to answer with the request's own path,
// switch on or off: GET /%2Fevil.example?meerkat-through-maintenance=0 gave
// Location: //evil.example, an open redirect for anybody.
func TestTheMaintenanceDoorIsNoOpenRedirect(t *testing.T) {
	rt, st, _ := maintainable(t)
	paths := []string{
		"/%2Fevil.example?" + bypassParam + "=0",
		"/%2Fevil.example/x?" + bypassParam + "=0",
		"/%5Cevil.example?" + bypassParam + "=0",
		"/%2F%5Cevil.example?" + bypassParam + "=0",
	}
	// Off: there is no door, nothing redirects, the request goes on.
	for _, p := range paths {
		rec := httptest.NewRecorder()
		rt.ServeHTTP(rec, httptest.NewRequest("GET", "http://gw"+p, nil))
		if loc := rec.Header().Get("Location"); loc != "" {
			t.Errorf("switch off, %s: redirected to %q", p, loc)
		}
	}
	// On: the door answers, and only ever with a local path.
	switchOn(t, rt, st, store.Maintenance{Enabled: true, Reason: store.ReasonMaintenance})
	for _, p := range paths {
		rec := httptest.NewRecorder()
		rt.ServeHTTP(rec, httptest.NewRequest("GET", "http://gw"+p, nil))
		loc := rec.Header().Get("Location")
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("switch on, %s: status %d, want 303", p, rec.Code)
		}
		if !strings.HasPrefix(loc, "/") || strings.HasPrefix(loc, "//") || strings.HasPrefix(loc, "/\\") {
			t.Errorf("switch on, %s: Location %q could leave the site", p, loc)
		}
		if u, err := url.Parse(loc); err != nil || u.Host != "" {
			t.Errorf("switch on, %s: Location %q names a host", p, loc)
		}
	}
}

func TestLocalTargetKeepsAnOrdinaryPath(t *testing.T) {
	q := url.Values{"a": {"1"}}
	if got := localTarget("/app/page", q); got != "/app/page?a=1" {
		t.Errorf("localTarget = %q, want /app/page?a=1", got)
	}
	if got := localTarget("//evil.example", nil); got != "/evil.example" {
		t.Errorf("localTarget = %q, want /evil.example", got)
	}
}
