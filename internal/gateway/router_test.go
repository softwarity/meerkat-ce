package gateway

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/softwarity/meerkat/internal/auth"
	"github.com/softwarity/meerkat/internal/certs"
	"github.com/softwarity/meerkat/internal/routing"
	"github.com/softwarity/meerkat/internal/session"
	"github.com/softwarity/meerkat/internal/store"
	"github.com/softwarity/meerkat/internal/store/dbtest"
)

func pathRoute(id, name string, order int, pattern, upstream string, filters ...routing.Spec) store.Route {
	return store.Route{
		ID: id, Name: name, Order: order, Enabled: true, Upstream: upstream,
		Predicates: []routing.Spec{{Type: "path", Args: map[string]any{"patterns": pattern}}},
		Filters:    filters,
	}
}

// testing.TB, not *testing.T: the benchmarks build routers the same way, and
// a helper that only one of the two can call is a helper that gets copied.
func newRouter(t testing.TB, routes ...store.Route) *Router {
	t.Helper()
	st, err := store.OpenAt(t.TempDir(), dbtest.URL(t))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	for _, r := range routes {
		if err := st.SaveRoute(context.Background(), r); err != nil {
			t.Fatalf("SaveRoute: %v", err)
		}
	}
	rt := New(st, session.NewManager(st))
	if err := rt.Reload(context.Background()); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	return rt
}

func get(t *testing.T, rt *Router, path string) (*http.Response, string) {
	t.Helper()
	srv := httptest.NewServer(rt)
	t.Cleanup(srv.Close)
	res, err := http.Get(srv.URL + path)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	body, err := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return res, string(body)
}

func htmlUpstream(t *testing.T, wantPath string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != wantPath {
			http.NotFound(w, r)
			return
		}
		if xf := r.Header.Get("X-Forwarded-For"); xf == "" {
			t.Error("missing X-Forwarded-For on upstream request")
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, `<html><head></head><body>ok</body></html>`)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestProxiesWithStripPrefixAndInjection(t *testing.T) {
	upstream := htmlUpstream(t, "/page")
	r := pathRoute("r1", "demo", 1, "/demo/**", upstream.URL,
		routing.Spec{Type: "strip-prefix", Args: map[string]any{"parts": 1}},
	)
	// Injection rides the UI options now (the generic inject-head filter is gone).
	r.IsUI = true
	r.UI = &store.RouteUI{Injections: []store.Injection{{Kind: "js", Code: "meerkat()", Position: "head-start"}}}
	rt := newRouter(t, r)
	res, body := get(t, rt, "/demo/page")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", res.StatusCode)
	}
	// Every UI page also carries the agent: it watches the session, so no
	// route opts out of it.
	want := "<html><head><script>\nmeerkat()\n</script>\n</head><body>" +
		`<script defer src="/meerkat/page.js?v=` + auth.ChromeVersion + `"></script>` + "ok</body></html>"
	if body != want {
		t.Fatalf("got %q, want %q", body, want)
	}
}

func TestUpstreamBasePathComposesWithStrip(t *testing.T) {
	upstream := htmlUpstream(t, "/base/page")
	// Upstream carries a base path: strip works on the REQUEST path, then the
	// base path is prepended - /demo/page -> /page -> /base/page.
	rt := newRouter(t, pathRoute("r1", "demo", 1, "/demo/**", upstream.URL+"/base",
		routing.Spec{Type: "strip-prefix", Args: map[string]any{"parts": 1}},
	))
	if res, _ := get(t, rt, "/demo/page"); res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", res.StatusCode)
	}
}

func TestFirstMatchWinsInOrder(t *testing.T) {
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "A")
	}))
	t.Cleanup(a.Close)
	b := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "B")
	}))
	t.Cleanup(b.Close)

	rt := newRouter(t,
		pathRoute("r2", "wide", 2, "/**", b.URL),
		pathRoute("r1", "narrow", 1, "/api/**", a.URL),
	)
	if _, body := get(t, rt, "/api/x"); body != "A" {
		t.Fatalf("/api/x routed to %q, want A", body)
	}
	if _, body := get(t, rt, "/other"); body != "B" {
		t.Fatalf("/other routed to %q, want B", body)
	}
}

func TestMultiplePredicatesAreANDed(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "hit")
	}))
	t.Cleanup(up.Close)
	r := pathRoute("r1", "and", 1, "/api/**", up.URL)
	r.Predicates = append(r.Predicates, routing.Spec{Type: "method", Args: map[string]any{"methods": "POST"}})
	rt := newRouter(t, r)

	if res, _ := get(t, rt, "/api/x"); res.StatusCode != http.StatusNotFound {
		t.Fatalf("GET matched a POST-only route: %d", res.StatusCode)
	}
	srv := httptest.NewServer(rt)
	t.Cleanup(srv.Close)
	res, err := http.Post(srv.URL+"/api/x", "text/plain", strings.NewReader("x"))
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("POST should match: %d", res.StatusCode)
	}
}

func TestCanaryWeightsEndToEnd(t *testing.T) {
	stable := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "stable")
	}))
	t.Cleanup(stable.Close)
	canary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "canary")
	}))
	t.Cleanup(canary.Close)

	rStable := pathRoute("r1", "stable", 1, "/app/**", stable.URL)
	rStable.Predicates = append(rStable.Predicates, routing.Spec{Type: "weight", Args: map[string]any{"group": "app", "weight": 9}})
	rCanary := pathRoute("r2", "canary", 2, "/app/**", canary.URL)
	rCanary.Predicates = append(rCanary.Predicates, routing.Spec{Type: "weight", Args: map[string]any{"group": "app", "weight": 1}})

	rt := newRouter(t, rStable, rCanary)
	draws := []float64{0.05, 0.5, 0.89, 0.91, 0.99}
	i := 0
	rt.lottery = func() float64 { v := draws[i%len(draws)]; i++; return v }

	got := make([]string, 0, len(draws))
	for range draws {
		_, body := get(t, rt, "/app/x")
		got = append(got, body)
	}
	want := []string{"stable", "stable", "stable", "canary", "canary"}
	for j := range want {
		if got[j] != want[j] {
			t.Fatalf("draw %v routed to %q, want %q (all: %v)", draws[j], got[j], want[j], got)
		}
	}
}

func TestRedirectRoute(t *testing.T) {
	r := store.Route{
		ID: "r1", Name: "moved", Order: 1, Enabled: true, Upstream: "http://unused.invalid",
		Predicates: []routing.Spec{{Type: "path", Args: map[string]any{"patterns": "/old/**"}}},
		Filters:    []routing.Spec{{Type: "redirect", Args: map[string]any{"location": "/new", "status": 301}}},
	}
	rt := newRouter(t, r)
	srv := httptest.NewServer(rt)
	t.Cleanup(srv.Close)
	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	res, err := noRedirect.Get(srv.URL + "/old/x")
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != 301 || res.Header.Get("Location") != "/new" {
		t.Fatalf("redirect: %d %q", res.StatusCode, res.Header.Get("Location"))
	}
}

func TestResponseHeaderFilters(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Server", "leaky")
		_, _ = io.WriteString(w, "ok")
	}))
	t.Cleanup(up.Close)
	rt := newRouter(t, pathRoute("r1", "hardened", 1, "/**", up.URL,
		routing.Spec{Type: "remove-response-header", Args: map[string]any{"name": "Server"}},
		routing.Spec{Type: "set-response-header", Args: map[string]any{"name": "X-Frame-Options", "value": "DENY"}},
	))
	res, _ := get(t, rt, "/x")
	if res.Header.Get("Server") != "" || res.Header.Get("X-Frame-Options") != "DENY" {
		t.Fatalf("response headers wrong: %+v", res.Header)
	}
}

// TestBrokenRouteIsLeftOutAndMarked: a route that does not compile is left out
// and named, and every other route keeps serving.
//
// This used to abort the whole reload, which on a RUNNING gateway kept the last
// good table - defensible - but at STARTUP meant a process that would not boot:
// one route naming a brick this build does not know, and the gateway was down
// with every other route. That is not hypothetical. The admin API refuses a bad
// route at save time, so a stored one can only come from elsewhere: a
// configuration imported from another version (the import writes routes without
// that check), a restore, an image rolled back past the brick a route names.
//
// So it is left out, logged, and REPORTED - Problems() is what the console
// reads. A route that quietly stops existing is a support call.
func TestBrokenRouteIsLeftOutAndMarked(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	t.Cleanup(up.Close)
	st, err := store.OpenAt(t.TempDir(), dbtest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	if err := st.SaveRoute(ctx, pathRoute("r1", "good", 1, "/**", up.URL)); err != nil {
		t.Fatal(err)
	}
	rt := New(st, nil)
	if err := rt.Reload(ctx); err != nil {
		t.Fatal(err)
	}

	// A route this build cannot compile arrives - here an unknown filter, which
	// is exactly what a rollback past a brick looks like.
	// Ahead of the catch-all, or it would never be the one to match and the
	// fallthrough below would prove nothing.
	broken := pathRoute("r2", "broken", 0, "/a/**", up.URL)
	broken.Filters = []routing.Spec{{Type: "no-such-brick"}}
	if err := st.SaveRoute(ctx, broken); err != nil {
		t.Fatal(err)
	}
	if err := rt.Reload(ctx); err != nil {
		t.Fatalf("one bad route must not fail the reload: %v", err)
	}
	problems := rt.Problems()
	if msg := problems["r2"]; msg == "" {
		t.Fatal("the route was left out with nothing said about it")
	} else if !strings.Contains(msg, "no-such-brick") {
		t.Errorf("the problem does not name what is wrong: %q", msg)
	}
	if _, ok := problems["r1"]; ok {
		t.Errorf("a sound route was reported as a problem: %v", problems)
	}
	// The rest of the table serves.
	if res, _ := get(t, rt, "/x"); res.StatusCode != http.StatusOK {
		t.Fatalf("the sound route stopped serving: %d", res.StatusCode)
	}
	// And it does not hand ITS paths to the next route in silence: falling
	// through is the right answer to an access refusal, not to a defect. It
	// keeps matching and says the service is unavailable.
	if res, _ := get(t, rt, "/a/thing"); res.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("a broken route let its traffic fall elsewhere: %d", res.StatusCode)
	}

	// Mended, it stops being reported.
	broken.Filters = nil
	if err := st.SaveRoute(ctx, broken); err != nil {
		t.Fatal(err)
	}
	if err := rt.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	if len(rt.Problems()) != 0 {
		t.Errorf("a mended route is still reported: %v", rt.Problems())
	}

	// A route whose PREDICATES are what failed cannot match anything, so there
	// is nothing to answer with and it is gone entirely - reported all the same.
	noPreds := store.Route{
		ID: "r3", Name: "unmatchable", Order: 3, Enabled: true, Upstream: up.URL,
		Predicates: []routing.Spec{{Type: "path", Args: map[string]any{"patterns": "/a/**/b"}}},
	}
	if err := st.SaveRoute(ctx, noPreds); err != nil {
		t.Fatal(err)
	}
	if err := rt.Reload(ctx); err != nil {
		t.Fatalf("a route with broken predicates must not fail the reload: %v", err)
	}
	if rt.Problems()["r3"] == "" {
		t.Error("the unmatchable route was not reported")
	}
	if res, _ := get(t, rt, "/x"); res.StatusCode != http.StatusOK {
		t.Fatalf("the sound route stopped serving: %d", res.StatusCode)
	}
}

func TestAuthenticatedRouteGating(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "secret")
	}))
	t.Cleanup(upstream.Close)

	st, err := store.OpenAt(t.TempDir(), dbtest.URL(t))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	if err := st.CreateUser(ctx, store.User{ID: "u1", Username: "admin", Enabled: true, PasswordHash: "x"}); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	secure := pathRoute("r1", "secure", 1, "/secure/**", upstream.URL)
	secure.Access = store.Access{Level: store.AccessAuth}
	if err := st.SaveRoute(ctx, secure); err != nil {
		t.Fatalf("SaveRoute: %v", err)
	}
	sm := session.NewManager(st)
	rt := New(st, sm)
	if err := rt.Reload(ctx); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	srv := httptest.NewServer(rt)
	t.Cleanup(srv.Close)

	req, _ := http.NewRequest("GET", srv.URL+"/secure/x?a=1", nil)
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	res, err := noRedirect.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/login?next=%2Fsecure%2Fx%3Fa%3D1" {
		t.Fatalf("anonymous HTML: %d %q", res.StatusCode, res.Header.Get("Location"))
	}

	res, err = http.Get(srv.URL + "/secure/api")
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anonymous API: %d, want 401", res.StatusCode)
	}

	rec := httptest.NewRecorder()
	if _, err := sm.Issue(ctx, rec, httptest.NewRequest("POST", "/login", nil), "u1"); err != nil {
		t.Fatalf("Issue: %v", err)
	}
	req, _ = http.NewRequest("GET", srv.URL+"/secure/x", nil)
	req.AddCookie(rec.Result().Cookies()[0])
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK || string(body) != "secret" {
		t.Fatalf("authenticated: %d %q", res.StatusCode, body)
	}
}

