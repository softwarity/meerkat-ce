package gateway

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/softwarity/meerkat/internal/store"
)

// Identity simulation (Try it out): the API-docs page lets a privileged tester
// call a route AS an arbitrary user with arbitrary roles - no account, no
// session to prepare. The two headers are honored only when the request ALSO
// carries an admin session (the admin cookie rides along on a same-host
// deployment) whose user is root, infra-admin or dev; anyone else gets
// an explicit 403. The simulated identity then replaces the data-plane session
// everywhere it counts - access gates, endpoint security (RBAC-07), page stamp,
// identity forwarding - so the route and the upstream behave exactly as they
// would for a real user shaped like that.
const (
	SimulateUserHeader  = "X-Meerkat-Simulate-User"
	SimulateRolesHeader = "X-Meerkat-Simulate-Roles"
)

var errSimulationRefused = errors.New(
	"identity simulation requires a signed-in admin session (root, infra-admin or dev) or a data session with the dev capability")

// simulationActor decides WHO may simulate: a privileged admin session (the
// console's swagger and test tools) or a data-plane session whose user holds
// the dev capability (the developer docs simulate on their own plane). via
// names the tool for the audit trail.
func (rt *Router) simulationActor(req *http.Request) (actor store.User, via string, ok bool) {
	if rt.AdminSessions != nil {
		if sess, err := rt.AdminSessions.Resolve(req.Context(), req); err == nil && sess.Pending == "" && fullPerimeter(sess) {
			if u, err := rt.st.GetUserByID(req.Context(), sess.UserID); err == nil && u.Enabled &&
				(u.Root || u.InfraAdmin || u.Dev) {
				return u, "console-swagger", true
			}
		}
	}
	// The data-plane branch follows the dev capability: this is the
	// developer's OWN plane. The admin branch above does not - it is the
	// console's test facility, gated by control-plane capabilities, and
	// taking developer tools from the served applications is not taking Try
	// it out from the console.
	if rt.sm != nil {
		if sess, err := rt.sm.Resolve(req.Context(), req); err == nil && sess.Pending == "" {
			if u, err := rt.st.GetUserByID(req.Context(), sess.UserID); err == nil && rt.st.DevAllowed(req.Context(), u) {
				return u, "dev-swagger", true
			}
		}
	}
	return store.User{}, "", false
}

// fullPerimeter says whether an admin-plane session may act with everything
// its user may: a person signed in (no token), or a token whose perimeter is
// full. A read-only, schedules or notifications token is let into the admin
// API for that perimeter alone, and posing an identity on the data plane, or
// walking through maintenance, is in none of them.
func fullPerimeter(sess store.Session) bool {
	return sess.TokenID == "" || sess.TokenScope == store.ScopeFull
}

type simKey struct{}

// withSimulatedIdentity poses d as the request's effective identity - what
// sessionIdentity answers from here on.
func withSimulatedIdentity(ctx context.Context, d identityData) context.Context {
	return context.WithValue(ctx, simKey{}, d)
}

// simMeta records that THIS request is a simulated (test) call, not a genuine
// user action: who is really behind it and through which tool. It becomes a
// log line on the gateway and marker headers on the upstream request, so the
// backend's own action log can tell a swagger test from real traffic.
type simMeta struct {
	By  string // the real signed-in user driving the test ("" for a bare token)
	Via string // dev-swagger | console-swagger | test-token | ui-test
	// Route scopes a UI test (uisim.go): the refusal page needs it to offer
	// the exit. Empty for the swagger flows.
	Route string
}

type simMetaKey struct{}

func withSimMeta(ctx context.Context, m simMeta) context.Context {
	return context.WithValue(ctx, simMetaKey{}, m)
}

func simulationMeta(ctx context.Context) (simMeta, bool) {
	m, ok := ctx.Value(simMetaKey{}).(simMeta)
	return m, ok
}

// specReadKey marks an IN-PROCESS spec read (developer docs): the caller was
// already verified, and reading a route's OpenAPI contract must not
// additionally require a data session - actual calls stay gated. Never set on
// a network request.
//
// The mark names the ONE route whose contract is being read. It used to be a
// bare yes, and the request it rode was matched like any other: a Host chosen
// by the caller could land it on another route, whose gates it walked through
// all the same. The router now honours it on that route alone (specReadFor).
type specReadKey struct{}

// WithSpecRead marks ctx as an internal read of routeID's spec, which that
// route's access gates let through.
func WithSpecRead(ctx context.Context, routeID string) context.Context {
	return context.WithValue(ctx, specReadKey{}, routeID)
}

