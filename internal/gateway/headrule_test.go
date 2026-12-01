package gateway

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/softwarity/meerkat/internal/store"
)

// An endpoint rule set on GET used to let a HEAD on the same path through: the
// guard compared the methods literally. A HEAD answers whether the resource
// exists and with which headers, so a GET rule covers it - unless an explicit
// HEAD rule says otherwise.
func TestAGetRuleCoversHead(t *testing.T) {
	var got string
	up := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got = r.Method + " " + r.RequestURI
	}))
	defer up.Close()
	r := pathRoute("r1", "api", 1, "/**", up.URL)
	r.API = &store.RouteAPI{Security: &store.EndpointSecurity{Endpoints: []store.EndpointPolicy{
		{Method: "GET", Path: "/orders/{id}/export", Access: store.Access{Level: store.AccessDeny}},
		{Method: "GET", Path: "/items/{id}", Access: store.Access{Level: store.AccessDeny}},
		{Method: "HEAD", Path: "/items/{id}", Access: store.Access{Level: store.AccessDelegated}},
	}}}
	rt := newRouter(t, r)
	for _, c := range []struct {
		method, path string
		through      bool
	}{
		{"GET", "/orders/1/export", false},
		{"HEAD", "/orders/1/export", false},
		{"GET", "/items/1", false},
		{"HEAD", "/items/1", true}, // an explicit HEAD rule wins over the GET one
		{"HEAD", "/other", true},
	} {
		got = ""
		rec := httptest.NewRecorder()
		rt.ServeHTTP(rec, httptest.NewRequest(c.method, "http://gw"+c.path, nil))
		if reached := got != ""; reached != c.through {
			t.Errorf("%s %s: reached upstream = %v (status %d), want %v", c.method, c.path, reached, rec.Code, c.through)
		}
	}
}

func TestMethodCovers(t *testing.T) {
	for _, c := range []struct {
		rule, method string
		headRuled    bool
		want         bool
	}{
		{"GET", "GET", false, true},
		{"GET", "HEAD", false, true},
		{"GET", "HEAD", true, false},
		{"HEAD", "HEAD", true, true},
		{"*", "HEAD", true, true},
		{"POST", "HEAD", false, false},
		{"HEAD", "GET", false, false},
	} {
		if got := methodCovers(c.rule, c.method, c.headRuled); got != c.want {
			t.Errorf("methodCovers(%s, %s, %v) = %v, want %v", c.rule, c.method, c.headRuled, got, c.want)
		}
	}
	if explicitHead("GET", 1, func(int) bool { return true }) {
		t.Error("only a HEAD request looks for an explicit HEAD rule")
	}
}
