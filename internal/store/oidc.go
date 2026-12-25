package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
)

// The OIDC provider's half of the store (SAUTH-05): the applications behind
// the data plane that sign their people in against this gateway, the codes in
// flight and the refresh tokens they hold.
//
// Separate tables from the agents' OAuth (oauth.go) on purpose, and that is
// the whole security argument: an agent client reaches the CONTROL plane, an
// application client the DATA plane, and a row shared between them would be a
// key that opens both. What is shared is code - the PKCE check, the
// single-use take - never rows.
//
// The clients are DECLARED by an administrator rather than registered by
// themselves: there is no consent screen, because the person who declared the
// application already decided it may know who signs in to it. Who may sign in
// is the route's business - its access rule - not the client's.

// OIDCClient is one application this gateway is the OpenID provider of.
type OIDCClient struct {
	// ID is the client_id, chosen by the administrator and immutable: it is
	// written in the application's own configuration.
	ID string `json:"id"`
	// Confidential says the application keeps a secret (a server). A public
	// one (code running in a browser) cannot, and proves itself by PKCE alone.
	Confidential bool `json:"confidential"`
	// SecretHash is the sha256 of the secret, hex. Never serialised: the
	// secret is shown once, when it is drawn, and never again.
	SecretHash string `json:"-"`
	// SecretPrefix is the start of the secret, to recognise which one an
	// application holds without being able to use it.
	SecretPrefix string `json:"secretPrefix"`
	// SecretRef is where the secret is read instead of kept: a key of a
	// Kubernetes Secret the application's deployment writes, namespace/name/key.
	// Set, it replaces the hash and the prefix (both empty): the provider reads
	// the key at each authentication, so the application rotating its secret
	// is all a rotation takes. Public - it names the Secret, not its value.
	SecretRef string `json:"secretRef,omitempty"`
	// No redirect uri is declared: an application is served behind its
	// routes, and a code goes back to an address under the routes bound to
	// the client (gateway.OIDCReturns), nowhere else. The redirect_uris
	// column of oidc_clients is left in place, written and read by nothing.
	// Audience is the "aud" of the access tokens. Empty means the client id.
	Audience string `json:"audience"`
	// TokenTTL is how long the id and access tokens live, an ISO-8601
	// duration. Empty means OIDCDefaultTokenTTL.
	TokenTTL string `json:"tokenTtl"`
	// BackchannelLogoutURI is where the application is told that a person's
	// session ended (a logout token, POSTed). Empty: it is told nothing. For
	// a client read from a document it is the document's, never typed.
	BackchannelLogoutURI string `json:"backchannelLogoutUri"`
	// Name is what the application calls itself, shown beside its id.
	Name string `json:"name"`
	// Upstream is the application the client is: where its routes forward
	// to. A route on this upstream is a route of this client - it signs
	// people into it (mechanism oidc), or forwards a JWT and has it told
	// when a session ends - and an upstream has one client, never two.
	// Empty on a client no route reaches yet.
	Upstream string `json:"upstream"`
	// DocumentURL is where the client's document is read (OAuth Client ID
	// Metadata Document): an address of the application, inside the cluster
	// or public. The client is then called what the document calls it.
	// Empty for a client declared by hand.
	DocumentURL string `json:"documentUrl"`
	// Document is what was read there, DocumentReadAt when, and DocumentError
	// why the last reading failed (the last good one is kept).
	Document       OIDCDocument `json:"document"`
	DocumentReadAt int64        `json:"documentReadAt"`
	DocumentError  string       `json:"documentError"`
	CreatedAt      int64        `json:"createdAt"`
	UpdatedAt      int64        `json:"updatedAt"`
}

// OIDCDocument is what a client read from a document says about itself: the
// fields of an OAuth Client ID Metadata Document the gateway shows or uses.
// Its redirect addresses are shown and decide nothing: a code only ever goes
// back under the routes bound to the client.
type OIDCDocument struct {
	// ClientID is what the application calls itself: the client's id.
	ClientID                         string   `json:"clientId,omitempty"`
	ClientName                       string   `json:"clientName,omitempty"`
	RedirectURIs                     []string `json:"redirectUris,omitempty"`
	PostLogoutRedirectURIs           []string `json:"postLogoutRedirectUris,omitempty"`
	BackchannelLogoutURI             string   `json:"backchannelLogoutUri,omitempty"`
	BackchannelLogoutSessionRequired bool     `json:"backchannelLogoutSessionRequired,omitempty"`
	TokenEndpointAuthMethod          string   `json:"tokenEndpointAuthMethod,omitempty"`
	GrantTypes                       []string `json:"grantTypes,omitempty"`
	ResponseTypes                    []string `json:"responseTypes,omitempty"`
	Scope                            string   `json:"scope,omitempty"`
}

