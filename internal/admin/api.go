// Package admin is Meerkat's control plane: the API served on the dedicated
// admin port (CONSOLE-11), consumed by the console. It is strictly separated
// from the data plane - nothing here is ever routable from the application
// port.
package admin

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/softwarity/meerkat/internal/appmail"
	"github.com/softwarity/meerkat/internal/certs"
	"github.com/softwarity/meerkat/internal/cluster"
	"github.com/softwarity/meerkat/internal/devtunnel"
	"github.com/softwarity/meerkat/internal/discovery"
	"github.com/softwarity/meerkat/internal/edition"
	"github.com/softwarity/meerkat/internal/gateway"
	"github.com/softwarity/meerkat/internal/instances"
	"github.com/softwarity/meerkat/internal/mail"
	"github.com/softwarity/meerkat/internal/metrics"
	"github.com/softwarity/meerkat/internal/mobile"
	"github.com/softwarity/meerkat/internal/notifier"
	"github.com/softwarity/meerkat/internal/oidcprovider"
	"github.com/softwarity/meerkat/internal/routing"
	"github.com/softwarity/meerkat/internal/session"
	"github.com/softwarity/meerkat/internal/store"
	"github.com/softwarity/meerkat/internal/vault"
)

// API serves the admin endpoints. Every endpoint requires a session whose
// user is root.
type API struct {
	// OIDC is the OpenID provider (SAUTH-05), for the internal plane: its
	// server-to-server endpoints, and their place in the discovery document.
	// Nil, or the community image's absent one, adds nothing.
	OIDC oidcprovider.Provider
	// oidcDocTried is when each connected client's document was last tried
	// by the periodic reading (RefreshOIDCDocuments).
	oidcDocTried sync.Map
	// Notify is the notifications (NOTIF-05): their internal plane API, and
	// what the console reads of them. Nil, or the community image's absent
	// one, adds nothing.
	Notify notifier.Notifier
	// AppMail is application mail (NOTIF-06): what the services send on the
	// internal plane. Nil on the community image, which answers 404.
	AppMail appmail.Mailer
	// MobileTest is the phone test address (MOBILE-08), the companion app's
	// own; nil answers 404, like the community image.
	MobileTest mobile.TestAddress
	// Served is what the developer tunnel serves and who is plugged in
	// (DEV-11, DEV-13), merged over the nodes; nil in tests that do not care.
	Served *devtunnel.Registry
	// Mailer sends outbound e-mail through the STORED config; nil answers "not
	// configured". Wired by main, faked in tests.
	Mailer func(ctx context.Context, msg mail.Message) error
	// MailerWith sends through an EXPLICIT config - the relay test tries what is
	// on screen, not what is stored. Defaults to mail.Send; faked in tests.
	MailerWith func(ctx context.Context, cfg mail.Config, msg mail.Message) error

	// DataAddr is the data plane's listen address (main's -addr), for the few
	// admin features that must name the sibling plane (e.g. OIDC callbacks).
	DataAddr string
	// InternalAddr is the internal plane's listen address (main's
	// -internal-addr): the console names its port beside the JWKS, and the
	// scheduler's how-to beside the API.
	InternalAddr string
	// InternalTLSAddr is the internal plane's HTTPS door (SSL-12): the address
	// the console names once a certificate is placed there.
	InternalTLSAddr string
	// DataDir is the gateway's data directory (main's -data): the mount the
	// file-system certificate door never looks into, since the database and
	// the vault key live there.
	DataDir string

	// ReleaseNotes is RELEASE_NOTES.md as the binary carries it (the root
	// package embeds it; main wires it). Empty in tests that do not ask.
	// EnterpriseFeatures are the Enterprise rows of FEATURES.md (the root
	// package embeds it), for the License screen (CONSOLE-14).
	EnterpriseFeatures []EditionFeature
	ReleaseNotes       string

	// LicenseFile is main's -license (MEERKAT_LICENSE_FILE): a license the
	// deployment mounts, which the console then shows and does not replace.
	LicenseFile string
	// LicenseKeys verify a license; nil means the ones the build carries.
	// Set by tests, which sign their own.
	LicenseKeys []ed25519.PublicKey

	// TLS is the live HTTPS state (SSL-01/02). Wired by main; nil in the tests
	// that have no listener to open, where saving material still has to work.
	TLS *certs.Supervisor
	// Instances is the gateways serving this installation, as each says of
	// itself (internal/instances): the Infrastructure screen.
	Instances *instances.Registry
	// InstancesMoved wakes the Infrastructure screens this node holds when
	// what it shows moved without a node coming or going: an overrun began.
	InstancesMoved func()
	// DoorTraffic is which of the console's doors are called (SSL-15): what
	// keeps the port a proxy still calls from being switched off.
	DoorTraffic *certs.Traffic

	// Self is the control plane as a request meets it - the mux wrapped in
	// what main wraps it in (the pause, the sliding session, the reload after
	// a write) - for the agent's calls through it (mcp_api.go). Nil falls back
	// to the mux Register was given. surface and selfMux are what Register saw.
	Self    http.Handler
	surface []string
	selfMux *http.ServeMux
	// DiscoverACME asks an authority's directory whether it answers, when an
	// authority is saved. Nil: Authority.Discover, over the network. A test
	// replaces it rather than reach Let's Encrypt.
	DiscoverACME func(context.Context, certs.Authority) error

	// Bus tells the other nodes what this one just reloaded (STORE-03). Wired
	// by main; nil wherever there is one node, which is every test and every
	// single-binary installation - see reload.go.
	Bus cluster.Bus

	// PauseMoved wakes the consoles when the gateway is paused or resumed, on
	// this node (pause.go). Nil in tests.
	PauseMoved func()

	// UpdatesMoved wakes the consoles this node holds when the update check
	// moved (updates.go). Nil in tests.
	UpdatesMoved func()
	// UpdateFeed is where the list of releases is read, empty for Softwarity's
	// public one: an installation may serve its own copy.
	UpdateFeed string

	// Scheduler is this node's own scheduler (SCHED-01), rung when a schedule
	// is written here: the other nodes hear it on the bus, and this one
	// sleeps until the next thing owed, so it has to be told. Wired by main;
	// nil is fine.
	Scheduler interface{ Wake() }

	// DataPlane is the application plane's whole handler, which an agent's
	// call_route hands its request to in process (MCP-08): the same filters,
	// rules and identity forwarding as any client's request. Wired by main;
	// nil and the tool says the plane is not reachable from here.
	DataPlane http.Handler
	// InternalPlane is the internal plane's whole handler, which the API
	// reference's Try it out hands its request to in process: the page runs in
	// a browser, and the internal plane is not reachable from one. Wired by
	// main; nil and that plane is read only on the page.
	InternalPlane http.Handler

	st     *store.Store
	sm     *session.Manager
	router *gateway.Router
	// Metrics is the live window the console draws (OBS-01). Set by main,
	// which owns the sampler; nil in a build that runs none, and the endpoint
	// answers an empty window rather than a 500.
	Metrics *metrics.Window
	// Live is the console's live channel: one socket for the whole control
	// plane, with a source per screen. Set by main. Nil leaves the endpoint
	// answering 503 rather than an upgrade nothing feeds.
	//
	// It is asked to serve FOR a caller rather than handed the request, because
	// what a subscriber may watch is decided here and not inside the socket:
	// the perimeter travels with the socket, and the sources only apply it - see
	// live.Server.ServeFor.
	Live LiveChannel
	// Changes is the journal the console's screens watch (CONSOLE-13): every
	// administrative write is recorded there by the audit funnel. Nil in the
	// tests, and in a build with no live channel.
	Changes ChangeJournal

	// movedWarned remembers the service tokens already told that the
	// scheduler's door moved to the internal plane (internalplane.go).
	movedWarned sync.Map
	// internalOrigin is where the services of this runtime reach the internal
	// plane, as the runtime names it (discovery.InternalOrigin), asked when a
	// screen needs it and kept a minute (internalplane.go).
	internalOrigin atomic.Pointer[internalOriginAt]
	// planeOrigins is the same answer for the console's and the application's
	// ports (SSL-14), by port, kept a minute each.
	planeOrigins sync.Map
	// LookupInternal asks the runtime; nil is discovery.InternalOrigin. A test
	// replaces it rather than reach a cluster.
	LookupInternal func(ctx context.Context, port int) discovery.Internal
	// LookupPlatform asks the runtime what this gateway runs on, for the
	// procedures of the Database tab; nil is discovery.Runtime. A test
	// replaces it rather than reach a cluster.
	LookupPlatform func(ctx context.Context) discovery.Platform
	// Callers says who calls the internal plane (internalaccess.go): a
	// ServiceAccount token checked with the API server, an address followed
	// to its workload or container. Wired by main; nil leaves a caller with
	// no Meerkat token unidentified, and the cluster mode unavailable.
	Callers CallerFinder
	// CertManager asks cert-manager for the internal plane's certificate
	// (SSL-13); nil when it cannot, and CertManagerWhy says why - another
	// runtime, or a chart that did not grant it.
	CertManager    CertManager
	CertManagerWhy string
	// CertManagers are the console's and the application's (SSL-14): a
	// certificate for the hop from a proxy in front, by plane.
	CertManagers map[string]CertManager
}

