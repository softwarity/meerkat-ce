package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/softwarity/meerkat/internal/vault"
)

// External authentication (AUTH-19): the authorities a person may sign in
// with, besides the local password. One row per authority, one row per link
// between a local account and what that authority calls the person.

// Provider kinds. OIDC covers every OAuth2 authority worth the name (the
// discovery document and the ID token are what make the identity verifiable);
// plain OAuth2 without OIDC is a per-vendor affair and is not a kind of its own.
const (
	// ProviderLocal is the accounts held HERE, answering the sign-in form with
	// the password Meerkat itself stores (AUTH-24). It is an authority like the
	// others so that one list answers "by which door does one come in", and
	// closing that door is the same gesture as closing any other. It has no
	// configuration: there is no third party to reach.
	//
	// It never applies to the ADMIN plane. The console is what one repairs a
	// broken authority with, so it always keeps its password sign-in.
	ProviderLocal = "local"
	ProviderOIDC  = "oidc"
	ProviderLDAP  = "ldap"
	ProviderSAML  = "saml"
	// GitHub is its OWN kind, not a generic "oauth2" one. OAuth2 alone says how
	// to get a token, never who the person is, so every vendor invents its own
	// identity endpoint and its own field names. A generic form would ask an
	// admin to fill in three URLs and a field mapping they should never have to
	// know: the vendor is the setting, and the rest is ours to hold.
	ProviderGitHub = "github"
)

// Tri-state policies: "" inherits the application setting.
const (
	PolicyInherit = ""
	PolicyYes     = "yes"
	PolicyNo      = "no"
)

// AuthProvider is one configured authority.
type AuthProvider struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
	Order   int    `json:"order"`
	// Config is kind-specific (see internal/idp). It may hold ${name} vault
	// references: they are resolved when the provider is USED, never stored
	// expanded.
	Config map[string]any `json:"config"`
	// MFAExempt spares the people arriving through this authority Meerkat's
	// own second factor: the authority is trusted to have asked for one. Not
	// exempt, Meerkat's rules apply as they do behind a password (the
	// account's own answer, then the gateway's). A new authority starts
	// exempt (the admin API's default): most of them already ask.
	MFAExempt bool `json:"mfaExempt"`
	// Passkeys overrides the application policy for people arriving through
	// this authority ("" inherits).
	Passkeys string `json:"passkeys"`
	// AutoCreate lets a first arrival create a PENDING account. Every authority
	// answers the same question, the LOCAL one included - there the arrival is
	// the sign-up form rather than a first sign-in.
	//
	// Tri-state, like the policies beside it: "" follows the application-wide
	// default, "yes" and "no" decide for this door whatever that default says.
	// An authority one trusts may keep its own answer while the default is
	// closed, and an authority one does not may stay shut while it is open.
	AutoCreate string `json:"autoCreate"`
	// Captcha is the home-grown anti-robot check, and it concerns the LOCAL
	// authority alone: it guards a public FORM. An arrival through a directory
	// or an identity provider was already made to prove itself over there.
	Captcha   bool  `json:"captcha"`
	CreatedAt int64 `json:"createdAt"`
	UpdatedAt int64 `json:"updatedAt"`
	// Rev is the revision this row was READ at, carried back by a save so a
	// write built on a version somebody has replaced is refused. Zero means "I
	// read no version" and still wins - see rev.go.
	Rev int64 `json:"rev,omitempty"`
}

// LocalProviderID is the fixed id of the local-accounts authority: exactly one
// exists, it is seeded at startup and it is never deleted - only turned off.
const LocalProviderID = "local"

// ReservedProviderIDs are the names an authority may not take, because the
// sign-in flow already serves a page at that address: an authority called
// "code" would sit behind /login/code, which is the mailed-code sign-in
// (AUTH-16), and Go's router prefers the literal - so the authority would
// simply never open, with nothing anywhere saying why.
var ReservedProviderIDs = []string{"code"}

// ProviderIDReserved reports whether id belongs to the flow rather than to an
// authority.
func ProviderIDReserved(id string) bool {
	for _, r := range ReservedProviderIDs {
		if id == r {
			return true
		}
	}
	return false
}

// ProviderKinds are the kinds we know how to drive. One list, read by the
// check and by the refusal that names what is allowed, so the two cannot
// disagree - they did, and the refusal left out github and local.
var ProviderKinds = []string{ProviderOIDC, ProviderGitHub, ProviderLDAP, ProviderSAML, ProviderLocal}

// ValidProviderKind reports whether kind is one we know how to drive.
func ValidProviderKind(kind string) bool {
	return slices.Contains(ProviderKinds, kind)
}

