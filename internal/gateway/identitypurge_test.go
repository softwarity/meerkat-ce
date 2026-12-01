package gateway

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// A route that forwards no identity used to let a caller's REMOTE_USER through
// to the application: the purge ran only inside the identity filter. The
// remote user names are now purged on every route; the catalogue's plain
// names (username, tenant...) stay an API's own on a route that forwards
// nobody.
func TestIdentityHeadersArePurgedOnARouteThatForwardsNobody(t *testing.T) {
	seen := http.Header{}
	up := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		seen = r.Header.Clone()
	}))
	defer up.Close()
	rt := newRouter(t, pathRoute("r1", "plain", 1, "/**", up.URL))
	req := httptest.NewRequest("GET", "http://gw/x", nil)
	for _, h := range []string{RemoteUserHeader, RemoteUserHeaderX, "username", "Roles", "email", "tenantid"} {
		req.Header.Set(h, "root")
	}
	req.Header.Set("X-Kept", "yes")
	rec := httptest.NewRecorder()
	rt.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	for _, h := range []string{RemoteUserHeader, RemoteUserHeaderX} {
		if v := seen.Get(h); v != "" {
			t.Errorf("%s reached the upstream as %q", h, v)
		}
	}
	for _, h := range []string{"username", "Roles", "email", "tenantid"} {
		if seen.Get(h) != "root" {
			t.Errorf("%s is an API's own header on a route that forwards nobody: kept", h)
		}
	}
	if seen.Get("X-Kept") != "yes" {
		t.Error("an ordinary header was purged too")
	}
}