// CertManager is what the API asks of cert-manager (discovery.CertManager): a
// test hands it a fake rather than reach a cluster.
type CertManager interface {
	SecretName() string
	Issuers(ctx context.Context) ([]discovery.Issuer, error)
	Ensure(ctx context.Context, issuerKind, issuerName string, names []string) error
	Status(ctx context.Context) (discovery.IssuedStatus, error)
	Delete(ctx context.Context) error
}

// LiveChannel serves the console's socket for one caller.
//
// A function and not an interface, because the perimeter below is declared HERE:
// an interface would force the transport to name this package's type, and the
// transport has no business knowing what a capability is. main translates, which
// is what main is for.
type LiveChannel func(p LivePerimeter, w http.ResponseWriter, r *http.Request)

// LivePerimeter is one caller's view of the channel: what they may be told,
// and the topics they may subscribe to.
type LivePerimeter struct {
	// Named are the kinds whose last write may be DESCRIBED to this reader -
	// the action, the instance, who did it - and Quiet the kinds they are only
	// told moved. The split is the trail's own partition (auditScope): a kind
	// whose rows belong to an organisation is partitioned by organisation,
	// which a shared read cannot check per subscriber, so it stays quiet.
	Named []string
	Quiet []string
	// The planes this reader administers, which is what decides the topics
	// BESIDES the changes journal. Named as capabilities rather than as topic
	// names on purpose: which source serves a plane is the live package's
	// business, and it is the one place that already knows.
	RoutingPlane     bool
	ApplicationPlane bool
}

