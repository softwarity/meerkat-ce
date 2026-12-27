package gateway

import (
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/softwarity/meerkat/internal/filters"
	"github.com/softwarity/meerkat/internal/limits"
	"github.com/softwarity/meerkat/internal/store"
)

// Enforcing a route's bounds (ROUTE-08, QUOTA-01/02).
//
// The counters and the reason they are shaped the way they are live in
// internal/limits. This file is only about WHERE a bound is checked and WHAT
// the caller is told, and both of those are decisions.
//
// WHERE. Bounds that need no identity - one for the whole route, one per
// address - are checked OUTERMOST, before a session is looked up, before a
// body is read, before an upstream is dialled. That is the same rule the size
// gates already follow, and for the same reason: refusing early is the whole
// point of a bound. Bounds keyed on a user, a token or an organisation cannot
// be, so they cost a session resolve - paid only by the routes that ask for
// one, which is why the two kinds are separated at compile time rather than
// sorted out per request.
//
// WHAT. A 429 with RateLimit-Limit, RateLimit-Remaining, RateLimit-Reset and
// Retry-After. A refusal without them is a door with no sign on it: a client
// that cannot read when to come back either gives up or hammers, and both are
// worse for the service the bound was installed to protect.

// OVER THE BOUND, three things can happen, and the rule says which (QUOTA-02):
// block, the refusal above; throttle, where the request is held until the
// window has room and then served, so the caller sees slower answers and no
// error; log, where it is served at once and only noted, which is how a bound
// is calibrated before it is allowed to refuse anybody.

// MaxHeld is how many requests one throttle rule holds at a time. A held
// request is a goroutine and a connection kept open, and how many arrive is
// chosen by whoever sends them: past this the bound refuses at once, which is
// what it would have done had it been a block.
const MaxHeld = 1000

// limitStats counts what a rule did to the requests over it, since the route
// was last loaded and on this gateway. Read by the console (Router.Health).
type limitStats struct {
	blocked atomic.Uint64 // refused with 429, a throttle that gave up included
	slowed  atomic.Uint64 // held, then served
	noted   atomic.Uint64 // served, and noted as over
	since   time.Time
}

// LimitHealth is limitStats as the console reads it, one per limit of the
// route and in their order.
type LimitHealth struct {
	Blocked uint64 `json:"blocked,omitempty"`
	Slowed  uint64 `json:"slowed,omitempty"`
	Noted   uint64 `json:"noted,omitempty"`
	// Since is when the counting started (unix seconds): the route's last
	// load on this gateway.
	Since int64 `json:"since"`
}

func (s *limitStats) health() LimitHealth {
	return LimitHealth{Blocked: s.blocked.Load(), Slowed: s.slowed.Load(), Noted: s.noted.Load(), Since: s.since.Unix()}
}

// compiledLimit is one rule with the counter it feeds.
type compiledLimit struct {
	rule    store.RateLimit
	counter *limits.Counter
	// needsIdentity is read from the rule at compile time. Recomputing it per
	// request would be free; keeping it here is what lets the two lists be
	// built once and wrapped at two different depths.
	needsIdentity bool
	// effect and wait are the rule's policy and longest hold, read once.
	effect string
	wait   time.Duration
	// held counts the requests a throttle rule is holding right now.
	held *atomic.Int64
	// said bounds what a rule tells: one line and one signal per caller and
	// per window, however many requests are over.
	said  *limits.Counter
	stats *limitStats
	// route names the route in the journal; empty for an operation's bound.
	route string
}

// compileLimits turns a route's rules into counters, split by what they need.
//
// The counters are made HERE, which means a reload gives a route fresh ones
// and a caller mid-window starts again. That is the honest trade for a design
// with no persistence: carrying counters across a reload would mean keying
// them by rule identity, and a rule has no identity - somebody editing "100 a
// minute" into "200 a minute" would inherit the count of a bound that no
// longer exists.
//
// stats has one entry per rule, in the rules' order, whether the rule compiled
// or not: what the console shows beside each line of the route.
func compileLimits(route string, rules []store.RateLimit) (free, identified []compiledLimit, stats []*limitStats) {
	now := time.Now()
	for _, rule := range rules {
		st := &limitStats{since: now}
		stats = append(stats, st)
		every := rule.Every()
		if every <= 0 || rule.Requests <= 0 {
			continue // refused by SanitizeRateLimits; nothing to enforce
		}
		c := compiledLimit{rule: rule, counter: limits.New(rule.Requests, every),
			needsIdentity: rule.NeedsIdentity(), effect: rule.Effect(), wait: rule.Wait(),
			held: &atomic.Int64{}, said: limits.New(1, every), stats: st, route: route}
		if c.needsIdentity {
			identified = append(identified, c)
		} else {
			free = append(free, c)
		}
	}
	return free, identified, stats
}

