package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/softwarity/meerkat/internal/mcp"
	"github.com/softwarity/meerkat/internal/store"
)

// The OIDC clients, as far as an agent reaches them (SAUTH-05).
//
// Putting an application behind the gateway end to end is a task an agent is
// asked to do: a route, a client, the claims its tokens carry. Leaving the
// client out would stop it one step short, with a person copying three fields
// from one screen to another. The secret is the delicate part, and it is
// handled the way the console handles it: shown once, in the answer of the
// call that drew it, and never readable afterwards.
func (a *API) oidcTools() []mcp.Tool {
	return []mcp.Tool{
		{
			Name: "list_oidc_clients", Allow: administersRouting, Title: "List the OIDC clients", ReadOnly: true,
			Description: "The applications that sign their people in against this gateway as an " +
				"OpenID provider: each client id, whether it keeps a secret (confidential) or proves " +
				"itself with PKCE alone (public), the addresses its routes serve where a redirect uri " +
				"is accepted - the only ones, a client declares none (acceptedUnder, and " +
				"wholeHostRoutes for a route covering a whole host), the audience and lifetime of its " +
				"tokens, the start of its secret, and the routes bound to it. A route binds to a " +
				"client with identity mechanism 'oidc'; its access rule decides who may sign in, " +
				"and the first route in routing order that grants the person wins. The secret " +
				"itself is never readable; a client may read it instead from a key of a Kubernetes " +
				"Secret its application's deployment writes (secretRef, namespace/name/key) - " +
				"readableSecrets lists the Secret keys the applications behind the routes read (each with those routes); any other namespace/name/key can be given too. " +
				"The provider lives at the gateway's issuer, one of the " +
				"application plane's public names declared in Domains & TLS (https://<name>), and " +
				"answers nothing while none is declared.",
			Schema: noArgs(),
			Call:   a.toolListOIDCClients,
		},
		{
			Name: "save_oidc_client", Allow: administersRouting, Title: "Declare an OIDC client, or edit one",
			Description: "Declare an application as a client of this gateway's OpenID provider, or " +
				"change one. It works BY ID: an id this gateway does not hold is a new client, an " +
				"id it holds is that client, and on an existing one what you pass is what changes. " +
				"A NEW confidential client comes back with its secret in clear, ONCE: hand it to " +
				"the application's configuration, it cannot be read again (regenerate_oidc_client_secret " +
				"draws a new one). When the application imposes its own secret (its chart generates it, " +
				"its vendor fixed it), pass it as secret: it is kept as a hash and not sent back. A client declares no redirect uri: a code goes back to an address " +
				"under the paths of the enabled routes of its upstream that use the oidc mechanism, on " +
				"their host - give the client its upstream, and the route the mechanism with save_route. " +
				"Enterprise edition only.",
			Schema: object(map[string]any{
				"id": str("The client_id, as the application's configuration will spell it: lower-case " +
					"letters, digits, . _ -. It cannot be changed afterwards. Left out for a new client: " +
					"it is then called by the host of its upstream (http://my-app.apps.svc:8080 gives " +
					"my-app.apps.svc), or what its document says."),
				"confidential": map[string]any{"type": "boolean",
					"description": "True (the default for a new client) when the application keeps a secret " +
						"on a server; false for code running in a browser or on a device, which proves " +
						"itself with PKCE alone."},
				"audience": str("The name the application expects in its access tokens. Empty: the client id."),
				"tokenTtl": str("How long the id and access tokens live, ISO-8601 from PT1M to PT24H. Empty: PT5M."),
				"secret": str("A NEW confidential client only: the application's own secret, 16 to 256 characters, " +
					"no spaces, when it imposes one. Omitted: one is drawn and shown once. An existing client's " +
					"secret changes with regenerate_oidc_client_secret."),
				"secretRef": str("A NEW confidential client only, instead of secret: the key of a Kubernetes Secret " +
					"the application's deployment writes, namespace/name/key, read at each sign-in - one of " +
					"list_oidc_clients' readableSecrets."),
				"upstream": str("The application the client is: the address its routes forward to, as list_routes " +
					"shows it (http://service.namespace.svc:8080). A route on this upstream is a route of this " +
					"client, without naming it; one client an upstream."),
				"signInRoutes": map[string]any{"type": "array", "items": map[string]any{"type": "string"},
					"description": "Ids of routes of that upstream that sign people in through this client: they take " +
						"identity mechanism 'oidc'. Nothing else of such a route moves: it keeps the facts it " +
						"declares, and one that declared none sends every fact. On a NEW client the others keep " +
						"what they forward. On an existing one the list is ALL of them: a route left out that " +
						"signed in through the client stops, forwards nothing and keeps its facts; leave the " +
						"argument out to change no route."},
				"name": str("What the application is called, shown beside its id. Not on a client read from a document."),
				"backchannelLogoutUri": str("Where the application is told that a person's session ended: a logout " +
					"token (OpenID Connect Back-Channel Logout) is POSTed there when they sign out, their session is " +
					"revoked, their account is disabled or removed, or their roles, groups or tenant change. An " +
					"address of the application inside the cluster (one of the client's upstreamBases plus a path), " +
					"or a public one under a route bound to the client. Empty: it is told nothing. Not on a client " +
					"read from a document, where it is the document's."),
				"documentUrl": str("A NEW client only: connect it from the document the application publishes " +
					"(OAuth Client ID Metadata Document) at this address - inside the cluster, as an upstream plus " +
					"a path, or public. The client is then called what the document calls it (leave id out), and " +
					"its name, its back-channel logout address and whether it keeps a secret are the document's. " +
					"read_oidc_client_document shows what a document says before connecting."),
			}),
			Call: a.toolSaveOIDCClient,
		},
		{
			Name: "read_oidc_client_document", Allow: administersRouting, Title: "Read the document an OIDC client publishes", ReadOnly: true,
			Description: "Read the document an application publishes about itself (OAuth Client ID Metadata " +
				"Document) and answer what it says, declaring nothing: the client id, its name, whether it " +
				"keeps a secret, its redirect addresses (shown, never honoured: a code only goes back under the " +
				"routes bound to the client), where it is told of sign-outs, the route the document was read " +
				"through when this gateway serves it, and the issuer the application is to read the provider " +
				"at. Then save_oidc_client with documentUrl connects it. Enterprise edition only.",
			Schema: object(map[string]any{
				"url": str("The address of the document: inside the cluster (http://service.namespace.svc:8080/oauth-client.json) or public."),
			}, "url"),
			Call: a.toolReadOIDCDocument,
		},
		{
			Name: "refresh_oidc_client", Allow: administersRouting, Title: "Read an OIDC client's document again",
			Description: "Read again the document a connected client was read from, and keep what it says " +
				"now. The gateway does it by itself every hour; do it after the application changed its " +
				"document. A reading that fails changes nothing: the client keeps what was read before, and " +
				"the answer says why. Enterprise edition only.",
			Schema: object(map[string]any{
				"id": str("The client id, as list_oidc_clients spells it."),
			}, "id"),
			Call: a.toolRefreshOIDCClient,
		},
		{
			Name: "regenerate_oidc_client_secret", Allow: administersRouting, Title: "Replace the secret of an OIDC client",
			Description: "Replace a confidential client's secret. The old one stops working AT ONCE, " +
				"so the application is refused until its configuration carries the new one. Without " +
				"secret, one is drawn and this answer shows it in clear, once; with secret, the " +
				"application's own is kept, as a hash, and not sent back. Do this when a secret leaked, " +
				"after making a public client confidential, or when the application's secret changed. " +
				"Enterprise edition only.",
			Schema: object(map[string]any{
				"id": str("The client id, as list_oidc_clients spells it."),
				"secret": str("The application's own secret, 16 to 256 characters, no spaces, when it " +
					"imposes one. Omitted: one is drawn."),
				"secretRef": str("Instead of secret: the key of a Kubernetes Secret the application's deployment " +
					"writes, namespace/name/key, read at each sign-in - one of list_oidc_clients' readableSecrets."),
			}, "id"),
			Call: a.toolRegenerateOIDCSecret,
		},
		{
			Name: "try_oidc_sign_in", Allow: administersRouting, Title: "Try a sign-in through an OIDC client", ReadOnly: true,
			Description: "What an application would get if this person signed in through this client now, " +
				"with nothing issued: the route that decides (the first bound to the client, in routing " +
				"order, whose access rule lets them in), the routes whose rule refuses them, and the claims " +
				"of the ID token, the access token and userinfo - built by the code that issues the real " +
				"ones, with the person's own roles and facts. Use it after save_route and save_oidc_client " +
				"to check a setup end to end, or to answer 'why does this person see nothing in the " +
				"application'. Enterprise edition only.",
			Schema: object(map[string]any{
				"id":   str("The client id, as list_oidc_clients spells it."),
				"user": str("The account, by id or username."),
				"tenant": str("Optional: the tenant the session would be opened in, by id or name. " +
					"Empty: the only one the person belongs to, as sign-in adopts it."),
			}, "id", "user"),
			Call: a.toolTryOIDCSignIn,
		},
		{
			Name: "delete_oidc_client", Allow: administersRouting, Title: "Delete an OIDC client",
			Description: "Remove a client, with the codes and refresh tokens it was handed. Refused " +
				"while a route still binds to it - the refusal names them: change their identity " +
				"mechanism or their client first, with get_route and save_route.",
			Schema: object(map[string]any{
				"id": str("The client id, as list_oidc_clients spells it."),
			}, "id"),
			Call: a.toolDeleteOIDCClient,
		},
	}
}

