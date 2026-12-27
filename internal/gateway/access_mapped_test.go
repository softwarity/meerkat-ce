package gateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/softwarity/meerkat/internal/session"
	"github.com/softwarity/meerkat/internal/store"
	"github.com/softwarity/meerkat/internal/store/dbtest"
)

// The roles the "mapped" level asks for are read with the route and never
// written in its JSON, and the expansion of vault references is a JSON round
// trip: it has to put them back, or the route the engine runs asks for one of
// no role at all and refuses everybody.
func TestExpandRouteKeepsTheMappedRoles(t *testing.T) {
	r := pathRoute("r-mapped", "mapped", 1, "/mapped/**", "http://localhost:1")
	r.API = &store.RouteAPI{RoleMap: map[string]string{"app:read": "reader", "app:write": "writer"}}
	r.Access = store.Access{Level: store.AccessMapped}
	// Not even set on the way in: a route that was never read from the store
	// (a draft under test, an import) is expanded all the same.
	got, _, err := ExpandRoute(r, nil)
	if err != nil {
		t.Fatalf("ExpandRoute: %v", err)
	}
	if want := []string{"reader", "writer"}; !slices.Equal(got.Access.MappedRoles, want) {
		t.Fatalf("mapped roles after the expansion = %v, want %v", got.Access.MappedRoles, want)
	}
}

// End to end on the real router, after a reload: a route open to any mapped
// role lets through a caller who holds one, and refuses one who holds none.
func TestAMappedRouteLetsAMappedRoleThrough(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(upstream.Close)

	st, err := store.OpenAt(t.TempDir(), dbtest.URL(t))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()

	r := pathRoute("r-mapped", "mapped", 1, "/mapped/**", upstream.URL)
	r.API = &store.RouteAPI{RoleMap: map[string]string{"app:read": "reader"}}
	r.Access = store.Access{Level: store.AccessMapped}
	if err := st.SaveRoute(ctx, r); err != nil {
		t.Fatalf("SaveRoute: %v", err)
	}
	rt := New(st, session.NewManager(st))
	if err := rt.Reload(ctx); err != nil {
		t.Fatalf("Reload: %v", err)
	}

	call := func(roles []string) int {
		req := httptest.NewRequest("GET", "http://localhost/mapped/things", nil)
		req = req.WithContext(WithScheduledCaller(req.Context(), roles, ""))
		rec := httptest.NewRecorder()
		rt.ServeHTTP(rec, req)
		return rec.Code
	}
	if code := call([]string{"reader"}); code != http.StatusOK {
		t.Fatalf("a caller holding a mapped role answered %d, want 200", code)
	}
	if code := call([]string{"something_else"}); code != http.StatusForbidden {
		t.Fatalf("a caller holding another role answered %d, want 403", code)
	}
	if code := call(nil); code != http.StatusForbidden {
		t.Fatalf("a caller holding no role answered %d, want 403", code)
	}
}