func (d OIDCDocument) empty() bool {
	return d.ClientID == "" && d.ClientName == "" && len(d.RedirectURIs) == 0 && len(d.PostLogoutRedirectURIs) == 0 &&
		d.BackchannelLogoutURI == "" && !d.BackchannelLogoutSessionRequired && d.TokenEndpointAuthMethod == "" &&
		len(d.GrantTypes) == 0 && len(d.ResponseTypes) == 0 && d.Scope == ""
}

// NormalizeUpstream is an upstream as two of them are compared: no space
// around, no trailing slash, and the scheme and host in lower case - the
// same service written two ways is the same application.
func NormalizeUpstream(raw string) string {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	if u, err := url.Parse(raw); err == nil && u.Scheme != "" && u.Host != "" {
		u.Scheme, u.Host = strings.ToLower(u.Scheme), strings.ToLower(u.Host)
		return strings.TrimRight(u.String(), "/")
	}
	return raw
}

// OIDCClientIDOf is the client id an upstream gives: its host, the name the
// application answers to (http://my-app.apps.svc:8080 gives
// my-app.apps.svc). Empty when the upstream names nothing usable - an
// address, a reference, more than 63 characters.
func OIDCClientIDOf(upstream string) string {
	u, err := url.Parse(NormalizeUpstream(upstream))
	if err != nil {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if net.ParseIP(host) != nil || !oidcClientIDOK.MatchString(host) {
		return ""
	}
	return host
}

// LogoutAddress is where the application is told that a session ended: the
// address typed, or its upstream followed by the path typed. Empty: nowhere.
func (c OIDCClient) LogoutAddress() string {
	if strings.HasPrefix(c.BackchannelLogoutURI, "/") {
		return c.Upstream + c.BackchannelLogoutURI
	}
	return c.BackchannelLogoutURI
}

// oneClientAnUpstream refuses a second client on an upstream: an application
// is one client.
func (s *Store) oneClientAnUpstream(ctx context.Context, c OIDCClient) error {
	if c.Upstream == "" {
		return nil
	}
	var other string
	err := s.db.QueryRowContext(ctx, `SELECT id FROM oidc_clients WHERE upstream = ? AND id <> ?`, c.Upstream, c.ID).Scan(&other)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("store: the client of upstream %q: %w", c.Upstream, err)
	}
	return invalidf(fmt.Errorf("upstream %s already has the OIDC client %q: an application is one client. "+
		"Edit that one, or delete it first", c.Upstream, other))
}

// bindRouteClients says, on each route, the OIDC client it belongs to: the
// one declared for its upstream. A route does not choose it. Only where a
// client means something: a route that signs people in (oidc), or forwards a
// JWT and has the client told when a session ends.
func (s *Store) bindRouteClients(ctx context.Context, routes []Route) {
	binds := false
	for i := range routes {
		if id := routes[i].Identity; id != nil {
			id.Client = ""
			binds = binds || id.Mechanism == IdentityOIDC || id.Mechanism == "jwt" || id.Mechanism == "signed-jwt"
		}
	}
	if !binds {
		return
	}
	byUpstream, err := s.oidcClientsByUpstream(ctx)
	if err != nil {
		slog.Warn("the OIDC clients of the routes were not read", "err", err)
		return
	}
	for i := range routes {
		id := routes[i].Identity
		if id == nil || (id.Mechanism != IdentityOIDC && id.Mechanism != "jwt" && id.Mechanism != "signed-jwt") {
			continue
		}
		id.Client = byUpstream[NormalizeUpstream(routes[i].Upstream)]
	}
}

// BindRouteClient is bindRouteClients for a route about to be saved: what it
// will read back as.
func (s *Store) BindRouteClient(ctx context.Context, r *Route) {
	if r.Identity != nil {
		// A copy: the caller's identity is not ours to write in.
		id := *r.Identity
		r.Identity = &id
	}
	one := []Route{*r}
	s.bindRouteClients(ctx, one)
	*r = one[0]
}

func (s *Store) oidcClientsByUpstream(ctx context.Context) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, upstream FROM oidc_clients WHERE upstream <> ''`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string]string{}
	for rows.Next() {
		var id, upstream string
		if err := rows.Scan(&id, &upstream); err != nil {
			return nil, err
		}
		out[upstream] = id
	}
	return out, rows.Err()
}

// adoptUpstream gives the client a route names its upstream, when the client
// has none and no other client is there: the route was written the way routes
// were before v123, by a configuration, an agent or a script, and what it
// meant is that this client is the application it forwards to.
func (s *Store) adoptUpstream(ctx context.Context, clientID, upstream string) {
	upstream = NormalizeUpstream(upstream)
	if clientID == "" || upstream == "" {
		return
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE oidc_clients SET upstream = ? WHERE id = ? AND upstream = ''
		   AND NOT EXISTS (SELECT 1 FROM (SELECT id FROM oidc_clients WHERE upstream = ?) AS taken)`,
		upstream, clientID, upstream)
	if err != nil {
		slog.Warn("OIDC client not attached to the upstream of its route", "client", clientID, "err", err)
		return
	}
	if n, _ := res.RowsAffected(); n > 0 {
		slog.Info("OIDC client attached to the upstream of its route", "client", clientID, "upstream", upstream)
	}
}