func (a *API) toolListOIDCClients(ctx context.Context, _ json.RawMessage) (any, error) {
	clients, err := a.st.ListOIDCClients(ctx)
	if err != nil {
		return nil, err
	}
	views, err := a.oidcViews(ctx, clients)
	if err != nil {
		return nil, err
	}
	offers, err := a.oidcSecretOffers(ctx)
	if err != nil {
		return nil, err
	}
	return map[string]any{"clients": views, "readableSecrets": offers}, nil
}

func (a *API) toolSaveOIDCClient(ctx context.Context, args json.RawMessage) (any, error) {
	var given map[string]json.RawMessage
	if err := json.Unmarshal(args, &given); err != nil {
		return nil, fmt.Errorf("this is not an OIDC client: %w", err)
	}
	var in struct {
		ID           string   `json:"id"`
		Confidential *bool    `json:"confidential"`
		RedirectURIs []string `json:"redirectUris"`
		Audience     string   `json:"audience"`
		TokenTTL     string   `json:"tokenTtl"`
		Secret       string   `json:"secret"`
		SecretRef    string   `json:"secretRef"`
		Name         string   `json:"name"`
		Backchannel  string   `json:"backchannelLogoutUri"`
		DocumentURL  string   `json:"documentUrl"`
		Upstream     string   `json:"upstream"`
		SignInRoutes []string `json:"signInRoutes"`
	}
	if err := decode(args, &in); err != nil {
		return nil, err
	}
	in.ID = strings.TrimSpace(in.ID)
	if in.ID == "" && strings.TrimSpace(in.DocumentURL) == "" && strings.TrimSpace(in.Upstream) == "" {
		return nil, fmt.Errorf("which client: pass its upstream (a new client is called by its host), its id, " +
			"or documentUrl to connect one from the document it publishes")
	}
	body := oidcClientIn{ID: in.ID, Confidential: in.Confidential, RedirectURIs: in.RedirectURIs,
		Audience: in.Audience, TokenTTL: in.TokenTTL, Secret: in.Secret, SecretRef: in.SecretRef,
		Name: in.Name, BackchannelLogoutURI: in.Backchannel, DocumentURL: in.DocumentURL,
		Upstream: in.Upstream, SignInRoutes: in.SignInRoutes}
	// Without an id the client is being connected from its document: nothing
	// says yet what it is called, so it cannot be an existing one.
	if in.ID != "" {
		if _, err := a.st.GetOIDCClient(ctx, in.ID); err == nil {
			out, err := a.updateOIDCClient(ctx, mcpActor(ctx), body, given)
			if err != nil {
				return nil, err
			}
			res := map[string]any{"saved": true, "created": false, "client": out.oidcClientView}
			if len(out.NotSwitched) > 0 {
				res["notSwitched"] = out.NotSwitched
			}
			return res, nil
		}
	}
	out, err := a.createOIDCClient(ctx, mcpActor(ctx), body)
	if err != nil {
		return nil, err
	}
	res := map[string]any{"saved": true, "created": true, "client": out.Client}
	if len(out.SwitchedRoutes) > 0 {
		res["switchedRoutes"] = out.SwitchedRoutes
	}
	if len(out.NotSwitched) > 0 {
		res["notSwitched"] = out.NotSwitched
	}
	if out.Secret != "" {
		res["secret"] = out.Secret
		res["note"] = "the secret is shown this once: put it in the application's configuration now"
	} else if in.SecretRef != "" {
		res["note"] = "the secret is read from the Secret " + in.SecretRef + " at each sign-in: nothing to copy"
	} else if in.Secret != "" {
		res["note"] = "the application's secret is kept, as a hash: nothing to copy"
	}
	return res, nil
}

