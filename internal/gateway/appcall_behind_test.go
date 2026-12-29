package gateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/softwarity/meerkat/internal/routing"
	"github.com/softwarity/meerkat/internal/session"
	"github.com/softwarity/meerkat/internal/store"
	"github.com/softwarity/meerkat/internal/store/dbtest"
)

// Where an address people use leads, told from the route that serves it: its
// upstream, the prefix it takes off or puts on. And nothing when it cannot be
// told, or when the address is not written plainly.
func TestBehindRoute(t *testing.T) {
	st, err := store.OpenAt(t.TempDir(), dbtest.URL(t))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()

	strip := func(n int) routing.Spec {
		return routing.Spec{Type: "strip-prefix", Args: map[string]any{"parts": n}}
	}
	hosted := pathRoute("r-desk", "desk", 1, "/desk/**", "http://desk.apps.svc:8080", strip(1))
	hosted.Predicates = append(hosted.Predicates,
		routing.Spec{Type: "host", Args: map[string]any{"hosts": []string{"app.example.com"}}})
	off := pathRoute("r-off", "off", 7, "/off/**", "http://off.apps.svc:8080")
	off.Enabled = false
	for _, r := range []store.Route{
		hosted,
		pathRoute("r-two", "two", 2, "/a/b/**", "https://two.apps.svc:8443", strip(2)),
		pathRoute("r-keep", "keep", 3, "/keep/**", "http://keep.apps.svc:8080/"),
		pathRoute("r-base", "base", 4, "/base/**", "http://base.apps.svc:8080/ctx", strip(1)),
		pathRoute("r-put", "put", 5, "/put/**", "http://put.apps.svc:8080", strip(1),
			routing.Spec{Type: "prefix-path", Args: map[string]any{"prefix": "/api"}}),
		pathRoute("r-rewrite", "rewrite", 6, "/rewrite/**", "http://rewrite.apps.svc:8080",
			routing.Spec{Type: "set-path", Args: map[string]any{"path": "/fixed"}}),
		off,
	} {
		if err := st.SaveRoute(ctx, r); err != nil {
			t.Fatalf("SaveRoute %s: %v", r.Name, err)
		}
	}
	rt := New(st, session.NewManager(st))
	if err := rt.Reload(ctx); err != nil {
		t.Fatalf("Reload: %v", err)
	}

	for public, want := range map[string]string{
		"https://app.example.com/desk/oauth-client.json": "http://desk.apps.svc:8080/oauth-client.json",
		// The host predicate decides, not the scheme the address is written with.
		"http://app.example.com/desk/oauth-client.json": "http://desk.apps.svc:8080/oauth-client.json",
		"https://gw.example.com/a/b/c/doc.json":         "https://two.apps.svc:8443/c/doc.json",
		"https://gw.example.com/keep/doc.json":          "http://keep.apps.svc:8080/keep/doc.json",
		"https://gw.example.com/base/doc.json":          "http://base.apps.svc:8080/ctx/doc.json",
		"https://gw.example.com/put/doc.json":           "http://put.apps.svc:8080/api/doc.json",
		"https://gw.example.com/keep/doc.json?v=2":      "http://keep.apps.svc:8080/keep/doc.json?v=2",
		// Another host than the route's, a route that rewrites, one that is
		// off, an address no route serves.
		"https://other.example.com/desk/oauth-client.json": "",
		"https://gw.example.com/rewrite/doc.json":          "",
		"https://gw.example.com/off/doc.json":              "",
		"https://gw.example.com/nowhere/doc.json":          "",
		// Not written plainly: an encoded character, a fragment, credentials,
		// no scheme, another scheme.
		"https://gw.example.com/keep/%64oc.json":       "",
		"https://gw.example.com/keep/doc.json#x":       "",
		"https://someone@gw.example.com/keep/doc.json": "",
		"gw.example.com/keep/doc.json":                 "",
		"ftp://gw.example.com/keep/doc.json":           "",
		"app":                                          "",
		"":                                             "",
	} {
		got, ok := rt.BehindRoute(ctx, public)
		if got != want || ok != (want != "") {
			t.Errorf("%q leads to %q (%v), want %q", public, got, ok, want)
		}
	}
}

// The gateway calling an application at an address of its people's, in
// https, says so: the application builds its links and its names from it.
func TestCallApplicationSaysHTTPS(t *testing.T) {
	var proto, host, prefix string
	upstream := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		proto, host, prefix = r.Header.Get("X-Forwarded-Proto"), r.Header.Get("X-Forwarded-Host"),
			r.Header.Get("X-Forwarded-Prefix")
	}))
	t.Cleanup(upstream.Close)
	st, err := store.OpenAt(t.TempDir(), dbtest.URL(t))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	r := pathRoute("r-desk", "desk", 1, "/desk/**", upstream.URL,
		routing.Spec{Type: "strip-prefix", Args: map[string]any{"parts": 1}})
	if err := st.SaveRoute(ctx, r); err != nil {
		t.Fatalf("SaveRoute: %v", err)
	}
	rt := New(st, session.NewManager(st))
	if err := rt.Reload(ctx); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	for scheme, want := range map[string]string{"https": "https", "http": "http"} {
		answer, err := rt.CallApplication(ctx, "r-desk", http.MethodGet, scheme+"://app.example.com/desk/about.json", "", nil, 1<<10)
		if err != nil || answer.Status != http.StatusOK {
			t.Fatalf("the call through the route: %d, %v", answer.Status, err)
		}
		if proto != want || host != "app.example.com" || prefix != "/desk" {
			t.Errorf("called in %s, the application was told %s://%s under %q", scheme, proto, host, prefix)
		}
	}
}
