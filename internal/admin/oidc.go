package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/softwarity/meerkat/internal/discovery"
	"github.com/softwarity/meerkat/internal/edition"
	"github.com/softwarity/meerkat/internal/gateway"
	"github.com/softwarity/meerkat/internal/oidcprovider"
	"github.com/softwarity/meerkat/internal/store"
)

// The OIDC clients (SAUTH-05): the applications behind the routes that sign
// their people in against this gateway as an OpenID provider. Declared here,
// in the drawer that already holds the issuer and the signing keys, because
// the three go together: a client is useless without an issuer its
// application can discover, and its tokens are signed with those keys.
//
// The provider itself is Enterprise and lives under ee/. What lives here is
// the declaration: on the community image the list can be read and a client
// deleted - a configuration or a database may have brought some over - but
// none can be declared or changed, and no secret drawn.

// oidcEdition is the community image's refusal, said once.
const oidcEdition = "The OIDC provider"

func (a *API) registerOIDC(mux Mux) {
	mux.Handle("GET /api/oidc/clients", a.infraAdmin(a.listOIDCClients))
	mux.Handle("POST /api/oidc/clients", a.infraAdmin(a.postOIDCClient))
	mux.Handle("PUT /api/oidc/clients/{id}", a.infraAdmin(a.putOIDCClient))
	mux.Handle("POST /api/oidc/clients/{id}/secret", a.infraAdmin(a.postOIDCSecret))
	// The Secrets a client's secret may be read from: those the applications
	// behind the routes read, with their keys, never a value.
	mux.Handle("GET /api/oidc/secrets", a.infraAdmin(a.listOIDCSecretSources))
	mux.Handle("DELETE /api/oidc/clients/{id}", a.infraAdmin(a.deleteOIDCClient))
	// A sign-in tried on someone's behalf: what the application would get.
	mux.Handle("POST /api/oidc/clients/{id}/try", a.infraAdmin(a.postOIDCTry))
	// A client read from the document its application publishes: read it and
	// show what it says, which writes nothing; read it again for a client
	// that was connected from one.
	mux.Handle("POST /api/oidc/document", a.infraAdmin(a.postOIDCDocument))
	mux.Handle("POST /api/oidc/clients/{id}/refresh", a.infraAdmin(a.postOIDCRefresh))
}

// oidcDocumentIn is the address of a client's document.
type oidcDocumentIn struct {
	URL string `json:"url"`
}

// oidcDocumentRead is what reading a document answers before anything is
// declared: what it says, the route it was read through when the gateway
// serves it, and what the application is to be configured with in return.
type oidcDocumentRead struct {
	URL      string             `json:"url"`
	Document store.OIDCDocument `json:"document"`
	// Route is the route serving the document, "" when it was read over the
	// network: the application is then not behind this gateway.
	Route string `json:"route"`
	// Issuer and Discovery are what the application reads the provider at.
	Issuer    string `json:"issuer"`
	Discovery string `json:"discovery"`
	// Known says a client is already connected from this address.
	Known bool `json:"known"`
}