// AdoptOIDCUpstream is adoptUpstream for a route about to be saved.
func (s *Store) AdoptOIDCUpstream(ctx context.Context, r Route) {
	if r.Identity != nil {
		s.adoptUpstream(ctx, r.Identity.Client, r.Upstream)
	}
}

// AdoptOIDCUpstreams gives a client that has no upstream the one of the
// routes that named it. Before v123 a route chose its client; a client is now
// the application behind an upstream. Run when a database is opened and after
// a configuration is imported: both may bring routes written the old way.
// A client two upstreams named takes the first, in routing order.
func (s *Store) AdoptOIDCUpstreams(ctx context.Context) error {
	clients, err := s.ListOIDCClients(ctx)
	if err != nil {
		return err
	}
	orphans := map[string]bool{}
	taken := map[string]bool{}
	for _, c := range clients {
		if c.Upstream == "" {
			orphans[c.ID] = true
		} else {
			taken[c.Upstream] = true
		}
	}
	if len(orphans) == 0 {
		return nil
	}
	routes, err := s.listRoutesStored(ctx)
	if err != nil {
		return err
	}
	for _, r := range routes {
		if r.Identity == nil || !orphans[r.Identity.Client] {
			continue
		}
		upstream := NormalizeUpstream(r.Upstream)
		if upstream == "" || taken[upstream] {
			continue
		}
		if _, err := s.db.ExecContext(ctx, `UPDATE oidc_clients SET upstream = ? WHERE id = ?`, upstream, r.Identity.Client); err != nil {
			return fmt.Errorf("store: the upstream of oidc client %q: %w", r.Identity.Client, err)
		}
		slog.Info("OIDC client attached to the upstream of its route", "client", r.Identity.Client, "upstream", upstream)
		delete(orphans, r.Identity.Client)
		taken[upstream] = true
	}
	return nil
}

// Connected says the client was read from a document rather than declared by
// hand.
func (c OIDCClient) Connected() bool { return c.DocumentURL != "" }

// CheckOIDCClientURL is the rule for an address an application gives the
// gateway to call or to read: absolute, http or https, no user, no fragment,
// no wildcard, up to 2000 characters. what names it in the refusal.
func CheckOIDCClientURL(what, raw string) error {
	u, err := url.Parse(raw)
	if err != nil || !u.IsAbs() || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return fmt.Errorf("%s %q is not allowed: an absolute http or https address", what, raw)
	}
	if u.User != nil || u.Fragment != "" || strings.Contains(raw, "#") || strings.Contains(raw, "*") || len(raw) > 2000 {
		return fmt.Errorf("%s %q is not allowed: no user, no fragment, no wildcard, up to 2000 characters", what, raw)
	}
	return nil
}

// OIDCPublicURLOK says whether an address read from a document, or the
// document's own, may be used: https, or http on this machine only (a
// developer's). An address typed by an administrator is not held to it: the
// application may be reached inside the cluster, as a route's upstream is.
func OIDCPublicURLOK(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	if u.Scheme == "https" {
		return true
	}
	host := u.Hostname()
	if host == "localhost" {
		return u.Scheme == "http"
	}
	ip := net.ParseIP(host)
	return u.Scheme == "http" && ip != nil && ip.IsLoopback()
}

// The bounds of a token's life. Short by default: an access token is a bearer
// credential, and a sign-out at the gateway reaches it only when it expires.
// A day at most, because past that the refresh token is what should be doing
// the work.
const (
	OIDCDefaultTokenTTL = 5 * time.Minute
	OIDCMinTokenTTL     = time.Minute
	OIDCMaxTokenTTL     = 24 * time.Hour
)

// OIDCCodeLifetime is how long an authorisation code may wait to be spent: the
// application is already waiting for it, so a minute is generous.
const OIDCCodeLifetime = 60 * time.Second

// OIDCSecretPrefix starts every client secret, so one found in a log or a
// repository says what it is.
const OIDCSecretPrefix = "mko_"

