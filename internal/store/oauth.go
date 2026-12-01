package store

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// The OAuth half of the agent endpoint (MCP-07): what lets an agent connect
// WITHOUT anybody copying a secret.
//
// The shape is the one Jira and Linear present to a client: the agent asks the
// gateway who may authorise it, registers itself, sends its user to a consent
// page, and comes back with a token nobody typed. What the person approves on
// that page is the PERIMETER - which is why the perimeter did not disappear
// with the minting dialog, it moved to the moment somebody actually connects
// an agent.
//
// The access token that comes out is an ordinary control-plane token
// (api_tokens, with client_id set), so everything already built keeps working
// unchanged: the plane isolation, the perimeter, the audit naming the token,
// and revoking it from one place.

// OAuthClient is an agent that registered itself (RFC 7591). There is no
// secret: these are command-line and desktop programs, which cannot keep one.
// What stands in for it is PKCE plus a redirect back to the loopback address.
type OAuthClient struct {
	ID           string   `json:"clientId"`
	Name         string   `json:"clientName"`
	RedirectURIs []string `json:"redirectUris"`
	CreatedAt    int64    `json:"createdAt"`
}

// maxRedirectURIs bounds a registration. A client needs one or two; a hundred
// is somebody filling the table.
const maxRedirectURIs = 8

// SanitizeRedirectURI refuses what a public client may not come back on.
//
// Loopback (RFC 8252) and https, and nothing else: a redirect to another host
// is how an authorisation code leaves for somewhere its owner never intended.
// The PORT of a loopback address is deliberately not checked at registration -
// a CLI takes whatever port the operating system gives it - so the comparison
// at authorise time ignores it too.
func SanitizeRedirectURI(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" && u.Scheme != "" && u.Opaque == "" {
		return "", fmt.Errorf("redirect uri %q: not a url", raw)
	}
	host := u.Hostname()
	switch {
	case u.Scheme == "http" && (host == "127.0.0.1" || host == "::1" || host == "localhost"):
		return u.String(), nil
	case u.Scheme == "https":
		return u.String(), nil
	default:
		return "", fmt.Errorf(
			"redirect uri %q: only https and loopback http (127.0.0.1, ::1, localhost) are allowed", raw)
	}
}

// SameRedirect compares a redirect against a registered one, ignoring the port
// of a loopback address: a command-line client is handed a free port by the
// system every time it runs, and pinning it would break the second run.
func SameRedirect(registered, asked string) bool {
	if registered == asked {
		return true
	}
	a, errA := url.Parse(registered)
	b, errB := url.Parse(asked)
	if errA != nil || errB != nil || a.Scheme != "http" || b.Scheme != "http" {
		return false
	}
	if !isLoopback(a.Hostname()) || !isLoopback(b.Hostname()) {
		return false
	}
	return a.Hostname() == b.Hostname() && a.Path == b.Path
}

// PKCEMatches checks an S256 challenge against its verifier (RFC 7636). Shared
// by the two authorisation servers - the agents' and the applications' - as
// code, never as rows. "plain" is not a method here: it protects nothing.
func PKCEMatches(challenge, verifier string) bool {
	if challenge == "" || verifier == "" {
		return false
	}
	sum := sha256.Sum256([]byte(verifier))
	return subtle.ConstantTimeCompare([]byte(base64.RawURLEncoding.EncodeToString(sum[:])), []byte(challenge)) == 1
}

func isLoopback(host string) bool {
	return host == "127.0.0.1" || host == "::1" || host == "localhost"
}

// OAuthRefusal is a refusal the agent endpoints may say to the client as it is:
// what was wrong with the request, and what is allowed. Any other error from
// these functions is the database's, and the client is told nothing of it.
type OAuthRefusal string

func (e OAuthRefusal) Error() string { return string(e) }

// maxClientName bounds a registered name, in characters: it is shown on the
// consent page.
const maxClientName = 60