// subject is who the caller is, resolved at most once per request and only
// when a rule actually needs it.
type subject struct {
	ok       bool
	userID   string
	tokenID  string
	tenantID string
	caller   store.Caller
}

// limitSubject resolves the caller for the limits that need one. Separate from
// sessionIdentity's own callers on purpose: this runs before the access rule
// has been applied on this path, so it must answer for a caller who may end up
// refused - somebody hammering with credentials that do not work is exactly
// who a bound is for.
func (rt *Router) limitSubject(req *http.Request, wantToken bool) *subject {
	s := &subject{}
	if rt.sm == nil {
		return s
	}
	d, ok := rt.sessionIdentity(req)
	if !ok {
		return s
	}
	s.ok, s.userID, s.tenantID = true, d.UserID, d.TenantID
	s.caller = rt.caller(req, d, ok)
	if wantToken {
		// A second resolve, and only for a rule that counts by token: the id
		// is on the session and sessionIdentity does not carry it out.
		if sess, err := rt.sm.Resolve(req.Context(), req); err == nil {
			s.tokenID = sess.TokenID
		}
	}
	return s
}

// key is what this rule counts by for this request, and "" means the rule does
// not apply to this caller at all.
//
// An anonymous caller has no user, no token and no organisation, so a rule
// keyed on one of those simply does not cover them - it is not a bound of zero
// and not a bound of infinity. Covering them is what a rule per address is
// for, and writing the two together is the ordinary shape.
func (c compiledLimit) key(req *http.Request, s *subject) (string, bool) {
	switch c.rule.Per {
	case store.PerRoute:
		return "", true
	case store.PerIP:
		return limits.AddressKey(filters.ClientIP(req)), true
	case store.PerUser:
		return s.userID, s.userID != ""
	case store.PerToken:
		return s.tokenID, s.tokenID != ""
	case store.PerTenant:
		return s.tenantID, s.tenantID != ""
	}
	return "", false
}

// rateGate applies a set of bounds before next.
//
// ALL of them are checked, not the first that matches: a bound is a bound, and
// "five thousand a minute for the route" and "a hundred a minute per user" are
// both true at once. The first one exceeded answers.
//
// A request refused by a LATER bound has already been counted against the
// earlier ones. Left that way knowingly: undoing it would need a check pass
// and a commit pass over every counter, and the error it removes goes in the
// direction you want to be wrong in - under abuse the wider bounds trip
// sooner, not later.
func (rt *Router) rateGate(rules []compiledLimit, next http.Handler) http.Handler {
	if len(rules) == 0 {
		return next // a route with no bound pays nothing per request
	}
	wantToken := false
	needsSubject := false
	for _, c := range rules {
		needsSubject = needsSubject || c.needsIdentity
		wantToken = wantToken || c.rule.Per == store.PerToken
	}
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		s := &subject{}
		if needsSubject {
			s = rt.limitSubject(req, wantToken)
		}
		now := time.Now()
		var held time.Duration
		for i := range rules {
			c := &rules[i]
			if !c.rule.Applies.Empty() && !c.rule.Applies.Grants(s.caller) {
				continue
			}
			key, covered := c.key(req, s)
			if !covered {
				continue
			}
			v := c.counter.Allow(key, now)
			if v.OK {
				continue
			}
			switch c.effect {
			case store.PolicyLog:
				// Served all the same: this bound is being calibrated.
				c.stats.noted.Add(1)
				rt.tellOver(c, key, s, "noted")
			case store.PolicyThrottle:
				waited, ok := c.hold(req, key, v)
				if !ok {
					if req.Context().Err() != nil {
						return // the caller left: nobody to answer
					}
					c.stats.blocked.Add(1)
					rt.tellOver(c, key, s, "refused")
					refuseRate(w, req, c.rule, v)
					return
				}
				c.stats.slowed.Add(1)
				rt.tellOver(c, key, s, "slowed")
				held += waited
			default:
				c.stats.blocked.Add(1)
				rt.tellOver(c, key, s, "refused")
				refuseRate(w, req, c.rule, v)
				return
			}
		}
		if held > 0 {
			// Said on the answer, so a developer reading a slow response
			// learns that it waited here and not in the service.
			w.Header().Set("RateLimit-Waited", strconv.FormatFloat(held.Seconds(), 'f', 3, 64))
		}
		next.ServeHTTP(w, req)
	})
}