// ChangeJournal is the live journal, as this package needs it: somewhere to put
// one event. internal/live implements it.
type ChangeJournal interface {
	Record(ev store.AuditEvent)
}

// New builds the admin API. router receives a hot reload after every
// mutation - saving IS applying.
func New(st *store.Store, sm *session.Manager, router *gateway.Router) *API {
	return &API{st: st, sm: sm, router: router}
}

// Mux is the slice of *http.ServeMux the control plane registers onto.
//
// An interface rather than the concrete type for ONE reason: a *http.ServeMux
// cannot be asked what was registered on it, and a surface nobody can
// enumerate is a surface nobody can hold to a rule. A test passes a recorder
// here and checks that every endpoint has been classified - read or write
// (tokenscope.go), and covered by an agent tool or knowingly not
// (mcp_coverage_test.go). Adding an endpoint is then a decision, not an
// oversight waiting to be found.
type Mux interface {
	Handle(pattern string, handler http.Handler)
	HandleFunc(pattern string, handler func(http.ResponseWriter, *http.Request))
}

// Register mounts the API on mux. The routing plane is GATEWAY scope
// (RBAC-05): root or the infra-admin capability.
func (a *API) Register(mux Mux) {
	// What is mounted is kept, for the agent's way into the whole control
	// plane (mcp_api.go): the list it reads, and the mux it calls through.
	rec := &recordingMux{next: mux}
	a.register(rec)
	a.surface = rec.patterns
	if sm, ok := mux.(*http.ServeMux); ok {
		a.selfMux = sm
	}
}