func TestUpstreamDownIs502(t *testing.T) {
	rt := newRouter(t, pathRoute("r1", "down", 1, "/down/**", "http://127.0.0.1:1"))
	res, body := get(t, rt, "/down")
	if res.StatusCode != http.StatusBadGateway || !strings.Contains(body, "upstream unavailable") {
		t.Fatalf("%d %q", res.StatusCode, body)
	}
}

func TestReloadPicksUpChanges(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "up")
	}))
	t.Cleanup(up.Close)

	st, err := store.OpenAt(t.TempDir(), dbtest.URL(t))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	rt := New(st, nil)
	if err := rt.Reload(context.Background()); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	srv := httptest.NewServer(rt)
	t.Cleanup(srv.Close)

	res, err := http.Get(srv.URL + "/new")
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("before reload: %d, want 404", res.StatusCode)
	}
	if err := st.SaveRoute(context.Background(), pathRoute("r1", "new", 1, "/new/**", up.URL)); err != nil {
		t.Fatalf("SaveRoute: %v", err)
	}
	if err := rt.Reload(context.Background()); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	res, err = http.Get(srv.URL + "/new")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK || string(body) != "up" {
		t.Fatalf("after reload: %d %q", res.StatusCode, body)
	}
}

// TestCatchAllRouteTraps: the TRAP (ROUTE-10) is an ordinary route - a "/**"
// catch-all ordered LAST. Whatever the routes above did not match lands on it,
// "/" included, any method; without such a route, unmatched is a plain 404.
func TestCatchAllRouteTraps(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("trapped"))
	}))
	t.Cleanup(up.Close)

	st, err := store.OpenAt(t.TempDir(), dbtest.URL(t))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	if err := st.SaveRoute(ctx, pathRoute("r1", "demo", 1, "/demo/**", up.URL+"/unused")); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveRoute(ctx, pathRoute("trap", "trap", 2, "/**", up.URL)); err != nil {
		t.Fatal(err)
	}
	rt := New(st, nil)
	if err := rt.Reload(ctx); err != nil {
		t.Fatal(err)
	}

	for _, req := range []*http.Request{
		httptest.NewRequest("GET", "/", nil),
		httptest.NewRequest("POST", "/nope", nil),
	} {
		rec := httptest.NewRecorder()
		rt.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || rec.Body.String() != "trapped" {
			t.Fatalf("%s %s: %d %q, want the catch-all to trap it", req.Method, req.URL.Path, rec.Code, rec.Body.String())
		}
	}
}

// hangingUpstream accepts the request and never answers it.
func hangingUpstream(t *testing.T) string {
	t.Helper()
	release := make(chan struct{})
	up := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		<-release // hang until the test ends
	}))
	t.Cleanup(func() { close(release); up.Close() })
	return up.URL
}

// TestUpstreamHangIs504: an upstream that never answers its headers gets a 504
// (Gateway Timeout) at the route's response bound, not before and not much
// after, thanks to the transport's ResponseHeaderTimeout (ROUTE-07). A 502
// stays for an upstream that cannot be reached at all.
func TestUpstreamHangIs504(t *testing.T) {
	// The route says how long it will wait, which is the point of ROUTE-07:
	// one global bound meant the slowest legitimate endpoint in an
	// installation set the wait for every other one.
	route := pathRoute("r1", "hang", 1, "/**", hangingUpstream(t))
	route.Timeouts = &store.RouteTimeouts{Response: "PT1S"}
	rt := newRouter(t, route)

	start := time.Now()
	rec := httptest.NewRecorder()
	rt.ServeHTTP(rec, httptest.NewRequest("GET", "/x", nil))
	elapsed := time.Since(start)
	if rec.Code != http.StatusGatewayTimeout {
		t.Fatalf("hanging upstream: %d, want 504", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "did not answer in time") {
		t.Errorf("the 504 does not say what happened: %q", rec.Body.String())
	}
	if elapsed < 900*time.Millisecond {
		t.Errorf("504 after %v - the gateway gave up before the route's bound", elapsed)
	}
	if elapsed > 3*time.Second {
		t.Fatalf("504 took %v - the route's own bound did not hold", elapsed)
	}
}

// A refused connection is the upstream being down, not slow: 502, at once.
//
// Port 1 on loopback, not a test server closed on purpose: a closed server's
// port goes back to the ephemeral pool, and on a busy CI another test's
// listener picked it up and never answered - a 504, a test failing on luck.
// Port 1 is never handed out as an ephemeral port and nothing listens there.
func TestUpstreamRefusingIs502(t *testing.T) {
	route := pathRoute("r1", "refused", 1, "/**", "http://127.0.0.1:1")
	route.Timeouts = &store.RouteTimeouts{Response: "PT5S"}
	rt := newRouter(t, route)

	start := time.Now()
	res, body := get(t, rt, "/x")
	if res.StatusCode != http.StatusBadGateway || !strings.Contains(body, "upstream unavailable") {
		t.Fatalf("refused connection: %d %q, want 502", res.StatusCode, body)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Errorf("502 took %v - a refused connection waited for the response bound", elapsed)
	}
}

// A TLS handshake that never completes is the connect bound running out, not
// the response one: 502.
func TestUpstreamSilentHandshakeIs502(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			t.Cleanup(func() { _ = c.Close() }) // accepted, never a word of TLS
		}
	}()
	route := pathRoute("r1", "mute", 1, "/**", "https://"+ln.Addr().String())
	route.Timeouts = &store.RouteTimeouts{Connect: "PT1S", Response: "PT10S"}
	rt := newRouter(t, route)
	res, _ := get(t, rt, "/x")
	if res.StatusCode != http.StatusBadGateway {
		t.Fatalf("silent TLS handshake: %d, want 502", res.StatusCode)
	}
}

// No connection within the connect bound is unreachable, not slow: 502 near
// the connect bound, never the response one.
func TestUpstreamUnreachableIs502(t *testing.T) {
	// A non-routable address: the SYN goes nowhere (or the network says at
	// once it cannot get there, which is the same answer sooner).
	route := pathRoute("r1", "unreachable", 1, "/**", "http://10.255.255.1:81")
	route.Timeouts = &store.RouteTimeouts{Connect: "PT1S", Response: "PT10S"}
	rt := newRouter(t, route)

	start := time.Now()
	res, _ := get(t, rt, "/x")
	if res.StatusCode != http.StatusBadGateway {
		t.Fatalf("unreachable upstream: %d, want 502", res.StatusCode)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("502 took %v - the connect bound did not hold", elapsed)
	}
}

// Routes naming the same bounds SHARE a transport, and a transport is a
// connection pool: one per route would multiply the sockets held against every
// upstream by the number of routes pointing at it.
func TestRoutesWithTheSameBoundsShareAPool(t *testing.T) {
	a := transportFor(store.DefaultConnectTimeout, store.DefaultResponseTimeout)
	b := transportFor(store.DefaultConnectTimeout, store.DefaultResponseTimeout)
	if a != b {
		t.Error("two routes on the defaults got two connection pools")
	}
	if c := transportFor(2*time.Second, store.DefaultResponseTimeout); c == a {
		t.Error("a route that asked for something else got the shared pool anyway")
	}
}

// Under concurrent load the pool REUSES its connections: rounds of parallel
// requests after the first must not dial again. With 8 idle connections kept
// per upstream, every round past the first reopened all but eight - a TCP
// handshake per request, which capped the gateway at a seventh of what the
// same core carries and ran out of ports on a long burst (see idlePerUpstream).
func TestTheUpstreamPoolKeepsWhatABurstOpened(t *testing.T) {
	var dials atomic.Int64
	up := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	up.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		if s == http.StateNew {
			dials.Add(1)
		}
	}
	up.Start()
	t.Cleanup(up.Close)

	// Bounds no other test names, so this pool starts empty.
	rt := transportFor(3*time.Second+7*time.Millisecond, 11*time.Second+3*time.Millisecond)
	const parallel, rounds = 64, 5
	for round := 0; round < rounds; round++ {
		var wg sync.WaitGroup
		// Every request holds its connection until all of them have one, so
		// the round really needs `parallel` connections at the same time.
		gate := make(chan struct{})
		for i := 0; i < parallel; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				req, _ := http.NewRequest(http.MethodGet, up.URL, nil)
				res, err := rt.RoundTrip(req)
				if err != nil {
					t.Error(err)
					return
				}
				<-gate
				_, _ = io.Copy(io.Discard, res.Body)
				_ = res.Body.Close()
			}()
		}
		time.Sleep(50 * time.Millisecond)
		close(gate)
		wg.Wait()
	}
	if got := dials.Load(); got > parallel {
		t.Fatalf("%d rounds of %d parallel requests dialled %d connections, want at most %d: "+
			"the pool closes what a burst opened and pays a handshake per request", rounds, parallel, got, parallel)
	}
}

// resolveLocale: cookie first, then Accept-Language (exact then base), then
// the route's first code.
func TestResolveLocale(t *testing.T) {
	codes := []string{"en-US", "fr-FR", "de"}
	mk := func(cookie, accept string) *http.Request {
		req := httptest.NewRequest("GET", "/", nil)
		if cookie != "" {
			req.AddCookie(&http.Cookie{Name: "MEERKAT_LANG", Value: cookie})
		}
		if accept != "" {
			req.Header.Set("Accept-Language", accept)
		}
		return req
	}
	cases := []struct{ cookie, accept, want string }{
		{"fr-FR", "", "fr-FR"},
		{"fr", "", "fr-FR"},      // base-language cookie picks the region variant
		{"es", "de;q=0.9", "de"}, // unknown cookie falls to Accept-Language
		{"", "fr-CA,en;q=0.8", "fr-FR"},
		{"", "es,pt", "en-US"}, // nothing matches: first code
		{"", "", "en-US"},
	}
	for _, c := range cases {
		if got := resolveLocale(mk(c.cookie, c.accept), codes); got != c.want {
			t.Errorf("resolveLocale(cookie=%q accept=%q) = %q, want %q", c.cookie, c.accept, got, c.want)
		}
	}
}

// Locale mechanisms belong to a PAGE. A service route reads Accept-Language,
// which every route carries with the caller's own language in front, so there
// is nothing for it to choose: anything else is refused rather than quietly
// configured and never used.
func TestValidateLocales(t *testing.T) {
	mk := func(isUI bool, mech, header, param string) store.Route {
		return store.Route{IsUI: isUI, Upstream: "http://up",
			Locales: &store.LocalesConfig{Mechanism: mech, Header: header, Param: param}}
	}
	if err := Validate(mk(true, "query", "", "lg")); err != nil {
		t.Fatalf("valid locales refused: %v", err)
	}
	for _, mech := range []string{"query", "path", "script", "custom"} {
		if err := Validate(mk(false, mech, "X-Locale", "lg")); err == nil {
			t.Errorf("%s mechanism accepted on a service route", mech)
		}
	}
	// Accept-Language, and saying nothing, are the two a service route may do.
	if err := Validate(mk(false, "accept", "", "")); err != nil {
		t.Fatalf("Accept-Language refused on a service route: %v", err)
	}
	if err := Validate(mk(false, "", "", "")); err != nil {
		t.Fatalf("a service route with no mechanism refused: %v", err)
	}
	// And it declares no language: it serves no page to write in one.
	speaking := mk(false, "", "", "")
	speaking.Locales.Speaks = []string{"fr"}
	if err := Validate(speaking); err == nil {
		t.Error("a service route was allowed to declare a language")
	}
	if err := Validate(mk(true, "header", "", "")); err == nil {
		t.Fatal("header is not a mechanism anymore (always sent)")
	}
	if err := Validate(mk(true, "custom", "X Locale", "")); err == nil {
		t.Fatal("bad custom header accepted")
	}
	// The script is a mechanism like the others - it carries the change to the
	// PAGE - so it has to pass validation, and it only makes sense where there
	// is a page.
	if err := Validate(mk(true, store.LocaleScript, "", "")); err != nil {
		t.Fatalf("the script mechanism was refused on a UI route: %v", err)
	}
	if err := Validate(mk(false, store.LocaleScript, "", "")); err == nil {
		t.Fatal("the script mechanism was accepted on a route that serves no page")
	}
}

// Accept-Language promotion: the resolved locale lands first, the caller's
// other preferences stay behind, duplicates are dropped.
func TestPromoteLocale(t *testing.T) {
	cases := []struct{ orig, loc, want string }{
		{"", "fr", "fr"},
		{"en-US,en;q=0.8", "fr", "fr, en-US, en;q=0.8"},
		{"fr;q=0.5,en;q=0.8", "fr", "fr, en;q=0.8"},
		{"de", "de", "de"},
	}
	for _, c := range cases {
		if got := promoteLocale(c.orig, c.loc); got != c.want {
			t.Errorf("promoteLocale(%q, %q) = %q, want %q", c.orig, c.loc, got, c.want)
		}
	}
}

