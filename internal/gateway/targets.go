package gateway

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/softwarity/meerkat/internal/discovery"
)

// The target check: is the service behind each route THERE at all (SVC-04).
//
// The breaker (breaker.go) watches real traffic, and that stays the verdict on
// whether a route works. What it cannot answer is the question an operator asks
// first on a quiet route: is the thing it points at even up? A route nobody has
// called has nothing to report. So this finds out:
//
//   - a service the runtime counts (internal/discovery: Swarm, Docker, and a
//     Kubernetes service whose pods this gateway may read) is read from its
//     replicas: all ready is up, some is degraded, none - or none wanted - is
//     down, with the images they run. No connection is made: the orchestrator
//     already counted. And no timer either: the runtime is WATCHED
//     (discovery.Watcher), and its events are what bring a new round.
//   - anything else - an external host, a service the runtime does not count,
//     a runtime that could not be asked - gets a TCP connect with a short
//     timeout, every TargetInterval: nothing announces an external host going
//     away. No HTTP request, so no authentication, no rate limit and no line
//     in the upstream's access log is spent on finding out. On an https route
//     the connect goes on to the TLS handshake before it is closed: a bare
//     connect on a TLS port is a client that said nothing, and many servers
//     log it as a failed handshake every round. A gateway with no such target
//     runs no timer at all.
//   - a name served from a developer's machine (plug, DEV-04) is neither: the
//     gateway's own agent answers for it, and a connect would only travel the
//     tunnel to knock on the developer's port. Its verdict is who serves it.
//
// Never on the request path, never blocking it: rounds run in the background,
// their results kept in memory and read by Health.
//
// Per NODE, like the breaker. Each gateway asks from where it stands - its own
// networks, its own DNS - which is the answer that matters for the traffic it
// sends. Kept only while the process lives: a gateway that starts knows nothing
// until its first round, and says so by showing nothing.

// TargetInterval is how often the targets are checked. Thirty seconds: a
// service that goes away is seen within half a minute, and a hundred routes
// cost a hundred connects (fewer, deduplicated) twice a minute.
const TargetInterval = 30 * time.Second

// targetDialTimeout bounds one connect. Short on purpose: a target that takes
// longer than this to accept a connection is not one anybody would call up.
const targetDialTimeout = 2 * time.Second

// targetDials is how many connects run at once, so a round over many dead
// targets takes a few timeouts rather than one per route.
const targetDials = 8

// Target states, as the console reads them. Degraded is a counted service
// with some of its replicas ready, not all: it answers, on less than it was
// given.
const (
	TargetUp       = "up"
	TargetDegraded = "degraded"
	TargetDown     = "down"
)

// TargetCheck is what a round needs from the world. Every field is a function
// so the tests can answer for the runtime, the network and the environment.
type TargetCheck struct {
	// Discover asks the runtime what services exist. Nil, or a result naming
	// why nothing answered, means every target is dialled.
	Discover func(context.Context) discovery.Result
	// Dial opens a connection, and is closed straight away.
	Dial func(ctx context.Context, network, address string) (net.Conn, error)
	// Proxy is what the upstream transports use (http.ProxyFromEnvironment).
	// When it names a proxy for a target, connecting to the target directly
	// would test a path no request takes - so the PROXY is what is dialled,
	// and the verdict says so.
	Proxy func(*http.Request) (*url.URL, error)
	// Flipped is told after a round in which a route's target changed state,
	// replicas or images, or became known: the console's live channel hangs
	// off it.
	Flipped func()
	// Changed receives when the runtime's answer changed: a new round. Nil
	// means the runtime is not watched.
	Changed <-chan struct{}
	// Served lists the names served from a developer's machine right now (the
	// developer tunnel, Enterprise). Nil, or empty, in the community image.
	Served func() []ServedName
}

// ServedName is a cluster name a developer's machine answers for.
type ServedName struct {
	Name  string
	Who   string
	Since time.Time
}

// ServedBy is who answers for a route's target, when a developer's machine
// does: the console draws it as such rather than as a host that answers.
type ServedBy struct {
	Who   string `json:"who,omitempty"`
	Since int64  `json:"since,omitempty"`
}

// DefaultTargetCheck reads the watched runtime and dials the real network.
func DefaultTargetCheck(w *discovery.Watcher, flipped func()) TargetCheck {
	return TargetCheck{
		Discover: func(context.Context) discovery.Result {
			if r, ok := w.Result(); ok {
				return r
			}
			return discovery.Result{Unavailable: "the runtime has not answered yet"}
		},
		Dial:    (&net.Dialer{Timeout: targetDialTimeout}).DialContext,
		Proxy:   http.ProxyFromEnvironment,
		Flipped: flipped,
		Changed: w.Changed(),
	}
}

