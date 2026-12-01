package gateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/softwarity/meerkat/internal/routing"
	"github.com/softwarity/meerkat/internal/store"
)

// An in-process spec read was a bare mark that every access gate let through,
// on whatever route the request matched - and its Host came from the caller.
// A Host naming another route's name landed it there, gates open. The mark
// now names the route being read, and only that one honours it.
func TestASpecReadOpensOnlyTheRouteBeingRead(t *testing.T) {
	hit := map[string]int{}
	upstream := func(name string) *httptest.Server {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			hit[name]++
			_, _ = w.Write([]byte(name))
		}))
		t.Cleanup(s.Close)
		return s
	}
	secret := pathRoute("secret", "secret", 1, "/api/**", upstream("secret").URL)
	secret.Predicates = append(secret.Predicates, routing.Spec{Type: "host", Args: map[string]any{"hosts": []any{"internal.example"}}})
	secret.Access = store.Access{Level: store.AccessAuth}
	docs := pathRoute("docs", "docs", 2, "/api/**", upstream("docs").URL)
	docs.Access = store.Access{Level: store.AccessAuth}
	rt := newRouter(t, secret, docs)

	req := httptest.NewRequest(http.MethodGet, "http://internal.example/api/openapi.json", nil)
	req = req.WithContext(WithSpecRead(context.Background(), "docs"))
	rec := httptest.NewRecorder()
	rt.ServeHTTP(rec, req)
	if hit["secret"] != 0 {
		t.Fatalf("a spec read of docs walked through the gates of secret (status %d)", rec.Code)
	}
	if hit["docs"] != 1 || rec.Code != http.StatusOK {
		t.Fatalf("the spec read of docs itself: status %d, docs hit %d", rec.Code, hit["docs"])
	}

	// Without any mark, both stay shut.
	rec = httptest.NewRecorder()
	rt.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://internal.example/api/openapi.json", nil))
	if rec.Code == http.StatusOK {
		t.Fatal("an anonymous call went through")
	}
}

// The Host a spec read is sent with is one the route answers to.
func TestASpecReadHostIsOneTheRouteAnswersTo(t *testing.T) {
	host := func(hosts ...any) store.Route {
		r := pathRoute("r", "r", 1, "/api/**", "http://up")
		if len(hosts) > 0 {
			r.Predicates = append(r.Predicates, routing.Spec{Type: "host", Args: map[string]any{"hosts": hosts}})
		}
		return r
	}
	for _, c := range []struct {
		route  store.Route
		caller string
		want   string
		ok     bool
	}{
		{host("api.example"), "evil.example", "api.example", true},
		{host(), "docs.example:8443", "docs.example", true},
		{host("*.example"), "app.example", "app.example", true},
		{host("*.example"), "internal.other", "", false},
	} {
		got, err := specReadHost(c.route, c.caller)
		if (err == nil) != c.ok || got != c.want {
			t.Errorf("caller %s: got %q, %v; want %q (ok %v)", c.caller, got, err, c.want, c.ok)
		}
	}
}