// Identity forwarding validates its mechanism, attributes and mapped names.
func TestValidateIdentity(t *testing.T) {
	mk := func(mech string, attrs ...store.IdentityAttr) store.Route {
		return store.Route{Upstream: "http://up",
			Identity: &store.IdentityForward{Mechanism: mech, Attributes: attrs}}
	}
	if err := Validate(mk("headers", store.IdentityAttr{Field: "username", As: "X-User"})); err != nil {
		t.Fatalf("valid headers identity refused: %v", err)
	}
	if err := Validate(mk("jwt", store.IdentityAttr{Field: "roles", As: "role_list", AsJSON: true})); err != nil {
		t.Fatalf("valid jwt identity refused: %v", err)
	}
	if err := Validate(mk("signed-jwt", store.IdentityAttr{Field: "username"})); err != nil {
		t.Fatalf("valid signed-jwt refused: %v", err)
	}
	badAlg := mk("signed-jwt", store.IdentityAttr{Field: "username"})
	badAlg.Identity.Algorithm = "HS256"
	if err := Validate(badAlg); err == nil {
		t.Fatal("bad signature algorithm accepted")
	}
	if err := Validate(mk("carrier-pigeon")); err == nil {
		t.Fatal("unknown mechanism accepted")
	}
	// A name that could be a custom field passes HERE: the list of those is
	// configuration, and this function is pure on a route. What it still
	// refuses is a name that could not be a field at all - and the admin API
	// checks the rest against the definitions, where there is a store to ask.
	if err := Validate(mk("headers", store.IdentityAttr{Field: "shoe size"})); err == nil {
		t.Fatal("a name that cannot be a field was accepted")
	}
	if err := Validate(mk("headers", store.IdentityAttr{Field: "employeeNumber"})); err != nil {
		t.Fatalf("a name that could be a custom field was refused: %v", err)
	}
	if err := Validate(mk("headers", store.IdentityAttr{Field: "email", As: "not a header"})); err == nil {
		t.Fatal("bad header name accepted")
	}
	if err := Validate(mk("jwt", store.IdentityAttr{Field: "email", As: "bad claim"})); err == nil {
		t.Fatal("bad claim name accepted")
	}
	if err := Validate(mk("headers", store.IdentityAttr{Field: "username"}, store.IdentityAttr{Field: "username"})); err == nil {
		t.Fatal("duplicate attribute accepted")
	}
	bad := mk("jwt", store.IdentityAttr{Field: "username"})
	bad.Identity.TTL = "banana"
	if err := Validate(bad); err == nil {
		t.Fatal("bad ttl accepted")
	}
	// The audience belongs to the tokens: a jwt or signed-jwt route may name
	// one, headers have no token to carry it, and an oidc client holds its own.
	aud := mk("signed-jwt", store.IdentityAttr{Field: "username"})
	aud.Identity.Audience = "api://orders"
	if err := Validate(aud); err != nil {
		t.Fatalf("valid audience refused: %v", err)
	}
	// The default is the route's name, which may hold a space: so may the
	// audience that stands in for it.
	aud.Identity.Audience = "GeoServer OGC"
	if err := Validate(aud); err != nil {
		t.Fatalf("audience with a space inside refused: %v", err)
	}
	aud.Identity.Audience = "line\nbreak"
	if err := Validate(aud); err == nil || !strings.Contains(err.Error(), "control character") {
		t.Fatalf("audience with a control character: %v", err)
	}
	onHeaders := mk("headers", store.IdentityAttr{Field: "username"})
	onHeaders.Identity.Audience = "orders"
	if err := Validate(onHeaders); err == nil || !strings.Contains(err.Error(), "takes no audience") {
		t.Fatalf("audience on headers: %v", err)
	}
}

// The aud is the route's name unless the route names one: an application
// that checks its own value, or a route renamed without its tokens changing.
func TestIdentityClaimsAudience(t *testing.T) {
	cfg := store.IdentityForward{Mechanism: "jwt"}
	if got := identityClaims(cfg, "orders", "iss", identityData{})["aud"]; got != "orders" {
		t.Fatalf("default aud = %v, want the route name", got)
	}
	cfg.Audience = "api://orders"
	if got := identityClaims(cfg, "orders", "iss", identityData{})["aud"]; got != "api://orders" {
		t.Fatalf("aud = %v, want the route's audience", got)
	}
}

// Identity forwarding rides EVERY request of the route, HTML navigations and
// API calls alike (a UI route's page and its /api calls share the pipe):
// headers reach the upstream, spoofed inbound values are purged, anonymous
// requests carry nothing.
func TestIdentityForwardHeadersReachUpstream(t *testing.T) {
	st, err := store.OpenAt(t.TempDir(), dbtest.URL(t))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	if err := st.CreateUser(ctx, store.User{ID: "u1", Username: "neo", Email: "neo@io",
		Timezone: "Europe/Paris", Enabled: true, PasswordHash: "x"}); err != nil {
		t.Fatal(err)
	}
	sm := session.NewManager(st)

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "user="+r.Header.Get("username")+
			";remote="+r.Header.Get(RemoteUserHeader)+
			";mail="+r.Header.Get("X-Mail")+
			";tenant="+r.Header.Get("tenant"))
	}))
	t.Cleanup(upstream.Close)

	route := store.Route{ID: "r", Name: "r", Enabled: true, Upstream: upstream.URL,
		Predicates: []routing.Spec{{Type: "path", Args: map[string]any{"patterns": []any{"/**"}}}},
		Identity: &store.IdentityForward{Mechanism: "headers", Attributes: []store.IdentityAttr{
			{Field: "username"}, {Field: "email", As: "X-Mail"},
		}}}
	if err := st.SaveRoute(ctx, route); err != nil {
		t.Fatal(err)
	}
	rt := New(st, sm)
	if err := rt.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(rt)
	t.Cleanup(srv.Close)

	rec := httptest.NewRecorder()
	if _, err := sm.Issue(ctx, rec, httptest.NewRequest("POST", "/login", nil), "u1"); err != nil {
		t.Fatalf("Issue: %v", err)
	}
	cookie := rec.Result().Cookies()[0]

	call := func(withSession bool) string {
		req, _ := http.NewRequest("GET", srv.URL+"/get", nil)
		// Spoofing attempts: the gateway must purge these.
		req.Header.Set("username", "hacker")
		req.Header.Set("tenant", "EvilCorp")
		if withSession {
			req.AddCookie(cookie)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		return string(body)
	}

	// Only the selected attributes travel: username (default name) and email
	// (mapped to X-Mail); the unselected tenant is purged (the inbound spoof is
	// dropped and nothing is written back). The username ALSO travels as
	// REMOTE_USER, which is the header applications already read.
	if got := call(true); got != "user=neo;remote=neo;mail=neo@io;tenant=" {
		t.Fatalf("signed-in forwarding wrong: %q", got)
	}
	if got := call(false); got != "user=;remote=;mail=;tenant=" {
		t.Fatalf("anonymous request must carry no identity: %q", got)
	}
}

// A multiple choice is a line in a header and an array in a token: the same
// value, in the form each transport can carry.
func TestAMultipleChoiceIsAnArrayInAToken(t *testing.T) {
	d := identityData{Fields: map[string]string{"regions": "FR,ES", "cc": "B200"},
		Arrays: map[string]bool{"regions": true}}
	cfg := store.IdentityForward{Mechanism: "jwt", Attributes: []store.IdentityAttr{{Field: "regions"}, {Field: "cc"}}}
	claims := identityClaims(cfg, "r", "iss", d)
	if got, ok := claims["regions"].([]string); !ok || len(got) != 2 || got[0] != "FR" || got[1] != "ES" {
		t.Fatalf("regions claim = %#v, want [FR ES]", claims["regions"])
	}
	if claims["cc"] != "B200" {
		t.Fatalf("a plain field became %#v", claims["cc"])
	}
	cfg.Mechanism = "headers"
	seen := false
	for _, h := range identityHeaderPairs(cfg, d) {
		if h.Name == "regions" {
			seen = true
		}
		if h.Name == "regions" && h.Value != "FR,ES" {
			t.Fatalf("regions header = %q, want FR,ES", h.Value)
		}
	}
	if !seen {
		t.Fatal("no regions header")
	}
}

// An organisation's own field travels like an account's (MODEL-03): named on
// the route, read from the session's organisation, and an inbound header of
// the same name is purged rather than believed.
func TestATenantFieldReachesUpstream(t *testing.T) {
	st, err := store.OpenAt(t.TempDir(), dbtest.URL(t))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	if err := st.CreateUser(ctx, store.User{ID: "u1", Username: "neo", Enabled: true, PasswordHash: "x",
		Fields: map[string]string{"costCenter": "B200"}}); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveMembership(ctx, store.Membership{UserID: "u1", TenantID: store.DefaultTenantID,
		Type: store.MemberUser, Enabled: true, BusinessAccess: store.BusinessAccess{Inherited: true}}); err != nil {
		t.Fatal(err)
	}
	tn, err := st.GetTenant(ctx, store.DefaultTenantID)
	if err != nil {
		t.Fatal(err)
	}
	tn.Fields = map[string]string{"plan": "premium"}
	if err := st.SaveTenant(ctx, tn); err != nil {
		t.Fatal(err)
	}
	sm := session.NewManager(st)

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "plan="+r.Header.Get("X-Plan")+";cc="+r.Header.Get("costCenter"))
	}))
	t.Cleanup(upstream.Close)
	route := store.Route{ID: "r", Name: "r", Enabled: true, Upstream: upstream.URL,
		Predicates: []routing.Spec{{Type: "path", Args: map[string]any{"patterns": []any{"/**"}}}},
		Identity: &store.IdentityForward{Mechanism: "headers", Attributes: []store.IdentityAttr{
			{Field: "plan", As: "X-Plan"}, {Field: "costCenter"},
		}}}
	if err := st.SaveRoute(ctx, route); err != nil {
		t.Fatal(err)
	}
	rt := New(st, sm)
	if err := rt.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(rt)
	t.Cleanup(srv.Close)

	rec := httptest.NewRecorder()
	if _, err := sm.Issue(ctx, rec, httptest.NewRequest("POST", "/login", nil), "u1"); err != nil {
		t.Fatalf("Issue: %v", err)
	}
	call := func(withSession bool) string {
		req, _ := http.NewRequest("GET", srv.URL+"/get", nil)
		req.Header.Set("X-Plan", "enterprise")
		if withSession {
			req.AddCookie(rec.Result().Cookies()[0])
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		return string(body)
	}
	if got := call(true); got != "plan=premium;cc=B200" {
		t.Fatalf("signed-in forwarding wrong: %q", got)
	}
	if got := call(false); got != "plan=;cc=" {
		t.Fatalf("an anonymous request carried a tenant field, or the spoof survived: %q", got)
	}
}

// TestIdentityForwardJWT: the jwt mechanism carries the selected attributes as
// claims in an Authorization: Bearer token, purges an inbound Authorization
// spoof, and writes nothing for an anonymous caller.
func TestIdentityForwardJWT(t *testing.T) {
	st, err := store.OpenAt(t.TempDir(), dbtest.URL(t))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	if err := st.CreateUser(ctx, store.User{ID: "u1", Username: "neo", Email: "neo@io",
		Enabled: true, PasswordHash: "x"}); err != nil {
		t.Fatal(err)
	}
	sm := session.NewManager(st)

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, r.Header.Get("Authorization"))
	}))
	t.Cleanup(upstream.Close)

	route := store.Route{ID: "r", Name: "orders", Enabled: true, Upstream: upstream.URL,
		Predicates: []routing.Spec{{Type: "path", Args: map[string]any{"patterns": []any{"/**"}}}},
		Identity: &store.IdentityForward{Mechanism: "jwt", Attributes: []store.IdentityAttr{
			{Field: "username", As: "preferred_username"},
		}}}
	if err := st.SaveRoute(ctx, route); err != nil {
		t.Fatal(err)
	}
	rt := New(st, sm)
	if err := rt.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(rt)
	t.Cleanup(srv.Close)

	rec := httptest.NewRecorder()
	if _, err := sm.Issue(ctx, rec, httptest.NewRequest("POST", "/login", nil), "u1"); err != nil {
		t.Fatalf("Issue: %v", err)
	}
	cookie := rec.Result().Cookies()[0]

	req, _ := http.NewRequest("GET", srv.URL+"/get", nil)
	req.Header.Set("Authorization", "Bearer spoofed") // must be purged
	req.AddCookie(cookie)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()

	got := string(body)
	if !strings.HasPrefix(got, "Bearer ") {
		t.Fatalf("no bearer token forwarded: %q", got)
	}
	parts := strings.Split(strings.TrimPrefix(got, "Bearer "), ".")
	if len(parts) != 3 || parts[2] != "" {
		t.Fatalf("not an unsigned JWT (header.payload.): %q", got)
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatalf("decode payload: %v", err)
	}
	var claims map[string]any
	if err := json.Unmarshal(payload, &claims); err != nil {
		t.Fatalf("payload not json: %v", err)
	}
	if claims["iss"] != "meerkat" || claims["sub"] != "u1" || claims["aud"] != "orders" {
		t.Fatalf("registered claims wrong: %+v", claims)
	}
	if claims["preferred_username"] != "neo" {
		t.Fatalf("mapped attribute claim wrong: %+v", claims)
	}
	if _, ok := claims["exp"]; !ok {
		t.Fatalf("missing exp claim: %+v", claims)
	}

	// The issuer follows the application plane's public names (AUTH-06),
	// and the next request after the reload carries it.
	tls := st.RawTLS(ctx)
	tls.AppDoor = certs.Door{Names: []string{"gw.example.com", "id.example.com"}}
	if err := st.SetSetting(ctx, store.SettingTLS, tls); err != nil {
		t.Fatal(err)
	}
	if err := st.SetJWTIssuer(ctx, rt.DataAddr, "https://id.example.com"); err != nil {
		t.Fatal(err)
	}
	if err := rt.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	again, _ := http.NewRequest("GET", srv.URL+"/get", nil)
	again.AddCookie(cookie)
	res3, err := http.DefaultClient.Do(again)
	if err != nil {
		t.Fatal(err)
	}
	body3, _ := io.ReadAll(res3.Body)
	_ = res3.Body.Close()
	payload3, _ := base64.RawURLEncoding.DecodeString(strings.Split(strings.TrimPrefix(string(body3), "Bearer "), ".")[1])
	if !strings.Contains(string(payload3), `"iss":"https://id.example.com"`) {
		t.Fatalf("the issuer set is not the one signed: %s", payload3)
	}

	// Anonymous: no token at all, and the inbound spoof is gone.
	anon, _ := http.NewRequest("GET", srv.URL+"/get", nil)
	anon.Header.Set("Authorization", "Bearer spoofed")
	res2, err := http.DefaultClient.Do(anon)
	if err != nil {
		t.Fatal(err)
	}
	body2, _ := io.ReadAll(res2.Body)
	_ = res2.Body.Close()
	if strings.TrimSpace(string(body2)) != "" {
		t.Fatalf("anonymous request must carry no Authorization: %q", string(body2))
	}
}

