package gateway

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/softwarity/meerkat/internal/routing"
	"github.com/softwarity/meerkat/internal/session"
	"github.com/softwarity/meerkat/internal/store"
	"github.com/softwarity/meerkat/internal/store/dbtest"
)

// A route's files are a piece of its page and are read on the page's terms:
// on the route's own hosts, under the route's own access rule. A file a
// browser would render as a document is sandboxed, so it never runs script
// with the visitor's session.
func TestRouteFilesAreServedOnTheRoutesTerms(t *testing.T) {
	st, err := store.OpenAt(t.TempDir(), dbtest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	if err := st.CreateUser(ctx, store.User{ID: "u1", Username: "neo", Enabled: true, PasswordHash: "x"}); err != nil {
		t.Fatal(err)
	}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, `<html><head></head><body>ok</body></html>`)
	}))
	t.Cleanup(up.Close)

	blocks := []store.Injection{
		{Kind: "css", File: "theme.css", Position: "head-end"},
		{Kind: "js", File: "logo.svg", Position: "body-end"},
		{Kind: "js", File: "page.html", Position: "body-end"},
	}
	open := pathRoute("open", "open", 1, "/open/**", up.URL)
	open.Predicates = append(open.Predicates, routing.Spec{Type: "host", Args: map[string]any{"hosts": []any{"app.example.com"}}})
	open.IsUI, open.UI = true, &store.RouteUI{Injections: blocks}
	guarded := pathRoute("guarded", "guarded", 2, "/guarded/**", up.URL)
	guarded.IsUI, guarded.UI = true, &store.RouteUI{Injections: blocks}
	guarded.Access = store.Access{Level: store.AccessAuth}
	for _, r := range []store.Route{open, guarded} {
		if err := st.SaveRoute(ctx, r); err != nil {
			t.Fatal(err)
		}
		for name, data := range map[string]string{
			"theme.css": "p{}",
			"logo.svg":  `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`,
			"page.html": `<script>alert(1)</script>`,
		} {
			if _, err := st.SetRouteFile(ctx, r.ID, name, []byte(data)); err != nil {
				t.Fatal(err)
			}
		}
	}
	sm := session.NewManager(st)
	rt := New(st, sm)
	if err := rt.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	neo := issueSession(t, sm, "u1")

	get := func(host, path string, c *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "http://"+host+path, nil)
		if c != nil {
			req.AddCookie(c)
		}
		rec := httptest.NewRecorder()
		rt.ServeHTTP(rec, req)
		return rec
	}

	t.Run("on the route's own host only", func(t *testing.T) {
		if rec := get("app.example.com:8080", "/meerkat/route-assets/open/theme.css", nil); rec.Code != http.StatusOK {
			t.Fatalf("on its host: %d", rec.Code)
		}
		if rec := get("other.example.com", "/meerkat/route-assets/open/theme.css", nil); rec.Code != http.StatusNotFound {
			t.Fatalf("on another host: %d, want 404", rec.Code)
		}
	})

	t.Run("under the route's access rule", func(t *testing.T) {
		if rec := get("any.example.com", "/meerkat/route-assets/guarded/theme.css", nil); rec.Code != http.StatusUnauthorized {
			t.Fatalf("anonymous: %d, want 401", rec.Code)
		}
		rec := get("any.example.com", "/meerkat/route-assets/guarded/theme.css?v=x", neo)
		if rec.Code != http.StatusOK || rec.Body.String() != "p{}" {
			t.Fatalf("signed in: %d %q", rec.Code, rec.Body.String())
		}
		if cc := rec.Header().Get("Cache-Control"); !strings.HasPrefix(cc, "private") {
			t.Fatalf("a file behind a rule is cached %q, want private", cc)
		}
		if cc := get("app.example.com", "/meerkat/route-assets/open/theme.css", nil).Header().Get("Cache-Control"); !strings.HasPrefix(cc, "public") {
			t.Fatalf("an open route's file is cached %q, want public", cc)
		}
	})

	t.Run("a document is sandboxed, a stylesheet is not", func(t *testing.T) {
		for _, name := range []string{"logo.svg", "page.html"} {
			rec := get("app.example.com", "/meerkat/route-assets/open/"+name, nil)
			if rec.Code != http.StatusOK {
				t.Fatalf("%s: %d", name, rec.Code)
			}
			if csp := rec.Header().Get("Content-Security-Policy"); csp != "sandbox" {
				t.Errorf("%s: Content-Security-Policy = %q, want sandbox", name, csp)
			}
			if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
				t.Errorf("%s: no nosniff", name)
			}
		}
		if csp := get("app.example.com", "/meerkat/route-assets/open/theme.css", nil).Header().Get("Content-Security-Policy"); csp != "" {
			t.Errorf("a stylesheet carries %q", csp)
		}
	})
}

func TestDocumentTypes(t *testing.T) {
	for ct, want := range map[string]bool{
		"text/html; charset=utf-8":       true,
		"image/svg+xml":                  true,
		"application/xml":                true,
		"text/xml; charset=utf-8":        true,
		"application/xhtml+xml":          true,
		"application/rss+xml":            true,
		"text/css; charset=utf-8":        false,
		"text/javascript; charset=utf-8": false,
		"font/woff2":                     false,
		"image/png":                      false,
		"application/json":               false,
		"text/plain; charset=utf-8":      false,
		"application/octet-stream":       false,
		"Text/HTML":                      true,
	} {
		if got := documentType(ct); got != want {
			t.Errorf("documentType(%q) = %v, want %v", ct, got, want)
		}
	}
}