// LocalSignInEnabled reports whether the accounts held here may still answer
// the sign-in form on the DATA plane. A missing row (a database that predates
// the seed) reads as enabled: an installation that never touched the setting
// signs in exactly as before.
func (s *Store) LocalSignInEnabled(ctx context.Context) bool {
	p, err := s.GetAuthProvider(ctx, LocalProviderID)
	if err != nil {
		return true
	}
	return p.Enabled
}

// seedLocalProvider puts the local-accounts authority in the list, once. Only
// the ROW is seeded: an existing one keeps whatever state an admin gave it,
// including disabled.
func (s *Store) seedLocalProvider() error {
	ctx := context.Background()
	if _, err := s.GetAuthProvider(ctx, LocalProviderID); err == nil {
		return nil
	}
	return s.SaveAuthProvider(ctx, AuthProvider{
		ID:      LocalProviderID,
		Kind:    ProviderLocal,
		Name:    "Local accounts",
		Enabled: true,
		// The sign-up form follows the application-wide default, which ships
		// closed; the anti-robot check is on for when it opens - opening a
		// public form is a decision, guarding one is a default.
		AutoCreate: PolicyInherit,
		Captcha:    true,
		// First in the list: it is the door every installation starts with.
		Order: -1,
	})
}

// SelfRegistrationAllowed answers, for ONE authority, whether a first arrival
// may create an account: the authority's own answer when it has one, the
// application-wide default otherwise.
func (s *Store) SelfRegistrationAllowed(ctx context.Context, p AuthProvider) bool {
	switch p.AutoCreate {
	case PolicyYes:
		return true
	case PolicyNo:
		return false
	default:
		return s.GetRegistrationPolicy(ctx).Enabled
	}
}

// ValidPolicy reports whether p is one of the tri-state values.
func ValidPolicy(p string) bool {
	return p == PolicyInherit || p == PolicyYes || p == PolicyNo
}

