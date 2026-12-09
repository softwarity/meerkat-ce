package gateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/softwarity/meerkat/internal/routing"
	"github.com/softwarity/meerkat/internal/session"
	"github.com/softwarity/meerkat/internal/store"
	"github.com/softwarity/meerkat/internal/store/dbtest"
)

// A wall screen signed in under a restricted tenant, end to end: it opens the
// board that names its tenant and nothing else that poses a condition, and the
// same account under another tenant is judged as anyone is.
func TestARestrictedTenantOverHTTP(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("upstream"))
	}))
	t.Cleanup(upstream.Close)

	st, err := store.OpenAt(t.TempDir(), dbtest.URL(t))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()

	if err := st.CreateUser(ctx, store.User{ID: "u-wall", Username: "wall", Enabled: true, PasswordHash: "x"}); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	for _, tn := range []store.Tenant{
		{ID: "control", Name: "control", Enabled: true, Restricted: true},
		{ID: "acme", Name: "acme", Enabled: true},
		{ID: "lone", Name: "lone", Enabled: true, Restricted: true},
	} {
		if err := st.SaveTenant(ctx, tn); err != nil {
			t.Fatalf("SaveTenant: %v", err)
		}
		if err := st.SaveMembership(ctx, store.Membership{UserID: "u-wall", TenantID: tn.ID, Type: store.MemberUser, Enabled: true}); err != nil {
			t.Fatalf("SaveMembership: %v", err)
		}
	}

	ui := func(id, pattern string, a store.Access) store.Route {
		r := pathRoute(id, id, 1, pattern, upstream.URL)
		r.IsUI = true
		r.Access = a
		return r
	}
	api := pathRoute("r-api", "r-api", 2, "/api/**", upstream.URL)
	api.Access = store.Access{Level: store.AccessTenant}
	for _, r := range []store.Route{
		ui("r-board", "/board/**", store.Access{Level: store.AccessTenants, Tenants: []string{"control"}}),
		ui("r-auth", "/auth/**", store.Access{Level: store.AccessAuth}),
		ui("r-any", "/any/**", store.Access{Level: store.AccessTenant}),
		ui("r-open", "/open/**", store.Access{}),
		api,
	} {
		if err := st.SaveRoute(ctx, r); err != nil {
			t.Fatalf("SaveRoute: %v", err)
		}
	}

	sm := session.NewManager(st)
	rt := New(st, sm)
	if err := rt.Reload(ctx); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	srv := httptest.NewServer(rt)
	t.Cleanup(srv.Close)

	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	get := func(t *testing.T, path string, c *http.Cookie) *http.Response {
		t.Helper()
		req, _ := http.NewRequest("GET", srv.URL+path, nil)
		req.Header.Set("Accept", "text/html")
		if c != nil {
			req.AddCookie(c)
		}
		res, err := noRedirect.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = res.Body.Close() })
		return res
	}

	wall := issueSession(t, sm, "u-wall")
	if err := sm.SetTenant(ctx, requestWith(srv.URL, wall), "control"); err != nil {
		t.Fatalf("SetTenant: %v", err)
	}

	t.Run("it opens the route that names its tenant", func(t *testing.T) {
		if res := get(t, "/board/x", wall); res.StatusCode != http.StatusOK {
			t.Fatalf("board = %d, want 200", res.StatusCode)
		}
	})

	t.Run("a route that poses no condition is shut too, though anyone signed out opens it", func(t *testing.T) {
		res := get(t, "/open/x", wall)
		if loc := res.Header.Get("Location"); res.StatusCode != http.StatusSeeOther || loc != "/board" {
			t.Fatalf("open = %d %q, want 303 to /board", res.StatusCode, loc)
		}
		if res := get(t, "/open/x", nil); res.StatusCode != http.StatusOK {
			t.Fatalf("open, signed out = %d, want 200", res.StatusCode)
		}
	})

	t.Run("every other page, and an address nothing serves, lead to the one it opens", func(t *testing.T) {
		for _, p := range []string{"/auth/x", "/any/x", "/nothing/here"} {
			res := get(t, p, wall)
			if loc := res.Header.Get("Location"); res.StatusCode != http.StatusSeeOther || loc != "/board" {
				t.Fatalf("%s = %d %q, want 303 to /board", p, res.StatusCode, loc)
			}
		}
	})

	t.Run("an API answers 403 and names the restriction", func(t *testing.T) {
		// A machine's call, not a person going to a page: it is told no, and
		// taken nowhere.
		req, _ := http.NewRequest("GET", srv.URL+"/api/x", nil)
		req.Header.Set("Accept", "application/json")
		req.AddCookie(wall)
		res, err := noRedirect.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = res.Body.Close() })
		if res.StatusCode != http.StatusForbidden {
			t.Fatalf("api = %d, want 403", res.StatusCode)
		}
		if body := readBody(t, res); !strings.Contains(body, "only opens the routes that name it") {
			t.Fatalf("403 body = %q, want it to name the restriction", body)
		}
	})

	t.Run("the test of a route says the same", func(t *testing.T) {
		res := rt.Probe("r-auth", routing.Synthesis{Method: "GET", Path: "/auth/x"}, ProbeAs{Username: "wall", TenantID: "control"})
		for _, s := range res.Steps {
			if s.RouteID == "r-auth" && (s.Rule || !strings.Contains(s.RuleReason, "only opens the routes that name it")) {
				t.Fatalf("probe of r-auth = %+v, want the restriction", s)
			}
			if s.RouteID == "r-board" && s.Matched && !s.Rule {
				t.Fatalf("probe shut the board: %+v", s)
			}
		}
	})

	t.Run("under another tenant the same account is judged by the rules alone", func(t *testing.T) {
		if err := sm.SetTenant(ctx, requestWith(srv.URL, wall), "acme"); err != nil {
			t.Fatalf("SetTenant: %v", err)
		}
		rt.ForgetIdentities()
		for _, p := range []string{"/auth/x", "/any/x", "/api/x", "/open/x"} {
			if res := get(t, p, wall); res.StatusCode != http.StatusOK {
				t.Fatalf("%s under acme = %d, want 200", p, res.StatusCode)
			}
		}
		if res := get(t, "/board/x", wall); res.StatusCode == http.StatusOK {
			t.Fatal("the board opened under a tenant it does not name")
		}
	})

	t.Run("entering a tenant from a page it may not see leads to one it opens", func(t *testing.T) {
		req := requestWith(srv.URL, wall)
		// The board is the control room's: acme is not served it, and is
		// offered a route it opens.
		if served, home := rt.Landing(req, store.Session{UserID: "u-wall", TenantID: "acme"}, "/board/x"); served || home == "" || home == "/board" {
			t.Fatalf("acme on /board/x: served=%v home=%q, want another route", served, home)
		}
		// A page acme opens is kept, and so is one no route claims.
		for _, p := range []string{"/auth/x", "/profile"} {
			if served, _ := rt.Landing(req, store.Session{UserID: "u-wall", TenantID: "acme"}, p); !served {
				t.Fatalf("acme on %s: not served, want it kept", p)
			}
		}
		// Into the control room from a page of acme's: its board.
		if served, home := rt.Landing(req, store.Session{UserID: "u-wall", TenantID: "control"}, "/auth/x"); served || home != "/board" {
			t.Fatalf("control on /auth/x: served=%v home=%q, want /board", served, home)
		}
	})

	t.Run("a restricted tenant no route names is told why, with nowhere to be taken", func(t *testing.T) {
		if err := sm.SetTenant(ctx, requestWith(srv.URL, wall), "lone"); err != nil {
			t.Fatalf("SetTenant: %v", err)
		}
		rt.ForgetIdentities()
		res := get(t, "/auth/x", wall)
		loc := res.Header.Get("Location")
		if res.StatusCode != http.StatusSeeOther || !strings.Contains(loc, "why=restricted") {
			t.Fatalf("/auth/x under lone = %d %q, want a refusal page with why=restricted", res.StatusCode, loc)
		}
	})
}