func (a *API) register(mux Mux) {
	mux.Handle("GET /api/catalog", a.gw(a.catalog))
	mux.Handle("GET /api/routes", a.gw(a.listRoutes))
	mux.Handle("POST /api/routes/reorder", a.infraAdmin(a.reorderRoutes))
	mux.Handle("POST /api/routes/respond-preview", a.infraAdmin(a.previewRespond))
	mux.Handle("POST /api/routes/version-preview", a.infraAdmin(a.previewVersion))
	mux.Handle("GET /api/routes/{id}", a.gw(a.getRoute))
	// What the route's pages asked for outside it (gateway/strays.go): the
	// sign of an application written for the root, on this node.
	mux.Handle("GET /api/routes/{id}/strays", a.gw(a.getRouteStrays))
	mux.Handle("PUT /api/routes/{id}", a.infraAdmin(a.putRoute))
	mux.Handle("DELETE /api/routes/{id}", a.infraAdmin(a.deleteRoute))
	a.registerOpenAPI(mux)
	a.registerRouteFiles(mux)
	a.registerSigning(mux)
	a.registerOIDC(mux)
	a.registerVault(mux)
	a.registerMailRelay(mux)
	a.registerProbe(mux)
	a.registerAuthProviders(mux)
	a.registerIdentity(mux)
	a.registerThemes(mux)
	a.registerLocaleEditor(mux)
	a.registerRBAC(mux)
	a.registerGroupRules(mux)
	a.registerAdminTokens(mux)
	a.registerMCP(mux)
	a.registerAPIDocs(mux)
	a.registerIssues(mux)
	a.registerProxyLimits(mux)
	a.registerRouteHealth(mux)
	a.registerLogs(mux)
	a.registerInfrastructure(mux)
	a.registerServices(mux)
	a.registerMetrics(mux)
	a.registerEdition(mux)
	a.registerReleaseNotes(mux)
	a.registerUpdates(mux)
	a.registerUserModel(mux)
	a.registerConfig(mux)
	a.registerConfigurations(mux)
	a.registerConfigRemotes(mux)
	a.registerConfigPoints(mux)
	a.registerBackup(mux)
	a.registerPause(mux)
	a.registerCertificates(mux)
	a.registerAuthorities(mux)
	a.registerTrust(mux)
	a.registerSchedules(mux)
	a.registerTelemetry(mux)
	a.registerPlug(mux)
	a.registerSessions(mux)
	a.registerDataTokens(mux)
	a.auditRegisterViewer(mux)
}

// gw adapts a plain handler to the infra-admin guard (the routing-plane
// handlers predate the userHandler signature and never need the actor).
func (a *API) gw(next http.HandlerFunc) http.Handler {
	return a.infraAdmin(func(w http.ResponseWriter, r *http.Request, _ store.User) { next(w, r) })
}

func (a *API) catalog(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, routing.Catalog())
}

// routeOut is a stored route plus what the RUNNING gateway has to say about it.
// The store holds what an operator wrote; the router holds whether it is being
// served. A route left out because it no longer compiles - an imported
// configuration, a restore, an image rolled back past a brick a route names -
// is still in the store and answers nothing, and the one place that must not
// hide it is the list where the operator looks for it.
type routeOut struct {
	store.Route
	// Problem is why the gateway is not serving it, or empty.
	Problem string `json:"problem,omitempty"`
}

func (a *API) withProblems(routes []store.Route) []routeOut {
	problems := map[string]string{}
	if a.router != nil {
		problems = a.router.Problems()
	}
	out := make([]routeOut, 0, len(routes))
	for _, r := range routes {
		out = append(out, routeOut{Route: r, Problem: problems[r.ID]})
	}
	return out
}

func (a *API) listRoutes(w http.ResponseWriter, r *http.Request) {
	routes, err := a.st.ListRoutes(r.Context())
	if err != nil {
		a.internal(w, err)
		return
	}
	writeJSON(w, http.StatusOK, a.withProblems(routes))
}

