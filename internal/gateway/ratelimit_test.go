package gateway

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/softwarity/meerkat/internal/routing"
	"github.com/softwarity/meerkat/internal/session"
	"github.com/softwarity/meerkat/internal/store"
	"github.com/softwarity/meerkat/internal/store/dbtest"
)

func limitedRoute(upstream string, limits ...store.RateLimit) store.Route {
	r := pathRoute("r1", "demo", 1, "/**", upstream)
	r.Limits = limits
	return r
}

// The bound refuses, and says the three things a client needs to back off on
// its own: what the limit was, what is left, and when to come back.
func TestARouteWideBoundRefusesWithItsHeaders(t *testing.T) {
	rt := newRouter(t, limitedRoute(echoUpstream(t).URL,
		store.RateLimit{Per: store.PerRoute, Requests: 3, Window: "PT1M"}))
	srv := httptest.NewServer(rt)
	t.Cleanup(srv.Close)

	for i := 1; i <= 3; i++ {
		res, err := http.Get(srv.URL + "/x")
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("request %d answered %d, want 200", i, res.StatusCode)
		}
	}
	res, err := http.Get(srv.URL + "/x")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("the fourth request answered %d, want 429", res.StatusCode)
	}
	for _, h := range []string{"RateLimit-Limit", "RateLimit-Remaining", "RateLimit-Reset", "Retry-After"} {
		if res.Header.Get(h) == "" {
			t.Errorf("no %s on the refusal: a door with no sign on it", h)
		}
	}
	if got := res.Header.Get("Retry-After"); got == "0" {
		t.Error("Retry-After: 0 is an invitation to hammer")
	}
	if res.Header.Get("Cache-Control") != "no-store" {
		t.Error("a refusal that can be cached answers the next caller too")
	}
	// The message names WHICH bound fired: a route with three rules and one
	// answer of "too many requests" leaves an operator guessing.
	if !contains(string(body), "3 per route") {
		t.Errorf("the refusal does not name the bound it hit: %q", body)
	}
}

// Nothing is bounded until somebody writes a bound, and a route without one
// must not pay for the machinery.
func TestARouteWithNoBoundIsNotLimited(t *testing.T) {
	rt := newRouter(t, limitedRoute(echoUpstream(t).URL))
	srv := httptest.NewServer(rt)
	t.Cleanup(srv.Close)
	for i := 0; i < 50; i++ {
		res, err := http.Get(srv.URL + "/x")
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("request %d answered %d on an unbounded route", i, res.StatusCode)
		}
	}
}

// Per address, each caller gets their own budget - and the address is read the
// way the whole product reads it (filters.ClientIP): this test server's peer is
// the loopback, a trusted proxy, so its X-Forwarded-For is walked from the
// right to the first address that is not a proxy of ours. The callers are
// PUBLIC addresses on purpose: a private one would itself count as a trusted
// hop, and the walk would go past it.
func TestPerAddressCountsCallersApart(t *testing.T) {
	rt := newRouter(t, limitedRoute(echoUpstream(t).URL,
		store.RateLimit{Per: store.PerIP, Requests: 2, Window: "PT1M"}))
	srv := httptest.NewServer(rt)
	t.Cleanup(srv.Close)

	get := func(forwarded string) int {
		req, _ := http.NewRequest("GET", srv.URL+"/x", nil)
		req.Header.Set("X-Forwarded-For", forwarded)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res.StatusCode
	}
	for i := 0; i < 2; i++ {
		if got := get("203.0.113.1"); got != http.StatusOK {
			t.Fatalf("203.0.113.1 request %d answered %d", i, got)
		}
	}
	if got := get("203.0.113.1"); got != http.StatusTooManyRequests {
		t.Fatalf("203.0.113.1 went over budget and answered %d", got)
	}
	// A different address has its own.
	if got := get("203.0.113.2"); got != http.StatusOK {
		t.Fatalf("203.0.113.2 answered %d, want its own budget", got)
	}
	// And a caller PREPENDING a forged address does not get a fresh one: what
	// counts is the entry our own hop appended, which is the last.
	if got := get("1.2.3.4, 203.0.113.1"); got != http.StatusTooManyRequests {
		t.Errorf("a prepended address minted a fresh budget: answered %d", got)
	}
}