// SaveOAuthClient records a registration.
func (s *Store) SaveOAuthClient(ctx context.Context, c OAuthClient) error {
	if len(c.RedirectURIs) == 0 {
		return OAuthRefusal("a client registration needs at least one redirect uri")
	}
	if len(c.RedirectURIs) > maxRedirectURIs {
		return OAuthRefusal(fmt.Sprintf("a client registration is limited to %d redirect uris", maxRedirectURIs))
	}
	clean := make([]string, 0, len(c.RedirectURIs))
	for _, raw := range c.RedirectURIs {
		uri, err := SanitizeRedirectURI(raw)
		if err != nil {
			return OAuthRefusal(err.Error())
		}
		clean = append(clean, uri)
	}
	name := strings.TrimSpace(c.Name)
	if name == "" {
		name = "an agent"
	}
	// Cut by characters: cut by bytes, a name in Greek or Japanese ended in
	// half a character, which the page then showed as garbage.
	if runes := []rune(name); len(runes) > maxClientName {
		name = strings.TrimSpace(string(runes[:maxClientName]))
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO oauth_clients (id, name, redirect_uris, created_at) VALUES (?, ?, ?, ?)`,
		c.ID, name, strings.Join(clean, "\n"), time.Now().Unix())
	if err != nil {
		return fmt.Errorf("store: register oauth client: %w", err)
	}
	return nil
}

// ErrNoOAuthClient is what an unknown client_id answers.
var ErrNoOAuthClient = errors.New("store: unknown oauth client")

// GetOAuthClient returns a registration.
func (s *Store) GetOAuthClient(ctx context.Context, id string) (OAuthClient, error) {
	var c OAuthClient
	var uris string
	err := s.db.QueryRowContext(ctx,
		`SELECT id, name, redirect_uris, created_at FROM oauth_clients WHERE id = ?`, id).
		Scan(&c.ID, &c.Name, &uris, &c.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrNoOAuthClient
	}
	if err != nil {
		return c, fmt.Errorf("store: oauth client %q: %w", id, err)
	}
	c.RedirectURIs = strings.Split(uris, "\n")
	return c, nil
}

// OAuthCode is an authorisation code in flight: the person has approved, the
// agent has not yet exchanged it. Everything the exchange needs is captured
// here, because the browser that approved is gone by then.
type OAuthCode struct {
	Hash        string
	ClientID    string
	UserID      string
	RedirectURI string
	// Challenge is the PKCE S256 challenge. Mandatory: a public client has no
	// secret, and this is what stops a code stolen from a redirect being spent
	// by somebody else.
	Challenge string
	Scope     string // the perimeter approved: readonly | full
	Resource  string // the audience the token is for (RFC 8707)
	ExpiresAt int64
}

// codeLifetime is deliberately short: a code is spent within seconds of being
// issued, by a program that is already waiting for it.
const codeLifetime = 5 * time.Minute

// SaveOAuthCode stores a freshly approved code.
func (s *Store) SaveOAuthCode(ctx context.Context, c OAuthCode) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO oauth_codes (code_hash, client_id, user_id, redirect_uri, challenge, scope, domain, resource, expires_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.Hash, c.ClientID, c.UserID, c.RedirectURI, c.Challenge, c.Scope, "", c.Resource,
		time.Now().Add(codeLifetime).Unix())
	if err != nil {
		return fmt.Errorf("store: save oauth code: %w", err)
	}
	return nil
}

// TakeOAuthCode returns a code and DELETES it in the same breath: a code is
// good once, and "once" has to survive two clients racing for it.
func (s *Store) TakeOAuthCode(ctx context.Context, hash string) (OAuthCode, error) {
	var c OAuthCode
	err := s.db.queryRowWrite(ctx,
		`DELETE FROM oauth_codes WHERE code_hash = ?
		 RETURNING code_hash, client_id, user_id, redirect_uri, challenge, scope, resource, expires_at`, hash).
		Scan(&c.Hash, &c.ClientID, &c.UserID, &c.RedirectURI, &c.Challenge, &c.Scope, &c.Resource, &c.ExpiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return c, OAuthRefusal("this authorisation code is unknown or already used")
	}
	if err != nil {
		return c, fmt.Errorf("store: take oauth code: %w", err)
	}
	if time.Now().Unix() >= c.ExpiresAt {
		return c, OAuthRefusal("this authorisation code has expired")
	}
	return c, nil
}

// SaveRefreshToken records the refresh token paired with an access token.
func (s *Store) SaveRefreshToken(ctx context.Context, hash, tokenID string, expiresAt int64) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO oauth_refresh (token_hash, token_id, expires_at) VALUES (?, ?, ?)`,
		hash, tokenID, expiresAt)
	if err != nil {
		return fmt.Errorf("store: save refresh token: %w", err)
	}
	return nil
}