// oidcClientIDOK is what a client id may be: it travels in URLs and in the
// application's configuration, so nothing that needs escaping.
var oidcClientIDOK = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,62}$`)

// ErrNoOIDCClient is what an unknown client id answers.
var ErrNoOIDCClient = errors.New("store: unknown oidc client")

// ErrOIDCGrant marks a code or refresh token that cannot be spent: unknown,
// already used, or expired. The provider answers invalid_grant for all three,
// and the wrapped sentence says which one it was.
var ErrOIDCGrant = errors.New("invalid grant")

// TTL is the lifetime of the client's tokens, its default when unset.
func (c OIDCClient) TTL() time.Duration {
	if c.TokenTTL == "" {
		return OIDCDefaultTokenTTL
	}
	d, err := ParseISODuration(c.TokenTTL)
	if err != nil {
		return OIDCDefaultTokenTTL
	}
	return d
}

// CheckAudience is the one rule for an "aud" this gateway writes, whether an
// OIDC client's or a route's JWT: any text, as RFC 7519 allows - a route's
// audience defaults to its name, and "GeoServer OGC" is a name - up to 255
// characters, with no control character and no space at either end, which no
// application would compare equal to what it was configured with.
func CheckAudience(aud string) error {
	if len(aud) > 255 || strings.TrimSpace(aud) != aud || strings.ContainsFunc(aud, unicode.IsControl) {
		return fmt.Errorf("audience %q is not allowed: up to 255 characters, "+
			"no control character, no space at either end", aud)
	}
	return nil
}

// CheckTokenIssuer is the rule for an "iss" a route writes over the gateway's
// own: any text up to 255 characters, as RFC 7519 allows, with no space or
// control character - an application compares it as it was typed.
func CheckTokenIssuer(iss string) error {
	if len(iss) > 255 || strings.ContainsFunc(iss, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return fmt.Errorf("issuer %q is not allowed: up to 255 characters, no space and no control character", iss)
	}
	return nil
}

// AudienceOrID is the "aud" its access tokens carry.
func (c OIDCClient) AudienceOrID() string {
	if c.Audience != "" {
		return c.Audience
	}
	return c.ID
}

// SecretMatches says whether secret is this client's, in constant time. A
// public client has none, and nothing matches it; nor does a client whose
// secret is read from a Secret (SecretRef) - SecretIs is the check then, with
// the value read.
func (c OIDCClient) SecretMatches(secret string) bool {
	if !c.Confidential || c.SecretHash == "" || secret == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(HashOIDCSecret(secret)), []byte(c.SecretHash)) == 1
}

// SecretIs compares a presented secret with the one read from the client's
// Secret, in constant time. Both hashed first, so the comparison does not
// leak the length either.
func SecretIs(presented, read string) bool {
	if presented == "" || read == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(HashOIDCSecret(presented)), []byte(HashOIDCSecret(read))) == 1
}

// oidcSecretRefOK is the shape of a SecretRef: a namespace, a Secret's name
// and one of its keys, as Kubernetes spells each.
var oidcSecretRefOK = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?/[a-z0-9]([-.a-z0-9]{0,251}[a-z0-9])?/[-._a-zA-Z0-9]{1,253}$`)

// CheckOIDCSecretRef says whether ref is a Secret key, in the words the
// console shows.
func CheckOIDCSecretRef(ref string) error {
	if !oidcSecretRefOK.MatchString(ref) {
		return invalidf(fmt.Errorf("%q is not a key of a Kubernetes Secret: write namespace/name/key, "+
			"as apps/my-app-oidc/client-secret", ref))
	}
	return nil
}