// TestIdentityForwardSignedJWT proves the whole signed-jwt chain: the route
// forwards a token the gateway signed (ES256), and that token verifies against
// the very key the gateway publishes at /.well-known/jwks.json.
func TestIdentityForwardSignedJWT(t *testing.T) {
	st, err := store.OpenAt(t.TempDir(), dbtest.URL(t))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	if err := st.CreateUser(ctx, store.User{ID: "u1", Username: "neo", Enabled: true, PasswordHash: "x"}); err != nil {
		t.Fatal(err)
	}
	sm := session.NewManager(st)

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, r.Header.Get("Authorization"))
	}))
	t.Cleanup(upstream.Close)

	route := store.Route{ID: "r", Name: "orders", Enabled: true, Upstream: upstream.URL,
		Predicates: []routing.Spec{{Type: "path", Args: map[string]any{"patterns": []any{"/**"}}}},
		Identity: &store.IdentityForward{Mechanism: "signed-jwt", Algorithm: "ES256",
			Attributes: []store.IdentityAttr{{Field: "username", As: "preferred_username"}}}}
	if err := st.SaveRoute(ctx, route); err != nil {
		t.Fatal(err)
	}
	rt := New(st, sm)
	if err := rt.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(rt)
	t.Cleanup(srv.Close)

	// The JWKS is public and carries an ES256 EC key. It is read where the
	// internal plane mounts it: this plane serves it only when told to.
	internal := httptest.NewServer(http.HandlerFunc(rt.ServeJWKS))
	t.Cleanup(internal.Close)
	pub, kid := fetchES256JWK(t, internal.URL+JWKSPath)

	rec := httptest.NewRecorder()
	if _, err := sm.Issue(ctx, rec, httptest.NewRequest("POST", "/login", nil), "u1"); err != nil {
		t.Fatalf("Issue: %v", err)
	}
	cookie := rec.Result().Cookies()[0]
	req, _ := http.NewRequest("GET", srv.URL+"/get", nil)
	req.AddCookie(cookie)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()

	token := strings.TrimPrefix(string(body), "Bearer ")
	parts := strings.Split(token, ".")
	if len(parts) != 3 || parts[2] == "" {
		t.Fatalf("expected a signed JWT (three non-empty segments): %q", string(body))
	}
	var header map[string]any
	if err := json.Unmarshal(mustB64(t, parts[0]), &header); err != nil {
		t.Fatalf("header: %v", err)
	}
	if header["alg"] != "ES256" || header["kid"] != kid {
		t.Fatalf("header alg/kid wrong: %+v (jwks kid %q)", header, kid)
	}
	// The signature verifies against the JWKS-published key.
	h := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	sig := mustB64(t, parts[2])
	r := new(big.Int).SetBytes(sig[:32])
	s := new(big.Int).SetBytes(sig[32:])
	if !ecdsa.Verify(pub, h[:], r, s) {
		t.Fatal("forwarded token does not verify against the published JWKS key")
	}
	var claims map[string]any
	if err := json.Unmarshal(mustB64(t, parts[1]), &claims); err != nil {
		t.Fatalf("claims: %v", err)
	}
	if claims["sub"] != "u1" || claims["aud"] != "orders" || claims["preferred_username"] != "neo" {
		t.Fatalf("claims wrong: %+v", claims)
	}
}

func mustB64(t *testing.T, s string) []byte {
	t.Helper()
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		t.Fatalf("base64url %q: %v", s, err)
	}
	return b
}

// fetchES256JWK pulls the JWKS and rebuilds the ES256 EC public key.
func fetchES256JWK(t *testing.T, url string) (*ecdsa.PublicKey, string) {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatalf("GET jwks: %v", err)
	}
	defer func() { _ = res.Body.Close() }()
	var doc struct {
		Keys []map[string]string `json:"keys"`
	}
	if err := json.NewDecoder(res.Body).Decode(&doc); err != nil {
		t.Fatalf("jwks decode: %v", err)
	}
	for _, k := range doc.Keys {
		if k["alg"] != "ES256" {
			continue
		}
		// Through the parser, not by filling in X and Y: those fields are
		// deprecated as of Go 1.26, and a test that builds a key the way
		// nothing else may is a test that stops resembling the code.
		key, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(),
			uncompressed(mustB64(t, k["x"]), mustB64(t, k["y"])))
		if err != nil {
			t.Fatalf("jwks EC key: %v", err)
		}
		return key, k["kid"]
	}
	t.Fatal("no ES256 key in JWKS")
	return nil, ""
}

// uncompressed lays x and y out as an uncompressed EC point, left-padded to
// the field size - JWK strips leading zeros, an EC point is fixed-width.
func uncompressed(x, y []byte) []byte {
	const size = 32 // P-256
	point := make([]byte, 1+2*size)
	point[0] = 4
	copy(point[1+size-len(x):], x)
	copy(point[1+2*size-len(y):], y)
	return point
}

// Outgoing filters apply to what the route answers ITSELF. An identity endpoint
// built with respond is called by a browser like any other, so it needs the
// same CORS or Cache-Control headers a proxied one would - telling admins that
// outgoing filters work everywhere except here would be arbitrary.
func TestOutgoingFiltersApplyToTheRoutesOwnAnswer(t *testing.T) {
	rt := newRouter(t, store.Route{
		ID: "own", Name: "own", Enabled: true, Order: 1,
		Predicates: []routing.Spec{{Type: "path", Args: map[string]any{"patterns": []string{"/who"}}}},
		Filters: []routing.Spec{
			{Type: "respond", Args: map[string]any{"body": `{"ok":true}`}},
			// Incoming: nothing is proxied, so it has nothing to modify.
			{Type: "strip-prefix", Args: map[string]any{"parts": 1}},
			// Outgoing: must land on the answer.
			{Type: "set-response-header", Args: map[string]any{
				"name": "Access-Control-Allow-Origin", "value": "https://app.example",
			}},
		},
	})

	rec := httptest.NewRecorder()
	rt.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/who", nil))
	res := rec.Result()
	defer func() { _ = res.Body.Close() }()

	if res.StatusCode != http.StatusOK {
		t.Fatalf("status %d", res.StatusCode)
	}
	if got := res.Header.Get("Access-Control-Allow-Origin"); got != "https://app.example" {
		t.Fatalf("the outgoing filter did not apply: %q", got)
	}
	body, _ := io.ReadAll(res.Body)
	if string(body) != `{"ok":true}` {
		t.Fatalf("body mangled by the filter pass: %q", body)
	}
	if res.Header.Get("Content-Type") == "" {
		t.Fatal("the terminal's own headers must survive the filter pass")
	}
}