func isSpecRead(ctx context.Context) bool {
	id, _ := ctx.Value(specReadKey{}).(string)
	return id != ""
}

// specReadFor is req as route routeID must see it: the spec-read mark kept
// when the read is for this route, dropped otherwise - so another route the
// request happens to match gates it as it gates anybody.
func specReadFor(req *http.Request, routeID string) *http.Request {
	id, _ := req.Context().Value(specReadKey{}).(string)
	if id == "" || id == routeID {
		return req
	}
	return req.WithContext(context.WithValue(req.Context(), specReadKey{}, ""))
}

// WithAgentCaller poses the identity an administrator's agent calls a route
// as (MCP-08), in the context of a request the control plane hands straight
// to the data plane - so, like a scheduled call, nothing of it travels on a
// wire and nothing of it can be forged from outside. by is the account behind
// the agent's token and token its name: both reach the gateway's log and the
// marker headers the service receives, so its own log can tell a test from
// real traffic. The roles are expanded through the catalogue, as a session's.
func (rt *Router) WithAgentCaller(ctx context.Context, user string, roles []string, tenantID, by, token string) context.Context {
	d := identityData{UserID: "simulated", Username: user, Fullname: "Agent call", TenantID: tenantID,
		Roles: rt.expandSimRoles(ctx, roles), Arrays: rt.arrayFields(ctx)}
	if tenantID != "" {
		if t, err := rt.st.GetTenant(ctx, tenantID); err == nil {
			d.Tenant = t.Name
			d.Restricted = t.Restricted
			d.TenantFields = t.Fields
			d.OwnFields, d.OwnArrays = t.OwnValues, store.ArrayFields(t.OwnFields)
		}
	}
	via := "mcp"
	if token != "" {
		via = "mcp:" + token
	}
	ctx = withSimulatedIdentity(ctx, d)
	return withSimMeta(ctx, simMeta{By: by, Via: via})
}

// PublicPath is where a client reaches a spec path through the route: under
// the route's prefix, unless the spec's path already carries it. Both shapes
// are common: a route that strips its prefix before the service sees the path,
// and a service mounted under the same prefix itself whose spec leaves it out
// of its paths - either way a client sends the prefix.
func PublicPath(route store.Route, specPath string) string {
	prefix := strings.TrimRight(routeMatchPrefix(route), "/")
	if prefix == "" || specPath == prefix || strings.HasPrefix(specPath, prefix+"/") {
		return specPath
	}
	return prefix + specPath
}

// RouteHost is the host a request must carry to reach the route: its first
// literal host predicate, or "" when it matches any host.
func RouteHost(route store.Route) string { return routeLiteralHost(route) }

// simulatedIdentity returns the identity posed by validated simulate headers.
func simulatedIdentity(ctx context.Context) (identityData, bool) {
	d, ok := ctx.Value(simKey{}).(identityData)
	return d, ok
}

// expandSimRoles applies the role hierarchy (RBAC-01) to a simulated
// identity: posing a role implies its descendants, exactly as a real session
// resolves them. Names outside the catalogue pass through (an app-only role
// stays testable); everything is class-token filtered like session roles.
func (rt *Router) expandSimRoles(ctx context.Context, roles []string) []string {
	expanded, err := rt.st.ExpandRoleNames(ctx, roles)
	if err != nil {
		return roles
	}
	out := make([]string, 0, len(expanded))
	for _, r := range expanded {
		if schemeTokenOK.MatchString(r) {
			out = append(out, r)
		}
	}
	return out
}