// An IPv6 client is counted by its /64: one machine drawing a fresh address
// per request inside its prefix is still one caller. Another /64 is another.
func TestPerAddressCountsAnIPv6ClientByItsPrefix(t *testing.T) {
	rt := newRouter(t, limitedRoute(echoUpstream(t).URL,
		store.RateLimit{Per: store.PerIP, Requests: 2, Window: "PT1M"}))
	srv := httptest.NewServer(rt)
	t.Cleanup(srv.Close)

	get := func(forwarded string) int {
		req, _ := http.NewRequest("GET", srv.URL+"/x", nil)
		req.Header.Set("X-Forwarded-For", forwarded)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res.StatusCode
	}
	for i, addr := range []string{"2001:db8:1:2::1", "2001:db8:1:2::2"} {
		if got := get(addr); got != http.StatusOK {
			t.Fatalf("request %d from %s answered %d", i, addr, got)
		}
	}
	if got := get("2001:db8:1:2:ffff::9"); got != http.StatusTooManyRequests {
		t.Fatalf("a third address of the same /64 answered %d, want it counted with the other two", got)
	}
	if got := get("2001:db8:1:3::1"); got != http.StatusOK {
		t.Fatalf("another /64 answered %d, want its own budget", got)
	}
}

// The bypass the audit reproduced (P0-02): a caller reaching the gateway
// DIRECTLY wrote X-Forwarded-For and a new address per request was a new
// budget per request. From a public peer the header is not read at all, so the
// rotation buys nothing and the third request is refused.
func TestARotatingForwardedForFromAPublicPeerIsStillCounted(t *testing.T) {
	rt := newRouter(t, limitedRoute(echoUpstream(t).URL,
		store.RateLimit{Per: store.PerIP, Requests: 2, Window: "PT1M"}))
	codes := []int{}
	for i := 0; i < 3; i++ {
		req := httptest.NewRequest(http.MethodGet, "http://gw.example/x", nil)
		req.RemoteAddr = "198.51.100.7:40000"
		req.Header.Set("X-Forwarded-For", fmt.Sprintf("203.0.113.%d", i+10))
		rec := httptest.NewRecorder()
		rt.ServeHTTP(rec, req)
		codes = append(codes, rec.Code)
	}
	if codes[0] != http.StatusOK || codes[1] != http.StatusOK || codes[2] != http.StatusTooManyRequests {
		t.Fatalf("answers %v, want 200 200 429: the forged addresses minted fresh budgets", codes)
	}
}

// A bound keyed on a user does not cover somebody who has none. It is not a
// bound of zero and not one of infinity - covering the anonymous is what a
// bound per address is for.
func TestPerUserDoesNotCoverTheAnonymous(t *testing.T) {
	rt := newRouter(t, limitedRoute(echoUpstream(t).URL,
		store.RateLimit{Per: store.PerUser, Requests: 1, Window: "PT1M"}))
	srv := httptest.NewServer(rt)
	t.Cleanup(srv.Close)
	for i := 0; i < 5; i++ {
		res, err := http.Get(srv.URL + "/x")
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("an anonymous caller was refused by a per-user bound: %d", res.StatusCode)
		}
	}
}