// Being added to an organisation must take effect on the session already open.
//
// Roles are held IN an organisation (RBAC-06), and a session opened before the
// membership existed carries none - so an administrator could tick every role
// into a group, put the account in it, and see the upstream receive no role at
// all, with nothing anywhere saying why. Sign-in adopts the only membership
// when there is exactly one; so does this, afterwards.
func TestJoiningTakesEffectOnAnOpenSession(t *testing.T) {
	st, err := store.OpenAt(t.TempDir(), dbtest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()

	if err := st.CreateUser(ctx, store.User{ID: "u1", Username: "alice", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	// A session with NO organisation on it: what someone signed in before
	// anyone put them in one is holding.
	sm := session.NewManager(st)
	cookie := issueSession(t, sm, "u1")

	echo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, r.Header.Get("roles"))
	}))
	t.Cleanup(echo.Close)

	rt := New(st, sm)
	if err := st.SaveRoute(ctx, store.Route{
		ID: "r", Name: "r", Enabled: true, Upstream: echo.URL,
		Predicates: []routing.Spec{{Type: "path", Args: map[string]any{"patterns": []string{"/**"}}}},
		Identity: &store.IdentityForward{Mechanism: "headers",
			Attributes: []store.IdentityAttr{{Field: "roles", As: "roles"}}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := rt.Reload(ctx); err != nil {
		t.Fatal(err)
	}

	call := func() string {
		req := httptest.NewRequest(http.MethodGet, "/x", nil)
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		rt.ServeHTTP(rec, req)
		body, _ := io.ReadAll(rec.Result().Body)
		return string(body)
	}

	if got := call(); got != "" {
		t.Fatalf("no organisation, no role: got %q", got)
	}

	// The administrator now does what an administrator does.
	if err := st.SaveTenant(ctx, store.Tenant{ID: "t1", Name: "Acme", Enabled: true,
		BusinessAccess: store.BusinessAccess{Inherited: true}}); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveMembership(ctx, store.Membership{UserID: "u1", TenantID: "t1",
		Type: store.MemberUser, Enabled: true,
		BusinessAccess: store.BusinessAccess{Inherited: true}}); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveRole(ctx, store.Role{Name: "ROLE_A"}); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveGroup(ctx, store.Group{ID: "g1", TenantID: "t1", Name: "ROOT",
		Roles: []string{"ROLE_A"}}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetMemberGroups(ctx, "t1", "u1", []string{"g1"}); err != nil {
		t.Fatal(err)
	}
	// These writes went straight to the store. Through the admin API they would
	// make the identity the router remembers stale by themselves (afterWrites,
	// cmd/meerkat): a test that skips the API does it by hand.
	rt.ForgetIdentities()

	// Same session, no sign-out.
	if got := call(); got != "ROLE_A" {
		t.Fatalf("the open session must pick the membership up: got %q", got)
	}
}

// One expression says what a route sends: which roles, under what names, in
// what shape. It reads as a pipeline, in the order it happens.
//
// The reason it exists is weight: 320 roles is 9 KB of header on every request
// for a service that uses three, and some upstreams refuse a header that size.
func TestRoleExpressionShapesWhatTravels(t *testing.T) {
	tags := map[string][]string{
		"ROLE_APP_BILLING":   {"BILLING"},
		"ROLE_BILLING_USER":  {"BILLING"},
		"ROLE_APP_REPORTING": {"REPORTING"},
		"ROLE_CONFIGURATOR":  {"OTHER"},
		"ROLE_PLOTTING":      {"OTHER"},
	}
	held := identityData{
		Roles:      []string{"ROLE_APP_BILLING", "ROLE_BILLING_USER", "ROLE_APP_REPORTING", "ROLE_CONFIGURATOR"},
		TagsOfRole: tags,
	}

	for _, tc := range []struct {
		name, expr, want string
	}{
		{"nothing written sends the plain list", "",
			"ROLE_APP_BILLING,ROLE_BILLING_USER,ROLE_APP_REPORTING,ROLE_CONFIGURATOR"},
		{"a JSON array", `{{json .Roles}}`,
			`["ROLE_APP_BILLING","ROLE_BILLING_USER","ROLE_APP_REPORTING","ROLE_CONFIGURATOR"]`},
		{"narrowed to a tag", `{{.Roles | .Keep "tag:BILLING" | join ","}}`,
			"ROLE_APP_BILLING,ROLE_BILLING_USER"},
		// A tag gathers roles no name pattern would - which is why the
		// selector is a tag.
		{"a tag plus one named role", `{{.Roles | .Keep "tag:OTHER" "ROLE_APP_REPORTING" | join ","}}`,
			"ROLE_APP_REPORTING,ROLE_CONFIGURATOR"},
		{"everything except a tag", `{{.Roles | .Drop "tag:BILLING" | join ","}}`,
			"ROLE_APP_REPORTING,ROLE_CONFIGURATOR"},
		{"the whole pipeline", `{{.Roles | .Keep "tag:BILLING" | cutHead "ROLE_" | join ","}}`,
			"APP_BILLING,BILLING_USER"},
		{"a head and a tail of one's own", `{{.Roles | .Keep "tag:REPORTING" | cutHead "ROLE_" | addHead "app:" | addTail ":ro" | join ";"}}`,
			"app:APP_REPORTING:ro"},
		{"lower case, as a JSON array", `{{.Roles | .Keep "tag:REPORTING" | lower | json}}`,
			`["role_app_reporting"]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := identityHeaderPairs(store.IdentityForward{
				Mechanism:  "headers",
				Attributes: []store.IdentityAttr{{Field: "roles", As: "roles", Expr: tc.expr}},
			}, held)
			if len(got) != 1 || got[0].Value != tc.want {
				t.Fatalf("got %+v, want %q", got, tc.want)
			}
		})
	}
}

// An expression is proven to run when the ROUTE IS SAVED. A verb that does not
// exist parses fine and would otherwise fail on the first request that needs
// it - on the header every request carries.
func TestRoleExpressionIsCheckedAtSaveTime(t *testing.T) {
	for _, tc := range []struct{ name, expr, wants string }{
		{"unknown verb", `{{.Roles | shout}}`, "shout"},
		{"unclosed", `{{.Roles | join ","`, "unclosed action"},
		{"a line break would forge a second header", "{{join \"\\n\" .Roles}}", "line break"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := routing.CompileRoleExpr(tc.expr); err == nil {
				t.Fatal("accepted an expression that cannot work")
			} else if !strings.Contains(err.Error(), tc.wants) {
				t.Fatalf("the error must name what is wrong (%q): %v", tc.wants, err)
			}
		})
	}
}

// A route may say what happens when someone picks a language, instead of the
// reload the button does by default (I18N-04). The script lands as a FUNCTION
// on the window - code belongs in a <script>, not quoted twice over in an HTML
// attribute - and the button looks it up by the one name both ends share.
func TestLocaleHookIsInjectedForUIRoutes(t *testing.T) {
	up := htmlUpstream(t, "/app")
	r := pathRoute("ui", "ui", 1, "/app/**", up.URL)
	r.IsUI = true
	r.Locales = &store.LocalesConfig{
		Mechanism: store.LocaleScript,
		OnChange:  "myApp.setLocale(locale);",
	}
	rt := newRouter(t, r)

	_, body := get(t, rt, "/app")
	if !strings.Contains(body, "window."+store.LocaleHookName+" = function (locale)") {
		t.Fatalf("the hook did not reach the page:\n%s", body)
	}
	if !strings.Contains(body, "myApp.setLocale(locale);") {
		t.Errorf("the route's own script is missing:\n%s", body)
	}

	// Nothing declared, nothing injected: the button reloads, as it always has.
	plain := pathRoute("ui2", "ui2", 1, "/app/**", up.URL)
	plain.IsUI = true
	_, body = get(t, newRouter(t, plain), "/app")
	if strings.Contains(body, store.LocaleHookName) {
		t.Errorf("a route that said nothing got a hook:\n%s", body)
	}

	// A script kept but the mechanism unticked: nothing runs. The list of
	// mechanisms is the switch, so untelling it does not cost the script -
	// ticking it again brings back what was written.
	off := pathRoute("ui3", "ui3", 1, "/app/**", up.URL)
	off.IsUI = true
	off.Locales = &store.LocalesConfig{OnChange: "myApp.setLocale(locale);"}
	_, body = get(t, newRouter(t, off), "/app")
	if strings.Contains(body, store.LocaleHookName) {
		t.Errorf("an unticked mechanism still injected its script:\n%s", body)
	}
}

// Where the language goes in the path, which is the whole question: after what
// the route matched on. The upstream serves an application that lives under
// the route's prefix, so /app/fr/route is a page it has and /fr/app/route is
// not. With a strip-prefix the head is already gone and the same rule puts the
// locale in front of what remains.
func TestLocalePathInsertion(t *testing.T) {
	prefixes := []string{"/app"}
	codes := []string{"en", "fr", "zh-Hans"}
	cases := []struct{ path, want string }{
		{"/app", "/app/fr"},
		{"/app/", "/app/fr/"},
		{"/app/route", "/app/fr/route"},
		{"/app/route/deep", "/app/fr/route/deep"},
		// Already carrying a locale at that spot: someone else drives it.
		{"/app/en/route", "/app/en/route"},
		{"/app/zh-Hans", "/app/zh-Hans"},
		// A segment that merely starts like one is not one.
		{"/app/energy", "/app/fr/energy"},
		// Post strip-prefix: the head is gone, so the locale leads.
		{"/route", "/fr/route"},
		{"/", "/fr/"},
		// A locale deeper in the path is not the locale segment.
		{"/app/docs/en/entry", "/app/fr/docs/en/entry"},
	}
	for _, c := range cases {
		if got := insertLocale(c.path, "fr", codes, prefixes); got != c.want {
			t.Errorf("insertLocale(%q) = %q, want %q", c.path, got, c.want)
		}
	}
}

// The prefix comes from the predicate, and stops at the first wildcard.
func TestPathPrefixesFromPredicates(t *testing.T) {
	specs := []routing.Spec{
		{Type: "path", Args: map[string]any{"patterns": []any{"/app/**", "/a/{id}/b", "/**"}}},
		{Type: "host", Args: map[string]any{"hosts": []any{"example.test"}}},
	}
	got := routing.PathPrefixes(specs)
	want := []string{"/app", "/a"}
	if len(got) != len(want) {
		t.Fatalf("PathPrefixes = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("PathPrefixes = %v, want %v", got, want)
		}
	}
}

// The path mechanism has a browser half: where the language lives in the URL,
// the page agent must know WHERE the segment sits to navigate to it. Without
// this the menu reloads the same localized URL for ever, which is what an
// application built per locale hands it back.
func TestPageAgentCarriesTheLocalePath(t *testing.T) {
	r := pathRoute("ui", "ui", 1, "/fpl-ui/**", "http://up")
	r.IsUI = true
	r.UI = &store.RouteUI{UserButton: store.UserButton{Enabled: true}}
	r.Locales = &store.LocalesConfig{Mechanism: "path"}

	got := pageAgentFragment(r, []string{"en", "fr"})
	if !strings.Contains(got, `data-locale-paths="/fpl-ui"`) {
		t.Errorf("the agent was not told where the language sits:\n%s", got)
	}

	// Without the mechanism there is nothing in the URL to move, and the
	// page keeps reloading as it always has.
	r.Locales = &store.LocalesConfig{Mechanisms: []string{"query"}}
	if got := pageAgentFragment(r, []string{"en", "fr"}); strings.Contains(got, "data-locale-paths") {
		t.Errorf("a route without the path mechanism got a locale path:\n%s", got)
	}
}

// The behaviour a route declares belongs to the PAGE, not to the chrome: a
// route that offers the light/dark switch used to get nothing at all when the
// button was turned off, because the only code applying it shipped inside the
// button and sat behind the button's own frame guard.
func TestPageAgentRunsWithoutTheButton(t *testing.T) {
	r := pathRoute("ui", "ui", 1, "/app/**", "http://up")
	r.IsUI = true
	r.UI = &store.RouteUI{
		Scheme: &store.SchemeConfig{Driven: true, Mechanism: "class", Light: "lt", Dark: "dk"},
	}
	// No user button on this route.
	if got := userButtonFragment(r, []string{"en", "fr"}); got != "" {
		t.Fatalf("a route without the button got chrome:\n%s", got)
	}
	got := pageAgentFragment(r, []string{"en", "fr"})
	for _, want := range []string{
		`src="/meerkat/page.js?v=` + auth.ChromeVersion + `"`, `data-scheme="select"`, `data-scheme-mechanism="class"`,
		`data-scheme-light="lt"`, `data-scheme-dark="dk"`, `data-languages="en,fr"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the agent lost %s:\n%s", want, got)
		}
	}

	// And a route that declares NOTHING still gets one: the agent carries the
	// session watch, so a page without it would go on looking signed in for
	// hours after the session ended.
	plain := pathRoute("plain", "plain", 1, "/plain/**", "http://up")
	plain.IsUI = true
	plain.UI = &store.RouteUI{}
	if got := pageAgentFragment(plain, nil); !strings.Contains(got, "/meerkat/page.js") {
		t.Errorf("a plain UI route got no agent:\n%s", got)
	}
	// Nor does one saved with no ui block at all (ui: null over the API): the
	// portal bar is drawn on it, and the agent is what moves its badges.
	plain.UI = nil
	if got := pageAgentFragment(plain, nil); !strings.Contains(got, "/meerkat/page.js") {
		t.Errorf("a UI route without a ui block got no agent:\n%s", got)
	}
}

// Both scripts are deferred, so they run in document order, and the button's
// element must not upgrade before window.meerkatPage exists.
func TestPageAgentComesBeforeTheButton(t *testing.T) {
	r := pathRoute("ui", "ui", 1, "/app/**", "http://up")
	r.IsUI = true
	r.UI = &store.RouteUI{UserButton: store.UserButton{Enabled: true}}

	frag := pageAgentFragment(r, []string{"en", "fr"}) + userButtonFragment(r, []string{"en", "fr"})
	agent := strings.Index(frag, "/meerkat/page.js")
	button := strings.Index(frag, "/meerkat/user-button.js")
	if agent < 0 || button < 0 || agent > button {
		t.Errorf("the button would upgrade before the agent exists:\n%s", frag)
	}
}

// The URL does not decide, the person does. A language in the path is where
// the application lives, not a choice: someone who has settled on English and
// opens a link a colleague sent in French reads it in English, and the address
// bar is corrected to say so rather than lie.
func TestLocaleInTheURLFollowsThePerson(t *testing.T) {
	up := htmlUpstream(t, "/app/en/page")
	r := pathRoute("ui", "ui", 1, "/app/**", up.URL)
	r.IsUI = true
	// The ROUTE says what it speaks: without it there is no language to
	// recognise in a path.
	r.Locales = &store.LocalesConfig{Mechanism: "path", Speaks: []string{"en", "fr"}}
	st, err := store.OpenAt(t.TempDir(), dbtest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	if err := st.SaveRoute(ctx, r); err != nil {
		t.Fatal(err)
	}
	rt := New(st, session.NewManager(st))
	if err := rt.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(rt)
	t.Cleanup(srv.Close)

	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	ask := func(path, cookie, mode string) *http.Response {
		req, err := http.NewRequest(http.MethodGet, srv.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Sec-Fetch-Mode", mode)
		req.AddCookie(&http.Cookie{Name: langCookie, Value: cookie})
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res
	}

	// French in the URL, English chosen: corrected, query carried over.
	res := ask("/app/fr/page?q=1", "en", "navigate")
	if res.StatusCode != http.StatusFound || res.Header.Get("Location") != "/app/en/page?q=1" {
		t.Fatalf("got %d %q, want a redirect to the person's language", res.StatusCode, res.Header.Get("Location"))
	}
	// Already in step: served, not bounced.
	if res := ask("/app/en/page", "en", "navigate"); res.StatusCode != http.StatusOK {
		t.Errorf("a URL already in the right language answered %d", res.StatusCode)
	}
	// Not a navigation: an asset a corrected page is fetching has nothing to
	// correct, and bouncing it would only cost a round trip.
	if res := ask("/app/fr/page", "en", "no-cors"); res.StatusCode == http.StatusFound {
		t.Error("an asset request was redirected")
	}
	// No language in the path: the browser is sent to the one it should have.
	// Inserting it only on the way upstream was enough until an application
	// built per locale stamped <base href="/app/en/">: every link it draws
	// then lives under /app/en/ while the address bar says /app/, and its
	// router resolves its default route against the base and lands on
	// /app/en/app. That reads as a segment the gateway doubled; it is the
	// application reconciling an address that was hidden from it.
	res = ask("/app/page", "en", "navigate")
	if res.StatusCode != http.StatusFound || res.Header.Get("Location") != "/app/en/page" {
		t.Errorf("got %d %q, want the language put in the address bar",
			res.StatusCode, res.Header.Get("Location"))
	}
	// A directory keeps its trailing slash: /app/en and /app/en/ are two
	// different resources for more upstreams than one would like.
	res = ask("/app/", "en", "navigate")
	if res.StatusCode != http.StatusFound || res.Header.Get("Location") != "/app/en/" {
		t.Errorf("got %d %q, want /app/en/", res.StatusCode, res.Header.Get("Location"))
	}
}

// The query parameter follows the same rule as the path: the gateway already
// overwrites it on the way upstream, so an old value left in the address bar
// names a language the page is not in.
func TestLocaleQueryFollowsThePerson(t *testing.T) {
	up := htmlUpstream(t, "/app/page")
	r := pathRoute("q", "q", 1, "/app/**", up.URL)
	r.IsUI = true
	r.Locales = &store.LocalesConfig{Mechanism: "query", Param: "lg", Speaks: []string{"en", "fr"}}
	st, err := store.OpenAt(t.TempDir(), dbtest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	if err := st.SaveRoute(ctx, r); err != nil {
		t.Fatal(err)
	}
	rt := New(st, session.NewManager(st))
	if err := rt.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(rt)
	t.Cleanup(srv.Close)

	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	ask := func(path, cookie string) *http.Response {
		req, _ := http.NewRequest(http.MethodGet, srv.URL+path, nil)
		req.Header.Set("Sec-Fetch-Mode", "navigate")
		req.AddCookie(&http.Cookie{Name: langCookie, Value: cookie})
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res
	}

	res := ask("/app/page?lg=fr&x=1", "en")
	if res.StatusCode != http.StatusFound {
		t.Fatalf("a stale language in the query was kept: %d", res.StatusCode)
	}
	if loc := res.Header.Get("Location"); !strings.Contains(loc, "lg=en") || !strings.Contains(loc, "x=1") {
		t.Errorf("Location = %q, want the language corrected and the rest kept", loc)
	}
	// A route with no locale in its path must not have one invented there.
	if loc := res.Header.Get("Location"); strings.Contains(loc, "/app/en/") {
		t.Errorf("the path was rewritten on a query-only route: %q", loc)
	}
	if res := ask("/app/page?lg=en", "en"); res.StatusCode != http.StatusOK {
		t.Errorf("a query already in the right language answered %d", res.StatusCode)
	}
	// Nothing to correct: the parameter is simply added upstream, as before.
	if res := ask("/app/page", "en"); res.StatusCode != http.StatusOK {
		t.Errorf("a URL with no parameter answered %d", res.StatusCode)
	}
}

// Code is not a vault reference. A script writes ${locale} inside a template
// literal, exactly the shape of a reference, and the expansion would read it
// as a name to resolve and refuse the save for an unknown vault entry. The two
// syntaxes share the form and code owns it here - the same call already made
// for a respond template.
func TestCodeBlocksAreNotVaultReferences(t *testing.T) {
	r := pathRoute("ui", "ui", 1, "/app/**", "http://up")
	r.IsUI = true
	r.UI = &store.RouteUI{Injections: []store.Injection{
		{Kind: "js", Code: "if ($rootScope.ready) { $translate.use('fr'); console.log(`lang ${locale}`); }", Position: "head-end"},
		{Kind: "css", Code: "a[href$='.pdf'] { color: red }", Position: "head-end"},
	}}
	r.Locales = &store.LocalesConfig{
		Mechanism: store.LocaleScript,
		OnChange:  "$translate.use(locale);\nconsole.log(`now ${locale}`);\n$rootScope.$applyAsync();",
	}

	expanded, missing, err := ExpandRoute(r, map[string]string{})
	if err != nil {
		t.Fatal(err)
	}
	if len(missing) != 0 {
		t.Fatalf("code was read as vault references: %v", missing)
	}
	if expanded.Locales.OnChange != r.Locales.OnChange {
		t.Errorf("the script came back changed:\n%s", expanded.Locales.OnChange)
	}
	if !slices.Equal(expanded.UI.Injections, r.UI.Injections) {
		t.Errorf("an injected block came back changed:\n%v", expanded.UI.Injections)
	}

	// What is NOT code still resolves: the upstream keeps its reference.
	r.Upstream = "${api-host}"
	expanded, missing, err = ExpandRoute(r, map[string]string{"api-host": "http://real:8080"})
	if err != nil {
		t.Fatal(err)
	}
	if len(missing) != 0 || expanded.Upstream != "http://real:8080" {
		t.Errorf("the upstream reference stopped resolving: %q %v", expanded.Upstream, missing)
	}
}

// One mechanism, not a set. The list held transports only, where cumulating
// meant something; it decides the page's behaviour too now, and declaring both
// "the language is in the path" and "the application applies it itself" is two
// contradictory answers to one question. A route configured before the choice
// became exclusive still runs: the first of the old list wins.
func TestLocaleMechanismIsOneChoice(t *testing.T) {
	if got := (store.LocalesConfig{}).Mode(); got != store.LocaleAccept {
		t.Errorf("nothing declared should mean %q, got %q", store.LocaleAccept, got)
	}
	if got := (store.LocalesConfig{Mechanism: store.LocalePath}).Mode(); got != store.LocalePath {
		t.Errorf("Mode() = %q", got)
	}
	// The retired form, as an instance configured yesterday still holds it.
	legacy := store.LocalesConfig{Mechanisms: []string{store.LocaleScript, store.LocalePath}}
	if got := legacy.Mode(); got != store.LocaleScript {
		t.Errorf("a route saved with the old list lost its mechanism: %q", got)
	}
	// And the explicit choice wins over the leftover.
	both := store.LocalesConfig{Mechanism: store.LocaleQuery, Mechanisms: []string{store.LocalePath}}
	if got := both.Mode(); got != store.LocaleQuery {
		t.Errorf("the explicit mechanism must win: %q", got)
	}
}

// set-host is the one filter whose whole purpose is a header the proxy machine
// also writes: SetURL points the request at the upstream and takes the Host
// with it, which is right by default and wrong here - a service answering by
// virtual host needs a name the upstream URL does not carry. Pinned end to
// end, because the unit test on the filter passed while the gateway undid it
// three lines later.
func TestSetHostSurvivesTheProxyRewrite(t *testing.T) {
	var seen string
	upstream := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		seen = r.Host
	}))
	t.Cleanup(upstream.Close)

	st, err := store.OpenAt(t.TempDir(), dbtest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	route := pathRoute("r-host", "host", 1, "/v/**", upstream.URL)
	route.Filters = []routing.Spec{
		{Type: "strip-prefix", Args: map[string]any{"parts": 1}},
		{Type: "set-host", Args: map[string]any{"host": "app.internal"}},
	}
	if err := st.SaveRoute(ctx, route); err != nil {
		t.Fatal(err)
	}
	rt := New(st, session.NewManager(st))
	if err := rt.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(rt)
	t.Cleanup(srv.Close)

	res, err := http.Get(srv.URL + "/v/x")
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if seen != "app.internal" {
		t.Fatalf("the upstream saw Host %q, want app.internal", seen)
	}
}

// preserve-host is the filter that changes nothing and must still win: it
// writes the Host the caller used, which is what the outbound request already
// carried, so a rewrite that compared values before and after would see no
// change and let SetURL hand the upstream's name over instead.
func TestPreserveHostSurvivesTheProxyRewrite(t *testing.T) {
	var seen string
	upstream := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		seen = r.Host
	}))
	t.Cleanup(upstream.Close)

	st, err := store.OpenAt(t.TempDir(), dbtest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	route := pathRoute("r-keep", "keep-host", 1, "/v/**", upstream.URL)
	route.Filters = []routing.Spec{
		{Type: "strip-prefix", Args: map[string]any{"parts": 1}},
		{Type: "preserve-host"},
	}
	if err := st.SaveRoute(ctx, route); err != nil {
		t.Fatal(err)
	}
	rt := New(st, session.NewManager(st))
	if err := rt.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(rt)
	t.Cleanup(srv.Close)

	req, err := http.NewRequest(http.MethodGet, srv.URL+"/v/x", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "shop.example"
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if seen != "shop.example" {
		t.Fatalf("the upstream saw Host %q, want the caller's shop.example", seen)
	}
}

// And a route with no host filter still reaches the upstream under the
// upstream's own name - the default must not have moved.
func TestWithoutAHostFilterTheUpstreamKeepsItsName(t *testing.T) {
	var seen string
	upstream := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		seen = r.Host
	}))
	t.Cleanup(upstream.Close)

	rt := newRouter(t, pathRoute("r-def", "default-host", 1, "/v/**", upstream.URL))
	if err := rt.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(rt)
	t.Cleanup(srv.Close)

	req, err := http.NewRequest(http.MethodGet, srv.URL+"/v/x", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "shop.example"
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if seen != strings.TrimPrefix(upstream.URL, "http://") {
		t.Fatalf("the upstream saw Host %q, want its own name", seen)
	}
}

// A service behind a stripped prefix sees /orders and would write /orders in
// any link it builds - which lands outside the route. X-Forwarded-Prefix is
// how it learns where it is published, and it must never be the caller's word
// for it.
func TestForwardedPrefixIsAnnouncedAndNeverTrusted(t *testing.T) {
	var seen string
	upstream := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		seen = r.Header.Get("X-Forwarded-Prefix")
	}))
	t.Cleanup(upstream.Close)

	call := func(t *testing.T, filters []routing.Spec, path, sent string) string {
		t.Helper()
		seen = ""
		route := pathRoute("r-fp", "prefixed", 1, "/**", upstream.URL)
		route.Filters = filters
		rt := newRouter(t, route)
		if err := rt.Reload(context.Background()); err != nil {
			t.Fatal(err)
		}
		srv := httptest.NewServer(rt)
		t.Cleanup(srv.Close)
		req, err := http.NewRequest(http.MethodGet, srv.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if sent != "" {
			req.Header.Set("X-Forwarded-Prefix", sent)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return seen
	}

	strip := func(parts int, args ...any) routing.Spec {
		a := map[string]any{"parts": parts}
		for i := 0; i+1 < len(args); i += 2 {
			a[args[i].(string)] = args[i+1]
		}
		return routing.Spec{Type: "strip-prefix", Args: a}
	}

	if got := call(t, []routing.Spec{strip(1)}, "/demo/orders", ""); got != "/demo" {
		t.Fatalf("prefix %q, want /demo", got)
	}
	if got := call(t, []routing.Spec{strip(2)}, "/api/v1/orders", ""); got != "/api/v1" {
		t.Fatalf("prefix %q, want /api/v1", got)
	}
	// Two strips in a row widen the announced prefix instead of the second one
	// overwriting it with its own share.
	if got := call(t, []routing.Spec{strip(1), strip(1)}, "/api/v1/orders", ""); got != "/api/v1" {
		t.Fatalf("two strips announced %q, want /api/v1", got)
	}
	// Off by choice: an application already configured to live under its prefix
	// would otherwise write it twice.
	if got := call(t, []routing.Spec{strip(1, "announcePrefix", false)}, "/demo/orders", ""); got != "" {
		t.Fatalf("announcement was posed while turned off: %q", got)
	}
	// The caller's own value never survives - with a strip that replaces it...
	if got := call(t, []routing.Spec{strip(1)}, "/demo/orders", "/evil"); got != "/demo" {
		t.Fatalf("prefix %q, want /demo - the caller's value won", got)
	}
	// ...and on a route that strips nothing, where nothing replaces it.
	if got := call(t, nil, "/orders", "/evil"); got != "" {
		t.Fatalf("a route with no strip-prefix carried the caller's %q", got)
	}
	// Off, the caller's value must not survive either.
	if got := call(t, []routing.Spec{strip(1, "announcePrefix", false)}, "/demo/orders", "/evil"); got != "" {
		t.Fatalf("turned off, the caller's %q went through", got)
	}
}

// Which ELEMENT carries the application's own light/dark switch is the route's
// to say: the mechanisms used to be applied to <html> and nothing else, so an
// application reading its theme off <body> - or off a wrapper it draws - could
// declare the right attribute and still never see it.
func TestSchemeSaysWhichTagCarriesIt(t *testing.T) {
	route := func(s *store.SchemeConfig) store.Route {
		r := pathRoute("ui", "ui", 1, "/app/**", "http://up")
		r.IsUI = true
		r.UI = &store.RouteUI{Scheme: s}
		return r
	}

	// Unsaid is <html>, which is where it was applied before and where a
	// color scheme is read from: the same page, not a new default.
	got := pageAgentFragment(route(&store.SchemeConfig{
		Driven: true, Mechanism: "class", Light: "lt", Dark: "dk"}), nil)
	if !strings.Contains(got, `data-scheme-tag="html"`) {
		t.Errorf("the default tag is not the one it always applied to:\n%s", got)
	}

	got = pageAgentFragment(route(&store.SchemeConfig{
		Driven: true, Mechanism: "class", Tag: "body", Light: "lt", Dark: "dk"}), nil)
	if !strings.Contains(got, `data-scheme-tag="body"`) {
		t.Errorf("the route named a tag and the page was not told:\n%s", got)
	}
	if strings.Contains(got, "data-scheme-attribute") {
		t.Errorf("the class mechanism was handed an attribute name:\n%s", got)
	}

	// add-attribute spells its two names out the way class does - they ARE the
	// attributes - so it has no attribute name of its own to carry.
	got = pageAgentFragment(route(&store.SchemeConfig{
		Driven: true, Mechanism: "add-attribute", Dark: "dark-theme"}), nil)
	for _, want := range []string{
		`data-scheme-mechanism="add-attribute"`, `data-scheme-light=""`,
		`data-scheme-dark="dark-theme"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("add-attribute lost %s:\n%s", want, got)
		}
	}
	if strings.Contains(got, "data-scheme-attribute") {
		t.Errorf("add-attribute was handed an attribute name of its own:\n%s", got)
	}

	// And what is refused says what is allowed - the new mechanism included,
	// so the list cannot go stale while the switch above accepts it.
	if err := Validate(route(&store.SchemeConfig{Driven: true, Mechanism: "attr"})); err == nil {
		t.Error("an unknown mechanism was accepted")
	} else if !strings.Contains(err.Error(), "add-attribute") {
		t.Errorf("the refusal does not list the mechanisms: %v", err)
	}
	if err := Validate(route(&store.SchemeConfig{
		Driven: true, Mechanism: "class", Tag: "body > div"})); err == nil {
		t.Error("a tag name that is a selector was accepted")
	}
	if err := Validate(route(&store.SchemeConfig{
		Driven: true, Mechanism: "add-attribute", Tag: "body", Dark: "dark-theme"})); err != nil {
		t.Errorf("a sound add-attribute route was refused: %v", err)
	}
}

// TestSchemeScriptIsServedNotEvaluated: the escape hatch's body never rides in
// the page. It is fetched as its own same-origin script, because the
// applications worth a gateway send a Content-Security-Policy and the ordinary
// one - "script-src \'self\'", which is what RabbitMQ sends - refuses
// new Function outright while allowing that script. The first shape of this
// feature put the body in a data attribute and the agent evaluated it; the
// browser said EvalError, and this test is what remembers why.
func TestSchemeScriptIsServedNotEvaluated(t *testing.T) {
	route := func(s *store.SchemeConfig) store.Route {
		r := pathRoute("ui", "ui", 1, "/app/**", "http://up")
		r.IsUI = true
		r.UI = &store.RouteUI{Scheme: s}
		return r
	}

	body := `document.querySelectorAll("link[media*=dark]").forEach(l => l.media = colorScheme === "dark" ? "all" : "not all");`
	got := pageAgentFragment(route(&store.SchemeConfig{
		Driven: true, Mechanism: store.SchemeScript, Script: body}), nil)
	if !strings.Contains(got, `data-scheme-mechanism="script"`) {
		t.Errorf("the script mechanism was not named:\n%s", got)
	}
	if strings.Contains(got, "querySelectorAll") {
		t.Errorf("the body rode in the page instead of being served:\n%s", got)
	}
	if !strings.Contains(got, `src="/meerkat/scheme.js?r=ui&amp;v=`) {
		t.Errorf("the route's scheme script is not fetched:\n%s", got)
	}
	// The hash busts a cached answer when the body changes, and only then.
	other := pageAgentFragment(route(&store.SchemeConfig{
		Driven: true, Mechanism: store.SchemeScript, Script: body + " // and one more thing"}), nil)
	ver := func(frag string) string {
		i := strings.Index(frag, "&amp;v=")
		return frag[i : i+15]
	}
	if ver(got) == ver(other) {
		t.Errorf("two different bodies share a version: %s", ver(got))
	}
	// The shapes that write on an element carry a tag and two values. This one
	// writes on nothing: carrying them would be exporting settings nothing reads.
	got = pageAgentFragment(route(&store.SchemeConfig{
		Driven: true, Mechanism: store.SchemeScript, Script: "void 0;", Tag: "body", Light: "lt", Dark: "dk"}), nil)
	for _, unwanted := range []string{"data-scheme-tag", "data-scheme-light", "data-scheme-dark", "data-scheme-attribute"} {
		if strings.Contains(got, unwanted) {
			t.Errorf("the script mechanism carried %s:\n%s", unwanted, got)
		}
	}

	// A mechanism that runs a body needs one, and the refusal says what the body
	// is: the alternative was a route that saves, injects, and does nothing.
	err := Validate(route(&store.SchemeConfig{Driven: true, Mechanism: store.SchemeScript}))
	if err == nil {
		t.Fatal("the script mechanism was accepted with no script")
	}
	if !strings.Contains(err.Error(), "colorScheme") {
		t.Errorf("the refusal does not say what the body is called with: %v", err)
	}
	if err := Validate(route(&store.SchemeConfig{
		Driven: true, Mechanism: store.SchemeScript, Script: strings.Repeat("x", store.SchemeScriptMax+1)})); err == nil {
		t.Error("a body past the limit was accepted")
	}
	if err := Validate(route(&store.SchemeConfig{
		Driven: true, Mechanism: store.SchemeScript, Script: "void 0;"})); err != nil {
		t.Errorf("a sound script route was refused: %v", err)
	}
}

// A route that offers no switch has nothing for the button to follow, and the
// button followed the visitor's system: light chrome floating on an
// application that is always dark. The route says what it wears there.
func TestButtonWearsWhatTheRouteSaysWhenThereIsNoSwitch(t *testing.T) {
	route := func(s *store.SchemeConfig) store.Route {
		r := pathRoute("ui", "ui", 1, "/app/**", "http://up")
		r.IsUI = true
		r.UI = &store.RouteUI{Scheme: s, UserButton: store.UserButton{Enabled: true}}
		return r
	}

	got := userButtonFragment(route(&store.SchemeConfig{Chrome: "dark"}), nil)
	if !strings.Contains(got, `scheme-wear="dark"`) {
		t.Errorf("the button was not dressed:\n%s", got)
	}
	// Nothing said, or no scheme block at all: the visitor's system.
	for _, s := range []*store.SchemeConfig{{}, nil} {
		if got := userButtonFragment(route(s), nil); !strings.Contains(got, `scheme-wear="system"`) || strings.Contains(got, `scheme="select"`) {
			t.Errorf("a page the route does not drive must follow the system, with no switch:\n%s", got)
		}
	}

	// Driving the page settles it: the button must SHOW the choice, or the
	// switch in its own menu would say one thing and the chrome another.
	got = userButtonFragment(route(&store.SchemeConfig{Driven: true, Chrome: "dark"}), nil)
	if strings.Contains(got, "scheme-wear") {
		t.Errorf("a button that offers the switch was dressed anyway:\n%s", got)
	}
	if !strings.Contains(got, `scheme="select"`) {
		t.Errorf("the switch stopped being offered:\n%s", got)
	}

	if err := Validate(route(&store.SchemeConfig{Chrome: "sombre"})); err == nil {
		t.Error("an unknown chrome was accepted")
	} else if !strings.Contains(err.Error(), "light, dark") {
		t.Errorf("the refusal does not say what is allowed: %v", err)
	}
}

// TestUIRouteAnswersItsBareMountPath: an application published under a path is
// entered by a URL people type without its final slash, and the browser then
// resolves every relative link in the page it gets against the parent directory
// - the page looks fine and everything it asks for 404s. A UI route answers that
// one path with the slashed one; a service route does not, because there the
// mount path is often a resource of its own and machine callers do not all
// follow redirects.
func TestUIRouteAnswersItsBareMountPath(t *testing.T) {
	upstream := htmlUpstream(t, "/page")
	ui := pathRoute("app", "app", 1, "/app/**", upstream.URL,
		routing.Spec{Type: "strip-prefix", Args: map[string]any{"parts": 1}})
	ui.IsUI = true
	rt := newRouter(t, ui)
	srv := httptest.NewServer(rt)
	t.Cleanup(srv.Close)
	// A redirect is the ANSWER here, so the client must not follow it: following
	// it measures the page at the other end instead of the move that was made.
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	call := func(base, path string) *http.Response {
		t.Helper()
		res, err := client.Get(base + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		_ = res.Body.Close()
		return res
	}

	res := call(srv.URL, "/app")
	if res.StatusCode != http.StatusPermanentRedirect {
		t.Fatalf("want 308 on the bare mount path, got %d", res.StatusCode)
	}
	if loc := res.Header.Get("Location"); loc != "/app/" {
		t.Errorf("want /app/, got %q", loc)
	}
	if loc := call(srv.URL, "/app?a=1&b=2").Header.Get("Location"); loc != "/app/?a=1&b=2" {
		t.Errorf("the query did not survive the redirect: %q", loc)
	}

	// Everything else goes through untouched - including the target itself, or
	// the browser would be sent round for ever.
	for _, path := range []string{"/app/", "/app/page", "/app/js/main.js"} {
		if res := call(srv.URL, path); res.StatusCode == http.StatusPermanentRedirect {
			t.Errorf("%s was redirected: only the mount path itself is answered", path)
		}
	}

	// A SERVICE route on the same shape keeps its bare path: it is a resource
	// there, and its callers are not browsers.
	svc := pathRoute("api", "api", 1, "/api/**", upstream.URL)
	svcSrv := httptest.NewServer(newRouter(t, svc))
	t.Cleanup(svcSrv.Close)
	if res := call(svcSrv.URL, "/api"); res.StatusCode == http.StatusPermanentRedirect {
		t.Error("a service route redirected its mount path")
	}

	// And a UI route that does NOT strip its prefix keeps it too: the
	// application behind it publishes that path itself, its pages are already
	// right, and the redirect would ask the upstream for a path it never had.
	kept := pathRoute("own", "own", 1, "/own/**", upstream.URL)
	kept.IsUI = true
	keptSrv := httptest.NewServer(newRouter(t, kept))
	t.Cleanup(keptSrv.Close)
	if res := call(keptSrv.URL, "/own"); res.StatusCode == http.StatusPermanentRedirect {
		t.Error("a UI route that keeps its prefix was redirected")
	}
}

// TestNoAutoTravelsToThePageAndTheButton: an application that knows only light
// and dark (Jaeger is the case that named it) must not be handed "auto" nor
// offered a switch with a third position. The route says so, and the answer has
// to reach three places: the agent, which resolves auto before applying it, the
// standalone button, and the bar that mounts that button under a portal.
func TestNoAutoTravelsToThePageAndTheButton(t *testing.T) {
	route := func(s *store.SchemeConfig) store.Route {
		r := pathRoute("ui", "ui", 1, "/app/**", "http://up")
		r.IsUI = true
		r.UI = &store.RouteUI{Scheme: s, UserButton: store.UserButton{Enabled: true}}
		return r
	}
	with := route(&store.SchemeConfig{Driven: true, Mechanism: "class", Light: "lt", Dark: "dk", NoAuto: true})
	without := route(&store.SchemeConfig{Driven: true, Mechanism: "class", Light: "lt", Dark: "dk"})

	if got := pageAgentFragment(with, nil); !strings.Contains(got, `data-scheme-no-auto="1"`) {
		t.Errorf("the agent was not told:\n%s", got)
	}
	if got := pageAgentFragment(without, nil); strings.Contains(got, "no-auto") {
		t.Errorf("a route with a system mode was told otherwise:\n%s", got)
	}
	if got := userButtonFragment(with, nil); !strings.Contains(got, " no-auto") {
		t.Errorf("the button still offers three positions:\n%s", got)
	}
	if got := userButtonFragment(without, nil); strings.Contains(got, "no-auto") {
		t.Errorf("the button lost a position it should keep:\n%s", got)
	}
}

// TestKeptPrefixIsTheCoordinateTheGuardCompares: an operation's address is what
// a request still carries when the guard looks at it - the route's own prefix
// minus what it strips. Getting this wrong is how a rule comes to name a path
// no request ever has, which is what happened to an application published at
// /otel-demo and mounted there itself.
func TestKeptPrefixIsTheCoordinateTheGuardCompares(t *testing.T) {
	// Mounted under a prefix it knows about: it strips nothing, so the prefix
	// is part of every operation's address.
	own := pathRoute("a", "a", 1, "/otel-demo/**", "http://up")
	if got := KeptPrefix(own); got != "/otel-demo" {
		t.Errorf("a route that strips nothing keeps its prefix, got %q", got)
	}
	// Republished: the application behind sees /, and so do the coordinates.
	republished := pathRoute("b", "b", 1, "/demo/**", "http://up",
		routing.Spec{Type: "strip-prefix", Args: map[string]any{"parts": 1}})
	if got := KeptPrefix(republished); got != "" {
		t.Errorf("a route that strips its prefix keeps none of it, got %q", got)
	}
	// Two segments published, one stripped: half of it stays.
	half := pathRoute("c", "c", 1, "/team/app/**", "http://up",
		routing.Spec{Type: "strip-prefix", Args: map[string]any{"parts": 1}})
	if got := KeptPrefix(half); got != "/app" {
		t.Errorf("want /app, got %q", got)
	}
}

// TestARefusalIsNotCoveredByAnErrorFurtherDown: a caller a rule turns away
// falls through - two routes may serve the same paths for two audiences - but
// only to an answer. When the route that answers has nothing at that address
// either, its 404 replaced the refusal: the person saw "no such page" where the
// truth was "you may not come in", and the rule they had just written looked
// like it did nothing.
func TestARefusalIsNotCoveredByAnErrorFurtherDown(t *testing.T) {
	// A catch-all that answers 404 for everything but /open, like the seeded
	// trap pointing at a service that has nothing at those paths.
	fallback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/open" {
			_, _ = io.WriteString(w, "a real page")
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(fallback.Close)

	guarded := pathRoute("guarded", "guarded", 1, "/**", "http://up")
	guarded.Access = store.Access{Level: store.AccessAuth}
	catchAll := pathRoute("catch", "catch", 2, "/**", fallback.URL)
	rt := newRouter(t, guarded, catchAll)

	// Refused by the first, and the catch-all has nothing there: the refusal
	// is what comes back, not somebody else's 404.
	res, _ := get(t, rt, "/secret")
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("want the refusal (401), got %d", res.StatusCode)
	}

	// And where the catch-all DOES have something, it still answers: the
	// fallthrough is the point, and an answer is an answer.
	res, body := get(t, rt, "/open")
	if res.StatusCode != http.StatusOK || !strings.Contains(body, "a real page") {
		t.Fatalf("the fallthrough stopped working: %d %q", res.StatusCode, body)
	}
}

// An application with ONE look tells its page which one, so the document wears
// it and what inherits the document's color-scheme - the portal bar above all -
// matches the application rather than the visitor's choice, which this
// application does not take. Without it a dark application with no
// color-scheme of its own sat under a light bar.
func TestAOneLookApplicationDressesItsDocument(t *testing.T) {
	route := func(s *store.SchemeConfig) store.Route {
		r := pathRoute("ui", "ui", 1, "/app/**", "http://up")
		r.IsUI = true
		r.UI = &store.RouteUI{Scheme: s}
		return r
	}
	dark := route(&store.SchemeConfig{Chrome: "dark"})
	if got := pageAgentFragment(dark, nil); !strings.Contains(got, `data-scheme-wear="dark"`) {
		t.Errorf("the page was not told its application is dark:\n%s", got)
	}
	light := route(&store.SchemeConfig{Chrome: "light"})
	if got := pageAgentFragment(light, nil); !strings.Contains(got, `data-scheme-wear="light"`) {
		t.Errorf("the page was not told its application is light:\n%s", got)
	}
	// An application that TAKES a choice is never pinned: its look is the
	// visitor's to make.
	switchable := route(&store.SchemeConfig{Driven: true, Mechanism: "class", Light: "lt", Dark: "dk", Chrome: "dark"})
	if got := pageAgentFragment(switchable, nil); strings.Contains(got, "scheme-wear") {
		t.Errorf("a route whose application switches was pinned to one look:\n%s", got)
	}
}

// TestTheApplicationPortDoesNotServeTheJWKS: the keys live on the internal
// plane, and on this one the path is an ordinary one - the catch-all route
// behind it gets it.
func TestTheApplicationPortDoesNotServeTheJWKS(t *testing.T) {
	st, err := store.OpenAt(t.TempDir(), dbtest.URL(t))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "the application")
	}))
	t.Cleanup(upstream.Close)
	if err := st.SaveRoute(ctx, store.Route{ID: "r", Name: "app", Enabled: true, Upstream: upstream.URL,
		Predicates: []routing.Spec{{Type: "path", Args: map[string]any{"patterns": []any{"/**"}}}}}); err != nil {
		t.Fatal(err)
	}
	rt := New(st, session.NewManager(st))
	if err := rt.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	rt.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, JWKSPath, nil))
	if got := rec.Body.String(); got != "the application" {
		t.Fatalf("the path belongs to the routes on this plane: got %q", got)
	}
}

