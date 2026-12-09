package gateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/softwarity/meerkat/internal/auth"
	"github.com/softwarity/meerkat/internal/routing"
	"github.com/softwarity/meerkat/internal/session"
	"github.com/softwarity/meerkat/internal/store"
	"github.com/softwarity/meerkat/internal/store/dbtest"
)

// routerWithPortal builds a router whose store carries a portal config, so the
// Reload bakes the portal decision into every compiled UI route - the same path
// a live gateway takes when an operator turns the portal on.
// standInBar registers a bar for one test. What is tested here is the
// gateway's side of the seam - where the fragment goes, what it replaces, the
// page that keeps it when the upstream is gone - not the bar, which is
// ee/portal's and tested there.
func standInBar(t *testing.T) {
	t.Helper()
	auth.RegisterPortalBar(&auth.PortalBar{
		Fragment: func(r store.Route, _ []string) string {
			if !r.IsUI {
				return ""
			}
			return `<script defer src="/meerkat/portal.js"></script>` +
				`<meerkat-portal-nav route="` + r.ID + `"></meerkat-portal-nav>`
		},
	})
	t.Cleanup(func() { auth.RegisterPortalBar(nil) })
}

// TestWithoutTheBarARouteKeepsItsButton: a portal-mode catalogue on an image
// without the bar - the community one, imported or carried over from the
// other image - injects no bar: the route keeps its own user button, whose
// menu offers the same list.
func TestWithoutTheBarARouteKeepsItsButton(t *testing.T) {
	upstream := htmlUpstream(t, "/page")
	r := pathRoute("r1", "demo", 1, "/demo/**", upstream.URL,
		routing.Spec{Type: "strip-prefix", Args: map[string]any{"parts": 1}})
	r.IsUI = true
	r.UI = &store.RouteUI{UserButton: store.UserButton{Enabled: true}}
	on := routerWithPortal(t,
		store.PortalConfig{Mode: store.PortalModePortal, Layout: store.PortalHeader, Side: "left",
			Entries: []store.PortalEntry{{RouteID: "r1"}}},
		r)
	if _, body := get(t, on, "/demo/page"); strings.Contains(body, "meerkat-portal-nav") ||
		!strings.Contains(body, "<meerkat-user-button") {
		t.Errorf("the community image must keep the user button and draw no bar:\n%s", body)
	}
}

func routerWithPortal(t *testing.T, portal store.PortalConfig, routes ...store.Route) *Router {
	t.Helper()
	st, err := store.OpenAt(t.TempDir(), dbtest.URL(t))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	for _, r := range routes {
		if err := st.SaveRoute(ctx, r); err != nil {
			t.Fatalf("SaveRoute: %v", err)
		}
	}
	if err := st.SetSetting(ctx, store.SettingPortal, portal); err != nil {
		t.Fatalf("SetSetting portal: %v", err)
	}
	rt := New(st, session.NewManager(st))
	if err := rt.Reload(ctx); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	return rt
}

// TestPortalBarReplacesTheUserButton: on a UI route with the user button on,
// turning the portal on swaps the standalone button for the portal bar (which
// mounts the button itself). The page agent rides either way.
func TestPortalBarReplacesTheUserButton(t *testing.T) {
	standInBar(t)
	upstream := htmlUpstream(t, "/page")
	uiRoute := func() store.Route {
		r := pathRoute("r1", "demo", 1, "/demo/**", upstream.URL,
			routing.Spec{Type: "strip-prefix", Args: map[string]any{"parts": 1}})
		r.IsUI = true
		r.UI = &store.RouteUI{UserButton: store.UserButton{Enabled: true}}
		return r
	}

	// Portal OFF: the standalone user button is injected, no bar.
	off := newRouter(t, uiRoute())
	if _, body := get(t, off, "/demo/page"); !strings.Contains(body, "<meerkat-user-button") ||
		strings.Contains(body, "meerkat-portal-nav") {
		t.Fatalf("portal off: expected the standalone button and no bar:\n%s", body)
	}

	// Portal ON: the bar is injected, the standalone button gives way to it.
	on := routerWithPortal(t,
		store.PortalConfig{Mode: store.PortalModePortal, Layout: store.PortalHeader, Side: "left",
			Entries: []store.PortalEntry{{RouteID: "r1"}}},
		uiRoute())
	_, body := get(t, on, "/demo/page")
	if !strings.Contains(body, "<meerkat-portal-nav") {
		t.Errorf("portal on: the bar should be injected:\n%s", body)
	}
	if !strings.Contains(body, "/meerkat/portal.js") {
		t.Errorf("portal on: portal.js should be injected:\n%s", body)
	}
	if strings.Contains(body, "<meerkat-user-button") {
		t.Errorf("portal on: the standalone button element must give way to the bar:\n%s", body)
	}
	if !strings.Contains(body, "/meerkat/page.js") {
		t.Errorf("portal on: the page agent rides either way:\n%s", body)
	}
}