func (a *API) toolReadOIDCDocument(ctx context.Context, args json.RawMessage) (any, error) {
	var in struct {
		URL string `json:"url"`
	}
	if err := decode(args, &in); err != nil {
		return nil, err
	}
	return a.readOIDCDocument(ctx, in.URL)
}

func (a *API) toolRefreshOIDCClient(ctx context.Context, args json.RawMessage) (any, error) {
	var in struct {
		ID string `json:"id"`
	}
	if err := decode(args, &in); err != nil {
		return nil, err
	}
	id := strings.TrimSpace(in.ID)
	if id == "" {
		return nil, fmt.Errorf("which client: pass its id, as list_oidc_clients spells it")
	}
	view, err := a.refreshOIDCClient(ctx, mcpActor(ctx), id)
	if err != nil {
		return nil, oidcToolErr(id, err)
	}
	return map[string]any{"refreshed": true, "client": view}, nil
}

func (a *API) toolRegenerateOIDCSecret(ctx context.Context, args json.RawMessage) (any, error) {
	var in struct {
		ID        string `json:"id"`
		Secret    string `json:"secret"`
		SecretRef string `json:"secretRef"`
	}
	if err := decode(args, &in); err != nil {
		return nil, err
	}
	id := strings.TrimSpace(in.ID)
	if id == "" {
		return nil, fmt.Errorf("which client: pass its id, as list_oidc_clients spells it")
	}
	out, err := a.regenerateOIDCSecret(ctx, mcpActor(ctx), id, in.Secret, in.SecretRef)
	if err != nil {
		return nil, oidcToolErr(id, err)
	}
	if in.SecretRef != "" {
		return map[string]any{
			"client": out.Client,
			"note":   "the old secret no longer works; the one in the Secret " + in.SecretRef + " is read at each sign-in",
		}, nil
	}
	if in.Secret != "" {
		return map[string]any{
			"client": out.Client,
			"note":   "the old secret no longer works; the application's is kept, as a hash",
		}, nil
	}
	return map[string]any{
		"client": out.Client, "secret": out.Secret,
		"note": "the old secret no longer works; this one is shown this once",
	}, nil
}