// Behind a proxy that terminates TLS (an ingress, trusted by its private
// address), the service is told https - the scheme the browser used - and so
// are the redirects the gateway rewrites for it. GeoServer's login posted to
// http:// under an https page because the gateway told it http (2026-10-14).
func TestTheUpstreamIsToldTheBrowsersScheme(t *testing.T) {
	var got http.Header
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		if r.URL.Path == "/login" {
			// A service writing its redirect under its own address.
			http.Redirect(w, r, "http://"+r.Host+"/web/", http.StatusFound)
		}
	}))
	t.Cleanup(up.Close)
	rt := newRouter(t, pathRoute("r1", "app", 1, "/**", up.URL))

	req := httptest.NewRequest("GET", "http://apps.example.com/x", nil)
	req.RemoteAddr = "10.0.0.7:5000" // the ingress, on the cluster network
	req.Header.Set("X-Forwarded-Proto", "https")
	req.Header.Set("X-Forwarded-For", "203.0.113.9")
	rt.ServeHTTP(httptest.NewRecorder(), req)
	if p := got.Get("X-Forwarded-Proto"); p != "https" {
		t.Errorf("behind a trusted proxy ending TLS the service was told %q, want https", p)
	}
	if f := got.Get("Forwarded"); f != "for=203.0.113.9;host=apps.example.com;proto=https" {
		t.Errorf("Forwarded %q", f)
	}

	// Its redirect, brought home by the gateway, never says http: to the
	// browser (relative, it keeps the scheme the browser used).
	req = httptest.NewRequest("GET", "http://apps.example.com/login", nil)
	req.RemoteAddr = "10.0.0.7:5000"
	req.Header.Set("X-Forwarded-Proto", "https")
	rec := httptest.NewRecorder()
	rt.ServeHTTP(rec, req)
	if loc := rec.Header().Get("Location"); strings.HasPrefix(loc, "http:") || !strings.HasSuffix(loc, "/web/") {
		t.Errorf("the service's redirect came back as %q", loc)
	}

	// A stranger saying https is not believed, and its chain is not passed on.
	req = httptest.NewRequest("GET", "http://apps.example.com/x", nil)
	req.RemoteAddr = "198.51.100.4:5000"
	req.Header.Set("X-Forwarded-Proto", "https")
	req.Header.Set("X-Forwarded-For", "1.2.3.4")
	rt.ServeHTTP(httptest.NewRecorder(), req)
	if p := got.Get("X-Forwarded-Proto"); p != "http" {
		t.Errorf("a stranger's https was believed: %q", p)
	}
	if f := got.Get("X-Forwarded-For"); f != "198.51.100.4" {
		t.Errorf("a stranger's chain was passed on: %q", f)
	}
}