// The one that makes the feature what it is: a limit written PER user gives
// each signed-in caller their own budget, without naming a single one of them.
func TestPerUserGivesEachCallerTheirOwnBudget(t *testing.T) {
	upstream := echoUpstream(t)
	st, err := store.OpenAt(t.TempDir(), dbtest.URL(t))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	for _, u := range []string{"alice", "bob"} {
		if err := st.CreateUser(ctx, store.User{ID: "u-" + u, Username: u, PasswordHash: "x", Enabled: true}); err != nil {
			t.Fatal(err)
		}
	}
	route := limitedRoute(upstream.URL, store.RateLimit{Per: store.PerUser, Requests: 2, Window: "PT1M"})
	route.Access = store.Access{Level: store.AccessAuth}
	if err := st.SaveRoute(ctx, route); err != nil {
		t.Fatal(err)
	}
	sm := session.NewManager(st)
	rt := New(st, sm)
	if err := rt.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(rt)
	t.Cleanup(srv.Close)

	cookieFor := func(id string) *http.Cookie {
		rec := httptest.NewRecorder()
		if _, err := sm.Issue(ctx, rec, httptest.NewRequest("POST", "/login", nil), id); err != nil {
			t.Fatal(err)
		}
		return rec.Result().Cookies()[0]
	}
	get := func(c *http.Cookie) int {
		req, _ := http.NewRequest("GET", srv.URL+"/x", nil)
		req.AddCookie(c)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res.StatusCode
	}
	alice, bob := cookieFor("u-alice"), cookieFor("u-bob")
	for i := 0; i < 2; i++ {
		if got := get(alice); got != http.StatusOK {
			t.Fatalf("alice request %d answered %d", i, got)
		}
	}
	if got := get(alice); got != http.StatusTooManyRequests {
		t.Fatalf("alice went over her budget and answered %d", got)
	}
	// Bob's budget is his own, and alice hitting hers says nothing about it.
	if got := get(bob); got != http.StatusOK {
		t.Errorf("bob was refused because alice was busy: %d", got)
	}
}

// Two bounds, both true at once, and the narrower one answers. This is where a
// rate limit differs from an access rule, where the first match wins.
func TestEveryBoundApplies(t *testing.T) {
	rt := newRouter(t, limitedRoute(echoUpstream(t).URL,
		store.RateLimit{Per: store.PerRoute, Requests: 100, Window: "PT1M"},
		store.RateLimit{Per: store.PerIP, Requests: 2, Window: "PT1M"}))
	srv := httptest.NewServer(rt)
	t.Cleanup(srv.Close)
	codes := make([]int, 0, 4)
	for i := 0; i < 4; i++ {
		res, err := http.Get(srv.URL + "/x")
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		codes = append(codes, res.StatusCode)
	}
	want := []int{200, 200, 429, 429}
	for i := range want {
		if codes[i] != want[i] {
			t.Fatalf("answers %v, want %v: the narrower bound is not being applied", codes, want)
		}
	}
}

// A refusal is a request the route answered, so it lands in the counters like
// any other - the metrics screen has to show a route being throttled, not a
// route that went quiet.
func TestRefusalsAreCounted(t *testing.T) {
	rt := newRouter(t, limitedRoute(echoUpstream(t).URL,
		store.RateLimit{Per: store.PerRoute, Requests: 1, Window: "PT1M"}))
	srv := httptest.NewServer(rt)
	t.Cleanup(srv.Close)
	for i := 0; i < 3; i++ {
		res, err := http.Get(srv.URL + "/x")
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
	}
	for _, s := range rt.Metrics().Snapshot().Routes {
		if s.ID == "r1" {
			if s.ByClass[4] != 2 {
				t.Errorf("%d refusals counted as 4xx, want 2", s.ByClass[4])
			}
			return
		}
	}
	t.Fatal("the route has no counters at all")
}

func contains(haystack, needle string) bool {
	return len(haystack) >= len(needle) && func() bool {
		for i := 0; i+len(needle) <= len(haystack); i++ {
			if haystack[i:i+len(needle)] == needle {
				return true
			}
		}
		return false
	}()
}