func (a *API) getRoute(w http.ResponseWriter, r *http.Request) {
	route, err := a.st.GetRoute(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "route not found")
		return
	}
	writeJSON(w, http.StatusOK, a.withProblems([]store.Route{route})[0])
}

// previewRespond renders a respond template against the witness caller, so the
// editor can show what an application would receive WHILE it is being written.
//
// It runs the engine's own code, not a re-implementation: a preview that agreed
// with a second parser and disagreed with the gateway would be worse than none.
// Nothing is persisted and nothing is read - the template only ever sees the
// fictional caller.
func (a *API) previewRespond(w http.ResponseWriter, r *http.Request, _ store.User) {
	var in struct {
		Body string `json:"body"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "malformed body: expected {\"body\": \"...\"}")
		return
	}
	out, err := routing.PreviewRespond(in.Body)
	if err != nil {
		// 200 with the error INSIDE: this is a live preview of something being
		// typed, and half of what someone types is not valid yet. A 4xx here
		// would light up the console's error handling on every keystroke.
		writeJSON(w, http.StatusOK, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"output": out, "caller": routing.PreviewCaller()})
}

// previewVersion runs a version predicate's arguments against a sample, so the
// editor can show what will be extracted and whether it falls in the range
// while someone is still typing the pattern.
//
// The ENGINE answers, not the browser: Go's regexps are RE2, which refuses the
// lookarounds JavaScript allows, so a preview computed in the console would
// report a match on a pattern the gateway turns down at save.
func (a *API) previewVersion(w http.ResponseWriter, r *http.Request, _ store.User) {
	var in struct {
		Args   map[string]any `json:"args"`
		Sample string         `json:"sample"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "malformed body: expected {\"args\": {...}, \"sample\": \"...\"}")
		return
	}
	extracted, matches, err := routing.PreviewVersion(in.Args, in.Sample)
	if err != nil {
		// 200 with the error inside, like the respond preview: half of what
		// someone types is not valid yet, and a 4xx per keystroke would light
		// up the console's error handling for nothing.
		writeJSON(w, http.StatusOK, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"extracted": extracted, "matches": matches})
}