func (a *API) toolTryOIDCSignIn(ctx context.Context, args json.RawMessage) (any, error) {
	var in struct {
		ID     string `json:"id"`
		User   string `json:"user"`
		Tenant string `json:"tenant"`
	}
	if err := decode(args, &in); err != nil {
		return nil, err
	}
	id := strings.TrimSpace(in.ID)
	trial, err := a.tryOIDCSignIn(ctx, id, oidcTryIn{User: in.User, Tenant: in.Tenant})
	if err != nil {
		return nil, oidcToolErr(id, err)
	}
	return trial, nil
}

func (a *API) toolDeleteOIDCClient(ctx context.Context, args json.RawMessage) (any, error) {
	id, err := oidcToolID(args)
	if err != nil {
		return nil, err
	}
	if err := a.dropOIDCClient(ctx, mcpActor(ctx), id); err != nil {
		return nil, oidcToolErr(id, err)
	}
	return map[string]any{"deleted": true, "id": id}, nil
}

func oidcToolID(args json.RawMessage) (string, error) {
	var in struct {
		ID string `json:"id"`
	}
	if err := decode(args, &in); err != nil {
		return "", err
	}
	id := strings.TrimSpace(in.ID)
	if id == "" {
		return "", fmt.Errorf("which client: pass its id, as list_oidc_clients spells it")
	}
	return id, nil
}

// oidcToolErr turns the store's "unknown client" into a sentence pointing at
// the tool that lists them.
func oidcToolErr(id string, err error) error {
	if errors.Is(err, store.ErrNoOIDCClient) {
		return fmt.Errorf("no OIDC client %q: call list_oidc_clients for the ids", id)
	}
	return err
}