// RefreshReuseWindow is how long a spent refresh token is still accepted.
//
// Rotation spends a refresh token on use, and a token presented twice used to
// be refused outright, on the reading that one of the two presenters stole it.
// The common second presenter is the same client: an agent that sends two
// requests at once after its access token expired refreshes twice with the one
// token it holds, loses the race once, and reads invalid_grant as "sign in
// again" - which is what had people reconnecting their agent every morning.
// Within the window the second presentation is served like the first; past it,
// it is refused as before. Both answers carry a refresh token of their own, so
// whichever the client keeps goes on working.
const RefreshReuseWindow = 30 * time.Second

// TakeRefreshToken spends a refresh token, returning the access token it
// renews. Rotating: once spent it is accepted again only within grace of its
// first use (RefreshReuseWindow for a refresh, none for a revocation).
func (s *Store) TakeRefreshToken(ctx context.Context, hash string, grace time.Duration) (tokenID string, err error) {
	now := time.Now()
	var expiresAt, usedAt int64
	err = s.db.queryRowWrite(ctx,
		`UPDATE oauth_refresh SET used_at = ? WHERE token_hash = ? AND used_at = 0 RETURNING token_id, expires_at`,
		now.Unix(), hash).Scan(&tokenID, &expiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		err = s.db.QueryRowContext(ctx,
			`SELECT token_id, expires_at, used_at FROM oauth_refresh WHERE token_hash = ?`, hash).
			Scan(&tokenID, &expiresAt, &usedAt)
		if errors.Is(err, sql.ErrNoRows) {
			return "", OAuthRefusal("this refresh token is unknown or already used")
		}
		if err == nil && now.Sub(time.Unix(usedAt, 0)) > grace {
			return "", OAuthRefusal("this refresh token is unknown or already used")
		}
	}
	if err != nil {
		return "", fmt.Errorf("store: take refresh token: %w", err)
	}
	if now.Unix() >= expiresAt {
		return "", OAuthRefusal("this refresh token has expired")
	}
	return tokenID, nil
}

// PurgeOAuthLeftovers drops expired codes and refresh tokens. Called by the
// same ticker that purges the audit trail: rows nobody can use any more are
// rows nobody should have to think about.
func (s *Store) PurgeOAuthLeftovers(ctx context.Context) error {
	now := time.Now().Unix()
	if _, err := s.db.ExecContext(ctx, `DELETE FROM oauth_codes WHERE expires_at < ?`, now); err != nil {
		return fmt.Errorf("store: purge oauth codes: %w", err)
	}
	spent := time.Now().Add(-RefreshReuseWindow).Unix()
	if _, err := s.db.ExecContext(ctx, `DELETE FROM oauth_refresh WHERE expires_at < ? OR (used_at > 0 AND used_at < ?)`, now, spent); err != nil {
		return fmt.Errorf("store: purge refresh tokens: %w", err)
	}
	return nil
}

// RenewAPIToken replaces the secret of an existing token, keeping its identity
// (its name, its perimeter, the client it belongs to) and its place in the
// list. This is what a refresh does: the same connection, a new key.
func (s *Store) RenewAPIToken(ctx context.Context, id, tokenHash, prefix string, expiresAt int64) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE api_tokens SET token_hash = ?, prefix = ?, expires_at = ? WHERE id = ?`,
		tokenHash, prefix, expiresAt, id)
	if err != nil {
		return fmt.Errorf("store: renew api token: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return OAuthRefusal("this connection has been revoked")
	}
	return nil
}
