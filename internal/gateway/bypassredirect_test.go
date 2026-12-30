package gateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/softwarity/meerkat/internal/session"
	"github.com/softwarity/meerkat/internal/store"
	"github.com/softwarity/meerkat/internal/store/dbtest"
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

// The language redirect answered with the request's own URI, language
// corrected: on an application served at the root of its name (/**), with the
// language in a query parameter, GET //evil.example/?lg=zz gave
// Location: //evil.example/?lg=en, which a browser reads as another host. Any
// value of the parameter the route does not speak was enough to trigger it.
func TestTheLanguageRedirectStaysOnThisGateway(t *testing.T) {
	ctx := context.Background()
	for _, mechanism := range []string{"query", "path"} {
		st, err := store.OpenAt(t.TempDir(), dbtest.URL(t))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = st.Close() })
		r := pathRoute("ui", "ui", 1, "/**", "http://app.test")
		r.IsUI = true
		r.Locales = &store.LocalesConfig{Mechanism: mechanism, Param: "lg", Speaks: []string{"en", "fr"}}
		if err := st.SaveRoute(ctx, r); err != nil {
			t.Fatal(err)
		}
		rt := New(st, session.NewManager(st))
		if err := rt.Reload(ctx); err != nil {
			t.Fatal(err)
		}
		for _, target := range []string{
			"//evil.example/?lg=zz",
			"///evil.example/?lg=zz",
			"//evil.example/x?lg=fr",
			"/%2Fevil.example/?lg=zz",
			"//evil.example",
		} {
			req := httptest.NewRequest(http.MethodGet, target, nil)
			req.Header.Set("Sec-Fetch-Mode", "navigate")
			req.AddCookie(&http.Cookie{Name: langCookie, Value: "en"})
			rec := httptest.NewRecorder()
			rt.ServeHTTP(rec, req)
			loc := rec.Header().Get("Location")
			if loc == "" {
				continue
			}
			if !strings.HasPrefix(loc, "/") || strings.HasPrefix(loc, "//") || strings.HasPrefix(loc, "/\\") {
				t.Errorf("%s, GET %s: Location %q leaves the gateway", mechanism, target, loc)
			}
			if u, err := url.Parse(loc); err != nil || u.Host != "" {
				t.Errorf("%s, GET %s: Location %q names a host", mechanism, target, loc)
			}
		}
	}
	for in, want := range map[string]string{
		"/app/page?lg=en":       "/app/page?lg=en", // the ordinary case, untouched
		"//evil.example/?lg=en": "/evil.example/?lg=en",
		"/\\evil.example/":      "/evil.example/",
		"/":                     "/",
	} {
		if got := onThisGateway(in); got != want {
			t.Errorf("onThisGateway(%q) = %q, want %q", in, got, want)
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