func BenchmarkRateGate(b *testing.B) {
	rt := &Router{}
	free, _, _ := compileLimits("", []store.RateLimit{
		{Per: store.PerRoute, Requests: 1_000_000_000, Window: "PT1M"},
		{Per: store.PerIP, Requests: 1_000_000_000, Window: "PT1M"},
	})
	h := rt.rateGate(free, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	req := httptest.NewRequest("GET", "/x", nil)
	req.RemoteAddr = "10.0.0.7:44444"
	w := httptest.NewRecorder()
	b.ReportAllocs()
	for b.Loop() {
		h.ServeHTTP(w, req)
	}
	_ = time.Now
}

// A bound on one operation leaves the others alone. That is the point of
// QUOTA-05: the expensive endpoint of a route gets its own ceiling without
// throttling the cheap ones beside it.
func TestAnEndpointCarriesItsOwnBound(t *testing.T) {
	route := pathRoute("r1", "demo", 1, "/demo/**", echoUpstream(t).URL,
		routing.Spec{Type: "strip-prefix", Args: map[string]any{"parts": 1}})
	route.API = &store.RouteAPI{Security: &store.EndpointSecurity{
		Endpoints: []store.EndpointPolicy{
			{Method: "GET", Path: "/report", Limits: []store.RateLimit{
				{Per: store.PerRoute, Requests: 2, Window: "PT1M"},
			}},
			{Method: "GET", Path: "/ping"},
		},
	}}
	rt := newRouter(t, route)
	srv := httptest.NewServer(rt)
	t.Cleanup(srv.Close)

	code := func(path string) int {
		res, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res.StatusCode
	}
	for i := 0; i < 2; i++ {
		if got := code("/demo/report"); got != http.StatusOK {
			t.Fatalf("/report request %d answered %d", i, got)
		}
	}
	if got := code("/demo/report"); got != http.StatusTooManyRequests {
		t.Fatalf("/report went over its bound and answered %d", got)
	}
	// The operation next to it has none, and did not inherit one.
	for i := 0; i < 5; i++ {
		if got := code("/demo/ping"); got != http.StatusOK {
			t.Fatalf("/ping was throttled by /report's bound: %d", got)
		}
	}
}

// What "only for" means for everybody else: NOTHING. A rule bounds the callers
// it describes, and somebody outside it is bounded by the other rules that
// cover them - by none, when there are none.
//
// This is the question the screen could not answer on its own, and the answer
// it now warns about: three narrow rules make a route look bounded while it is
// wide open to everyone the three do not describe.
func TestANarrowBoundLeavesTheRestAlone(t *testing.T) {
	upstream := echoUpstream(t)
	st, err := store.OpenAt(t.TempDir(), dbtest.URL(t))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(st.CreateUser(ctx, store.User{ID: "u-trial", Username: "trial", PasswordHash: "x", Enabled: true}))
	must(st.CreateUser(ctx, store.User{ID: "u-partner", Username: "partner", PasswordHash: "x", Enabled: true}))
	must(st.SaveTenant(ctx, store.Tenant{ID: "t1", Name: "acme", Enabled: true}))
	must(st.SaveRole(ctx, store.Role{Name: "trial"}))
	must(st.SaveGroup(ctx, store.Group{ID: "g-trial", TenantID: "t1", Name: "Trial", Roles: []string{"trial"}}))
	for _, u := range []string{"u-trial", "u-partner"} {
		must(st.SaveMembership(ctx, store.Membership{UserID: u, TenantID: "t1", Type: store.MemberUser,
			Enabled: true, BusinessAccess: store.BusinessAccess{Inherited: true}}))
	}
	must(st.SetMemberGroups(ctx, "t1", "u-trial", []string{"g-trial"}))

	route := limitedRoute(upstream.URL, store.RateLimit{
		Per: store.PerUser, Requests: 2, Window: "PT1M",
		Applies: store.Access{Level: store.AccessAuth, Roles: []string{"trial"}},
	})
	route.Access = store.Access{Level: store.AccessAuth}
	must(st.SaveRoute(ctx, route))

	sm := session.NewManager(st)
	rt := New(st, sm)
	must(rt.Reload(ctx))
	srv := httptest.NewServer(rt)
	t.Cleanup(srv.Close)

	cookie := func(user, group string) *http.Cookie {
		rec := httptest.NewRecorder()
		if _, err := sm.IssueWith(ctx, rec, httptest.NewRequest("POST", "/login", nil),
			user, "t1", group, time.Hour, "", "", ""); err != nil {
			t.Fatal(err)
		}
		return rec.Result().Cookies()[0]
	}
	code := func(c *http.Cookie) int {
		req, _ := http.NewRequest("GET", srv.URL+"/x", nil)
		req.AddCookie(c)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res.StatusCode
	}

	trial := cookie("u-trial", "g-trial")
	for i := 0; i < 2; i++ {
		if got := code(trial); got != http.StatusOK {
			t.Fatalf("trial request %d answered %d", i, got)
		}
	}
	if got := code(trial); got != http.StatusTooManyRequests {
		t.Fatalf("the rule did not bound the callers it describes: %d", got)
	}
	// And whoever the rule does not describe is bounded by nothing here.
	partner := cookie("u-partner", "")
	for i := 0; i < 10; i++ {
		if got := code(partner); got != http.StatusOK {
			t.Fatalf("a caller outside the rule was bounded by it: %d on request %d", got, i)
		}
	}
}

// A bound that only notes serves everything: it is being calibrated, and what
// it would have refused is counted where the console reads it.
func TestALogBoundServesAndCounts(t *testing.T) {
	rt := newRouter(t, limitedRoute(echoUpstream(t).URL,
		store.RateLimit{Per: store.PerRoute, Requests: 2, Window: "PT1M", Policy: store.PolicyLog}))
	told := 0
	rt.LimitPassed(func() { told++ })
	srv := httptest.NewServer(rt)
	t.Cleanup(srv.Close)

	for i := 1; i <= 5; i++ {
		res, err := http.Get(srv.URL + "/x")
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("request %d answered %d: a bound that notes refuses nobody", i, res.StatusCode)
		}
	}
	got := rt.Health()["r1"].Limits
	if len(got) != 1 || got[0].Noted != 3 || got[0].Blocked != 0 || got[0].Slowed != 0 {
		t.Fatalf("counts %+v, want 3 noted and nothing else", got)
	}
	// Three requests over, one line and one signal: per caller and per window.
	if told != 1 {
		t.Errorf("the console was told %d times, want once a window", told)
	}
}