// HashOIDCSecret is how a client secret is kept: sha256, hex, like the API
// tokens. The secret is 32 random bytes, so a slow hash would buy nothing.
func HashOIDCSecret(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// NewOIDCSecret draws a client secret: its clear value (shown once), its hash
// (kept) and its prefix (shown always).
func NewOIDCSecret() (secret, hash, prefix string, err error) {
	b := make([]byte, 32)
	if _, err = rand.Read(b); err != nil {
		return "", "", "", fmt.Errorf("store: draw an oidc client secret: %w", err)
	}
	secret = OIDCSecretPrefix + base64.RawURLEncoding.EncodeToString(b)
	return secret, HashOIDCSecret(secret), secret[:len(OIDCSecretPrefix)+8], nil
}

// The bounds of a secret the application brings. Its sha256 travels in an
// exported configuration, and a fast hash of a short secret is one a laptop
// finds back: sixteen characters is where that stops being an afternoon.
const (
	OIDCMinGivenSecret = 16
	OIDCMaxGivenSecret = 256
)

// OIDCFingerprint is how a secret the application brings is recognised
// afterwards: the start of its hash, never a character of the secret. Its first
// four characters used to be shown, which is a quarter of a sixteen-character
// one handed to whoever reads the client's screen, its audit line or an
// exported configuration. A drawn secret keeps its prefix: eight characters of
// forty-three drawn at random say which one it is and help find none of the rest.
func OIDCFingerprint(hash string) string {
	if len(hash) < 8 {
		return ""
	}
	return "sha256:" + hash[:8]
}

// OIDCSecretGiven keeps a secret handed to the gateway rather than drawn by
// it: the application's own (its chart generates it, its vendor fixed it), or
// one the console drew in the browser, shown in its form before it was saved.
// Its hash and its prefix, like a drawn one; a secret in the drawn shape keeps
// the drawn prefix, so the list tells the two apart. Refusals name what is
// allowed.
func OIDCSecretGiven(secret string) (hash, prefix string, err error) {
	if n := len(secret); n < OIDCMinGivenSecret || n > OIDCMaxGivenSecret {
		return "", "", invalidf(fmt.Errorf("a client secret of %d characters is not allowed: from %d to %d, "+
			"since its sha256 travels in an exported configuration and a short one is found back from it",
			n, OIDCMinGivenSecret, OIDCMaxGivenSecret))
	}
	if strings.ContainsFunc(secret, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return "", "", invalidf(errors.New("a client secret with a space or a control character is not allowed: " +
			"an application sends it in a form or an Authorization header, where either is lost"))
	}
	hash = HashOIDCSecret(secret)
	if strings.HasPrefix(secret, OIDCSecretPrefix) && len(secret) > len(OIDCSecretPrefix)+8 {
		return hash, secret[:len(OIDCSecretPrefix)+8], nil
	}
	return hash, OIDCFingerprint(hash), nil
}

// SanitizeOIDCClient checks a client and normalises what it can. Refusals
// name what is allowed: they are read by the person typing the form.
func SanitizeOIDCClient(c *OIDCClient) error {
	c.ID = strings.TrimSpace(c.ID)
	c.DocumentURL = strings.TrimSpace(c.DocumentURL)
	if c.DocumentURL != "" {
		// Read from a document: where it is read is an administrator's
		// choice, as a route's upstream is, and what it says is the
		// document's to say - the client id first.
		if err := CheckOIDCClientURL("the document of a client", c.DocumentURL); err != nil {
			return invalidf(err)
		}
		if c.ID != c.Document.ClientID {
			return invalidf(fmt.Errorf("client id %q is not allowed: a client read from a document "+
				"is called what the document calls it, %q", c.ID, c.Document.ClientID))
		}
		if !oidcClientIDOK.MatchString(c.ID) {
			if err := CheckOIDCClientURL("the client id", c.ID); err != nil {
				return invalidf(fmt.Errorf("client id %q is not allowed: an address, or 1 to 63 lower-case "+
					"letters, digits, and . _ - after the first character", c.ID))
			}
		}
		if c.Confidential != (c.Document.TokenEndpointAuthMethod != "none") {
			return invalidf(fmt.Errorf("client %q keeps a secret or not as its document says "+
				"(token_endpoint_auth_method %q)", c.ID, c.Document.TokenEndpointAuthMethod))
		}
		c.Name, c.BackchannelLogoutURI = c.Document.ClientName, c.Document.BackchannelLogoutURI
	} else {
		if !oidcClientIDOK.MatchString(c.ID) {
			return invalidf(fmt.Errorf("client id %q is not allowed: 1 to 63 lower-case letters, digits, "+
				"and . _ - after the first character, which is a letter or a digit", c.ID))
		}
		c.Document, c.DocumentReadAt, c.DocumentError = OIDCDocument{}, 0, ""
	}
	c.Name = strings.TrimSpace(c.Name)
	if len(c.Name) > 120 || strings.ContainsFunc(c.Name, unicode.IsControl) {
		return invalidf(fmt.Errorf("client name %q is not allowed: up to 120 characters, no control character", c.Name))
	}
	c.Upstream = NormalizeUpstream(c.Upstream)
	if len(c.Upstream) > 500 || strings.ContainsFunc(c.Upstream, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return invalidf(fmt.Errorf("upstream %q is not allowed: the address a route forwards to, "+
			"up to 500 characters, with no space", c.Upstream))
	}
	c.BackchannelLogoutURI = strings.TrimSpace(c.BackchannelLogoutURI)
	switch {
	case c.BackchannelLogoutURI == "":
	case strings.HasPrefix(c.BackchannelLogoutURI, "/"):
		// A path of the application: called on its upstream.
		if c.Upstream == "" {
			return invalidf(fmt.Errorf("the back-channel logout address %q is a path, and client %q has no "+
				"upstream to call it on: give the client its upstream, or a whole address", c.BackchannelLogoutURI, c.ID))
		}
		if strings.ContainsAny(c.BackchannelLogoutURI, "#* ") || len(c.BackchannelLogoutURI) > 2000 {
			return invalidf(fmt.Errorf("the back-channel logout address %q is not allowed: a path with no "+
				"fragment, no wildcard and no space", c.BackchannelLogoutURI))
		}
	default:
		if err := CheckOIDCClientURL("the back-channel logout address", c.BackchannelLogoutURI); err != nil {
			return invalidf(fmt.Errorf("%w, or a path of the application starting with /", err))
		}
	}
	c.Audience = strings.TrimSpace(c.Audience)
	if err := CheckAudience(c.Audience); err != nil {
		return invalidf(err)
	}
	c.TokenTTL = strings.TrimSpace(c.TokenTTL)
	if c.TokenTTL != "" {
		d, err := ParseISODuration(c.TokenTTL)
		if err != nil {
			return invalidf(fmt.Errorf("token lifetime %q is not an ISO-8601 duration: %w", c.TokenTTL, err))
		}
		if d < OIDCMinTokenTTL || d > OIDCMaxTokenTTL {
			return invalidf(fmt.Errorf("token lifetime %q is not allowed: from PT1M to PT24H", c.TokenTTL))
		}
	}
	c.SecretRef = strings.TrimSpace(c.SecretRef)
	if !c.Confidential {
		c.SecretHash, c.SecretPrefix, c.SecretRef = "", "", ""
	}
	if c.SecretRef != "" {
		if err := CheckOIDCSecretRef(c.SecretRef); err != nil {
			return err
		}
		c.SecretHash, c.SecretPrefix = "", ""
	}
	return nil
}

const oidcClientCols = `id, confidential, secret_hash, secret_prefix, secret_ref, audience, token_ttl,
	backchannel_logout_uri, name, upstream, document_url, document, document_read_at, document_error, created_at, updated_at`

func scanOIDCClient(row rowScanner) (OIDCClient, error) {
	var c OIDCClient
	var doc string
	err := row.Scan(&c.ID, &c.Confidential, &c.SecretHash, &c.SecretPrefix, &c.SecretRef,
		&c.Audience, &c.TokenTTL, &c.BackchannelLogoutURI, &c.Name, &c.Upstream, &c.DocumentURL, &doc,
		&c.DocumentReadAt, &c.DocumentError, &c.CreatedAt, &c.UpdatedAt)
	if err == nil && doc != "" {
		// What was written by encodeOIDCDocument: it decodes, or the client
		// simply shows no document.
		_ = json.Unmarshal([]byte(doc), &c.Document)
	}
	return c, err
}

func encodeOIDCDocument(d OIDCDocument) string {
	if d.empty() {
		return ""
	}
	b, err := json.Marshal(d)
	if err != nil {
		return ""
	}
	return string(b)
}

// CreateOIDCClient records a new client, refusing an id already taken. The
// secret, if any, is set apart (SetOIDCClientSecret): drawing one is an act
// of its own, and the hash passed here is kept as it is.
func (s *Store) CreateOIDCClient(ctx context.Context, c OIDCClient) (OIDCClient, error) {
	if err := SanitizeOIDCClient(&c); err != nil {
		return c, err
	}
	if err := s.oneClientAnUpstream(ctx, c); err != nil {
		return c, err
	}
	now := time.Now().Unix()
	c.CreatedAt, c.UpdatedAt = now, now
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO oidc_clients (`+oidcClientCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT (id) DO NOTHING`,
		c.ID, c.Confidential, c.SecretHash, c.SecretPrefix, c.SecretRef,
		c.Audience, c.TokenTTL, c.BackchannelLogoutURI, c.Name, c.Upstream, c.DocumentURL, encodeOIDCDocument(c.Document),
		c.DocumentReadAt, c.DocumentError, c.CreatedAt, c.UpdatedAt)
	if err != nil {
		return c, fmt.Errorf("store: create oidc client %q: %w", c.ID, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return c, invalidf(fmt.Errorf("an OIDC client is already called %q: a client id is unique", c.ID))
	}
	return c, nil
}

// UpdateOIDCClient changes what a client says about itself. The id, the
// creation date and the secret are not its to change: a secret is drawn by
// SetOIDCClientSecret only - and dropped when the client becomes public, since
// a client that keeps no secret must not be accepted with one.
func (s *Store) UpdateOIDCClient(ctx context.Context, c OIDCClient) (OIDCClient, error) {
	old, err := s.GetOIDCClient(ctx, c.ID)
	if err != nil {
		return c, err
	}
	c.SecretHash, c.SecretPrefix, c.SecretRef, c.CreatedAt = old.SecretHash, old.SecretPrefix, old.SecretRef, old.CreatedAt
	// Where a client comes from is not its to change either: a client read
	// from a document stays one, at the same address.
	c.DocumentURL = old.DocumentURL
	if err := SanitizeOIDCClient(&c); err != nil {
		return c, err
	}
	if err := s.oneClientAnUpstream(ctx, c); err != nil {
		return c, err
	}
	c.UpdatedAt = time.Now().Unix()
	res, err := s.db.ExecContext(ctx,
		`UPDATE oidc_clients SET confidential = ?, secret_hash = ?, secret_prefix = ?, secret_ref = ?,
		   audience = ?, token_ttl = ?, backchannel_logout_uri = ?, name = ?, upstream = ?, document = ?,
		   document_read_at = ?, document_error = ?, updated_at = ? WHERE id = ?`,
		c.Confidential, c.SecretHash, c.SecretPrefix, c.SecretRef,
		c.Audience, c.TokenTTL, c.BackchannelLogoutURI, c.Name, c.Upstream, encodeOIDCDocument(c.Document),
		c.DocumentReadAt, c.DocumentError, c.UpdatedAt, c.ID)
	if err != nil {
		return c, fmt.Errorf("store: update oidc client %q: %w", c.ID, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return c, ErrNoOIDCClient
	}
	return c, nil
}

// SetOIDCClientSecret replaces a confidential client's secret: the old one
// stops working at once. A Secret it was read from is forgotten.
func (s *Store) SetOIDCClientSecret(ctx context.Context, id, hash, prefix string) error {
	return s.setOIDCSecret(ctx, id, hash, prefix, "")
}

// SetOIDCClientSecretRef makes a confidential client's secret the value of a
// key of a Kubernetes Secret, read at each authentication: the hash kept so
// far stops working at once.
func (s *Store) SetOIDCClientSecretRef(ctx context.Context, id, ref string) error {
	ref = strings.TrimSpace(ref)
	if err := CheckOIDCSecretRef(ref); err != nil {
		return err
	}
	return s.setOIDCSecret(ctx, id, "", "", ref)
}

func (s *Store) setOIDCSecret(ctx context.Context, id, hash, prefix, ref string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE oidc_clients SET secret_hash = ?, secret_prefix = ?, secret_ref = ?, updated_at = ? WHERE id = ? AND confidential = ?`,
		hash, prefix, ref, time.Now().Unix(), id, true)
	if err != nil {
		return fmt.Errorf("store: set the secret of oidc client %q: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if _, err := s.GetOIDCClient(ctx, id); err != nil {
			return err
		}
		return invalidf(fmt.Errorf("client %q is public: it keeps no secret, and proves itself with PKCE", id))
	}
	return nil
}

// GetOIDCClient returns one client.
func (s *Store) GetOIDCClient(ctx context.Context, id string) (OIDCClient, error) {
	c, err := scanOIDCClient(s.db.QueryRowContext(ctx,
		`SELECT `+oidcClientCols+` FROM oidc_clients WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return OIDCClient{}, ErrNoOIDCClient
	}
	if err != nil {
		return OIDCClient{}, fmt.Errorf("store: oidc client %q: %w", id, err)
	}
	return c, nil
}

// ListOIDCClients returns every client, by id. Never nil.
func (s *Store) ListOIDCClients(ctx context.Context) ([]OIDCClient, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+oidcClientCols+` FROM oidc_clients ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("store: list oidc clients: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []OIDCClient{}
	for rows.Next() {
		c, err := scanOIDCClient(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan oidc client: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// DeleteOIDCClient removes a client, and with it the codes and refresh tokens
// it was handed: a token of a client that no longer exists must not be
// spendable on a client created later under the same id.
//
// Whether a route still names it is the caller's question (RoutesForOIDCClient):
// the store keeps no reference from a route's JSON to this table.
func (s *Store) DeleteOIDCClient(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM oidc_clients WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete oidc client %q: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoOIDCClient
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM oidc_codes WHERE client_id = ?`, id); err != nil {
		return fmt.Errorf("store: delete the codes of oidc client %q: %w", id, err)
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM oidc_refresh WHERE client_id = ?`, id); err != nil {
		return fmt.Errorf("store: delete the refresh tokens of oidc client %q: %w", id, err)
	}
	for _, q := range []string{`DELETE FROM oidc_sessions WHERE client_id = ?`, `DELETE FROM oidc_logouts WHERE client_id = ?`} {
		if _, err := s.db.ExecContext(ctx, q, id); err != nil {
			return fmt.Errorf("store: forget the sessions of oidc client %q: %w", id, err)
		}
	}
	return nil
}

// RoutesForOIDCClient returns the routes that name a client - the ones that
// sign people into it, and the ones that forward a JWT and are bound to it so
// that it is told when their session ends - in
// routing order - which is the order the provider tries them in: the first
// whose access rule grants the person decides what its tokens say. Disabled
// routes are included; the caller decides whether they count.
func (s *Store) RoutesForOIDCClient(ctx context.Context, clientID string) ([]Route, error) {
	routes, err := s.ListRoutes(ctx)
	if err != nil {
		return nil, err
	}
	out := []Route{}
	for _, r := range routes {
		if r.Identity != nil && r.Identity.Client == clientID {
			out = append(out, r)
		}
	}
	return out, nil
}

// OIDCCode is an authorisation code in flight: the person has been granted by
// a route, the application has not yet exchanged the code. Everything the
// exchange needs is captured here, because the browser is gone by then.
type OIDCCode struct {
	Hash     string
	ClientID string
	UserID   string
	TenantID string
	GroupID  string
	// SessionHash is the gateway session the person signed in with: what
	// ties the tokens to a sign-out.
	SessionHash string
	// RouteID is the route whose access rule granted the person, and whose
	// claims the tokens carry.
	RouteID     string
	RedirectURI string
	// Challenge is the PKCE S256 challenge.
	Challenge string
	Nonce     string
	Scope     string
	ExpiresAt int64
}

// SaveOIDCCode stores a freshly issued code. ExpiresAt left at zero is
// OIDCCodeLifetime from now.
func (s *Store) SaveOIDCCode(ctx context.Context, c OIDCCode) error {
	if c.ExpiresAt == 0 {
		c.ExpiresAt = time.Now().Add(OIDCCodeLifetime).Unix()
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO oidc_codes (code_hash, client_id, user_id, tenant_id, group_id, session_hash, route_id,
		   redirect_uri, challenge, nonce, scope, expires_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.Hash, c.ClientID, c.UserID, c.TenantID, c.GroupID, c.SessionHash, c.RouteID,
		c.RedirectURI, c.Challenge, c.Nonce, c.Scope, c.ExpiresAt)
	if err != nil {
		return fmt.Errorf("store: save oidc code: %w", err)
	}
	return nil
}

// TakeOIDCCode returns a code and DELETES it in the same statement, like
// TakeOAuthCode: good once, and "once" has to survive two requests racing.
func (s *Store) TakeOIDCCode(ctx context.Context, hash string) (OIDCCode, error) {
	var c OIDCCode
	err := s.db.queryRowWrite(ctx,
		`DELETE FROM oidc_codes WHERE code_hash = ?
		 RETURNING code_hash, client_id, user_id, tenant_id, group_id, session_hash, route_id,
		   redirect_uri, challenge, nonce, scope, expires_at`, hash).
		Scan(&c.Hash, &c.ClientID, &c.UserID, &c.TenantID, &c.GroupID, &c.SessionHash, &c.RouteID,
			&c.RedirectURI, &c.Challenge, &c.Nonce, &c.Scope, &c.ExpiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return c, fmt.Errorf("this authorisation code is unknown or already used: %w", ErrOIDCGrant)
	}
	if err != nil {
		return c, fmt.Errorf("store: take oidc code: %w", err)
	}
	if time.Now().Unix() >= c.ExpiresAt {
		return c, fmt.Errorf("this authorisation code has expired: %w", ErrOIDCGrant)
	}
	return c, nil
}

// OIDCRefresh is a refresh token an application holds.
type OIDCRefresh struct {
	Hash        string
	ClientID    string
	SessionHash string
	UserID      string
	TenantID    string
	GroupID     string
	Scope       string
	ExpiresAt   int64
}

// SaveOIDCRefresh records a refresh token. It must say when it expires: a
// refresh token that never does is a session nobody can end.
func (s *Store) SaveOIDCRefresh(ctx context.Context, r OIDCRefresh) error {
	if r.ExpiresAt <= 0 {
		return errors.New("store: an oidc refresh token needs an expiry")
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO oidc_refresh (token_hash, client_id, session_hash, user_id, tenant_id, group_id, scope, expires_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		r.Hash, r.ClientID, r.SessionHash, r.UserID, r.TenantID, r.GroupID, r.Scope, r.ExpiresAt)
	if err != nil {
		return fmt.Errorf("store: save oidc refresh token: %w", err)
	}
	return nil
}

// TakeOIDCRefresh spends a refresh token. Rotating, and deleted on use: the
// caller issues the next one, and a token presented twice means one of the two
// presenters stole it.
func (s *Store) TakeOIDCRefresh(ctx context.Context, hash string) (OIDCRefresh, error) {
	var r OIDCRefresh
	err := s.db.queryRowWrite(ctx,
		`DELETE FROM oidc_refresh WHERE token_hash = ?
		 RETURNING token_hash, client_id, session_hash, user_id, tenant_id, group_id, scope, expires_at`, hash).
		Scan(&r.Hash, &r.ClientID, &r.SessionHash, &r.UserID, &r.TenantID, &r.GroupID, &r.Scope, &r.ExpiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return r, fmt.Errorf("this refresh token is unknown or already used: %w", ErrOIDCGrant)
	}
	if err != nil {
		return r, fmt.Errorf("store: take oidc refresh token: %w", err)
	}
	if time.Now().Unix() >= r.ExpiresAt {
		return r, fmt.Errorf("this refresh token has expired: %w", ErrOIDCGrant)
	}
	return r, nil
}

// RevokeOIDCSession drops what a gateway session handed to applications - its
// codes in flight and its refresh tokens - so a sign-out at the gateway ends
// them too. The access tokens already out live until their short expiry.
func (s *Store) RevokeOIDCSession(ctx context.Context, sessionHash string) (int64, error) {
	if sessionHash == "" {
		return 0, nil
	}
	var total int64
	for _, q := range []string{
		`DELETE FROM oidc_codes WHERE session_hash = ?`,
		`DELETE FROM oidc_refresh WHERE session_hash = ?`,
	} {
		res, err := s.db.ExecContext(ctx, q, sessionHash)
		if err != nil {
			return total, fmt.Errorf("store: revoke oidc session: %w", err)
		}
		n, _ := res.RowsAffected()
		total += n
	}
	return total, nil
}

// PurgeOIDCLeftovers drops the codes and refresh tokens past their expiry:
// rows nobody can spend any more. Run by the periodic upkeep.
func (s *Store) PurgeOIDCLeftovers(ctx context.Context, now int64) (int64, error) {
	var total int64
	for _, q := range []string{
		`DELETE FROM oidc_codes WHERE expires_at < ?`,
		`DELETE FROM oidc_refresh WHERE expires_at < ?`,
	} {
		res, err := s.db.ExecContext(ctx, q, now)
		if err != nil {
			return total, fmt.Errorf("store: purge oidc leftovers: %w", err)
		}
		n, _ := res.RowsAffected()
		total += n
	}
	n, err := s.purgeOIDCSessions(ctx, now)
	return total + n, err
}