// SaveAuthProvider inserts or updates one authority.
func (s *Store) SaveAuthProvider(ctx context.Context, p AuthProvider) error {
	// See rev.go: a write built on a version somebody has replaced is refused.
	if err := s.checkRev(ctx, "auth_providers", "authentication provider", p.ID, p.Rev); err != nil {
		return err
	}
	p.Name = strings.TrimSpace(p.Name)
	if p.ID == "" || p.Name == "" {
		return fmt.Errorf("store: an auth provider needs an id and a name")
	}
	if !ValidProviderKind(p.Kind) {
		return fmt.Errorf("store: auth provider %q: unknown kind %q (allowed: %s, %s, %s)",
			p.Name, p.Kind, ProviderOIDC, ProviderLDAP, ProviderSAML)
	}
	if !ValidPolicy(p.Passkeys) {
		return fmt.Errorf("store: auth provider %q: a policy must be empty (inherit), %q or %q",
			p.Name, PolicyYes, PolicyNo)
	}
	cfg, err := json.Marshal(p.Config)
	if err != nil {
		return fmt.Errorf("store: auth provider %q config: %w", p.Name, err)
	}
	now := time.Now().Unix()
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO auth_providers (id, kind, name, enabled, ord, config, mfa_exempt, passkeys, auto_create, captcha, created_at, updated_at, rev)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1)
		 ON CONFLICT(id) DO UPDATE SET
		   kind = excluded.kind, name = excluded.name, enabled = excluded.enabled,
		   ord = excluded.ord, config = excluded.config, mfa_exempt = excluded.mfa_exempt,
		   passkeys = excluded.passkeys, auto_create = excluded.auto_create,
		   captcha = excluded.captcha, updated_at = excluded.updated_at,
		   rev = auth_providers.rev + 1`,
		p.ID, p.Kind, p.Name, p.Enabled, p.Order, string(cfg),
		p.MFAExempt, p.Passkeys, p.AutoCreate, p.Captcha, now, now)
	if err != nil {
		return fmt.Errorf("store: save auth provider %q: %w", p.Name, err)
	}
	return nil
}

const providerCols = `id, kind, name, enabled, ord, config, mfa_exempt, passkeys, auto_create, captcha, created_at, updated_at, rev`

func scanProvider(sc scanner) (AuthProvider, error) {
	var p AuthProvider
	var cfg string
	if err := sc.Scan(&p.ID, &p.Kind, &p.Name, &p.Enabled, &p.Order, &cfg,
		&p.MFAExempt, &p.Passkeys, &p.AutoCreate, &p.Captcha, &p.CreatedAt, &p.UpdatedAt, &p.Rev); err != nil {
		return p, err
	}
	if cfg != "" {
		if err := json.Unmarshal([]byte(cfg), &p.Config); err != nil {
			return p, fmt.Errorf("store: auth provider %q: bad config: %w", p.ID, err)
		}
	}
	return p, nil
}

// ListAuthProviders returns every authority in display order. Configs come
// back as STORED, references unresolved: listing is not using.
func (s *Store) ListAuthProviders(ctx context.Context) ([]AuthProvider, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+providerCols+` FROM auth_providers ORDER BY ord, name`)
	if err != nil {
		return nil, fmt.Errorf("store: list auth providers: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []AuthProvider
	for rows.Next() {
		p, err := scanProvider(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// GetAuthProvider returns one authority, config as stored.
func (s *Store) GetAuthProvider(ctx context.Context, id string) (AuthProvider, error) {
	p, err := scanProvider(s.db.QueryRowContext(ctx,
		`SELECT `+providerCols+` FROM auth_providers WHERE id = ?`, id))
	if err != nil {
		return p, fmt.Errorf("store: auth provider %q: %w", id, err)
	}
	return p, nil
}

// ResolvedAuthProvider returns one authority ready to USE: its ${name}
// references expanded in the INFRA scope, in memory only. Infra, because that
// is the plane an authority belongs to: it is a third-party service reached by
// URL with credentials, configured by an infra admin, who creates their
// secrets there. Resolving against the app scope meant an admin could never
// find the entry they had just created. The unresolved
// names come back so a misconfiguration names itself instead of failing as a
// bad client secret.
func (s *Store) ResolvedAuthProvider(ctx context.Context, id string) (AuthProvider, []string, error) {
	p, err := s.GetAuthProvider(ctx, id)
	if err != nil {
		return p, nil, err
	}
	values, err := s.VaultValues(ctx, vault.ScopeInfra)
	if err != nil {
		return p, nil, err
	}
	expanded, missing := vault.ExpandAny(p.Config, func(n string) (string, bool) {
		v, ok := values[n]
		return v, ok
	})
	if m, ok := expanded.(map[string]any); ok {
		p.Config = m
	}
	return p, missing, nil
}

// DeleteAuthProvider removes an authority; its identity links go with it, so
// the accounts stay but stop being reachable through it.
func (s *Store) DeleteAuthProvider(ctx context.Context, id string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM auth_providers WHERE id = ?`, id)
	if err != nil {
		return false, fmt.Errorf("store: delete auth provider %q: %w", id, err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// ── identity links ───────────────────────────────────────────────────────────

// Identity links a local account to what one authority calls that person, plus
// what that authority last said about them.
type Identity struct {
	ProviderID string `json:"providerId"`
	ExternalID string `json:"externalId"`
	UserID     string `json:"userId"`
	// Groups is what the authority reported at the LAST sign-in: its own group
	// names, verbatim. Kept because an admin cannot map what they cannot see,
	// and because "which groups does upstream actually send" is the first
	// question every mapping raises.
	Groups     []string `json:"groups,omitempty"`
	CreatedAt  int64    `json:"createdAt"`
	LastSeenAt int64    `json:"lastSeenAt,omitempty"`
}

// LinkIdentity records that providerID's externalID is userID, and what the
// authority reported this time. Called on EVERY sign-in, not only the first:
// group membership changes upstream, and a snapshot from the day the account
// was created would describe someone who has since changed teams.
func (s *Store) LinkIdentity(ctx context.Context, providerID, externalID, userID string, groups []string) error {
	if providerID == "" || externalID == "" || userID == "" {
		return fmt.Errorf("store: an identity link needs a provider, an external id and a user")
	}
	raw, err := json.Marshal(groups)
	if err != nil {
		return fmt.Errorf("store: identity groups: %w", err)
	}
	if len(groups) == 0 {
		raw = nil // an authority that reports nothing stores nothing
	}
	now := time.Now().Unix()
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO user_identities (provider_id, external_id, user_id, groups, created_at, last_seen_at)
		 VALUES (?, ?, ?, ?, ?, ?)
		 ON CONFLICT(provider_id, external_id) DO UPDATE SET
		   user_id = excluded.user_id, groups = excluded.groups,
		   last_seen_at = excluded.last_seen_at`,
		providerID, externalID, userID, string(raw), now, now)
	if err != nil {
		return fmt.Errorf("store: link identity %s/%s: %w", providerID, externalID, err)
	}
	return nil
}

// UserByIdentity resolves an authority's external id to a local account.
// sql.ErrNoRows means this person has never signed in here.
func (s *Store) UserByIdentity(ctx context.Context, providerID, externalID string) (User, error) {
	u, err := scanUser(s.db.QueryRowContext(ctx,
		`SELECT `+userCols+` FROM users
		 WHERE id = (SELECT user_id FROM user_identities WHERE provider_id = ? AND external_id = ?)`,
		providerID, externalID))
	if err != nil {
		if err == sql.ErrNoRows {
			return User{}, err
		}
		return User{}, fmt.Errorf("store: user by identity %s/%s: %w", providerID, externalID, err)
	}
	return u, nil
}

// IdentitiesOfUser lists the authorities one account can sign in through -
// what the profile and the admin's user drawer show.
func (s *Store) IdentitiesOfUser(ctx context.Context, userID string) ([]Identity, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT provider_id, external_id, user_id, groups, created_at, last_seen_at
		 FROM user_identities WHERE user_id = ? ORDER BY created_at`, userID)
	if err != nil {
		return nil, fmt.Errorf("store: identities of %q: %w", userID, err)
	}
	defer func() { _ = rows.Close() }()
	var out []Identity
	for rows.Next() {
		var i Identity
		var groups string
		if err := rows.Scan(&i.ProviderID, &i.ExternalID, &i.UserID, &groups,
			&i.CreatedAt, &i.LastSeenAt); err != nil {
			return nil, fmt.Errorf("store: scan identity: %w", err)
		}
		if groups != "" {
			if err := json.Unmarshal([]byte(groups), &i.Groups); err != nil {
				return nil, fmt.Errorf("store: identity %s/%s groups: %w", i.ProviderID, i.ExternalID, err)
			}
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

// UnlinkIdentity drops one link (the admin revoking an authority for one
// person, or a user detaching an account from their profile).
func (s *Store) UnlinkIdentity(ctx context.Context, providerID, externalID string) (bool, error) {
	res, err := s.db.ExecContext(ctx,
		`DELETE FROM user_identities WHERE provider_id = ? AND external_id = ?`, providerID, externalID)
	if err != nil {
		return false, fmt.Errorf("store: unlink identity %s/%s: %w", providerID, externalID, err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// LinkedPerson is one account linked to an authority, as the authority last
// described it: what the console's test shows - "who came in through here,
// and with which groups".
type LinkedPerson struct {
	Identity
	Username string `json:"username"`
	Fullname string `json:"fullname,omitempty"`
}

// LinkedPeople counts, per authority id, the accounts linked to it: what its
// deletion would strand. Accounts, not identities - one person linked twice
// to the same authority is still one person. An authority nobody came in
// through is absent, which reads as zero.
func (s *Store) LinkedPeople(ctx context.Context) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT provider_id, COUNT(DISTINCT user_id) FROM user_identities GROUP BY provider_id`)
	if err != nil {
		return nil, fmt.Errorf("store: count linked accounts: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]int{}
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, fmt.Errorf("store: scan linked accounts: %w", err)
		}
		out[id] = n
	}
	return out, rows.Err()
}

// IdentitiesOfProvider lists the accounts linked to one authority, the most
// recently seen first, with the groups each reported at their last sign-in.
// limit bounds the list; an authority with thousands of people is shown its
// latest, which is what someone checking a mapping is looking at.
func (s *Store) IdentitiesOfProvider(ctx context.Context, providerID string, limit int) ([]LinkedPerson, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT i.provider_id, i.external_id, i.user_id, i.groups, i.created_at, i.last_seen_at,
		        COALESCE(u.username, ''), COALESCE(u.fullname, '')
		 FROM user_identities i LEFT JOIN users u ON u.id = i.user_id
		 WHERE i.provider_id = ? ORDER BY i.last_seen_at DESC, i.created_at DESC LIMIT ?`, providerID, limit)
	if err != nil {
		return nil, fmt.Errorf("store: identities of authority %q: %w", providerID, err)
	}
	defer func() { _ = rows.Close() }()
	var out []LinkedPerson
	for rows.Next() {
		var p LinkedPerson
		var groups string
		if err := rows.Scan(&p.ProviderID, &p.ExternalID, &p.UserID, &groups,
			&p.CreatedAt, &p.LastSeenAt, &p.Username, &p.Fullname); err != nil {
			return nil, fmt.Errorf("store: scan identity: %w", err)
		}
		if groups != "" {
			if err := json.Unmarshal([]byte(groups), &p.Groups); err != nil {
				return nil, fmt.Errorf("store: identity %s/%s groups: %w", p.ProviderID, p.ExternalID, err)
			}
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
