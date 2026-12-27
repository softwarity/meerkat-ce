package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/softwarity/meerkat/internal/config"
	"github.com/softwarity/meerkat/internal/discovery"
	"github.com/softwarity/meerkat/internal/edition"
	"github.com/softwarity/meerkat/internal/filters"
	"github.com/softwarity/meerkat/internal/gateway"
	"github.com/softwarity/meerkat/internal/logging"
	"github.com/softwarity/meerkat/internal/mcp"
	"github.com/softwarity/meerkat/internal/metrics"
	"github.com/softwarity/meerkat/internal/routing"
	"github.com/softwarity/meerkat/internal/store"
	"github.com/softwarity/meerkat/internal/version"
)

// The agent endpoint (MCP-01): ONE path on the control plane, behind the same
// guard as the API it sits next to.
//
// No port of its own. A port here is a listener, a row in the certificates
// table, a firewall rule, an ingress and an environment variable - and the
// administrator whose agent is asking already reaches this one, since it is
// where their console lives.
//
// The tools speak the PRODUCT, not the REST API. One tool per endpoint would
// be sixty tools, and an agent that recomposes HTTP calls instead of doing the
// work; a dozen that answer questions an administrator actually asks is the
// whole difference.
// originOf is this plane as the caller reached it.
func originOf(r *http.Request) string {
	scheme := "http"
	if filters.Secure(r) {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

func (a *API) registerMCP(mux Mux) {
	// Infrastructure: the switch decides whether the DOOR exists on the control
	// plane, like the certificate of that plane. It hands out nothing - what
	// comes through it is bounded by the token it presents - so it is not a
	// partition anybody crosses.
	mux.Handle("GET /api/settings/agent", a.gw(a.getAgentSetting))
	mux.Handle("PUT /api/settings/agent", a.infraAdmin(a.putAgentSetting))
	// The whole path, not "POST /mcp": the console's catch-all sits under "/",
	// so a GET here would be answered by the single-page app - a client
	// probing for the transport's optional stream would get HTML and a 200,
	// which is worse than a refusal. The transport answers for its own path
	// and says what it allows.
	mux.Handle("/mcp", a.agentDoor(a.authed(a.serveMCP)))
}

// agentSetting is the switch, and it ships OFF (MCP-01). A control-plane token
// is required either way, so this is not the lock - it is the decision that
// the door exists at all, taken by a person rather than inherited from an
// upgrade. Same rule as the issue tracker, same place: the screen where you
// would look for it, which is where the tokens are minted.
type agentSetting struct {
	Enabled bool `json:"enabled"`
}

func (a *API) agentEnabled(ctx context.Context) bool {
	var enabled bool
	_ = a.st.GetSetting(ctx, store.SettingAgentEnabled, &enabled)
	return enabled
}

func (a *API) getAgentSetting(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, agentSetting{Enabled: a.agentEnabled(r.Context())})
}

func (a *API) putAgentSetting(w http.ResponseWriter, r *http.Request, actor store.User) {
	var body agentSetting
	if err := decodeStrict(r, &body); err != nil {
		writeErr(w, bodyStatus(err), "malformed setting: "+err.Error())
		return
	}
	before := agentSetting{Enabled: a.agentEnabled(r.Context())}
	if err := a.st.SetSetting(r.Context(), store.SettingAgentEnabled, body.Enabled); err != nil {
		a.internal(w, err)
		return
	}
	a.auditUpdate(r.Context(), actor, "agent.expose", "settings", "", "", "", before, body)
	writeJSON(w, http.StatusOK, body)
}

// mcpServer builds the tool set. Rebuilt per call rather than cached: it costs
// nothing next to the work the tools do, and a server value that outlives a
// request would have to be kept in step with a router reload.
func (a *API) mcpServer() *mcp.Server {
	return mcp.NewServer("meerkat", version.Version, a.tools())
}

// agentDoor closes the whole endpoint when the switch is off (MCP-01), BEFORE
// authentication: a door that does not exist answers the same to everyone, and
// a client would otherwise be told to go and authorise for nothing.
func (a *API) agentDoor(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !a.agentEnabled(r.Context()) {
			writeErr(w, http.StatusNotFound,
				"the agent endpoint is switched off: turn it on in the console, under Infra, MCP")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (a *API) serveMCP(w http.ResponseWriter, r *http.Request, actor store.User) {
	sess, err := a.sm.Resolve(r.Context(), r)
	if err != nil {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	caller := mcp.Caller{ReadOnly: sess.TokenScope == store.ScopeReadOnly}
	// The tools run as the caller: they read the actor from the context rather
	// than take it as an argument, so a tool added later cannot forget it.
	r = r.WithContext(context.WithValue(r.Context(), mcpActorKey{}, actor))
	// And its credentials, for the calls the agent makes through the control
	// plane itself (mcp_api.go): they go in as this request came, so the
	// guards, the token's perimeter and the audit see the same caller.
	r = r.WithContext(context.WithValue(r.Context(), mcpCredsKey{}, mcpCreds(r)))
	a.mcpServer().Handle(w, r, caller, a.mcpAllowOrigin)
}

// mcpAllowOrigin refuses every browser origin. An agent is not a browser, so
// an Origin header on this endpoint is a page trying to drive the gateway with
// the operator's credentials - the rebinding attack the specification warns
// about. The console has the REST API and needs nothing here.
func (a *API) mcpAllowOrigin(string) bool { return false }

type mcpActorKey struct{}

// mcpActor returns the user the current tool call runs as.
func mcpActor(ctx context.Context) store.User {
	u, _ := ctx.Value(mcpActorKey{}).(store.User)
	return u
}

// Who may run a tool. These mirror the guards the REST endpoints carry
// (a.infraAdmin, a.appAdmin, a.rootOnly) on purpose: an agent must not be a
// second door into what the console refuses, and the day a capability moves,
// the two have to move together.
func administersRouting(ctx context.Context) bool {
	u := mcpActor(ctx)
	return u.Root || u.InfraAdmin
}

func administersIdentity(ctx context.Context) bool {
	u := mcpActor(ctx)
	return u.Root || u.AppAdmin
}

func isRoot(ctx context.Context) bool { return mcpActor(ctx).Root }

// administersSomething is the audit trail's own rule: whoever administers a
// domain sees that domain's events, and the tool then answers with exactly the
// window the console would show them.
func (a *API) administersSomething(ctx context.Context) bool {
	_, ok := a.auditScope(ctx, mcpActor(ctx))
	return ok
}

// object is the argument schema of a tool, spelled out. Written literally
// rather than derived from a Go type: this text is READ BY A MODEL, and the
// wording of a field description is what decides whether the call arrives
// correct on the first try.
func object(props map[string]any, required ...string) map[string]any {
	s := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func noArgs() map[string]any { return object(map[string]any{}) }

func str(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }

// decode reads a tool's arguments, refusing what it does not know: a model
// that invents a field must be told, or it will keep inventing it.
func decode(args json.RawMessage, into any) error {
	if len(args) == 0 {
		return nil
	}
	dec := json.NewDecoder(strings.NewReader(string(args)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		return fmt.Errorf("bad arguments: %w", err)
	}
	return nil
}

// tools is the whole catalogue.
func (a *API) tools() []mcp.Tool {
	read := []mcp.Tool{
		{
			Name: "describe_gateway", Title: "Describe the gateway", ReadOnly: true,
			Description: "What this Meerkat installation is: edition (community or Enterprise), version, " +
				"tenant mode, and how many routes, users and tenants it holds. " +
				"Call this FIRST: it says which edition you are talking to, and what your own perimeter " +
				"is. Both matter for the same reason - an Enterprise capability is absent from the " +
				"Community edition, and a tool outside your perimeter is not in your list - so knowing them " +
				"is how you say 'that needs the Enterprise edition' or 'this token may not change " +
				"anything' instead of failing at it.",
			Schema: noArgs(),
			Call:   a.toolDescribe,
		},
		{
			Name: "list_routes", Allow: administersRouting, Title: "List the routes", ReadOnly: true,
			Description: "Every route in matching order, one line each: name, whether it is enabled, " +
				"the paths it matches, its target and its access rule. This is the map of the gateway. " +
				"Use get_route for the full definition of one of them.",
			Schema: noArgs(),
			Call:   a.toolListRoutes,
		},
		{
			Name: "get_route", Allow: administersRouting, Title: "Get one route", ReadOnly: true,
			Description: "The complete definition of one route: predicates, filters, target, access rule, " +
				"identity forwarding, per-endpoint security and OpenAPI declaration. For a UI route that strips " +
				"a prefix, `strays` lists what its pages asked for OUTSIDE the route since it was last saved " +
				"(landing on a catch-all, a 404 or no route): an application writing its addresses from the root, " +
				"which `ui.rootPaths` or a host of its own fixes.",
			Schema: object(map[string]any{
				"id": str("The route id, as given by list_routes."),
			}, "id"),
			Call: a.toolGetRoute,
		},
		{
			Name: "test_routing", Allow: administersRouting, Title: "Test which route a request reaches", ReadOnly: true,
			Description: "Answer 'where does this call land, and why'. Give a request and it names the " +
				"winning route and what each route did with it; give a routeId and it builds a request " +
				"that SHOULD reach that route. Nothing is proxied and nothing is written. " +
				"This is the tool for diagnosing a route that does not catch what its author expected.",
			Schema: object(map[string]any{
				"routeId": str("Optional: the route you expect to win. Seeds a request from its predicates."),
				"request": map[string]any{
					"type":        "object",
					"description": "Optional: the request to try, overriding the seeded one field by field.",
					"properties": map[string]any{
						"method":     str("GET, POST..."),
						"path":       str("The path as the client sends it, e.g. /api/orders/42."),
						"host":       str("The Host header."),
						"remoteAddr": str("The client address, e.g. 10.0.0.4:51000."),
						"headers":    map[string]any{"type": "object", "description": "Request headers by name."},
					},
				},
				// Without this the tool answers for an anonymous caller only,
				// which is the wrong answer to the question people actually
				// ask: "why does ALICE not reach this". A route's rule takes
				// part in choosing it, so identity changes the winner.
				"as": map[string]any{
					"type": "object",
					"description": "Optional: who the request pretends to come from. Omit for an anonymous caller. " +
						"A route's access rule takes part in CHOOSING it - a caller a rule turns away falls " +
						"through to the next route that matches - so this is what answers 'why does this " +
						"person land somewhere else'.",
					"properties": map[string]any{
						"username":    str("The account, for a rule that names people."),
						"tenantId":    str("The tenant ACTIVE on the session, which is what a rule reads. Not the ones they belong to."),
						"roles":       map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "The effective roles IN that tenant."},
						"memberships": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "The tenants they could switch to. These grant nothing; they tell a final refusal from one a switch would fix."},
						"signedIn":    map[string]any{"type": "boolean", "description": "There is a session, with no tenant chosen - what a fresh account looks like."},
					},
				},
			}),
			Call: a.toolTestRouting,
		},
		{
			Name: "list_users", Allow: administersIdentity, Title: "List the accounts", ReadOnly: true,
			Description: "The local accounts: username, full name, e-mail, whether enabled, the " +
				"administrative capabilities each one holds, and the values of the application's account " +
				"fields (get_field_model defines them, save_user sets them).",
			Schema: noArgs(),
			Call:   a.toolListUsers,
		},
		{
			Name: "list_tenants", Allow: administersIdentity, Title: "List the tenants", ReadOnly: true,
			Description: "The tenants and their owner. In single-tenant mode there " +
				"is one, and the others are held back rather than deleted. Each carries its custom fields: " +
				"the values of the application's tenant fields, its own fields (sent as tenant:<name> / " +
				"Tenant-<name>) and the definitions of its member fields (sent as member:<name> / Member-<name>, " +
				"values in list_members). save_tenant_fields writes them. restricted marks a tenant whose sessions " +
				"open only the routes whose access lists it (level tenants), open routes included.",
			Schema: noArgs(),
			Call:   a.toolListTenants,
		},
		{
			Name: "list_services", Allow: administersRouting, Title: "List what the runtime can route to", ReadOnly: true,
			Description: "The services this gateway's runtime knows about - Swarm services, Docker containers or " +
				"Kubernetes services, of its own namespace unless another is named - with the ports they listen on " +
				"inside and a suggested upstream url. On Kubernetes the answer also lists the namespaces that hold a " +
				"service, when the deployment grants reading them. Ask this BEFORE writing an upstream by hand: a name that " +
				"does not resolve or a port belonging to the neighbouring service only shows up when traffic does. An " +
				"installation with no runtime to ask answers why, and an upstream typed by hand still works.",
			Schema: object(map[string]any{
				"namespace": str("Kubernetes only: the namespace to list, among those the answer names. Omit for the gateway's own."),
			}),
			Call: a.toolListServices,
		},
		{
			Name: "read_traffic", Allow: administersRouting, Title: "Read what is passing through", ReadOnly: true,
			Description: "What the gateway has actually served over the last hour, per route: requests by " +
				"status class, latency, and upstream failures by kind. Use it to answer 'is anything broken " +
				"or slow right now', and to tell a route that is failing from one nobody is calling - the two " +
				"look identical in a configuration. Summed over every node of a cluster, and each interval " +
				"says how many it covers. In memory: a restart starts a new hour. " +
				"It also answers WHICH endpoint the time went to, in `endpoints`: the costliest twenty " +
				"operations, named by their template (/orders/{id}), never by a raw path. They cover the " +
				"same minutes as the samples - `since` says from when - so a route's endpoints add up to " +
				"the route, on the node that answered. " +
				"A line marked `deduced` was named from the SHAPE of the paths seen, not from a spec: " +
				"identifier-looking segments were folded to {id}, which can be wrong (a year reads like an " +
				"id). Declaring an OpenAPI spec on the route is what makes its names exact.",
			Schema: object(map[string]any{
				"minutes": map[string]any{"type": "integer", "description": "How far back, 1 to 60 (default 15)."},
			}),
			Call: a.toolReadTraffic,
		},
		{
			Name: "read_logs", Allow: administersRouting, Title: "Read the gateway's own log", ReadOnly: true,
			Description: "The last lines this gateway wrote about itself - startup, reloads, upstreams going " +
				"down, refused configurations - newest last, with their level, message, attributes and " +
				"trace id. Use it to answer 'why is this route failing' or 'what happened at startup'. " +
				"The lines are the node that answered (`node`); in a cluster the others hold their own. " +
				"The access log (one line per request) is not in it: read_traffic answers that.",
			Schema: object(map[string]any{
				"limit":  map[string]any{"type": "integer", "description": "How many lines, 1 to 500 (default 100)."},
				"level":  str("Optional: only this level and above - debug, info, warn or error."),
				"search": str("Optional: only lines whose message or attributes contain this text, ignoring case."),
			}),
			Call: a.toolReadLogs,
		},
		{
			Name: "read_audit", Allow: a.administersSomething, Title: "Read the audit trail", ReadOnly: true,
			Description: "Who changed what, most recent first, with the value before and after each field. " +
				"Use it to answer 'when did this change and who did it'. The trail also holds the SECURITY " +
				"of the accounts - sign-ins, refused sign-ins with their reason and address, a factor or a " +
				"password changed by its owner: kind 'security' keeps those, kind 'admin' leaves them out.",
			Schema: object(map[string]any{
				"limit":  map[string]any{"type": "integer", "description": "How many events, 1 to 200 (default 50)."},
				"target": str("Optional: only this kind of object - route, user, role, settings, tenant, token, issue, account (an application account's security), console (a console sign-in), endpoint (a call of an audited operation)."),
				"kind":   str("Optional: 'admin' for the changes, 'security' for the sign-ins and the ways into an account. Both when absent."),
			}),
			Call: a.toolReadAudit,
		},
		{
			Name: "export_configuration", Allow: isRoot, Title: "Export the whole configuration", ReadOnly: true,
			Description: "The entire infrastructure as one YAML document: routes, roles, tenants, " +
				"authorities, OIDC clients, settings and the vault entries it REFERENCES (never their values). " +
				"An OIDC client's secret is carried as its sha256 (secretHash) only, never in clear. " +
				"The cheapest way to get the whole picture in one call before answering a broad question. " +
				"Pictures are left out, as they are in a plain export.",
			Schema: noArgs(),
			Call:   a.toolExportConfiguration,
		},
	}
	// The half that changes something, and its own file says how (mcp_write.go).
	read = append(read, a.lookTools()...)
	read = append(read, a.writeTools()...)
	read = append(read, a.scheduleTools()...)
	read = append(read, a.notificationTools()...)
	read = append(read, a.roleTools()...)
	read = append(read, a.oidcTools()...)
	read = append(read, a.identityTools()...)
	read = append(read, a.apiTools()...)
	read = append(read, a.grantTools()...)
	read = append(read, a.accountTools()...)
	read = append(read, a.fieldTools()...)
	read = append(read, a.gitTools()...)
	read = append(read, a.callTools()...)
	return append(read, a.lookWriteTools()...)
}

// routeLine is a route as an agent needs it in a list: enough to choose one,
// not enough to flood the conversation. A full dump of fifty routes is tens of
// thousands of tokens for a question that was "which one handles /api".
type routeLine struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Order   int      `json:"order"`
	Enabled bool     `json:"enabled"`
	Paths   []string `json:"paths,omitempty"`
	Target  string   `json:"target"`
	Access  string   `json:"access"`
	IsUI    bool     `json:"isUi"`
}

func (a *API) toolDescribe(ctx context.Context, _ json.RawMessage) (any, error) {
	routes, err := a.st.ListRoutes(ctx)
	if err != nil {
		return nil, err
	}
	users, err := a.st.ListUsers(ctx)
	if err != nil {
		return nil, err
	}
	tenants, err := a.st.ListTenants(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]any{
		"product":    "Meerkat, an app-gateway that also holds the identity of the applications behind it",
		"version":    version.Version,
		"edition":    edition.Name,
		"enterprise": edition.Enterprise,
		"tenancy":    a.st.Tenancy(ctx),
		"routes":     len(routes),
		"users":      len(users),
		"tenants":    len(tenants),
		"actingAs":   mcpActor(ctx).Username,
		"perimeter":  tokenPerimeter(ctx),
	}
	if !edition.Enterprise {
		// So the agent can SAY why, instead of stopping at a tool it cannot
		// find. The community image simply does not carry that code.
		out["enterpriseWouldAdd"] = []string{
			"more than one tenant",
			"arranging the built-in pages (layouts)",
			"the orchestrator directories",
			"removing the Meerkat mark",
		}
	}
	return out, nil
}

func (a *API) toolListRoutes(ctx context.Context, _ json.RawMessage) (any, error) {
	routes, err := a.st.ListRoutes(ctx)
	if err != nil {
		return nil, err
	}
	lines := make([]routeLine, 0, len(routes))
	for _, r := range routes {
		lines = append(lines, routeLine{
			ID: r.ID, Name: r.Name, Order: r.Order, Enabled: r.Enabled,
			Paths: routing.MatchPaths(r.Predicates), Target: routeTarget(r),
			Access: accessSummary(r.Access), IsUI: r.IsUI,
		})
	}
	return map[string]any{"routes": lines}, nil
}

func (a *API) toolGetRoute(ctx context.Context, args json.RawMessage) (any, error) {
	var in struct {
		ID string `json:"id"`
	}
	if err := decode(args, &in); err != nil {
		return nil, err
	}
	if in.ID == "" {
		return nil, fmt.Errorf("which route: pass the id given by list_routes")
	}
	route, err := a.st.GetRoute(ctx, in.ID)
	if err != nil {
		return nil, fmt.Errorf("no route %q: call list_routes for the ids", in.ID)
	}
	if a.router != nil {
		if strays := a.router.Strays(in.ID); len(strays) > 0 {
			return struct {
				store.Route
				Strays []gateway.Stray `json:"strays"`
			}{route, strays}, nil
		}
	}
	return route, nil
}

func (a *API) toolTestRouting(ctx context.Context, args json.RawMessage) (any, error) {
	var p probePayload
	if err := decode(args, &p); err != nil {
		return nil, err
	}
	if p.TargetRouteID == "" && p.Request == nil {
		return nil, fmt.Errorf("nothing to test: pass a request, a routeId, or both")
	}
	return a.probe(ctx, p)
}

func (a *API) toolListUsers(ctx context.Context, _ json.RawMessage) (any, error) {
	users, err := a.st.ListUsers(ctx)
	if err != nil {
		return nil, err
	}
	type line struct {
		ID           string            `json:"id"`
		Username     string            `json:"username"`
		Fullname     string            `json:"fullname,omitempty"`
		Email        string            `json:"email,omitempty"`
		Enabled      bool              `json:"enabled"`
		Capabilities []string          `json:"capabilities,omitempty"`
		Fields       map[string]string `json:"fields,omitempty"`
	}
	out := make([]line, 0, len(users))
	for _, u := range users {
		var caps []string
		for _, c := range []struct {
			on   bool
			name string
		}{
			{u.Root, "root"}, {u.InfraAdmin, "gateway-admin"}, {u.AppAdmin, "app-admin"},
			{u.TenantCreator, "tenant-creator"}, {u.Dev, "developer"},
		} {
			if c.on {
				caps = append(caps, c.name)
			}
		}
		out = append(out, line{
			ID: u.ID, Username: u.Username, Fullname: u.Fullname, Email: u.Email,
			Enabled: u.Enabled, Capabilities: caps, Fields: u.Fields,
		})
	}
	return map[string]any{"users": out}, nil
}

func (a *API) toolListTenants(ctx context.Context, _ json.RawMessage) (any, error) {
	tenants, err := a.st.ListTenants(ctx)
	if err != nil {
		return nil, err
	}
	type line struct {
		ID          string `json:"id"`
		Name        string `json:"name"`
		Description string `json:"description,omitempty"`
		Enabled     bool   `json:"enabled"`
		Owner       string `json:"owner,omitempty"`
		Fields      any    `json:"fields,omitempty"`
		// Restricted: signed in under it, a person opens only the routes
		// whose access lists it.
		Restricted bool `json:"restricted,omitempty"`
	}
	out := make([]line, 0, len(tenants))
	for _, t := range tenants {
		owner := t.OwnerID
		if u, err := a.st.GetUserByID(ctx, t.OwnerID); err == nil {
			owner = u.Username
		}
		l := line{ID: t.ID, Name: t.Name, Description: t.Description, Enabled: t.Enabled, Owner: owner, Restricted: t.Restricted}
		if f := tenantFieldsView(t); len(f) > 0 {
			l.Fields = f
		}
		out = append(out, l)
	}
	return map[string]any{"tenancy": a.st.Tenancy(ctx), "tenants": out}, nil
}

func (a *API) toolReadAudit(ctx context.Context, args json.RawMessage) (any, error) {
	var in struct {
		Limit  int    `json:"limit"`
		Target string `json:"target"`
		Kind   string `json:"kind"`
	}
	if err := decode(args, &in); err != nil {
		return nil, err
	}
	if in.Limit <= 0 {
		in.Limit = 50
	}
	if in.Limit > 200 {
		in.Limit = 200
	}
	scope, ok := a.auditScope(ctx, mcpActor(ctx))
	if !ok {
		return nil, fmt.Errorf("your account administers nothing, so there is no trail to show you")
	}
	f := store.AuditFilter{Limit: in.Limit, Target: in.Target, Kind: in.Kind, Scope: scope}
	events, err := a.st.ListAuditEvents(ctx, f)
	if err != nil {
		return nil, err
	}
	return map[string]any{"events": events}, nil
}

func (a *API) toolExportConfiguration(ctx context.Context, _ json.RawMessage) (any, error) {
	doc, literals, err := config.Export(ctx, a.st)
	if err != nil {
		return nil, err
	}
	stripped, err := config.WithoutImages(doc)
	if err != nil {
		return nil, err
	}
	file, err := config.Marshal(stripped)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"yaml": string(file)}
	if len(literals) > 0 {
		out["secretsLeftBehind"] = len(literals)
	}
	return out, nil
}

// routeTarget says where a route sends what it catches, in one word: the
// terminal filter it carries, or its upstream (ROUTE-16 - one target, chosen
// and not accumulated).
func routeTarget(r store.Route) string {
	if t := routing.TerminalType(r.Filters); t != "" {
		return t
	}
	if r.Upstream != "" {
		return "proxy " + r.Upstream
	}
	return "none"
}

// accessSummary renders a route's access rule as a phrase, because a nested
// object in a listing is read by nobody, model or human.
func accessSummary(a store.Access) string {
	var parts []string
	switch a.Level {
	case store.AccessDelegated:
		parts = append(parts, "open (the upstream decides)")
	case store.AccessAuth:
		parts = append(parts, "signed in")
	case store.AccessTenant:
		parts = append(parts, "signed in with a tenant chosen")
	case store.AccessTenants:
		parts = append(parts, "tenant in "+strings.Join(a.Tenants, ", "))
	case store.AccessCapable:
		caps := "capabilities " + strings.Join(a.Capabilities, ", ")
		if len(a.AdminTenants) > 0 {
			caps += " (tenantAdmin of " + strings.Join(a.AdminTenants, ", ") + ")"
		}
		parts = append(parts, caps)
	case store.AccessMapped:
		if len(a.MappedRoles) == 0 {
			parts = append(parts, "one of the roles the route maps (none mapped yet: nobody)")
		} else {
			parts = append(parts, "one of the roles the route maps: "+strings.Join(a.MappedRoles, ", "))
		}
	case store.AccessDeny:
		parts = append(parts, "nobody")
	default:
		parts = append(parts, a.Level)
	}
	if len(a.Roles) > 0 {
		parts = append(parts, "roles "+strings.Join(a.Roles, ", "))
	}
	if len(a.Users) > 0 {
		parts = append(parts, "always "+strings.Join(a.Users, ", "))
	}
	return strings.Join(parts, "; ")
}

// toolListServices answers what the runtime can route to (SVC-02).
func (a *API) toolListServices(ctx context.Context, raw json.RawMessage) (any, error) {
	var in struct {
		Namespace string `json:"namespace"`
	}
	if err := decode(raw, &in); err != nil {
		return nil, err
	}
	if in.Namespace != "" {
		if err := discovery.ValidNamespace(in.Namespace); err != nil {
			return nil, err
		}
	}
	return discovery.DiscoverIn(ctx, in.Namespace), nil
}

func (a *API) toolReadTraffic(_ context.Context, raw json.RawMessage) (any, error) {
	var asked struct {
		Minutes int `json:"minutes"`
	}
	_ = json.Unmarshal(raw, &asked)
	if asked.Minutes <= 0 || asked.Minutes > 60 {
		asked.Minutes = 15
	}
	if a.Metrics == nil {
		return metricsAnswer{}, nil
	}
	samples := a.Metrics.Samples()
	// An agent reading an hour of five-second samples spends its context on
	// nothing: the shape of a curve is not what it can act on. Trimmed to
	// what was asked for, as the console's own screen does.
	if want := asked.Minutes * 60 / int(metrics.DefaultInterval.Seconds()); want < len(samples) {
		samples = samples[len(samples)-want:]
	}
	answer := metricsAnswer{
		Interval: int(metrics.DefaultInterval.Seconds()),
		Buckets:  metrics.Buckets,
		Samples:  samples,
	}
	// And WHICH endpoint, for the routes that can name theirs. Twenty is the
	// head of a list sorted by time spent: an agent asked "what is slow" acts
	// on the first few lines, and the rest is context spent on nothing.
	// Over the same minutes the samples cover, so an agent reading both is
	// reading one period and not two.
	answer.endpoints(a.registry(), time.Now().Add(-time.Duration(asked.Minutes)*time.Minute), 20)
	return answer, nil
}

func (a *API) toolReadLogs(_ context.Context, raw json.RawMessage) (any, error) {
	var asked struct {
		Limit  int    `json:"limit"`
		Level  string `json:"level"`
		Search string `json:"search"`
	}
	_ = json.Unmarshal(raw, &asked)
	if asked.Limit <= 0 || asked.Limit > 500 {
		asked.Limit = 100
	}
	answer := logsAnswer{logLevelState: currentLogLevel(), Node: nodeName(), Last: logging.LastSeq(), Entries: []logging.Entry{}}
	floor := logging.ParseLevel(asked.Level)
	needle := strings.ToLower(asked.Search)
	all := logging.Recent(0, 0)
	// Newest first while filtering, so the limit keeps the recent ones.
	for i := len(all) - 1; i >= 0 && len(answer.Entries) < asked.Limit; i-- {
		e := all[i]
		if asked.Level != "" && logging.ParseLevel(e.Level) < floor {
			continue
		}
		if needle != "" && !entryContains(e, needle) {
			continue
		}
		answer.Entries = append(answer.Entries, e)
	}
	slices.Reverse(answer.Entries)
	return answer, nil
}

func entryContains(e logging.Entry, needle string) bool {
	if strings.Contains(strings.ToLower(e.Message), needle) {
		return true
	}
	for k, v := range e.Attrs {
		if strings.Contains(strings.ToLower(k+"="+fmt.Sprint(v)), needle) {
			return true
		}
	}
	return false
}