// targetState is one route's verdict.
type targetState struct {
	State string
	Why   string
	At    int64
	// Replicas is set for a counted service, nil for anything dialled.
	Replicas *Replicas
	// Served is set while a developer's machine answers for the target.
	Served *ServedBy
}

// Replicas is a counted service's replicas, as the routes screen shows them.
type Replicas struct {
	Ready  int               `json:"ready"`
	Wanted int               `json:"wanted"`
	Images []discovery.Image `json:"images,omitempty"`
	Source string            `json:"source"`
}

// same says two verdicts would draw the same: the console is woken when the
// state, a count or an image moves, and not when only the time does.
func (a targetState) same(b targetState) bool {
	if a.State != b.State || (a.Replicas == nil) != (b.Replicas == nil) || (a.Served == nil) != (b.Served == nil) {
		return false
	}
	if a.Served != nil && *a.Served != *b.Served {
		return false
	}
	if a.Replicas == nil {
		return true
	}
	x, y := a.Replicas, b.Replicas
	if x.Ready != y.Ready || x.Wanted != y.Wanted || len(x.Images) != len(y.Images) {
		return false
	}
	for i := range x.Images {
		if x.Images[i] != y.Images[i] {
			return false
		}
	}
	return true
}

// targetStates holds the last round's verdicts, by route id.
type targetStates struct {
	mu sync.RWMutex
	by map[string]targetState
}

func newTargetStates() *targetStates { return &targetStates{by: map[string]targetState{}} }