// reorderRoutes persists a new route order (first-match-wins, so order matters)
// from a JSON array of route ids, then reloads the data-plane snapshot.
func (a *API) reorderRoutes(w http.ResponseWriter, r *http.Request, actor store.User) {
	var ids []string
	if err := decodeStrict(r, &ids); err != nil {
		if bodyStatus(err) == http.StatusRequestEntityTooLarge {
			writeErr(w, bodyStatus(err), "malformed order: "+err.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, "malformed order: expected a JSON array of route ids")
		return
	}
	if err := a.st.ReorderRoutes(r.Context(), ids); err != nil {
		a.internal(w, err)
		return
	}
	if err := a.reloadRouting(r.Context()); err != nil {
		a.internal(w, fmt.Errorf("reordered, but reload failed: %w", err))
		return
	}
	a.auditEvent(r.Context(), actor, "route.reorder", "route", "", "", "", fmt.Sprintf("%d routes reordered", len(ids)))
	writeJSON(w, http.StatusOK, map[string]int{"reordered": len(ids)})
}

// putRoute upserts a route: the body is validated by COMPILING it - the
// exact same code path the engine uses - so an invalid route is refused with
// the engine's precise error and never persisted.
func (a *API) putRoute(w http.ResponseWriter, r *http.Request, actor store.User) {
	// The READ shape, problem included: a route is changed by reading it,
	// changing one thing and sending it back (the console's enable toggle does
	// exactly that), and refusing a field the server itself wrote would make a
	// broken route the one route nobody can touch. The problem is read and
	// dropped: the gateway says it, a client never does.
	var in routeOut
	dec := json.NewDecoder(limitBody(r, maxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		err = tooLarge(err, maxBody)
		writeErr(w, bodyStatus(err), "malformed route: "+err.Error())
		return
	}
	route := in.Route
	route.ID = r.PathValue("id")
	saved, err := a.saveRoute(r.Context(), actor, route)
	if err != nil {
		if conflict(w, err) {
			return
		}
		if isInvalid(err) {
			writeErr(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		a.internal(w, err)
		return
	}
	// The GET shape: a saved route that names an empty vault entry is stored
	// and not served, and the one answer the caller reads should say so.
	writeJSON(w, http.StatusOK, a.withProblems([]store.Route{saved})[0])
}

// saveRoute creates or updates one route and applies it: validate, store,
// reload, record. Shared by the endpoint and by the agent's save_route tool,
// because a second implementation would be a second set of rules about what a
// route may be - and the one an agent uses would be the one nobody reviews.
func (a *API) saveRoute(ctx context.Context, actor store.User, route store.Route) (store.Route, error) {
	route.Identity.Fold()
	// The OIDC client is not the route's to choose: it is the one declared
	// for its upstream, whatever the body names. A body that names a client
	// with no upstream yet - the way routes were written before - gives it
	// this route's.
	a.st.AdoptOIDCUpstream(ctx, route)
	a.st.BindRouteClient(ctx, &route)
	if strings.TrimSpace(route.ID) == "" {
		return route, invalid("a route needs an id: it is what names it in an export and in the audit")
	}
	// A body without filters means none: stored as [], and answered so.
	route.Filters = orEmpty(route.Filters)
	if strings.TrimSpace(route.Name) == "" {
		return route, invalid("route name is required")
	}
	if len(route.Predicates) == 0 {
		return route, invalid("a route needs at least one predicate")
	}
	if route.API != nil && route.API.Spec != nil {
		if route.API.Spec.Empty() {
			route.API.Spec = nil
		} else if err := store.SanitizeRouteSpec(route.API.Spec); err != nil {
			return route, invalidErr(err)
		}
	}
	// The OIDC provider is Enterprise (SAUTH-05). Refused only when the
	// identity CHANGES, like the endpoint audit below: a route a configuration
	// brought over keeps its mechanism, and stays saveable for everything else.
	// Asked before validateRoute, so the community image says what it is
	// rather than that the client is missing - it could never declare one.
	if id := route.Identity; id != nil && id.Mechanism == store.IdentityOIDC {
		if prev, err := a.st.GetRoute(ctx, route.ID); err != nil || !reflect.DeepEqual(prev.Identity, route.Identity) {
			if err := edition.Require(oidcEdition); err != nil {
				return route, invalidErr(err)
			}
		}
	}
	// The prior route (if any): the audit tells a create from an update diff,
	// and what it already carried is not refused a second time.
	old, hadRoute := store.Route{}, false
	if prev, err := a.st.GetRoute(ctx, route.ID); err == nil {
		old, hadRoute = prev, true
	}
	// Pausing is the one save nothing may refuse: a route a configuration
	// brought over with something this gateway does not accept is the very
	// route somebody needs to stop, and it was the one route nobody could.
	if !hadRoute || !onlyPauses(old, route) {
		if err := a.validateRoute(ctx, route, old); err != nil {
			return route, invalidErr(err)
		}
	}
	// Endpoint audit is Enterprise (AUD-04). Refused only when the rules
	// CHANGE: a route saved on the community image with rules a configuration
	// brought over keeps them, unapplied, rather than being unsaveable.
	if newAudit := auditOf(route); len(newAudit) > 0 && !reflect.DeepEqual(newAudit, auditOf(old)) {
		if err := edition.Require("auditing a route's operations"); err != nil {
			return route, invalidErr(err)
		}
	}
	// A route that stops declaring a deposited spec drops the file with it:
	// bytes nothing names any more are bytes nobody will ever delete on
	// purpose, and they would come back to life the day the declaration does.
	if hadRoute && old.Spec().Type == store.SpecFile && route.Spec().Type != store.SpecFile {
		if err := a.st.DeleteRouteSpec(ctx, route.ID); err != nil {
			return route, err
		}
	}
	if err := a.st.SaveRoute(ctx, route); err != nil {
		return route, err
	}
	// What the store HOLDS from here on, not what was sent: the revision moved
	// on and the store cleaned the access rules, and a caller that builds its
	// next save on this answer - the console's editor does - was refused as
	// stale with the route it had just written.
	stored, err := a.st.GetRoute(ctx, route.ID)
	if err != nil {
		return route, fmt.Errorf("saved, but reading it back failed: %w", err)
	}
	route = stored
	// Same rule for uploaded files: a route that does not serve them (the
	// files mode) keeps only those its custom code names. A block removed
	// takes its file with it, rather than leaving bytes nobody sees.
	if _, isFiles, _ := routing.FilesOf(route.Filters); !isFiles {
		keep := map[string]bool{}
		if route.UI != nil {
			for _, in := range route.UI.Injections {
				if in.File != "" {
					keep[in.File] = true
				}
			}
		}
		if _, err := a.st.PruneRouteFiles(ctx, route.ID, keep); err != nil {
			return route, err
		}
	}
	if err := a.reloadRouting(ctx); err != nil {
		// This route is valid, so a reload failure means another stored route
		// is broken - surface it instead of pretending everything applied.
		return route, fmt.Errorf("saved, but reload failed: %w", err)
	}
	if hadRoute {
		a.auditUpdate(ctx, actor, "route.update", "route", route.ID, route.Name, "", old, route)
	} else {
		a.auditEvent(ctx, actor, "route.create", "route", route.ID, route.Name, "", "")
	}
	return route, nil
}

// invalidError marks what the CALLER got wrong, as opposed to what broke. The
// two answer differently over HTTP (422 against 500) and read differently to
// an agent ("fix your arguments" against "something is wrong here").
type invalidError struct{ err error }

func (e invalidError) Error() string { return e.err.Error() }
func (e invalidError) Unwrap() error { return e.err }

func invalid(format string, args ...any) error { return invalidError{fmt.Errorf(format, args...)} }
func invalidErr(err error) error               { return invalidError{err} }

func isInvalid(err error) bool {
	var t invalidError
	// store.ErrInvalid counts too: the sanitisers live in the store so that
	// every writer of a route passes through them, and a refusal that crossed
	// that boundary used to reach the operator as "internal error" while the
	// sentence naming what is allowed stayed in the log.
	return errors.As(err, &t) || errors.Is(err, store.ErrInvalid)
}

// validateRoute compiles the route the ENGINE will run: the stored route with
// its ${name} references expanded (VAULT-01). Validating the raw form would
// reject a perfectly good "upstream: ${api-host}"; validating the expansion also
// catches a typo in a reference at save time rather than at reload time.
//
// prev is the route as it is stored, empty for a new one: what it already
// names is kept (see knownFields).
func (a *API) validateRoute(ctx context.Context, route, prev store.Route) error {
	values, err := a.st.VaultValues(ctx, vault.ScopeInfra)
	if err != nil {
		return fmt.Errorf("vault unavailable: %w", err)
	}
	expanded, missing, err := gateway.ExpandRoute(route, values)
	if err != nil {
		return err
	}
	if len(missing) > 0 {
		return fmt.Errorf("unknown vault entries: %s", strings.Join(missing, ", "))
	}
	if err := gateway.Validate(expanded); err != nil {
		return err
	}
	if err := a.knownOIDCClient(ctx, expanded); err != nil {
		return err
	}
	return a.knownFields(ctx, expanded, prev)
}

// onlyPauses reports whether next is prev with nothing changed but the
// switch, turned off. Compared as the JSON both are exchanged in: a body read
// from the API and sent back says an empty list where the store holds none.
func onlyPauses(prev, next store.Route) bool {
	if next.Enabled || !prev.Enabled {
		return false
	}
	prev.Enabled, prev.Rev = false, next.Rev
	a, errA := json.Marshal(prev)
	b, errB := json.Marshal(next)
	return errA == nil && errB == nil && bytes.Equal(a, b)
}

// knownFields refuses a route naming a custom identity field this installation
// has not defined - on an account or on an organisation (MODEL-03), which
// share one namespace.
//
// gateway.Validate cannot ask: it is a pure function on a route, used by the
// tests and by the agent, and handing it the settings would make every caller
// carry a store to check a spelling. It therefore accepts any name that COULD
// be one - so a configuration imported from another installation degrades to
// forwarding nothing rather than failing the whole import.
//
// Here there is a store and a person, which is exactly where a typo should be
// caught rather than discovered by a service that never received its header.
//
// A name the stored route already carries is kept, like the rest of what a
// configuration brought over: refused only when it is ADDED, so that such a
// route stays saveable for everything else. It forwards nothing for that name.
func (a *API) knownFields(ctx context.Context, r, prev store.Route) error {
	defs := append(a.fieldDefs(ctx, store.SettingUserFields), a.fieldDefs(ctx, store.SettingTenantFields)...)
	carried := map[string]bool{}
	if prev.Identity != nil {
		for _, at := range prev.Identity.Attributes {
			carried[at.Field] = true
		}
	}
	known := func(name string, builtin []string) error {
		if slices.Contains(builtin, name) || carried[name] {
			return nil
		}
		for _, f := range defs {
			if f.Name == name {
				return nil
			}
		}
		available := slices.Clone(builtin)
		for _, f := range defs {
			available = append(available, f.Name)
		}
		return fmt.Errorf("field %q is not one this gateway knows: %s",
			name, strings.Join(available, ", "))
	}
	if r.Identity != nil {
		for _, at := range r.Identity.Attributes {
			if err := known(at.Field, store.IdentityFields); err != nil {
				return err
			}
		}
	}
	return nil
}

func (a *API) deleteRoute(w http.ResponseWriter, r *http.Request, actor store.User) {
	switch err := a.dropRoute(r.Context(), actor, r.PathValue("id")); {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case isInvalid(err):
		writeErr(w, http.StatusNotFound, err.Error())
	default:
		a.internal(w, err)
	}
}

// dropRoute removes one route and applies it. Shared with the agent's tool for
// the same reason saveRoute is.
func (a *API) dropRoute(ctx context.Context, actor store.User, id string) error {
	route, _ := a.st.GetRoute(ctx, id) // capture the name before deletion
	existed, err := a.st.DeleteRoute(ctx, id)
	if err != nil {
		return err
	}
	if !existed {
		return invalid("route not found")
	}
	if err := a.reloadRouting(ctx); err != nil {
		return fmt.Errorf("deleted, but reload failed: %w", err)
	}
	a.auditEvent(ctx, actor, "route.delete", "route", id, route.Name, "", "")
	return nil
}

func (a *API) internal(w http.ResponseWriter, err error) {
	// A refusal that reached here is still a refusal: the store's sanitisers
	// sit behind every writer, and a handler that forgot to ask isInvalid
	// would hand the operator "internal error" while the sentence naming what
	// IS allowed went to the log. Decided once, here, rather than at each of
	// the call sites that can meet one.
	if isInvalid(err) {
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	slog.Error("admin api error", "err", err)
	writeErr(w, http.StatusInternalServerError, "internal error")
}

// checkAnswer sees every value the API is about to answer, when set. The tests
// set it to the guard that no list goes out as null (jsonshape_test.go): the
// console reads a list as a list, and a null one emptied a whole dialog.
// Production leaves it nil.
var checkAnswer func(v any)

func writeJSON(w http.ResponseWriter, status int, v any) {
	if checkAnswer != nil {
		checkAnswer(v)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil && !errors.Is(err, http.ErrHandlerTimeout) {
		slog.Error("admin api encode", "err", err)
	}
}

// conflict answers 409 when a write lost a race with somebody else's, and says
// so to the caller. It returns false for anything else, so a handler keeps its
// own mapping: this is one case added in front, not a replacement.
//
// Its own status because it is its own thing: nothing is wrong with what was
// sent except that the object moved under it. 409 is what tells a client to
// read again rather than to fix its payload - and what the console turns into
// one sentence and a Reload, on every screen at once.
func conflict(w http.ResponseWriter, err error) bool {
	if errors.Is(err, store.ErrStale) {
		writeErr(w, http.StatusConflict, err.Error())
		return true
	}
	return false
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// getRouteStrays answers the addresses the route's pages asked for outside
// its prefix since its current revision, counted on the node that answers.
func (a *API) getRouteStrays(w http.ResponseWriter, r *http.Request) {
	strays := []gateway.Stray{}
	if a.router != nil {
		strays = a.router.Strays(r.PathValue("id"))
	}
	writeJSON(w, http.StatusOK, map[string]any{"strays": strays})
}