// A person who chose no currency gets the one each request's browser points
// to, read past the identity cache: the same session from two browsers
// carries two currencies. A chosen one wins over any browser.
func TestTheCurrencyFollowsTheBrowserUntilChosen(t *testing.T) {
	st, err := store.OpenAt(t.TempDir(), dbtest.URL(t))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	if err := st.CreateUser(ctx, store.User{ID: "u1", Username: "neo", Enabled: true, PasswordHash: "x"}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSetting(ctx, store.SettingAccountPreferences, store.AccountPreferences{Timezone: true, Currency: true}); err != nil {
		t.Fatal(err)
	}
	sm := session.NewManager(st)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, r.Header.Get("currency"))
	}))
	t.Cleanup(upstream.Close)
	route := store.Route{ID: "r", Name: "r", Enabled: true, Upstream: upstream.URL,
		Predicates: []routing.Spec{{Type: "path", Args: map[string]any{"patterns": []any{"/**"}}}},
		Identity:   &store.IdentityForward{Mechanism: "headers", Attributes: []store.IdentityAttr{{Field: "currency"}}}}
	if err := st.SaveRoute(ctx, route); err != nil {
		t.Fatal(err)
	}
	rt := New(st, sm)
	if err := rt.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(rt)
	t.Cleanup(srv.Close)
	rec := httptest.NewRecorder()
	if _, err := sm.Issue(ctx, rec, httptest.NewRequest("POST", "/login", nil), "u1"); err != nil {
		t.Fatalf("Issue: %v", err)
	}
	cookie := rec.Result().Cookies()[0]
	call := func(languages string) string {
		req, _ := http.NewRequest("GET", srv.URL+"/get", nil)
		req.Header.Set("Accept-Language", languages)
		req.AddCookie(cookie)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		return string(body)
	}
	if got := call("de-CH,de;q=0.9"); got != "CHF" {
		t.Fatalf("a Swiss browser carries %q, want CHF", got)
	}
	if got := call("fr-FR,fr;q=0.9"); got != "EUR" {
		t.Fatalf("the same session from a French browser carries %q, want EUR", got)
	}
	if err := st.SetUserCurrency(ctx, "u1", "JPY"); err != nil {
		t.Fatal(err)
	}
	rt.ForgetIdentities()
	if got := call("de-CH"); got != "JPY" {
		t.Fatalf("a chosen currency gave way to the browser: %q", got)
	}
}