func (a *API) postOIDCDocument(w http.ResponseWriter, r *http.Request, _ store.User) {
	var in oidcDocumentIn
	if err := decodeStrict(r, &in); err != nil {
		writeErr(w, bodyStatus(err), "malformed request: "+err.Error()+` - send {"url": "https://..."}`)
		return
	}
	out, err := a.readOIDCDocument(r.Context(), in.URL)
	if err != nil {
		a.writeOIDCErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// readOIDCDocument reads a client's document and declares nothing.
func (a *API) readOIDCDocument(ctx context.Context, address string) (oidcDocumentRead, error) {
	if err := edition.Require(oidcEdition); err != nil {
		return oidcDocumentRead{}, invalidErr(err)
	}
	address = strings.TrimSpace(address)
	if address == "" {
		return oidcDocumentRead{}, invalidErr(errors.New("the address of the document: pass url, " +
			"as https://app.example.com/oauth-client.json"))
	}
	doc, err := a.OIDC.ReadDocument(ctx, address)
	if err != nil {
		return oidcDocumentRead{}, invalidErr(err)
	}
	out := oidcDocumentRead{URL: address, Document: doc}
	if a.router != nil {
		_, out.Route, _ = a.router.RouteServing(address)
		out.Issuer = a.router.Issuer()
		if strings.HasPrefix(out.Issuer, "http") {
			out.Discovery = strings.TrimRight(out.Issuer, "/") + oidcprovider.DiscoveryPath
		}
	}
	if _, err := a.st.GetOIDCClient(ctx, doc.ClientID); err == nil {
		out.Known = true
	}
	return out, nil
}

func (a *API) postOIDCRefresh(w http.ResponseWriter, r *http.Request, actor store.User) {
	out, err := a.refreshOIDCClient(r.Context(), actor, r.PathValue("id"))
	if err != nil {
		a.writeOIDCErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// refreshOIDCClient reads a connected client's document again and keeps what
// it says now. A reading that fails changes nothing but the note of why: the
// last good one goes on being honoured, since an application that is down for
// a minute has not stopped being itself.
func (a *API) refreshOIDCClient(ctx context.Context, actor store.User, id string) (oidcClientView, error) {
	if err := edition.Require(oidcEdition); err != nil {
		return oidcClientView{}, invalidErr(err)
	}
	old, err := a.st.GetOIDCClient(ctx, id)
	if err != nil {
		return oidcClientView{}, err
	}
	if !old.Connected() {
		return oidcClientView{}, invalidErr(fmt.Errorf("client %q was declared by hand: there is no document "+
			"to read again. Edit it instead", id))
	}
	c := old
	doc, err := a.OIDC.ReadDocument(ctx, old.DocumentURL)
	if err == nil {
		// Who the client is, and how it proves itself, are what it was
		// connected as: a document that changes either is another client.
		switch {
		case doc.ClientID != old.ID:
			err = fmt.Errorf("the document at %s now names another client (%q): connect that one, "+
				"and delete this one", old.DocumentURL, doc.ClientID)
		case (doc.TokenEndpointAuthMethod != "none") != old.Confidential:
			err = fmt.Errorf("the document at %s now asks for token_endpoint_auth_method %q: a client does not "+
				"start or stop keeping a secret. Connect it again, and delete this one",
				old.DocumentURL, doc.TokenEndpointAuthMethod)
		}
	}
	if err != nil {
		c.DocumentError = err.Error()
	} else {
		c.Document, c.DocumentError, c.DocumentReadAt = doc, "", time.Now().Unix()
	}
	saved, serr := a.st.UpdateOIDCClient(ctx, c)
	if serr != nil {
		return oidcClientView{}, serr
	}
	// Written to the trail only when something moved: an hourly reading that
	// finds the same document is not an event.
	if !reflect.DeepEqual(old.Document, saved.Document) || old.DocumentError != saved.DocumentError {
		a.auditUpdate(ctx, actor, "oidc.client.refresh", "oidc-client", saved.ID, oidcClientLabel(saved), "", old, saved)
	}
	if err != nil {
		return oidcClientView{}, invalidErr(fmt.Errorf("%w. The client keeps what was read before", err))
	}
	return a.oidcView(ctx, saved)
}

// RefreshOIDCDocuments reads again the document of every connected client
// whose last reading is older than olderThan: the periodic upkeep, run by one
// node. An application that changes its document is followed within the hour
// without anybody pressing Refresh.
func (a *API) RefreshOIDCDocuments(ctx context.Context, olderThan time.Duration) {
	if edition.Require(oidcEdition) != nil || a.OIDC == nil {
		return
	}
	clients, err := a.st.ListOIDCClients(ctx)
	if err != nil {
		slog.Warn("OIDC client documents not read again", "err", err)
		return
	}
	limit := time.Now().Add(-olderThan).Unix()
	for _, c := range clients {
		if !c.Connected() || c.DocumentReadAt > limit {
			continue
		}
		// A reading that fails leaves the date of the last good one: tried
		// again at the same pace, not every minute.
		if tried, ok := a.oidcDocTried.Load(c.ID); ok && tried.(int64) > limit {
			continue
		}
		a.oidcDocTried.Store(c.ID, time.Now().Unix())
		if _, err := a.refreshOIDCClient(ctx, store.User{}, c.ID); err != nil {
			slog.Info("OIDC client document not read again", "client", c.ID, "why", err.Error())
		}
	}
}

// ForgetOIDCDocumentTries makes the periodic reading try every connected
// client again at its next turn, whatever it tried lately.
func (a *API) ForgetOIDCDocumentTries() { a.oidcDocTried.Clear() }

// oidcClientLabel is how a client is named in the trail: what it calls
// itself, or its id.
func oidcClientLabel(c store.OIDCClient) string {
	if c.Name != "" {
		return c.Name
	}
	return c.ID
}

// oidcTryIn is who a sign-in is tried for: an account, by id or username,
// and the organisation the session would be opened in ("" adopts the only
// membership, as sign-in does).
type oidcTryIn struct {
	User   string `json:"user"`
	Tenant string `json:"tenant"`
}

func (a *API) postOIDCTry(w http.ResponseWriter, r *http.Request, _ store.User) {
	var in oidcTryIn
	if err := decodeStrict(r, &in); err != nil {
		writeErr(w, bodyStatus(err), "malformed trial: "+err.Error()+` - send {"user": "...", "tenant": "..."}`)
		return
	}
	out, err := a.tryOIDCSignIn(r.Context(), r.PathValue("id"), in)
	if err != nil {
		a.writeOIDCErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// tryOIDCSignIn resolves the person as their session would be, then asks the
// provider what it would issue: the route that lets them in, those that do
// not, and the claims. Nothing is signed, stored or sent. Shared by the
// endpoint and the agent's tool.
func (a *API) tryOIDCSignIn(ctx context.Context, clientID string, in oidcTryIn) (oidcprovider.Trial, error) {
	if err := edition.Require(oidcEdition); err != nil {
		return oidcprovider.Trial{}, invalidErr(err)
	}
	client, err := a.st.GetOIDCClient(ctx, clientID)
	if err != nil {
		return oidcprovider.Trial{}, err
	}
	ref := strings.TrimSpace(in.User)
	if ref == "" {
		return oidcprovider.Trial{}, invalidErr(errors.New("whom to try it for: pass an account, by id or username"))
	}
	u, err := a.st.GetUserByID(ctx, ref)
	if err != nil {
		if u, err = a.st.GetUserByUsername(ctx, ref); err != nil {
			return oidcprovider.Trial{}, invalidErr(fmt.Errorf("no account %q, by id or by username", ref))
		}
	}
	tenantID := ""
	if t := strings.TrimSpace(in.Tenant); t != "" {
		if tenantID, err = a.tenantRef(ctx, t); err != nil {
			return oidcprovider.Trial{}, invalidErr(err)
		}
	}
	if a.router == nil || a.OIDC == nil {
		return oidcprovider.Trial{}, errors.New("the application plane is not reachable from this control plane")
	}
	person, err := a.router.PersonFor(ctx, u.ID, tenantID)
	if err != nil {
		return oidcprovider.Trial{}, invalidErr(err)
	}
	trial, err := a.OIDC.Try(ctx, client, person)
	if err != nil {
		return oidcprovider.Trial{}, invalidErr(err)
	}
	return trial, nil
}

// oidcRouteRef is a route that names a client: one that signs people into it
// (mechanism oidc), or one that forwards a JWT and has it told when a session
// ends.
type oidcRouteRef struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Mechanism string `json:"mechanism"`
}

// oidcClientView is a client as the console sees it: never its secret's hash,
// and the routes bound to it - what deleting it would break, and where its
// access rules are.
//
// AcceptedUnder is where the provider accepts a redirect_uri
// (https://host/prefix/), read from the enabled routes bound to it by the
// provider's own function: a client declares none. WholeHostRoutes names those of them
// covering every path of their host: any address there may receive a code,
// which the console says rather than leaves to be found out.
type oidcClientView struct {
	store.OIDCClient
	Routes          []oidcRouteRef `json:"routes"`
	AcceptedUnder   []string       `json:"acceptedUnder"`
	WholeHostRoutes []string       `json:"wholeHostRoutes"`
	// RedirectsOutside are the redirect addresses of the client's document
	// that no route bound to it serves: a sign-in returning there is refused.
	RedirectsOutside []string `json:"redirectsOutside"`
}

// oidcClientIssued is what declaring a client or drawing its secret answers:
// the secret in clear, this once. Never again - only its hash is kept. Empty
// when the secret was the application's: the caller has it already, and
// sending it back would only be one more place it is written.
type oidcClientIssued struct {
	Client oidcClientView `json:"client"`
	Secret string         `json:"secret,omitempty"`
	// SwitchedRoutes are the routes turned to the oidc mechanism with the
	// declaration, by name; NotSwitched those asked for that were not, each
	// with why.
	SwitchedRoutes []string `json:"switchedRoutes,omitempty"`
	NotSwitched    []string `json:"notSwitched,omitempty"`
}

// oidcClientSaved is what an edit answers: the client as it is now and, when
// its routes were said with it, those that could not follow, each with why.
type oidcClientSaved struct {
	oidcClientView
	NotSwitched []string `json:"notSwitched,omitempty"`
}

// oidcClientIn is what a write accepts. Confidential is a pointer because its
// absence means something: true for a new client (the console's default), the
// value it had for an existing one. The read-only fields of a view are
// accepted and ignored, so a console may send back what it read.
type oidcClientIn struct {
	ID           string `json:"id"`
	Confidential *bool  `json:"confidential"`
	// RedirectURIs is refused when it names an address (checkNoRedirectURIs):
	// a client declares none any more, and saying so beats dropping it.
	RedirectURIs []string `json:"redirectUris"`
	Audience     string   `json:"audience"`
	TokenTTL     string   `json:"tokenTtl"`
	// Secret is the application's own, when it imposes one (its chart
	// generates it, its vendor fixed it): kept as a hash, never drawn. Empty
	// on a new confidential client: one is drawn. Only on a creation - a
	// client's secret changes through POST /api/oidc/clients/{id}/secret.
	Secret string `json:"secret"`
	// SecretRef is where the secret is read instead (namespace/name/key of a
	// Kubernetes Secret the application's deployment writes). Like Secret,
	// only on a creation; on an edit it is the view's, sent back, and ignored
	// unless it changes - which is refused there.
	SecretRef    string          `json:"secretRef"`
	SecretPrefix string          `json:"secretPrefix"`
	CreatedAt    int64           `json:"createdAt"`
	UpdatedAt    int64           `json:"updatedAt"`
	Routes       json.RawMessage `json:"routes"`
	// Read-only, derived from the routes.
	AcceptedUnder    json.RawMessage `json:"acceptedUnder"`
	WholeHostRoutes  json.RawMessage `json:"wholeHostRoutes"`
	RedirectsOutside json.RawMessage `json:"redirectsOutside"`
	// Upstream is the application the client is: where its routes forward
	// to. One client an upstream.
	Upstream string `json:"upstream"`
	// SignInRoutes, on a creation, are the routes of that upstream to turn
	// to the oidc mechanism at once: those that forward nothing yet. A route
	// that already forwards something keeps it unless named here. On an
	// edit they are, when said, all the routes that sign people in through
	// the client: one left out lets the mechanism go (signInOnly).
	SignInRoutes []string `json:"signInRoutes"`
	// Name is what the application is called, beside its id.
	Name string `json:"name"`
	// BackchannelLogoutURI is where the application is told that a session
	// ended. For a client read from a document it is the document's.
	BackchannelLogoutURI string `json:"backchannelLogoutUri"`
	// DocumentURL, on a creation, connects the client from the document at
	// that address: it is then the client id, and what the document says is
	// read, not passed. The rest is the view's, accepted and ignored.
	DocumentURL    string          `json:"documentUrl"`
	Document       json.RawMessage `json:"document"`
	DocumentReadAt int64           `json:"documentReadAt"`
	DocumentError  string          `json:"documentError"`
}

// errOIDCClientNotFound and oidcInUse are the two refusals that are not the
// caller's typing: the client is not there (404), or routes still need it
// (409).
var errOIDCClientNotFound = errors.New("OIDC client not found")

type oidcInUse struct{ msg string }

func (e oidcInUse) Error() string { return e.msg }

// oidcViews binds each client to its routes, in routing order, reading the
// routes once.
func (a *API) oidcViews(ctx context.Context, clients []store.OIDCClient) ([]oidcClientView, error) {
	routes, err := a.st.ListRoutes(ctx)
	if err != nil {
		return nil, err
	}
	bound := map[string][]oidcRouteRef{}
	for _, r := range routes {
		if r.Identity != nil && r.Identity.Client != "" {
			bound[r.Identity.Client] = append(bound[r.Identity.Client],
				oidcRouteRef{ID: r.ID, Name: r.Name, Mechanism: r.Identity.Mechanism})
		}
	}
	out := make([]oidcClientView, 0, len(clients))
	for _, c := range clients {
		refs := bound[c.ID]
		if refs == nil {
			refs = []oidcRouteRef{}
		}
		view := oidcClientView{OIDCClient: c, Routes: refs, AcceptedUnder: []string{}, WholeHostRoutes: []string{},
			RedirectsOutside: []string{}}
		returns := oidcprovider.Returns(a.router, c.ID)
		for _, ret := range returns {
			if p := ret.String(); !slices.Contains(view.AcceptedUnder, p) {
				view.AcceptedUnder = append(view.AcceptedUnder, p)
			}
			if ret.WholeHost() && !slices.Contains(view.WholeHostRoutes, ret.Route) {
				view.WholeHostRoutes = append(view.WholeHostRoutes, ret.Route)
			}
		}
		// An address on the host the document was read at is the
		// application's own, as it sees itself from where it was read (inside
		// a cluster, its service name): its people never go there, and it is
		// not one a route is expected to serve.
		// A document read at an address a route serves is a public one,
		// and its addresses are held to the routes as before.
		docHost := ""
		if du, err := url.Parse(c.DocumentURL); err == nil && a.router != nil {
			if _, _, served := a.router.RouteServing(c.DocumentURL); !served {
				docHost = strings.ToLower(du.Host)
			}
		}
		for _, u := range c.Document.RedirectURIs {
			if ru, err := url.Parse(u); err == nil && docHost != "" && strings.ToLower(ru.Host) == docHost {
				continue
			}
			if !gateway.OIDCReturnAccepts(returns, u) {
				view.RedirectsOutside = append(view.RedirectsOutside, u)
			}
		}
		out = append(out, view)
	}
	return out, nil
}

func (a *API) oidcView(ctx context.Context, c store.OIDCClient) (oidcClientView, error) {
	views, err := a.oidcViews(ctx, []store.OIDCClient{c})
	if err != nil {
		return oidcClientView{}, err
	}
	return views[0], nil
}

func (a *API) listOIDCClients(w http.ResponseWriter, r *http.Request, _ store.User) {
	clients, err := a.st.ListOIDCClients(r.Context())
	if err != nil {
		a.internal(w, err)
		return
	}
	views, err := a.oidcViews(r.Context(), clients)
	if err != nil {
		a.internal(w, err)
		return
	}
	writeJSON(w, http.StatusOK, views)
}

// writeOIDCErr answers a refusal with its status: what is missing, what is
// still in use, what the caller got wrong, or what broke.
func (a *API) writeOIDCErr(w http.ResponseWriter, err error) {
	var inUse oidcInUse
	switch {
	case errors.Is(err, errOIDCClientNotFound), errors.Is(err, store.ErrNoOIDCClient):
		writeErr(w, http.StatusNotFound, errOIDCClientNotFound.Error())
	case errors.As(err, &inUse):
		writeErr(w, http.StatusConflict, err.Error())
	case isInvalid(err):
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
	default:
		a.internal(w, err)
	}
}

func (a *API) postOIDCClient(w http.ResponseWriter, r *http.Request, actor store.User) {
	var in oidcClientIn
	if err := decodeStrict(r, &in); err != nil {
		writeErr(w, bodyStatus(err), "malformed OIDC client: "+err.Error())
		return
	}
	out, err := a.createOIDCClient(r.Context(), actor, in)
	if err != nil {
		a.writeOIDCErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

func (a *API) putOIDCClient(w http.ResponseWriter, r *http.Request, actor store.User) {
	var in oidcClientIn
	if err := decodeStrict(r, &in); err != nil {
		writeErr(w, bodyStatus(err), "malformed OIDC client: "+err.Error())
		return
	}
	id := r.PathValue("id")
	if in.ID != "" && in.ID != id {
		writeErr(w, http.StatusUnprocessableEntity, fmt.Sprintf(
			"a client id cannot change: %q is written in the application's configuration. "+
				"Declare a new client and delete this one instead", id))
		return
	}
	in.ID = id
	out, err := a.updateOIDCClient(r.Context(), actor, in, nil)
	if err != nil {
		a.writeOIDCErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// oidcSecretIn is what POST /api/oidc/clients/{id}/secret accepts: nothing,
// or null, to draw a secret; the application's own to keep that one; or the
// key of a Secret its deployment writes, to read it from there.
type oidcSecretIn struct {
	Secret    string `json:"secret"`
	SecretRef string `json:"secretRef"`
}

func (a *API) postOIDCSecret(w http.ResponseWriter, r *http.Request, actor store.User) {
	var in oidcSecretIn
	if err := decodeStrict(r, &in); err != nil && !errors.Is(err, io.EOF) {
		writeErr(w, bodyStatus(err), "malformed secret: "+err.Error()+` - send nothing to draw one, or {"secret": "..."} to keep the application's`)
		return
	}
	out, err := a.regenerateOIDCSecret(r.Context(), actor, r.PathValue("id"), in.Secret, in.SecretRef)
	if err != nil {
		a.writeOIDCErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *API) listOIDCSecretSources(w http.ResponseWriter, r *http.Request, _ store.User) {
	offers, err := a.oidcSecretOffers(r.Context())
	if err != nil {
		a.internal(w, err)
		return
	}
	writeJSON(w, http.StatusOK, offers)
}

// oidcSecretOffers is what the applications behind the declared routes read
// in Secrets: the offer for a client's secret. The notes (a namespace whose
// pods cannot be read) go to the log, where an operator looks for them.
func (a *API) oidcSecretOffers(ctx context.Context) ([]discovery.SecretOffer, error) {
	routes, err := a.st.ListRoutes(ctx)
	if err != nil {
		return nil, err
	}
	targets := make([]discovery.RouteTarget, 0, len(routes))
	for _, r := range routes {
		if u, err := url.Parse(r.Upstream); err == nil && u.Hostname() != "" {
			targets = append(targets, discovery.RouteTarget{Route: r.Name, Host: u.Hostname()})
		}
	}
	offers, notes := discovery.OfferSecrets(ctx, targets)
	for _, n := range notes {
		slog.Info("OIDC client secrets: a route's Secrets are not offered", "why", n)
	}
	return offers, nil
}

// readableSecretRef refuses a Secret key the gateway cannot read now: the
// shape, then a read. Said at the moment it is chosen rather than at the
// application's first sign-in, where it would read as a wrong secret.
func readableSecretRef(ctx context.Context, id, ref string) error {
	if err := store.CheckOIDCSecretRef(ref); err != nil {
		return err
	}
	if _, err := discovery.ReadSecretKey(ctx, ref); err != nil {
		return invalidErr(fmt.Errorf("the secret of client %q cannot be read from %s: %w", id, ref, err))
	}
	return nil
}

func (a *API) deleteOIDCClient(w http.ResponseWriter, r *http.Request, actor store.User) {
	if err := a.dropOIDCClient(r.Context(), actor, r.PathValue("id")); err != nil {
		a.writeOIDCErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// createOIDCClient declares a client and, when it keeps a secret, draws it -
// or keeps the one the application brings.
// Shared by the endpoint and the agent's tool: one set of rules about what a
// client may be.
func (a *API) createOIDCClient(ctx context.Context, actor store.User, in oidcClientIn) (oidcClientIssued, error) {
	if err := edition.Require(oidcEdition); err != nil {
		return oidcClientIssued{}, invalidErr(err)
	}
	if err := checkNoRedirectURIs(in); err != nil {
		return oidcClientIssued{}, err
	}
	c := store.OIDCClient{
		ID: in.ID, Confidential: in.Confidential == nil || *in.Confidential,
		Audience: in.Audience, TokenTTL: in.TokenTTL,
		Name: in.Name, BackchannelLogoutURI: in.BackchannelLogoutURI, Upstream: in.Upstream,
	}
	if address := strings.TrimSpace(in.DocumentURL); address != "" {
		// Connected from the document the application publishes: the client
		// is called what the document calls it, says of itself what the
		// document says, and keeps a secret only if the document asks for
		// one.
		doc, err := a.OIDC.ReadDocument(ctx, address)
		if err != nil {
			return oidcClientIssued{}, invalidErr(err)
		}
		if in.ID != "" && in.ID != doc.ClientID {
			return oidcClientIssued{}, invalidErr(fmt.Errorf("client id %q is not allowed with a document: "+
				"the client is called what its document calls it, %q. Leave id out", in.ID, doc.ClientID))
		}
		secretive := doc.TokenEndpointAuthMethod != "none"
		if !secretive && (in.Secret != "" || strings.TrimSpace(in.SecretRef) != "") {
			return oidcClientIssued{}, invalidErr(fmt.Errorf("client %q keeps no secret: its document says "+
				"token_endpoint_auth_method none, so it proves itself with PKCE", doc.ClientID))
		}
		c.ID, c.DocumentURL, c.Confidential = doc.ClientID, address, secretive
		c.Document, c.DocumentReadAt = doc, time.Now().Unix()
	}
	// Not typed: a client is called after the application it is, the host of
	// its upstream. An id passed all the same is kept - an application that
	// imposes its own.
	if strings.TrimSpace(c.ID) == "" && c.DocumentURL == "" {
		if c.ID = store.OIDCClientIDOf(c.Upstream); c.ID == "" {
			return oidcClientIssued{}, invalidErr(fmt.Errorf("upstream %q gives the client no name: a client "+
				"is called by the host of its upstream, and this one is an address, a reference or too long. "+
				"Pass id", c.Upstream))
		}
	}
	var secret string
	in.SecretRef = strings.TrimSpace(in.SecretRef)
	switch {
	case in.SecretRef != "" && in.Secret != "":
		return oidcClientIssued{}, invalidErr(fmt.Errorf("client %q is given a secret and a Secret to read it "+
			"from: pass one of the two", c.ID))
	case in.SecretRef != "" && !c.Confidential:
		return oidcClientIssued{}, invalidErr(fmt.Errorf("client %q is public: it keeps no secret, and proves "+
			"itself with PKCE - make it confidential to read its secret from a Secret", c.ID))
	case in.SecretRef != "":
		if err := readableSecretRef(ctx, c.ID, in.SecretRef); err != nil {
			return oidcClientIssued{}, err
		}
		c.SecretRef = in.SecretRef
	case in.Secret != "" && !c.Confidential:
		return oidcClientIssued{}, invalidErr(fmt.Errorf("client %q is public: it keeps no secret, and proves "+
			"itself with PKCE - make it confidential to give it the application's secret", c.ID))
	case in.Secret != "":
		var err error
		if c.SecretHash, c.SecretPrefix, err = store.OIDCSecretGiven(in.Secret); err != nil {
			return oidcClientIssued{}, err
		}
	case c.Confidential:
		var err error
		if secret, c.SecretHash, c.SecretPrefix, err = store.NewOIDCSecret(); err != nil {
			return oidcClientIssued{}, err
		}
	}
	saved, err := a.st.CreateOIDCClient(ctx, c)
	if err != nil {
		return oidcClientIssued{}, err
	}
	kind := "public"
	if saved.Confidential {
		kind = "confidential"
	}
	if in.Secret != "" {
		kind += ", secret given"
	}
	if saved.SecretRef != "" {
		kind += ", secret read from the Secret " + saved.SecretRef
	}
	if saved.Connected() {
		kind += ", read from its document"
	}
	if saved.BackchannelLogoutURI != "" {
		kind += ", told of sign-outs at " + saved.BackchannelLogoutURI
	}
	a.auditEvent(ctx, actor, "oidc.client.create", "oidc-client", saved.ID, oidcClientLabel(saved), "", kind)
	// The routes of the application chosen to sign people in through it.
	// The client is declared: a route that cannot be turned is said, and
	// stays what it was.
	switched, notSwitched := a.signInThrough(ctx, actor, saved, in.SignInRoutes)
	// A route's client is read from its upstream: the routes there now have
	// one, which the router learns by loading them again.
	if a.router != nil {
		if err := a.reloadRouting(ctx); err != nil {
			slog.Warn("routes not reloaded after an OIDC client was declared", "client", saved.ID, "err", err)
		}
	}
	view, err := a.oidcView(ctx, saved)
	if err != nil {
		return oidcClientIssued{}, err
	}
	return oidcClientIssued{Client: view, Secret: secret, SwitchedRoutes: switched, NotSwitched: notSwitched}, nil
}

// signInThrough turns the named routes of a client's upstream to the oidc
// mechanism: people are signed into the application through the gateway.
// Nothing else of the route moves: the facts it declares, the names they
// travel under, its fixed values and its issuer stay, and the tokens carry
// them. A route that declared nothing sends what its Identity section shows
// ticked the day nobody chose (everyFact).
func (a *API) signInThrough(ctx context.Context, actor store.User, c store.OIDCClient, ids []string) (switched, refused []string) {
	switched, refused = []string{}, []string{}
	for _, id := range ids {
		route, err := a.st.GetRoute(ctx, id)
		if err != nil {
			refused = append(refused, fmt.Sprintf("%s: no such route", id))
			continue
		}
		if c.Upstream == "" || store.NormalizeUpstream(route.Upstream) != c.Upstream {
			refused = append(refused, fmt.Sprintf("%s: it does not forward to %s, the client's upstream", route.Name, c.Upstream))
			continue
		}
		next := store.IdentityForward{Mechanism: store.IdentityOIDC}
		if route.Identity != nil {
			// What an OIDC token does not read is let go, as the route's
			// editor lets it go: the lifetime and the audience are the
			// client's, and nothing is signed with the route's algorithm.
			next.Attributes, next.Fixed, next.Issuer = route.Identity.Attributes, route.Identity.Fixed, route.Identity.Issuer
		}
		if len(next.Attributes) == 0 {
			next.Attributes = a.everyFact(ctx)
		}
		route.Identity = &next
		if _, err := a.saveRoute(ctx, actor, route); err != nil {
			refused = append(refused, fmt.Sprintf("%s: %s", route.Name, err.Error()))
			continue
		}
		switched = append(switched, route.Name)
	}
	return switched, refused
}

// oidcFirstNames are the names a first OIDC setup gives two facts, the ones
// every OIDC library reads first. The route's editor writes the same.
var oidcFirstNames = map[string]string{"username": "preferred_username", "fullname": "name"}

// everyFact is what a route that declared nothing sends once it signs people
// in: every fact this installation's accounts carry, which is what the
// route's Identity section shows ticked until somebody chooses. A preference
// switched off carries nothing and is left out; so are the tenant's facts on
// an installation with a single tenant, where they say nothing.
func (a *API) everyFact(ctx context.Context) []store.IdentityAttr {
	prefs := a.st.AccountPreferences(ctx)
	multi := a.st.Tenancy(ctx) == store.TenancyMulti
	var out []store.IdentityAttr
	for _, f := range store.IdentityFields {
		if prefs.Off(f) || (!multi && (f == "tenant" || f == "tenantid")) {
			continue
		}
		out = append(out, store.IdentityAttr{Field: f, As: oidcFirstNames[f]})
	}
	for _, f := range a.fieldDefs(ctx, store.SettingUserFields) {
		out = append(out, store.IdentityAttr{Field: f.Name})
	}
	if multi {
		for _, f := range a.fieldDefs(ctx, store.SettingTenantFields) {
			out = append(out, store.IdentityAttr{Field: f.Name})
		}
	}
	return out
}

// checkNoRedirectURIs refuses a client that names return addresses. An
// application is served behind its routes, and a code goes back under the
// routes bound to its client, nowhere else: an address typed here would be
// taken for one the provider honours, and silently it would not be. An empty
// list is what an older console sends, and says nothing.
func checkNoRedirectURIs(in oidcClientIn) error {
	for _, u := range in.RedirectURIs {
		if strings.TrimSpace(u) != "" {
			return invalidErr(fmt.Errorf("redirectUris: a client declares no return address - the provider "+
				"accepts an address under the routes bound to it, so bind the application's route to the "+
				"client (Auth forward, mechanism oidc) instead of declaring %q", u))
		}
	}
	return nil
}

// updateOIDCClient changes what a client says about itself. given, when not
// nil, names the fields the caller passed (the agent's "what you pass is what
// changes"); nil means the body is the whole client, as the console sends it.
// The secret is never touched here.
func (a *API) updateOIDCClient(ctx context.Context, actor store.User, in oidcClientIn, given map[string]json.RawMessage) (oidcClientSaved, error) {
	if err := edition.Require(oidcEdition); err != nil {
		return oidcClientSaved{}, invalidErr(err)
	}
	if err := checkNoRedirectURIs(in); err != nil {
		return oidcClientSaved{}, err
	}
	if in.Secret != "" {
		return oidcClientSaved{}, invalidErr(fmt.Errorf("an edit does not change the secret of client %q: "+
			"set it with POST /api/oidc/clients/%s/secret, which says when the old one stops working", in.ID, in.ID))
	}
	old, err := a.st.GetOIDCClient(ctx, in.ID)
	if err != nil {
		return oidcClientSaved{}, err
	}
	if ref := strings.TrimSpace(in.SecretRef); ref != "" && ref != old.SecretRef {
		return oidcClientSaved{}, invalidErr(fmt.Errorf("an edit does not change where the secret of client %q "+
			"is read: set it with POST /api/oidc/clients/%s/secret and {\"secretRef\": ...}", in.ID, in.ID))
	}
	passed := func(k string) bool {
		if given == nil {
			return true
		}
		_, ok := given[k]
		return ok
	}
	c := old
	if in.Confidential != nil {
		c.Confidential = *in.Confidential
	}
	if passed("audience") {
		c.Audience = in.Audience
	}
	if passed("tokenTtl") {
		c.TokenTTL = in.TokenTTL
	}
	if passed("upstream") {
		c.Upstream = in.Upstream
	}
	if old.Connected() {
		// What the document says is the document's: said rather than
		// dropped when somebody passes another value.
		if in.Confidential != nil && *in.Confidential != old.Confidential {
			return oidcClientSaved{}, invalidErr(fmt.Errorf("client %q is read from its document, which says "+
				"whether it keeps a secret (token_endpoint_auth_method %q)", in.ID, old.Document.TokenEndpointAuthMethod))
		}
		if given != nil && (passed("name") || passed("backchannelLogoutUri")) {
			return oidcClientSaved{}, invalidErr(fmt.Errorf("client %q is read from its document: its name and "+
				"its back-channel logout address are the document's. Change the document, then read it again "+
				"(POST /api/oidc/clients/{id}/refresh)", in.ID))
		}
	} else {
		if passed("name") {
			c.Name = in.Name
		}
		if passed("backchannelLogoutUri") {
			c.BackchannelLogoutURI = in.BackchannelLogoutURI
		}
	}
	if d := strings.TrimSpace(in.DocumentURL); d != "" && d != old.DocumentURL {
		return oidcClientSaved{}, invalidErr(fmt.Errorf("an edit does not connect client %q to a document: "+
			"a client read from one is called by its address. Connect a new client instead", in.ID))
	}
	saved, err := a.st.UpdateOIDCClient(ctx, c)
	if err != nil {
		return oidcClientSaved{}, err
	}
	a.auditUpdate(ctx, actor, "oidc.client.update", "oidc-client", saved.ID, oidcClientLabel(saved), "", old, saved)
	if a.router != nil && saved.Upstream != old.Upstream {
		if err := a.reloadRouting(ctx); err != nil {
			slog.Warn("routes not reloaded after an OIDC client changed upstream", "client", saved.ID, "err", err)
		}
	}
	// The routes are said with the client only when the list is there: a
	// body without it leaves them as they are, an empty one leaves none.
	var refused []string
	if in.SignInRoutes != nil && passed("signInRoutes") {
		if refused, err = a.signInOnly(ctx, actor, saved, in.SignInRoutes); err != nil {
			return oidcClientSaved{}, err
		}
	}
	view, err := a.oidcView(ctx, saved)
	if err != nil {
		return oidcClientSaved{}, err
	}
	return oidcClientSaved{oidcClientView: view, NotSwitched: refused}, nil
}

// signInOnly makes the named routes the ones that sign people in through a
// client, among the routes of its upstream. A route named takes the oidc
// mechanism (signInThrough). One left out that had it lets it go: it forwards
// nothing, and keeps what it declares of the caller for the day it forwards
// again. A route of another application is never touched.
func (a *API) signInOnly(ctx context.Context, actor store.User, c store.OIDCClient, ids []string) (refused []string, err error) {
	routes, err := a.st.ListRoutes(ctx)
	if err != nil {
		return nil, err
	}
	named := make(map[string]bool, len(ids))
	for _, id := range ids {
		named[id] = true
	}
	signs := map[string]bool{}
	refused = []string{}
	for _, route := range routes {
		if route.Identity == nil || route.Identity.Mechanism != store.IdentityOIDC ||
			c.Upstream == "" || store.NormalizeUpstream(route.Upstream) != c.Upstream {
			continue
		}
		if named[route.ID] {
			signs[route.ID] = true
			continue
		}
		rest := store.IdentityForward{Attributes: route.Identity.Attributes, Fixed: route.Identity.Fixed, Issuer: route.Identity.Issuer}
		route.Identity = &rest
		if _, err := a.saveRoute(ctx, actor, route); err != nil {
			refused = append(refused, fmt.Sprintf("%s: %s", route.Name, err.Error()))
		}
	}
	var turn []string
	for _, id := range ids {
		if !signs[id] {
			turn = append(turn, id)
		}
	}
	_, not := a.signInThrough(ctx, actor, c, turn)
	return append(refused, not...), nil
}

// regenerateOIDCSecret draws a new secret for a confidential client, or keeps
// the one given (the application's own): the old one stops working at once,
// which is the point - this is what is done when a secret leaked, when a
// client became confidential, or when the application's secret changed.
func (a *API) regenerateOIDCSecret(ctx context.Context, actor store.User, id, given, ref string) (oidcClientIssued, error) {
	if err := edition.Require(oidcEdition); err != nil {
		return oidcClientIssued{}, invalidErr(err)
	}
	if _, err := a.st.GetOIDCClient(ctx, id); err != nil {
		return oidcClientIssued{}, err
	}
	if ref = strings.TrimSpace(ref); ref != "" {
		if given != "" {
			return oidcClientIssued{}, invalidErr(fmt.Errorf("client %q is given a secret and a Secret to read it "+
				"from: pass one of the two", id))
		}
		if err := readableSecretRef(ctx, id, ref); err != nil {
			return oidcClientIssued{}, err
		}
		if err := a.st.SetOIDCClientSecretRef(ctx, id, ref); err != nil {
			return oidcClientIssued{}, err
		}
		saved, err := a.st.GetOIDCClient(ctx, id)
		if err != nil {
			return oidcClientIssued{}, err
		}
		a.auditEvent(ctx, actor, "oidc.client.secret", "oidc-client", id, id, "", "secret read from the Secret "+ref)
		view, err := a.oidcView(ctx, saved)
		if err != nil {
			return oidcClientIssued{}, err
		}
		return oidcClientIssued{Client: view}, nil
	}
	var secret, hash, prefix string
	var err error
	// The trail says which kind of secret, never any part of it: the audit is
	// read by more people than the client's own screen, and exported further.
	what := "new secret drawn"
	if given != "" {
		hash, prefix, err = store.OIDCSecretGiven(given)
		what = "secret given by the application"
	} else {
		secret, hash, prefix, err = store.NewOIDCSecret()
	}
	if err != nil {
		return oidcClientIssued{}, err
	}
	if err := a.st.SetOIDCClientSecret(ctx, id, hash, prefix); err != nil {
		return oidcClientIssued{}, err
	}
	saved, err := a.st.GetOIDCClient(ctx, id)
	if err != nil {
		return oidcClientIssued{}, err
	}
	a.auditEvent(ctx, actor, "oidc.client.secret", "oidc-client", id, id, "", what)
	view, err := a.oidcView(ctx, saved)
	if err != nil {
		return oidcClientIssued{}, err
	}
	return oidcClientIssued{Client: view, Secret: secret}, nil
}

// dropOIDCClient deletes a client, refused while a route still signs people
// into it: the route would keep sending its application to a provider that
// then refuses it, and nothing on the route's screen would say why. The routes
// are named, so the way out is in the refusal.
//
// Allowed on the community image: removing what a database brought over is
// cleaning up, not using the provider.
func (a *API) dropOIDCClient(ctx context.Context, actor store.User, id string) error {
	if _, err := a.st.GetOIDCClient(ctx, id); err != nil {
		return err
	}
	routes, err := a.st.RoutesForOIDCClient(ctx, id)
	if err != nil {
		return err
	}
	// Only the routes that sign people in need it: one that forwards a JWT
	// goes on forwarding it, and simply has nobody left to tell.
	names := []string{}
	for _, r := range routes {
		if r.Identity != nil && r.Identity.Mechanism == store.IdentityOIDC {
			names = append(names, r.Name)
		}
	}
	if len(names) > 0 {
		return oidcInUse{fmt.Sprintf("OIDC client %q still signs people in for the route(s) %s: "+
			"give them another mechanism first (Auth forward)", id, strings.Join(names, ", "))}
	}
	if err := a.st.DeleteOIDCClient(ctx, id); err != nil {
		return err
	}
	a.auditEvent(ctx, actor, "oidc.client.delete", "oidc-client", id, id, "", "")
	if a.router != nil && len(routes) > 0 {
		if err := a.reloadRouting(ctx); err != nil {
			slog.Warn("routes not reloaded after an OIDC client was deleted", "client", id, "err", err)
		}
	}
	return nil
}

// knownOIDCClient refuses a route naming a client this gateway has not
// declared. Asked where there is a store (validateRoute), since the engine's
// own validation is a pure function on a route.
func (a *API) knownOIDCClient(_ context.Context, r store.Route) error {
	id := r.Identity
	if id == nil || id.Mechanism != store.IdentityOIDC || id.Client != "" {
		return nil
	}
	return fmt.Errorf("no OIDC client is declared for the upstream of this route (%s): declare one for it "+
		"in OIDC / JWT, or connect it from the document the application publishes, then choose the oidc "+
		"mechanism", r.Upstream)
}