// A bound that throttles holds the request over it until there is room, then
// serves it, and says on the answer that it waited.
func TestAThrottleBoundHoldsThenServes(t *testing.T) {
	rt := newRouter(t, limitedRoute(echoUpstream(t).URL,
		store.RateLimit{Per: store.PerRoute, Requests: 2, Window: "PT1S", Policy: store.PolicyThrottle, MaxWait: "PT5S"}))
	srv := httptest.NewServer(rt)
	t.Cleanup(srv.Close)

	start := time.Now()
	var waited string
	for i := 1; i <= 3; i++ {
		res, err := http.Get(srv.URL + "/x")
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("request %d answered %d: a throttled request is served, late", i, res.StatusCode)
		}
		waited = res.Header.Get("RateLimit-Waited")
	}
	if took := time.Since(start); took < 400*time.Millisecond {
		t.Errorf("three requests on a bound of two a second took %s: the third was not held", took)
	}
	if waited == "" {
		t.Error("no RateLimit-Waited on the held answer: a slow response with no reason given")
	}
	if got := rt.Health()["r1"].Limits; len(got) != 1 || got[0].Slowed != 1 || got[0].Blocked != 0 {
		t.Fatalf("counts %+v, want one slowed", got)
	}
}

// Held no longer than the rule says: a wait known to pass it is refused at
// once, with the same answer a block gives.
func TestAThrottleBoundRefusesPastItsLongestWait(t *testing.T) {
	rt := newRouter(t, limitedRoute(echoUpstream(t).URL,
		store.RateLimit{Per: store.PerRoute, Requests: 1, Window: "PT1M", Policy: store.PolicyThrottle, MaxWait: "PT1S"}))
	srv := httptest.NewServer(rt)
	t.Cleanup(srv.Close)

	res, err := http.Get(srv.URL + "/x")
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	start := time.Now()
	res, err = http.Get(srv.URL + "/x")
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusTooManyRequests || res.Header.Get("Retry-After") == "" {
		t.Fatalf("answered %d (Retry-After %q), want the 429 of a block", res.StatusCode, res.Header.Get("Retry-After"))
	}
	if took := time.Since(start); took > 500*time.Millisecond {
		t.Errorf("refused after %s: a request that cannot be served in time is not held first", took)
	}
	if got := rt.Health()["r1"].Limits; len(got) != 1 || got[0].Blocked != 1 {
		t.Fatalf("counts %+v, want one blocked", got)
	}
}