// TestUnavailableUIPageKeepsThePortalBar: when a UI route's upstream is dead and
// a portal is on, the 502 is an HTML page that still carries the bar, so the
// visitor can navigate away instead of being stranded. With the portal off it
// stays the plain-text 502.
func TestUnavailableUIPageKeepsThePortalBar(t *testing.T) {
	standInBar(t)
	// A server we close at once: connections to it are refused, so the proxy's
	// ErrorHandler fires.
	dead := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	deadURL := dead.URL
	dead.Close()

	uiRoute := func() store.Route {
		r := pathRoute("r1", "demo", 1, "/demo/**", deadURL,
			routing.Spec{Type: "strip-prefix", Args: map[string]any{"parts": 1}})
		r.IsUI = true
		return r
	}

	on := routerWithPortal(t,
		store.PortalConfig{Mode: store.PortalModePortal, Layout: store.PortalHeader, Side: "left",
			Entries: []store.PortalEntry{{RouteID: "r1"}}},
		uiRoute())
	res, body := get(t, on, "/demo/x")
	if res.StatusCode != http.StatusBadGateway {
		t.Fatalf("want 502, got %d", res.StatusCode)
	}
	if !strings.Contains(res.Header.Get("Content-Type"), "text/html") {
		t.Errorf("the unavailable page should be HTML, got %q", res.Header.Get("Content-Type"))
	}
	if !strings.Contains(body, "<meerkat-portal-nav") || !strings.Contains(body, "/meerkat/portal.js") {
		t.Errorf("the unavailable page must carry the portal bar:\n%s", body)
	}

	// Portal off: the plain 502 stands (no bar, not HTML chrome).
	off := newRouter(t, uiRoute())
	res2, body2 := get(t, off, "/demo/x")
	if res2.StatusCode != http.StatusBadGateway {
		t.Fatalf("want 502, got %d", res2.StatusCode)
	}
	if strings.Contains(body2, "meerkat-portal-nav") {
		t.Errorf("portal off: the 502 should stay plain, got:\n%s", body2)
	}
}

// The portal's HTML page follows the gateway's code: an upstream that does not
// answer in time is a 504 there too, still carrying the bar.
func TestUnavailableUIPageSaysTimeoutWith504(t *testing.T) {
	standInBar(t)
	r := pathRoute("r1", "demo", 1, "/demo/**", hangingUpstream(t),
		routing.Spec{Type: "strip-prefix", Args: map[string]any{"parts": 1}})
	r.IsUI = true
	r.Timeouts = &store.RouteTimeouts{Response: "PT1S"}
	on := routerWithPortal(t,
		store.PortalConfig{Mode: store.PortalModePortal, Layout: store.PortalHeader, Side: "left",
			Entries: []store.PortalEntry{{RouteID: "r1"}}},
		r)
	res, body := get(t, on, "/demo/x")
	if res.StatusCode != http.StatusGatewayTimeout {
		t.Fatalf("want 504, got %d", res.StatusCode)
	}
	if !strings.Contains(body, "<meerkat-portal-nav") {
		t.Errorf("the 504 page must carry the portal bar:\n%s", body)
	}
}

// A UI route the portal does not offer is outside the navigation: its pages
// wear no bar and keep the button the route was given - or nothing, when it
// was given none. A module turned off is not offered either.
func TestARouteOutsideThePortalWearsNoBar(t *testing.T) {
	standInBar(t)
	upstream := htmlUpstream(t, "/page")
	ui := func(id, name, pattern string, button bool) store.Route {
		r := pathRoute(id, name, 1, pattern, upstream.URL,
			routing.Spec{Type: "strip-prefix", Args: map[string]any{"parts": 1}})
		r.IsUI = true
		r.UI = &store.RouteUI{UserButton: store.UserButton{Enabled: button}}
		return r
	}
	rt := routerWithPortal(t,
		store.PortalConfig{Mode: store.PortalModePortal, Layout: store.PortalHeader, Side: "left",
			Entries: []store.PortalEntry{
				{RouteID: "in"},
				{RouteID: "off", Disabled: true},
				{Label: "Group", Children: []store.PortalSubEntry{{RouteID: "child"}}},
			}},
		ui("in", "in", "/in/**", true), ui("child", "child", "/child/**", true),
		ui("off", "off", "/off/**", true), ui("out", "out", "/out/**", true),
		ui("board", "board", "/board/**", false))

	for path, want := range map[string]struct{ bar, button bool }{
		"/in/page": {bar: true}, "/child/page": {bar: true},
		"/off/page": {button: true}, "/out/page": {button: true},
		"/board/page": {},
	} {
		_, body := get(t, rt, path)
		if got := strings.Contains(body, "<meerkat-portal-nav"); got != want.bar {
			t.Errorf("%s: bar %v, want %v", path, got, want.bar)
		}
		if got := strings.Contains(body, "<meerkat-user-button"); got != want.button {
			t.Errorf("%s: button %v, want %v", path, got, want.button)
		}
	}
}