// hold keeps a request over a throttle bound until the window has room, and
// says how long that took. False when it will not be served: the wait would
// pass the rule's longest, too many are held already, or the caller left.
func (c *compiledLimit) hold(req *http.Request, key string, v limits.Verdict) (time.Duration, bool) {
	if v.RoomIn > c.wait {
		return 0, false // known now: do not hold a request only to refuse it later
	}
	if c.held.Add(1) > MaxHeld {
		c.held.Add(-1)
		return 0, false
	}
	defer c.held.Add(-1)
	start := time.Now()
	deadline := start.Add(c.wait)
	next := v.RoomIn
	timer := time.NewTimer(next)
	defer timer.Stop()
	for {
		select {
		case <-req.Context().Done():
			return 0, false
		case <-timer.C:
		}
		now := time.Now()
		// Asked again rather than assumed: others were waiting for the same
		// room, and one of them may have taken it.
		again := c.counter.Allow(key, now)
		if again.OK {
			return now.Sub(start), true
		}
		if now.Add(again.RoomIn).After(deadline) {
			return 0, false
		}
		timer.Reset(again.RoomIn)
	}
}

// tellOver says that a rule was passed: a line in the journal, and a signal to
// the console that the route's counts moved. Once per caller and per window,
// whatever the traffic: a flood must not become a flood of lines.
func (rt *Router) tellOver(c *compiledLimit, key string, s *subject, what string) {
	if !c.said.Allow(key, time.Now()).OK {
		return
	}
	attrs := []any{"route", c.route, "per", c.rule.Per, "requests", c.rule.Requests, "window", c.rule.Window,
		"policy", c.effect, "outcome", what}
	if s != nil && s.caller.Username != "" {
		attrs = append(attrs, "user", s.caller.Username)
	}
	if c.rule.Per == store.PerIP {
		attrs = append(attrs, "address", key)
	}
	slog.Info("rate limit passed", attrs...)
	if told := rt.limitPassed.Load(); told != nil {
		(*told)()
	}
}

// LimitPassed names who is told that a route's rate limits counted something:
// the console's route health, which then reads Health again.
func (rt *Router) LimitPassed(told func()) { rt.limitPassed.Store(&told) }

// refuseRate answers 429 and says what to do about it.
func refuseRate(w http.ResponseWriter, r *http.Request, rule store.RateLimit, v limits.Verdict) {
	secs := int(v.ResetIn / time.Second)
	if secs < 1 {
		secs = 1
	}
	h := w.Header()
	// The standard fields (QUOTA-02). A client that reads them backs off on
	// its own, which is the difference between a bound that protects a service
	// and one that turns every caller into a retry storm.
	h.Set("RateLimit-Limit", strconv.Itoa(v.Limit))
	h.Set("RateLimit-Remaining", strconv.Itoa(v.Remaining))
	h.Set("RateLimit-Reset", strconv.Itoa(secs))
	h.Set("Retry-After", strconv.Itoa(secs))
	h.Set("Content-Type", "text/plain; charset=utf-8")
	// Nothing was served, so nothing may be cached: the next request, a second
	// later, must reach the gateway rather than be answered from this.
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusTooManyRequests)
	if r != nil && r.Method == http.MethodHead {
		return
	}
	// Which bound was hit, in the words it was written in: "too many requests"
	// alone leaves an operator guessing which of a route's three rules fired.
	_, _ = fmt.Fprintf(w, "too many requests: this route allows %d per %s every %s, try again in %ds\n",
		rule.Requests, rule.Per, rule.Every(), secs)
}