// A caller who leaves while held costs nothing more: nothing is served.
func TestAHeldRequestWhoseCallerLeftIsDropped(t *testing.T) {
	served := 0
	up := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { served++ }))
	t.Cleanup(up.Close)
	rt := newRouter(t, limitedRoute(up.URL,
		store.RateLimit{Per: store.PerRoute, Requests: 1, Window: "PT2S", Policy: store.PolicyThrottle, MaxWait: "PT10S"}))

	rt.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/x", nil))
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	rt.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/x", nil).WithContext(ctx))
	if served != 1 {
		t.Fatalf("the service was called %d times, want once: the second caller left while held", served)
	}
}

// A bound over which too many are held already refuses the next one.
func TestAThrottleBoundHoldsOnlySoMany(t *testing.T) {
	_, _, stats := compileLimits("demo", nil)
	if stats != nil {
		t.Fatal("no rule, no counts")
	}
	free, _, _ := compileLimits("demo", []store.RateLimit{
		{Per: store.PerRoute, Requests: 1, Window: "PT1M", Policy: store.PolicyThrottle, MaxWait: "PT30S"}})
	c := &free[0]
	c.wait = time.Hour // the cap is what refuses here, not the wait
	c.held.Store(MaxHeld)
	c.counter.Allow("", time.Now()) // the one request the window has room for
	v := c.counter.Allow("", time.Now())
	if _, ok := c.hold(httptest.NewRequest("GET", "/x", nil), "", v); ok {
		t.Fatal("held past MaxHeld: how many are kept waiting must not be the sender's choice")
	}
}

// A limit written before policies existed blocks, as it always did.
func TestALimitWithNoPolicyBlocks(t *testing.T) {
	l := []store.RateLimit{{Per: store.PerRoute, Requests: 1, Window: "PT1M"},
		{Per: store.PerRoute, Requests: 1, Window: "PT1M", Policy: "Block", MaxWait: "PT3S"},
		{Per: store.PerRoute, Requests: 1, Window: "PT1M", Policy: store.PolicyThrottle}}
	if err := store.SanitizeRateLimits(l); err != nil {
		t.Fatal(err)
	}
	if l[0].Effect() != store.PolicyBlock || l[1].Policy != "" || l[1].MaxWait != "" {
		t.Fatalf("%+v: block is the default and is not written, and it waits for nothing", l[:2])
	}
	if l[2].Wait() != store.DefaultRateWait {
		t.Fatalf("a throttle with no wait holds %s, want %s", l[2].Wait(), store.DefaultRateWait)
	}
	for _, bad := range []store.RateLimit{
		{Per: store.PerRoute, Requests: 1, Window: "PT1M", Policy: "slow"},
		{Per: store.PerRoute, Requests: 1, Window: "PT1M", Policy: store.PolicyThrottle, MaxWait: "PT5M"},
	} {
		if store.SanitizeRateLimits([]store.RateLimit{bad}) == nil {
			t.Errorf("%+v was accepted", bad)
		}
	}
}