// The fields a tenant defined for itself travel on every route that forwards
// the identity, without the route naming them: Tenant-<name> in a header,
// tenant:<name> in a token (an array for several values). What a client sends
// under that prefix never reaches the service, nor a custom field's own name
// when the caller's value is empty.
func TestATenantsOwnFieldsTravelWithoutBeingNamed(t *testing.T) {
	st, err := store.OpenAt(t.TempDir(), dbtest.URL(t))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	if err := st.CreateUser(ctx, store.User{ID: "u1", Username: "neo", Enabled: true, PasswordHash: "x"}); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveMembership(ctx, store.Membership{UserID: "u1", TenantID: store.DefaultTenantID,
		Type: store.MemberUser, Enabled: true, BusinessAccess: store.BusinessAccess{Inherited: true}}); err != nil {
		t.Fatal(err)
	}
	tn, err := st.GetTenant(ctx, store.DefaultTenantID)
	if err != nil {
		t.Fatal(err)
	}
	tn.OwnFields = []store.UserField{{Name: "region", Kind: store.FieldText},
		{Name: "langs", Kind: store.FieldMultiChoice, Choices: []string{"FR", "ES"}}}
	tn.OwnValues = map[string]string{"region": "emea", "langs": "FR,ES"}
	// And the ones it defines for its members, filled on the membership.
	tn.MemberFields = []store.UserField{{Name: "operator", Kind: store.FieldChoice, Choices: []string{"ABC", "XYZ"}},
		{Name: "quals", Kind: store.FieldList}}
	if err := st.SaveTenant(ctx, tn); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveMembership(ctx, store.Membership{UserID: "u1", TenantID: store.DefaultTenantID,
		Type: store.MemberUser, Enabled: true, BusinessAccess: store.BusinessAccess{Inherited: true},
		Fields: map[string]string{"operator": "ABC", "quals": "A320,B737", "stale": "x"}}); err != nil {
		t.Fatal(err)
	}
	// A save that does not state them, a group rule's, keeps them.
	if err := st.SaveMembership(ctx, store.Membership{UserID: "u1", TenantID: store.DefaultTenantID,
		Type: store.MemberUser, Enabled: true, BusinessAccess: store.BusinessAccess{Inherited: true}}); err != nil {
		t.Fatal(err)
	}
	sm := session.NewManager(st)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "region="+r.Header.Get("Tenant-Region")+";langs="+r.Header.Get("Tenant-Langs")+
			";op="+r.Header.Get("Member-Operator")+";stale="+r.Header.Get("Member-Stale")+
			";evil="+r.Header.Get("Tenant-Evil")+";cc="+r.Header.Get("costCenter"))
	}))
	t.Cleanup(upstream.Close)
	route := store.Route{ID: "r", Name: "r", Enabled: true, Upstream: upstream.URL,
		Predicates: []routing.Spec{{Type: "path", Args: map[string]any{"patterns": []any{"/**"}}}},
		Identity:   &store.IdentityForward{Mechanism: "headers", Attributes: []store.IdentityAttr{{Field: "costCenter"}}}}
	if err := st.SaveRoute(ctx, route); err != nil {
		t.Fatal(err)
	}
	rt := New(st, sm)
	if err := rt.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(rt)
	t.Cleanup(srv.Close)
	rec := httptest.NewRecorder()
	if _, err := sm.Issue(ctx, rec, httptest.NewRequest("POST", "/login", nil), "u1"); err != nil {
		t.Fatalf("Issue: %v", err)
	}
	call := func(withSession bool) string {
		req, _ := http.NewRequest("GET", srv.URL+"/get", nil)
		req.Header.Set("Tenant-Evil", "x")
		req.Header.Set("Tenant-Region", "spoofed")
		req.Header.Set("Member-Operator", "spoofed")
		req.Header.Set("costCenter", "spoofed")
		if withSession {
			req.AddCookie(rec.Result().Cookies()[0])
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		return string(body)
	}
	// The account has no cost centre: the client's must not pass for it.
	// A value whose definition is gone does not travel.
	if got := call(true); got != "region=emea;langs=FR,ES;op=ABC;stale=;evil=;cc=" {
		t.Fatalf("signed in: %q", got)
	}
	if got := call(false); got != "region=;langs=;op=;stale=;evil=;cc=" {
		t.Fatalf("anonymous: %q", got)
	}

	member, arrays := memberFieldValues(ctx, st, tn, "u1")
	d := identityData{UserID: "u1", OwnFields: tn.OwnValues, OwnArrays: store.ArrayFields(tn.OwnFields),
		MemberFields: member, MemberArrays: arrays}
	claims := identityClaims(store.IdentityForward{Mechanism: "jwt"}, "r", "iss", d)
	if claims["tenant:region"] != "emea" || claims["member:operator"] != "ABC" || claims["tenant:operator"] != nil {
		t.Fatalf("tenant:region = %#v, member:operator = %#v, tenant:operator = %#v",
			claims["tenant:region"], claims["member:operator"], claims["tenant:operator"])
	}
	if l, ok := claims["tenant:langs"].([]string); !ok || len(l) != 2 || l[1] != "ES" {
		t.Fatalf("tenant:langs = %#v", claims["tenant:langs"])
	}
	if l, ok := claims["member:quals"].([]string); !ok || len(l) != 2 || l[0] != "A320" {
		t.Fatalf("member:quals = %#v", claims["member:quals"])
	}
	// A claim the route named itself keeps its value.
	claims = identityClaims(store.IdentityForward{Mechanism: "jwt", Attributes: []store.IdentityAttr{{Field: "username", As: "tenant:region"}}},
		"r", "iss", identityData{Username: "neo", OwnFields: tn.OwnValues})
	if claims["tenant:region"] != "neo" {
		t.Fatalf("the route's own claim was overwritten: %#v", claims["tenant:region"])
	}
}