// applySimulation validates the simulate headers and stashes the simulated
// identity in the request context. Requests without the headers pass through
// untouched; requests with them and no privileged admin session are refused.
func (rt *Router) applySimulation(req *http.Request) (*http.Request, error) {
	// An ephemeral test token IS the authorization: minted by a privileged
	// admin, TTL-bounded, self-contained - no session needed alongside.
	if auth := req.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer "+SimTokenPrefix) {
		d, ok := rt.verifySimulationToken(strings.TrimPrefix(auth, "Bearer "))
		if !ok {
			return nil, errSimTokenInvalid
		}
		d.Roles = rt.expandSimRoles(req.Context(), d.Roles)
		slog.Info("simulated request (swagger test)", "via", "test-token", "as", d.Username,
			"roles", d.Roles, "method", req.Method, "path", req.URL.Path)
		ctx := context.WithValue(req.Context(), simKey{}, d)
		ctx = withSimMeta(ctx, simMeta{Via: "test-token"})
		return req.WithContext(ctx), nil
	}
	user := strings.TrimSpace(req.Header.Get(SimulateUserHeader))
	rolesRaw := strings.TrimSpace(req.Header.Get(SimulateRolesHeader))
	if user == "" && rolesRaw == "" {
		return req, nil
	}
	actor, via, ok := rt.simulationActor(req)
	if !ok {
		return nil, errSimulationRefused
	}
	d := identityData{UserID: "simulated", Username: user, Fullname: "Simulated identity"}
	for role := range strings.SplitSeq(rolesRaw, ",") {
		if role = strings.TrimSpace(role); role != "" && schemeTokenOK.MatchString(role) {
			d.Roles = append(d.Roles, role)
		}
	}
	d.Roles = rt.expandSimRoles(req.Context(), d.Roles)
	slog.Info("simulated request (swagger test)", "via", via, "by", actor.Username, "as", user,
		"roles", d.Roles, "method", req.Method, "path", req.URL.Path)
	ctx := context.WithValue(req.Context(), simKey{}, d)
	ctx = withSimMeta(ctx, simMeta{By: actor.Username, Via: via})
	return req.WithContext(ctx), nil
}

// ── Ephemeral test tokens ────────────────────────────────────────────────────
//
// The API screen mints a short-lived token carrying an arbitrary identity
// (user + roles), pasted into swagger's Authorize: the whole authorization
// travels IN the token, so Try it out works without cookies or sessions. The
// HMAC key is drawn per boot and never leaves the process - tokens die with
// it, which is exactly the lifespan a test artifact deserves.

// SimTokenPrefix marks an ephemeral test token in an Authorization header.
const SimTokenPrefix = "mksim_"

var errSimTokenInvalid = errors.New("invalid or expired test token - mint a fresh one on the API screen")

type simTokenClaims struct {
	User  string   `json:"u"`
	Roles []string `json:"r"`
	Exp   int64    `json:"e"`
}

// MintSimulationToken issues a test token for the given identity; the admin
// API gates WHO may call this (root, infra-admin or dev).
func (rt *Router) MintSimulationToken(user string, roles []string, ttl time.Duration) (string, time.Time) {
	exp := time.Now().Add(ttl)
	payload, _ := json.Marshal(simTokenClaims{User: user, Roles: roles, Exp: exp.Unix()})
	return SimTokenPrefix + rt.seal(simTokenLabel, payload), exp
}

// The labels the simulation key seals under, one per kind of seal, so that
// none verifies as another. The swagger token's is empty: it was the first,
// and its tokens already in hands carry no label.
const (
	simTokenLabel = ""
	uiSimLabel    = "ui-test\x00"
)

// seal is payload with its HMAC under the simulation key, label first:
// base64url(payload) "." base64url(mac), both unpadded.
func (rt *Router) seal(label string, payload []byte) string {
	return base64.RawURLEncoding.EncodeToString(payload) + "." +
		base64.RawURLEncoding.EncodeToString(rt.sealMAC(label, payload))
}

// open is the payload of a value seal wrote under label, false for anything
// malformed or forged. Whether the payload is still valid (its expiry) is
// the caller's to read.
func (rt *Router) open(label, v string) ([]byte, bool) {
	p64, m64, ok := strings.Cut(v, ".")
	if !ok {
		return nil, false
	}
	payload, err := base64.RawURLEncoding.DecodeString(p64)
	if err != nil {
		return nil, false
	}
	sig, err := base64.RawURLEncoding.DecodeString(m64)
	if err != nil {
		return nil, false
	}
	if !hmac.Equal(sig, rt.sealMAC(label, payload)) {
		return nil, false
	}
	return payload, true
}

func (rt *Router) sealMAC(label string, payload []byte) []byte {
	mac := hmac.New(sha256.New, rt.simKey())
	mac.Write([]byte(label))
	mac.Write(payload)
	return mac.Sum(nil)
}

// verifySimulationToken authenticates a minted token and yields its identity.
func (rt *Router) verifySimulationToken(token string) (identityData, bool) {
	payload, ok := rt.open(simTokenLabel, strings.TrimPrefix(token, SimTokenPrefix))
	if !ok {
		return identityData{}, false
	}
	var claims simTokenClaims
	if err := json.Unmarshal(payload, &claims); err != nil || time.Now().Unix() > claims.Exp {
		return identityData{}, false
	}
	d := identityData{UserID: "simulated", Username: claims.User, Fullname: "Simulated identity"}
	for _, role := range claims.Roles {
		if role != "" && schemeTokenOK.MatchString(role) {
			d.Roles = append(d.Roles, role)
		}
	}
	return d, true
}
