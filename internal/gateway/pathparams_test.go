package gateway

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/softwarity/meerkat/internal/store"
)

// A route that denies /api/admin/** above an open /api/**: a ;parameter or a
// ..; segment used to land on the open route, and a servlet container behind
// it served /api/admin/users all the same.
func TestPathParametersDoNotWalkAroundADenyRoute(t *testing.T) {
	var got string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.RequestURI
		_, _ = w.Write([]byte("up"))
	}))
	defer up.Close()
	admin := pathRoute("r1", "admin", 1, "/api/admin/**", up.URL)
	admin.Access = store.Access{Level: store.AccessDeny}
	public := pathRoute("r2", "public", 2, "/api/**", up.URL)
	rt := newRouter(t, admin, public)
	for path, want := range map[string]int{
		"/api/admin/users":            http.StatusUnauthorized, // deny, to an anonymous caller
		"/api/admin;x/users":          http.StatusUnauthorized, // deny, to an anonymous caller
		"/api;y/admin;x/users":        http.StatusUnauthorized, // deny, to an anonymous caller
		"/api/public/..;/admin/users": http.StatusBadRequest,
		"/api/public/.;/x":            http.StatusBadRequest,
		"/api/public/../admin/users":  http.StatusBadRequest,
		"/api/public/x;y":             http.StatusOK,
	} {
		got = ""
		rec := httptest.NewRecorder()
		rt.ServeHTTP(rec, httptest.NewRequest("GET", "http://gw"+path, nil))
		if rec.Code != want {
			t.Errorf("%s: status %d, want %d (upstream saw %q)", path, rec.Code, want, got)
		}
		if want != http.StatusOK && got != "" {
			t.Errorf("%s: reached the upstream as %q", path, got)
		}
		if want == http.StatusOK && got != path {
			t.Errorf("%s: the upstream must receive the path as sent, got %q", path, got)
		}
	}
}