func (t *targetStates) get(id string) (targetState, bool) {
	if t == nil {
		return targetState{}, false
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	s, ok := t.by[id]
	return s, ok
}

// WatchTargets runs a round now, then on every change of the runtime and
// every reload of the routes, until ctx ends. Only while some target has to
// be dialled does a timer run as well, every TargetInterval: nothing tells
// this gateway that an external host went away.
func (rt *Router) WatchTargets(ctx context.Context, tc TargetCheck) {
	var ticker *time.Ticker
	var tick <-chan time.Time
	defer func() {
		if ticker != nil {
			ticker.Stop()
		}
	}()
	for {
		_, dialled := rt.checkTargets(ctx, tc)
		switch {
		case dialled && ticker == nil:
			ticker = time.NewTicker(TargetInterval)
			tick = ticker.C
		case !dialled && ticker != nil:
			ticker.Stop()
			ticker, tick = nil, nil
		}
		select {
		case <-ctx.Done():
			return
		case <-tick:
		case <-tc.Changed:
		case <-rt.reloaded:
		}
	}
}

// RecheckTargets asks for a round now, without waiting for the timer or the
// runtime: the names served from developers' machines changed. Never blocks;
// a round already asked for is enough.
func (rt *Router) RecheckTargets() {
	select {
	case rt.reloaded <- struct{}{}:
	default:
	}
}

// targetPlan is what one route needs found out.
type targetPlan struct {
	id string
	// verdict is already decided (discovery answered, or the upstream cannot
	// be read); dial is the address to connect to otherwise.
	verdict *targetState
	dial    string
	// viaProxy says the address is a proxy's, which the verdict names.
	viaProxy bool
	// tls is an https target reached directly: the connect goes on to the
	// handshake, sent with serverName.
	tls        bool
	serverName string
}

// key is what one connect answers for: the same address asked the same way.
func (p targetPlan) key() string {
	if p.tls {
		return "tls|" + p.serverName + "|" + p.dial
	}
	return p.dial
}

// CheckTargets runs one round and reports whether anything flipped. Exported
// for the wiring's first round and for tests; WatchTargets is the loop.
func (rt *Router) CheckTargets(ctx context.Context, tc TargetCheck) bool {
	flipped, _ := rt.checkTargets(ctx, tc)
	return flipped
}

// checkTargets runs one round, and also says whether anything was dialled.
func (rt *Router) checkTargets(ctx context.Context, tc TargetCheck) (bool, bool) {
	rt.mu.RLock()
	routes := rt.routes
	rt.mu.RUnlock()

	now := time.Now()
	var plans []targetPlan
	for _, c := range routes {
		if c.upstream != "" {
			plans = append(plans, targetPlan{id: c.id})
		}
	}
	// Discovery is asked only when there is something to ask it about: a
	// gateway whose routes all answer by themselves has no target to check.
	var services []discovery.Service
	source := ""
	if len(plans) > 0 && tc.Discover != nil {
		if res := tc.Discover(ctx); res.Unavailable == "" {
			services, source = res.Services, res.Source
		}
	}
	byID := map[string]compiledRoute{}
	for _, c := range routes {
		byID[c.id] = c
	}
	var served []ServedName
	if len(plans) > 0 && tc.Served != nil {
		served = tc.Served()
	}
	dials := map[string]targetPlan{}
	for i := range plans {
		plans[i] = planTarget(plans[i].id, byID[plans[i].id].upstream, services, source, served, tc.Proxy, now)
		if plans[i].verdict == nil {
			dials[plans[i].key()] = plans[i]
		}
	}

	// One connect per address, however many routes point at it, at most
	// targetDials at a time.
	dialed := map[string]dialResult{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	slots := make(chan struct{}, targetDials)
	for key, p := range dials {
		wg.Add(1)
		go func(key string, p targetPlan) {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			res := dialOnce(ctx, tc.Dial, p)
			mu.Lock()
			dialed[key] = res
			mu.Unlock()
		}(key, p)
	}
	wg.Wait()

	next := make(map[string]targetState, len(plans))
	for _, p := range plans {
		v := p.verdict
		if v == nil {
			v = dialVerdict(dialed[p.key()], p.viaProxy, now)
		}
		// The breaker has the last word: traffic that fails is a target that
		// fails, whatever a connect or a replica count says.
		c := byID[p.id]
		if h := rt.breakers.of(p.id).health(c.breaker, now); h.State != circuitClosed {
			v = &targetState{State: TargetDown, Why: "not answering (circuit open)", At: now.Unix(), Replicas: v.Replicas, Served: v.Served}
		}
		next[p.id] = *v
	}

	rt.targets.mu.Lock()
	flipped := false
	for id, s := range next {
		if before, ok := rt.targets.by[id]; !ok || !before.same(s) {
			flipped = true
		}
	}
	rt.targets.by = next
	rt.targets.mu.Unlock()
	if flipped && tc.Flipped != nil {
		tc.Flipped()
	}
	return flipped, len(dials) > 0
}

// planTarget decides how one route's target is found out.
func planTarget(id, upstream string, services []discovery.Service, source string, served []ServedName,
	proxy func(*http.Request) (*url.URL, error), now time.Time) targetPlan {
	u, err := url.Parse(upstream)
	if err != nil || u.Hostname() == "" {
		return targetPlan{id: id, verdict: &targetState{State: TargetDown, Why: "the upstream cannot be read", At: now.Unix()}}
	}
	host := u.Hostname()
	// Served from a developer's machine: the gateway's own agent answers for
	// the name, and that is the verdict. Asked before the runtime, which
	// counts the Service's replicas while plug has parked them out of it.
	if s, ok := servedFor(host, served); ok {
		v := &targetState{State: TargetUp, Why: "served from a developer's machine", At: now.Unix(),
			Served: &ServedBy{Who: s.Who}}
		if s.Who != "" {
			v.Why = "served from " + s.Who + "'s machine"
		}
		if !s.Since.IsZero() {
			v.Served.Since = s.Since.Unix()
		}
		return targetPlan{id: id, verdict: v}
	}
	// A service the runtime counted: its replicas are the answer. One it did
	// not count (a Kubernetes service without a selector, or whose pods this
	// gateway may not read) is dialled like any other host.
	if s, ok := findService(services, host); ok && s.Counted {
		return targetPlan{id: id, verdict: countedVerdict(s, source, now)}
	}
	port := u.Port()
	if port == "" {
		port = "80"
		if u.Scheme == "https" {
			port = "443"
		}
	}
	plan := targetPlan{id: id, dial: net.JoinHostPort(host, port), tls: u.Scheme == "https", serverName: host}
	// The transports honour HTTP_PROXY and friends, and they ask with the
	// request's http(s) scheme - an h2c target travels as http.
	if proxy != nil {
		asked := *u
		if asked.Scheme == SchemeH2C {
			asked.Scheme = "http"
		}
		if p, err := proxy(&http.Request{URL: &asked}); err == nil && p != nil && p.Hostname() != "" {
			pport := p.Port()
			if pport == "" {
				pport = "80"
				if p.Scheme == "https" {
					pport = "443"
				}
			}
			// A proxy is spoken to in its own terms: a connect, not a handshake
			// meant for the target behind it.
			plan.dial, plan.viaProxy, plan.tls = net.JoinHostPort(p.Hostname(), pport), true, false
		}
	}
	return plan
}

// findService matches a host against what the runtime says resolves to each
// service - the names the console offers as upstreams. A Kubernetes-style
// fully qualified name is matched without its cluster domain.
func findService(services []discovery.Service, host string) (discovery.Service, bool) {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	host = strings.TrimSuffix(host, ".cluster.local")
	for _, s := range services {
		// A service on no network this gateway shares resolves under no name
		// from here: a host that happens to match it is somebody else, and
		// the connect says what really happens.
		if !s.Reachable {
			continue
		}
		if strings.EqualFold(s.Name, host) {
			return s, true
		}
		for _, n := range s.Names {
			if strings.EqualFold(n, host) {
				return s, true
			}
		}
	}
	return discovery.Service{}, false
}

// countedVerdict reads a counted service: every replica ready is up, some is
// degraded, none is down - and none WANTED is down too, said as stopped: a
// service scaled to zero answers nobody, deliberately or not.
func countedVerdict(s discovery.Service, source string, now time.Time) *targetState {
	v := &targetState{At: now.Unix(),
		Replicas: &Replicas{Ready: s.Ready, Wanted: s.Wanted, Images: s.Images, Source: sourceName(source)}}
	switch {
	case s.Wanted == 0 && s.Ready == 0:
		v.State, v.Why = TargetDown, "stopped (0 of 0)"
	case s.Ready == 0:
		v.State, v.Why = TargetDown, fmt.Sprintf("0 of %d ready", s.Wanted)
	case s.Ready < s.Wanted:
		v.State, v.Why = TargetDegraded, fmt.Sprintf("%d of %d ready", s.Ready, s.Wanted)
	default:
		v.State, v.Why = TargetUp, fmt.Sprintf("%d of %d ready in %s", s.Ready, s.Wanted, sourceName(source))
	}
	return v
}

func sourceName(source string) string {
	switch source {
	case "swarm":
		return "Swarm"
	case "docker":
		return "Docker"
	case "kubernetes":
		return "Kubernetes"
	}
	return source
}

// servedFor finds the name a developer's machine serves under host, whichever
// way the route writes it: name, name.namespace, name.namespace.svc, with or
// without the cluster domain. A served name with no namespace matches the
// first label only.
func servedFor(host string, served []ServedName) (ServedName, bool) {
	h := strings.TrimSuffix(strings.ToLower(host), ".")
	h = strings.TrimSuffix(h, ".cluster.local")
	h = strings.TrimSuffix(h, ".svc")
	for _, s := range served {
		n := strings.TrimSuffix(strings.ToLower(s.Name), ".")
		n = strings.TrimSuffix(n, ".cluster.local")
		n = strings.TrimSuffix(n, ".svc")
		if n == "" {
			continue
		}
		if h == n || (!strings.Contains(n, ".") && strings.HasPrefix(h, n+".")) {
			return s, true
		}
	}
	return ServedName{}, false
}

// dialResult is one connect: whether it was accepted, and for an https
// target whether the handshake went through.
type dialResult struct {
	err    error
	tlsErr error
}

func dialOnce(ctx context.Context, dial func(context.Context, string, string) (net.Conn, error), p targetPlan) dialResult {
	ctx, cancel := context.WithTimeout(ctx, targetDialTimeout)
	defer cancel()
	conn, err := dial(ctx, "tcp", p.dial)
	if err != nil {
		return dialResult{err: err}
	}
	defer func() { _ = conn.Close() }()
	if !p.tls {
		return dialResult{}
	}
	// The handshake only: whether something speaks TLS there. Verifying the
	// certificate is the transport's job on every real request, with the
	// route's own trust; a check that refused an untrusted one here would
	// call down a target the traffic reaches.
	tc := tls.Client(conn, &tls.Config{ServerName: p.serverName, InsecureSkipVerify: true}) //nolint:gosec // reachability only, see above
	if err := tc.HandshakeContext(ctx); err != nil {
		return dialResult{tlsErr: err}
	}
	_ = tc.Close()
	return dialResult{}
}

// dialVerdict turns a connect into words an operator reads in a tooltip.
func dialVerdict(res dialResult, viaProxy bool, now time.Time) *targetState {
	err := res.err
	if err == nil {
		why := "answers"
		switch {
		case viaProxy:
			why = "proxy answers"
		case res.tlsErr != nil:
			// It accepts connections, so it is there; but not in TLS, which
			// is what the route speaks to it. The traffic will say the rest.
			why = "answers, but not in TLS: " + dialError(res.tlsErr)
		}
		return &targetState{State: TargetUp, Why: why, At: now.Unix()}
	}
	why := dialError(err)
	if viaProxy {
		why = "proxy: " + why
	}
	return &targetState{State: TargetDown, Why: why, At: now.Unix()}
}

func dialError(err error) string {
	var dns *net.DNSError
	switch {
	case errors.Is(err, syscall.ECONNREFUSED):
		return "connection refused"
	case errors.As(err, &dns):
		return "unknown host"
	case errors.Is(err, context.DeadlineExceeded) || errors.Is(err, os.ErrDeadlineExceeded):
		return "no answer in " + targetDialTimeout.String()
	case errors.Is(err, syscall.EHOSTUNREACH) || errors.Is(err, syscall.ENETUNREACH):
		return "unreachable"
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return "no answer in " + targetDialTimeout.String()
	}
	return err.Error()
}
