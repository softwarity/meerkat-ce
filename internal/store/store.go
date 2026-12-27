// Package store is Meerkat's storage. Two databases behind one set of
// queries: a single SQLite file, pure Go (no CGO), which is the
// zero-dependency default; and PostgreSQL, which is what several gateways
// serving one installation share (STORE-03). What differs between them is in
// dialect.go and db.go, and nowhere else.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	_ "modernc.org/sqlite" // registers the "sqlite" database/sql driver

	"github.com/softwarity/meerkat/internal/routing"
	"github.com/softwarity/meerkat/internal/vault"
)

// Store wraps the embedded database.
type Store struct {
	db *database
	// calls writes the audited calls of the data plane in the background, in
	// batches (endpointcalls.go). Started on the first call.
	calls callWriter
	// locks holds the per-process half of the cluster locks (locks.go): one
	// mutex per name, kept for the life of the store.
	locks sync.Map
	// vaultCipher seals the vault's secret entries at rest (VAULT-01). The
	// master key comes from MEERKAT_VAULT_KEY, or a 0600 key file in dataDir.
	vaultCipher *vault.Cipher
	// dataDir is kept so a snapshot can be written next to the database and
	// the console can name the real paths in its restore procedure (STORE-05).
	dataDir string
	// location names the PostgreSQL database this store runs on (lastcopy.go),
	// read from its URL: "" on the embedded one, and when the URL does not say.
	location string
	// sessionsMoved is told that somebody signed in, out, finished a sign-in
	// step or changed organisation (OnSessionsMoved). Nil until wired.
	sessionsMoved atomic.Pointer[func()]
	// issuedPair is where a certificate cert-manager issued (SSL-13) is read
	// on this node: the Secret as the watch last saw it. Nil until wired.
	issuedPair atomic.Pointer[func(secret string) (certPEM, keyPEM string, ok bool)]
	// ownAudit is where the events the store writes BY ITSELF go - nobody's
	// request behind them (OnOwnAudit). Nil until wired: then straight to
	// the table.
	ownAudit atomic.Pointer[func(context.Context, AuditEvent)]
	// rightsMoved is told that an account joined or left a tenant, or may
	// hold a role there it did not (OnRightsMoved). Nil until wired.
	rightsMoved atomic.Pointer[func(tenantID, userID string)]
	// oidcLogoutQueued is told that a logout token waits to be sent to an
	// application (oidclogout.go).
	oidcLogoutQueued atomic.Pointer[func()]
}

// OnOwnAudit names the funnel for the events the store raises on its own, a
// schedule starting or stopping to fail (SCHED-06): the control plane's, so
// such an event reaches the console's live channel and the other nodes like
// any administrator's write, instead of sitting in the table until somebody
// reloads the trail.
func (s *Store) OnOwnAudit(f func(context.Context, AuditEvent)) { s.ownAudit.Store(&f) }

// AuditOwn writes an event the gateway raises by itself, outside any
// administrator's request: a logout token sent to an application.
func (s *Store) AuditOwn(ctx context.Context, ev AuditEvent) { s.auditOwn(ctx, ev) }

func (s *Store) auditOwn(ctx context.Context, ev AuditEvent) {
	if f := s.ownAudit.Load(); f != nil {
		(*f)(ctx, ev)
		return
	}
	if err := s.AddAuditEvent(ctx, ev); err != nil {
		slog.Warn("store: an event was not written to the audit trail", "action", ev.Action, "err", err)
	}
}

// OnSessionsMoved names what to call when the set of open sessions changes:
// one created, one deleted, a pending step completed, an organisation chosen.
// The console's presence indicator listens through it (CONSOLE-07). Called
// after the write, outside any transaction; a slow listener slows the sign-in,
// so it must only signal.
func (s *Store) OnSessionsMoved(f func()) { s.sessionsMoved.Store(&f) }

// OnRightsMoved names who is told that an account joined or left a tenant,
// or was granted a role there - through a group of roles it was put in, or a
// group of roles of its given the role: the notifications give such an account what it may now receive. It
// is called after the write, on the writer's path: it must not block.
func (s *Store) OnRightsMoved(f func(tenantID, userID string)) { s.rightsMoved.Store(&f) }

func (s *Store) rightsChanged(tenantID string, userIDs ...string) {
	s.rightsMovedFor(tenantID, userIDs...)
	f := s.rightsMoved.Load()
	if f == nil {
		return
	}
	for _, u := range userIDs {
		(*f)(tenantID, u)
	}
}

// rightsMovedFor is rightsChanged for the applications: the sessions of these
// people under this tenant were described to them with rights that changed.
// Apart from the hook above, which only exists when somebody listens.
func (s *Store) rightsMovedFor(tenantID string, userIDs ...string) {
	for _, u := range userIDs {
		if tenantID == "" {
			s.queueOIDCLogouts(context.Background(), OIDCLogoutRights, true, `user_id = ?`, u)
			continue
		}
		s.queueOIDCLogouts(context.Background(), OIDCLogoutRights, true, `user_id = ? AND tenant_id = ?`, u, tenantID)
	}
}

func (s *Store) sessionsChanged() {
	if f := s.sessionsMoved.Load(); f != nil {
		(*f)()
	}
}

// Open opens (creating if needed) the embedded database inside dataDir and
// applies migrations.
//
// The embedded one is the default and the promise: a `docker run` with nothing
// else must keep working exactly as it does. OpenAt is the other door.
func Open(dataDir string) (*Store, error) {
	return OpenAt(dataDir, "")
}

// OpenAt opens the database a URL names, falling back to the embedded one when
// the URL is empty.
//
// An external database is what several gateways serving one installation need,
// and PostgreSQL is the one option - chosen for a reason that is not storage.
// It carries LISTEN/NOTIFY, which is how one instance tells the others to
// re-read what changed, and advisory locks, which is the one exclusion the
// product needs. No Redis, no message bus.
func OpenAt(dataDir, url string) (*Store, error) {
	return OpenChecked(dataDir, url, nil)
}

// MigrationCheck is asked before a database is moved to this build's schema,
// and an error leaves it as it was. from and to are the schema versions; st
// can be read, and only read: nothing has been migrated yet.
//
// It is what keeps a step nobody can take back from being taken by mistake. A
// migrated database no longer opens with an earlier build (checkNotNewer), so
// whatever made this build the wrong one to run has to be said before, not
// after.
type MigrationCheck func(ctx context.Context, from, to int, st *Store) error

// OpenChecked is OpenAt, with check asked before any migration. A fresh
// database, or one already at this build's schema, is not asked about.
func OpenChecked(dataDir, url string, check MigrationCheck) (*Store, error) {
	if strings.TrimSpace(url) != "" {
		return openPostgres(dataDir, url, check)
	}
	return openEmbedded(dataDir, check)
}

func openEmbedded(dataDir string, check MigrationCheck) (*Store, error) {
	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)",
		filepath.Join(dataDir, "meerkat.db"))
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("store: open: %w", err)
	}
	// SQLite serializes writers; a single connection avoids SQLITE_BUSY storms
	// while the skeleton has no connection-pool needs.
	db.SetMaxOpenConns(1)
	s := &Store{db: &database{DB: db, dialect: dialectSQLite}, dataDir: dataDir}
	if err := s.loadCipher(dataDir); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := s.migrate(check); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := s.sealAtRest(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// Close writes what the call writer still holds, then closes the database.
func (s *Store) Close() error {
	s.calls.stop()
	return s.db.Close()
}

// schemaVersion is bumped on every schema change; migrate upgrades any older
// database it opens (DEPLOY-06: upgrades without intervention).
// v3 identity (users widened, tenants, memberships, settings); v4 sessions
// carry the active tenant (TENANT-03); v5 the multi-step login flow (AUTH-05:
// sessions carry their pending step, users their must-change-password flag);
// v6 themes for the flow pages (THEME-04); v10 the second factor (MFA-01:
// users carry a TOTP secret + scratch codes); v11 the MFA policy lives on the
// user (mfa_required tri-state) + global - NOT per tenant, since the MFA step
// runs before tenant selection (AUTH-05), so a tenant override is unresolvable;
// v12 passkeys (AUTH-15): per-user WebAuthn credentials + a challenge store;
// v13 role descriptions (RBAC-01); v14 tenant descriptions; v15 business-access
// windows became per-day hour ranges (design phase: no data conversion -
// databases are recreated, the model and schema just move together);
// v16 route types API/UI + per-type options (ROUTE-02);
// v17 sign-in history (login_events: one row per completed login, pruned);
// v18 split administration (RBAC-05): infra_admin (routing plane, built-in
// pages) and app_admin (users, roles, identity settings) capabilities - root
// keeps implying both; tenant administration stays the membership type;
// v19 self-registration (AUTH-12): users carry email_verified +
// self_registered, one-shot email_tokens (confirmation, later resets);
// v20 the webauthn_challenges table became the GENERIC one-shot challenges
// store (WebAuthn ceremonies + the registration captcha);
// v21 exclusive group mode (RBAC-03): sessions carry the ACTIVE group chosen
// at login when the tenant's effective mode is SINGLE;
// v22 API tokens (AUTH-16): personal access tokens for the data-plane API,
// each capturing the tenant+group context it was created in;
// v23 tenants carry created_by (audit: who created the tenant); groups gain a
// human description (RBAC-02);
// v24 tenant ownership is DECOUPLED from membership (TENANT-02 revised) - the
// tenant carries owner_id (always set, the creator by default, transferable),
// so a tenant always has an owner even when created by root, and an owner need
// not be a member; the OWNER membership type is retired (types are ADMIN/USER);
// v25 the audit trail (audit_events): one row per administrative mutation, with
// the actor, the target, and the FIELD-LEVEL diff (before/after) - not "object
// modified" but "groupMode: MULTIPLE -> SINGLE";
// v26 API tokens carry a PLANE (data|admin): a data token authenticates on the
// data plane only, an admin (control-plane) token on the admin port only -
// each plane accepts its own scope, never the other's. Admin tokens are the
// foundation for headless management (CLI/MCP), minted by root.
// v48 accounts carry their colour scheme beside their language (THEME-05):
// both are preferences of the PERSON, so both are re-applied to the cookie at
// sign-in, on a browser that never knew them.
// v47 a route's OpenAPI spec may be DEPOSITED rather than declared upstream
// (SVC-06): route.api.spec names the source (upstream|file) and, for a file,
// the single segment the gateway serves it under; the bytes live in
// route_specs, out of the routes' api column.
// v33 issue reports (ISSUE-01/02): user-filed reports from the injected
// user-button panel - description, captured context (url, console, browser),
// an optional screenshot, statuses and team comments.
// schemaSQL is the WHOLE schema, always current: every column a build knows
// about is declared here, and an existing database catches up through
// addMissingColumns below.
//
// One spelling for both databases, which is what makes that possible - and it
// is why whole numbers are BIGINT and never INTEGER. On the embedded database
// the two are the same word; on PostgreSQL, INTEGER is 32 bits, and every
// timestamp in here is a Unix second. A session valid until 2100 already
// overflowed it, and the rest would have waited until 2038 to say so. The
// guard in schemaguard_test.go refuses the narrow spelling so the next column
// does not learn it by copying its neighbour.
const schemaSQL = `
CREATE TABLE IF NOT EXISTS routes (
  id            TEXT PRIMARY KEY,
  name          TEXT NOT NULL UNIQUE,
  ord           BIGINT NOT NULL DEFAULT 0,
  enabled       BOOLEAN NOT NULL DEFAULT TRUE,
  is_ui         BOOLEAN NOT NULL DEFAULT FALSE,
  -- The route's place in the tracing (v65, OBS-04). Two answers, because they
  -- are two questions: whether this route is reported on at all, and whether
  -- the journey starts in its pages rather than here. Scalars and not a JSON
  -- block: a switch somebody flips is not a configuration.
  --
  -- telemetry is NULLABLE on purpose: null is "not said", which reads as
  -- traced. A NOT NULL DEFAULT would have made a route that never mentioned
  -- the subject look like one that answered no.
  telemetry     BOOLEAN,
  telemetry_ui  BOOLEAN NOT NULL DEFAULT FALSE,
  -- The stream value of this route's audited calls (v105), when it is not
  -- the installation's template. '' is "the installation's".
  audit_stream  TEXT NOT NULL DEFAULT '',
  upstream      TEXT NOT NULL,
  predicates    TEXT NOT NULL DEFAULT '[]',
  filters       TEXT NOT NULL DEFAULT '[]',
  api           TEXT NOT NULL DEFAULT '{}',
  ui            TEXT NOT NULL DEFAULT '{}',
  identity      TEXT NOT NULL DEFAULT '{}',
  locales       TEXT NOT NULL DEFAULT '{}',
  -- How long this upstream may take (v54, ROUTE-07). '{}' is the
  -- installation's defaults, which is what every route ran with when the
  -- bounds were global.
  timeouts      TEXT NOT NULL DEFAULT '{}',
  -- When to stop calling an upstream that stopped answering (v55, ROUTE-09).
  breaker       TEXT NOT NULL DEFAULT '{}',
  -- What this route may CARRY, per caller (v58, ROUTE-08).
  --
  -- rate_limits and not limits: that name was ROUTE-04's size caps, retired
  -- into the gate bricks. addMissingColumns never drops anything, so the dead
  -- column is still there on every database old enough to have had it, with
  -- its old default of '{}' - and a name reused is a column read with the
  -- wrong shape, which is a gateway that will not start.
  rate_limits   TEXT NOT NULL DEFAULT '[]',
  -- The route's unified base security (RBAC-06): who may call it at all,
  -- which per-endpoint rules then override (RBAC-07).
  access        TEXT NOT NULL DEFAULT '{}',
  -- The revision this row is on, raised by every write. It is what a writer
  -- says it edited, so a save built on a version somebody else has replaced is
  -- refused instead of quietly winning: three writers on one route - a console
  -- screen opened five minutes ago, an agent, an API call - and the last one
  -- destroys what the other two decided, without anyone noticing.
  rev           BIGINT NOT NULL DEFAULT 0);

-- A spec deposited on a route (SVC-06). Kept out of the routes' api column on
-- purpose: that column is read in full by every ListRoutes - the console's
-- table, every reload of the router - and a spec is the one thing there big
-- enough to make listing names cost megabytes. The key is (route, genre) so a
-- second attachment would not need a table of its own. The file is stored AS
-- DEPOSITED; JSON is what leaves, converted on the way out.
CREATE TABLE IF NOT EXISTS route_specs (
  route_id TEXT NOT NULL REFERENCES routes(id) ON DELETE CASCADE,
  kind     TEXT NOT NULL DEFAULT 'openapi',
  content  TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (route_id, kind)
);

-- Files uploaded on a route (v79, ROUTE-22): what a route in the "files"
-- mode serves under its own path. Out of the routes table for the reason
-- route_specs is: every listing reads routes in full. The content is base64
-- in TEXT, the schema keeping to the three column types both dialects spell
-- alike.
CREATE TABLE IF NOT EXISTS route_files (
  route_id     TEXT NOT NULL REFERENCES routes(id) ON DELETE CASCADE,
  name         TEXT NOT NULL,
  content_type TEXT NOT NULL DEFAULT '',
  size         BIGINT NOT NULL DEFAULT 0,
  sha          TEXT NOT NULL DEFAULT '',
  content      TEXT NOT NULL DEFAULT '',
  updated_at   BIGINT NOT NULL DEFAULT 0,
  PRIMARY KEY (route_id, name)
);

CREATE TABLE IF NOT EXISTS users (
  id                   TEXT PRIMARY KEY,
  username             TEXT NOT NULL UNIQUE,
  password_hash        TEXT NOT NULL,
  root                 BOOLEAN NOT NULL DEFAULT FALSE,
  fullname             TEXT NOT NULL DEFAULT '',
  email                TEXT NOT NULL DEFAULT '',
  enabled              BOOLEAN NOT NULL DEFAULT TRUE,
  dev                  BOOLEAN NOT NULL DEFAULT FALSE,
  tenant_creator       BOOLEAN NOT NULL DEFAULT FALSE,
  -- Split administration (RBAC-05): the routing plane and the application's
  -- identity are separate concerns with separate admins. Tenant
  -- administration is NOT a flag here - it lives in memberships (TENANT-02).
  infra_admin          BOOLEAN NOT NULL DEFAULT FALSE,
  app_admin            BOOLEAN NOT NULL DEFAULT FALSE,
  locale               TEXT NOT NULL DEFAULT '',
  -- The colour scheme the person chose: "" (follow the system), light, dark.
  -- Beside the language for the same reason - both are read by the pages the
  -- gateway serves, and both follow the PERSON rather than the machine.
  scheme               TEXT NOT NULL DEFAULT '',
  timezone             TEXT NOT NULL DEFAULT '',
  -- The currency amounts are shown in for this person, ISO 4217 ("EUR"):
  -- empty is no choice. Offered only when Infra > Model turns it on.
  currency             TEXT NOT NULL DEFAULT '',
  created_at           BIGINT NOT NULL DEFAULT 0,
  updated_at           BIGINT NOT NULL DEFAULT 0,
  last_connection_at   BIGINT NOT NULL DEFAULT 0,
  must_change_password BOOLEAN NOT NULL DEFAULT FALSE,
  -- When the password was last set, for the expiry rule (AUTH-10). Checked at
  -- SIGN-IN, never by a clock: expiring at three in the morning would sign
  -- nobody out, it would only refuse the next login.
  password_changed_at  BIGINT NOT NULL DEFAULT 0,
  -- The password was ISSUED by an administrator (a creation, a reset), not
  -- chosen by its owner (CONSOLE-07): it works for a limited time, counted
  -- from password_changed_at. Forcing a change at next sign-in does NOT set
  -- it - that password is the owner's, and expiring it would lock them out.
  password_temporary   BOOLEAN NOT NULL DEFAULT FALSE,
  -- The second factor (MFA-01). totp_secret is the confirmed base32 TOTP
  -- secret ('' = not enrolled); totp_pending holds a secret mid-enrolment,
  -- before the first code confirms it; totp_scratch is a JSON array of the
  -- SHA-256 hashes of single-use backup codes. These never travel on the User
  -- struct - they are read and written only through the mfa.go methods.
  totp_secret          TEXT NOT NULL DEFAULT '',
  totp_pending         TEXT NOT NULL DEFAULT '',
  totp_scratch         TEXT NOT NULL DEFAULT '[]',
  -- The public id of the session that started totp_pending: a pending secret
  -- is shown to, and confirmed by, that session only. Without it a session
  -- that never proved the current factor could read a secret its owner left
  -- half-enrolled and point the factor at its own phone.
  totp_pending_by      TEXT NOT NULL DEFAULT '',
  -- The last TOTP time step (unix seconds / 30) a code was accepted for: a
  -- code at or below it is refused, so one seen over a shoulder or caught on
  -- the wire cannot be typed again within its window.
  totp_last_step       BIGINT NOT NULL DEFAULT 0,
  -- The per-user MFA policy (MFA-04): '' inherits the global setting,
  -- 'true'/'false' force the second factor for this user. Resolvable before
  -- tenant selection (unlike a per-tenant override).
  mfa_required         TEXT NOT NULL DEFAULT '',
  avatar               TEXT NOT NULL DEFAULT '',
  -- What this installation knows about a person that the product could not
  -- have guessed (see userfields.go): a JSON object, keyed by the field names
  -- the settings define. Empty on every account until an installation defines
  -- one, and pruned back to the definitions on every save.
  fields               TEXT NOT NULL DEFAULT '{}',
  -- The validity window (see uservalidity.go), unix seconds, 0 = unbounded on
  -- that side. Days rather than instants: an access valid until the 31st works
  -- all of the 31st.
  valid_from           BIGINT NOT NULL DEFAULT 0,
  valid_until          BIGINT NOT NULL DEFAULT 0,
  -- The account's own working hours (TENANT-04, Enterprise): a window that
  -- applies on top of its organisation's, wherever it signs in. Inherited
  -- means none of its own.
  business_access      TEXT NOT NULL DEFAULT '{"inherited":true}',
  -- Self-registration (AUTH-12). email_verified defaults to 1: admin-created
  -- accounts answer for their address; only the /register flow creates
  -- unverified ones (and confirms them by e-mail).
  email_verified       BOOLEAN NOT NULL DEFAULT TRUE,
  self_registered      BOOLEAN NOT NULL DEFAULT FALSE,
  -- The revision this row is on, raised by every write. See ErrStale: a save
  -- built on a version somebody has already replaced is refused rather than
  -- winning silently.
  rev BIGINT NOT NULL DEFAULT 0
);

-- v27 the vault (VAULT-01): named entries the configuration references by
-- ${name}. The value column holds clear text for a "value" entry, and the sealed
-- blob (base64 nonce||ciphertext, AES-256-GCM) for a "secret" one.
CREATE TABLE IF NOT EXISTS vault_entries (
  name        TEXT NOT NULL,
  kind        TEXT NOT NULL DEFAULT 'value',
  scope       TEXT NOT NULL DEFAULT 'infra',
  value       TEXT NOT NULL DEFAULT '',
  description TEXT NOT NULL DEFAULT '',
  tags        TEXT NOT NULL DEFAULT '[]',
  created_at  BIGINT NOT NULL DEFAULT 0,
  updated_at  BIGINT NOT NULL DEFAULT 0,
  -- A reminder date, in days, 0 = none (VAULT). It renders nothing obsolete:
  -- the gateway cannot know a token was rotated at its provider, so this only
  -- feeds the daily digest - never the resolution of a reference.
  expires_at  BIGINT NOT NULL DEFAULT 0,
  PRIMARY KEY (scope, name)
);

-- Retired password hashes, so a policy can refuse the last N (AUTH-10). Only
-- hashes, never passwords, and trimmed to the ceiling a policy may ask for:
-- rows nobody will ever compare against are secrets kept for no reason.
CREATE TABLE IF NOT EXISTS password_history (
  user_id       TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  password_hash TEXT NOT NULL,
  -- Milliseconds: it only orders the history, and a second tied two changes.
  changed_at    BIGINT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_password_history_user ON password_history(user_id, changed_at DESC);

CREATE TABLE IF NOT EXISTS sessions (
  token_hash TEXT PRIMARY KEY,
  user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  expires_at BIGINT NOT NULL,
  -- The active tenant chosen at login or on the select-tenant page
  -- (TENANT-03); '' = none chosen (no membership, or selection pending).
  tenant_id  TEXT NOT NULL DEFAULT '',
  -- The active group in SINGLE mode (RBAC-03); '' = none/cumulative.
  group_id   TEXT NOT NULL DEFAULT '',
  -- The login-flow step this session must complete before anything else
  -- (AUTH-05): 'update-password', 'totp'...; '' = flow complete.
  pending    TEXT NOT NULL DEFAULT '',
  -- The post-login destination, carried on the session instead of the URL.
  next       TEXT NOT NULL DEFAULT '',
  -- How the FIRST factor was answered (password, passkey, external). Carried
  -- so the sign-in history can name it once every step is done: the step that
  -- finishes the flow knows about the second factor, not about the first.
  method     TEXT NOT NULL DEFAULT '',
  -- The lifetime this session was issued with, in seconds: the deadline above
  -- slides, and pushing it needs the value the login resolved.
  ttl        BIGINT NOT NULL DEFAULT 0,
  plane      TEXT NOT NULL DEFAULT 'data',
  -- What a list of sessions shows (v69, AUTH-14): when it was opened, from
  -- which address, with which browser. Recorded at issue, never updated.
  created_at BIGINT NOT NULL DEFAULT 0,
  ip         TEXT NOT NULL DEFAULT '',
  agent      TEXT NOT NULL DEFAULT '',
  -- When the working hours this session was let in under close (TENANT-04),
  -- unix seconds, 0 = no window. The deadline above slides; it never slides
  -- past this, so a session opened at 17:55 ends at the window's 18:00.
  hours_until BIGINT NOT NULL DEFAULT 0,
  -- The paired device whose app opened this session (MOBILE-02), '' for a
  -- sign-in: removing the pairing ends its sessions, which would otherwise
  -- slide on for as long as the app is used.
  pairing_id TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS sessions_expires ON sessions(expires_at);

CREATE TABLE IF NOT EXISTS tenants (
  id              TEXT PRIMARY KEY,
  name            TEXT NOT NULL UNIQUE,
  description     TEXT NOT NULL DEFAULT '',
  enabled         BOOLEAN NOT NULL DEFAULT TRUE,
  business_access TEXT NOT NULL DEFAULT '{"inherited":true}',
  session_ttl     TEXT NOT NULL DEFAULT '',
  -- '' = inherit the gateway-wide group mode; MULTIPLE/SINGLE = forced here.
  group_mode      TEXT NOT NULL DEFAULT '',
  -- Who created the tenant (audit) - set once, never changed.
  created_by      TEXT NOT NULL DEFAULT '',
  -- The tenant's owner (TENANT-02): always set (the creator by default),
  -- transferable, and INDEPENDENT of membership - an owner need not be a
  -- member. This is why there is no OWNER membership type.
  owner_id        TEXT NOT NULL DEFAULT '',
  -- What this installation knows about an organisation that the product could
  -- not have guessed (MODEL-03, see userfields.go): the same JSON object as
  -- users.fields, keyed by the names the tenant_fields setting defines.
  fields          TEXT NOT NULL DEFAULT '{}',
  -- The fields the tenant's administrator defines for the tenant itself (a
  -- JSON list of definitions) and their values (userfields.go, "A tenant's
  -- own fields").
  own_fields      TEXT NOT NULL DEFAULT '[]',
  own_values      TEXT NOT NULL DEFAULT '{}',
  member_fields   TEXT NOT NULL DEFAULT '[]',
  -- Whoever is signed in under this tenant opens only the routes that name
  -- it (Access.Admits).
  restricted      BOOLEAN NOT NULL DEFAULT FALSE,
  created_at      BIGINT NOT NULL DEFAULT 0,
  updated_at      BIGINT NOT NULL DEFAULT 0,
  -- The revision this row is on, raised by every write. See ErrStale: a save
  -- built on a version somebody has already replaced is refused rather than
  -- winning silently.
  rev BIGINT NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS memberships (
  user_id         TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  tenant_id       TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  type            TEXT NOT NULL DEFAULT 'USER',
  -- Who placed this person here (v32): '' an administrator, 'rule' a group
  -- rule. A synchronisation only removes what it added itself.
  source          TEXT NOT NULL DEFAULT '',
  enabled         BOOLEAN NOT NULL DEFAULT TRUE,
  business_access TEXT NOT NULL DEFAULT '{"inherited":true}',
  session_ttl     TEXT NOT NULL DEFAULT '',
  fields          TEXT NOT NULL DEFAULT '{}',
  created_at      BIGINT NOT NULL DEFAULT 0,
  updated_at      BIGINT NOT NULL DEFAULT 0,
  PRIMARY KEY (user_id, tenant_id)
);
CREATE INDEX IF NOT EXISTS memberships_tenant ON memberships(tenant_id);

CREATE TABLE IF NOT EXISTS settings (
  key   TEXT PRIMARY KEY,
  value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS themes (
  id         TEXT PRIMARY KEY,
  name       TEXT NOT NULL UNIQUE,
  active     BOOLEAN NOT NULL DEFAULT FALSE,
  flat       BOOLEAN NOT NULL DEFAULT FALSE,
  dark       TEXT NOT NULL DEFAULT '{}',
  light      TEXT NOT NULL DEFAULT '{}',
  created_at BIGINT NOT NULL DEFAULT 0,
  updated_at BIGINT NOT NULL DEFAULT 0,
  -- The revision this row is on, raised by every write. See ErrStale: a save
  -- built on a version somebody has already replaced is refused rather than
  -- winning silently.
  rev BIGINT NOT NULL DEFAULT 0,
  -- The source colours (v76): a theme made the way Material Theme Builder
  -- makes one is these, a contrast level and its "color match" switch; dark
  -- and light are then generated from them. '{}' is a theme typed token by
  -- token before they existed, which keeps its tokens.
  colors      TEXT NOT NULL DEFAULT '{}',
  contrast    TEXT NOT NULL DEFAULT '',
  color_match BOOLEAN NOT NULL DEFAULT FALSE,
  -- The typefaces (v78): display, body and code, each a family the gateway
  -- ships or absent for the system's.
  fonts       TEXT NOT NULL DEFAULT '{}'
);

-- Locale overrides (v61): the strings an integrator corrected or added, on top
-- of the twenty catalogues the binary embeds. One row per language, holding
-- ONLY what differs - so an upgrade that fixes a translation is picked up
-- everywhere it was not overridden, and a reset is a DELETE.
CREATE TABLE IF NOT EXISTS locale_overrides (
  code       TEXT PRIMARY KEY,
  entries    TEXT NOT NULL DEFAULT '{}',
  updated_at BIGINT NOT NULL DEFAULT 0
);

-- RBAC (v8): a GLOBAL role catalogue (hierarchical), per-tenant groups bundling
-- roles, and per-tenant member↔group assignments.
--
-- A ROLE IS ITS NAME (v71). It carried a generated id beside a name that was
-- already UNIQUE, so the id identified nothing the name did not - and it cost
-- more than it looks: a configuration document read "parentId:
-- d040c48df431b1e7bd...", which nobody can follow, and two installations that
-- both have ROLE_ADMIN gave it two different ids, so comparing one customer's
-- configuration with another showed every role as removed and added again
-- (CFG-07 is the feature that made that impossible to ignore). The name is also
-- what everything else already uses: an access rule names roles by name, a JWT
-- carries names, upstream services read names.
--
-- THERE IS NO RENAME, so there is no ON UPDATE CASCADE either. The name leaves
-- this gateway: a JWT carries it to every service behind it, a customer's
-- configuration carries it in a git repository, their own code spells it out.
-- Meerkat can rewrite its own rules and nothing else, so a rename would look
-- complete and never be - and a cascade here would be the clause that made it
-- look safe. Changing a name is deleting the role and declaring the new one,
-- through the refusal that names every rule still pointing at it.
CREATE TABLE IF NOT EXISTS roles (
  name        TEXT PRIMARY KEY,
  description TEXT NOT NULL DEFAULT '',
  parent      TEXT REFERENCES roles(name) ON DELETE SET NULL,
  tags        TEXT NOT NULL DEFAULT '[]',
  system      BOOLEAN NOT NULL DEFAULT FALSE,
  created_at  BIGINT NOT NULL DEFAULT 0,
  updated_at  BIGINT NOT NULL DEFAULT 0,
  -- The revision this row is on, raised by every write. See ErrStale: a save
  -- built on a version somebody has already replaced is refused rather than
  -- winning silently.
  rev BIGINT NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS groups (
  id          TEXT PRIMARY KEY,
  tenant_id   TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  name        TEXT NOT NULL,
  -- A human description (RBAC-02), editable from the matrix's group menu and
  -- shown as the label the roles hang under.
  description TEXT NOT NULL DEFAULT '',
  -- The group's own working hours (TENANT-04, Enterprise), held only in an
  -- organisation in exclusive mode, where one group is chosen per session: a
  -- day shift, a night shift. Inherited means none of its own.
  business_access TEXT NOT NULL DEFAULT '{"inherited":true}',
  created_at BIGINT NOT NULL DEFAULT 0,
  updated_at BIGINT NOT NULL DEFAULT 0,
  -- The revision this row is on, raised by every write. See ErrStale: a save
  -- built on a version somebody has already replaced is refused rather than
  -- winning silently. Before the table constraint below: a column after one is
  -- a syntax error, which is how this was found.
  rev BIGINT NOT NULL DEFAULT 0,
  UNIQUE (tenant_id, name)
);
CREATE INDEX IF NOT EXISTS groups_tenant ON groups(tenant_id);

CREATE TABLE IF NOT EXISTS group_roles (
  group_id TEXT NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
  role     TEXT NOT NULL REFERENCES roles(name) ON DELETE CASCADE,
  PRIMARY KEY (group_id, role)
);

-- source (v32) says who put this row here: '' placed by an administrator,
-- 'rule' derived from a group rule. A synchronisation only ever adds or
-- removes its OWN rows, so it can never undo a hand-made decision.
CREATE TABLE IF NOT EXISTS member_groups (
  tenant_id TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  user_id   TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  group_id  TEXT NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
  source    TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (tenant_id, user_id, group_id)
);
CREATE INDEX IF NOT EXISTS member_groups_member ON member_groups(tenant_id, user_id);

-- Group rules (v32, RBAC-10): how what an authority SAYS becomes membership
-- and groups HERE. A rule is declared IN a tenant and can only grant what
-- belongs to that tenant, which is what keeps an authority (infra) from
-- deciding what anyone may do (application).
--
-- external is the authority's own group name, verbatim. EMPTY means "anyone
-- who signs in through this authority", which is how one gives an
-- organisation its own directory rather than one directory carrying per-org
-- groups. group_id NULL grants the membership alone, no group.
CREATE TABLE IF NOT EXISTS group_rules (
  id          TEXT PRIMARY KEY,
  tenant_id   TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  provider_id TEXT NOT NULL DEFAULT '',
  external    TEXT NOT NULL DEFAULT '',
  group_id    TEXT REFERENCES groups(id) ON DELETE CASCADE,
  created_at  BIGINT NOT NULL DEFAULT 0,
  UNIQUE (tenant_id, provider_id, external, group_id)
);
CREATE INDEX IF NOT EXISTS group_rules_tenant ON group_rules(tenant_id);

-- Trusted browsers (v10, MFA-03): after a successful second factor a user may
-- mark the browser as trusted, skipping the TOTP challenge until expiry. Only
-- the token HASH is stored; deleting a row revokes the trust immediately.
CREATE TABLE IF NOT EXISTS trusted_browsers (
  id         TEXT PRIMARY KEY,
  user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  token_hash TEXT NOT NULL UNIQUE,
  label      TEXT NOT NULL DEFAULT '',
  created_at BIGINT NOT NULL DEFAULT 0,
  expires_at BIGINT NOT NULL
);
CREATE INDEX IF NOT EXISTS trusted_browsers_user ON trusted_browsers(user_id);

-- Passkeys (v12, AUTH-15): per-user WebAuthn credentials. data is the JSON of
-- the go-webauthn Credential (opaque to the store); credential_id is the
-- base64url raw ID, used to look a credential up on login.
CREATE TABLE IF NOT EXISTS webauthn_credentials (
  id            TEXT PRIMARY KEY,
  user_id       TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  credential_id TEXT NOT NULL UNIQUE,
  data          TEXT NOT NULL,
  label         TEXT NOT NULL DEFAULT '',
  created_at    BIGINT NOT NULL DEFAULT 0,
  last_used_at  BIGINT NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS webauthn_credentials_user ON webauthn_credentials(user_id);

-- Generic short-lived one-shot challenges (v20): WebAuthn ceremony state
-- between begin and finish, and the registration captcha's expected code.
-- Consuming deletes the row - nothing here is ever replayable.
CREATE TABLE IF NOT EXISTS challenges (
  id         TEXT PRIMARY KEY,
  data       TEXT NOT NULL,
  expires_at BIGINT NOT NULL
);
DROP TABLE IF EXISTS webauthn_challenges;

-- Sign-in history (v17): one row per COMPLETED login; the profile lists them.
-- browser_hash is the hash of the durable MEERKAT_BROWSER token ("this
-- browser" badge); country comes from a CDN/LB geo header when present.
-- Pruned to a fixed depth per user on every insert.
-- A DEVELOPER's public SSH keys (v67, DEV-02): the credentials their plugged
-- services authenticate with (DEV-11), one per workstation - plug keeps a pair
-- per profile, so two machines are two keys. Self-service, /profile. A key
-- rather than a signed certificate, so that removing it takes effect at the
-- next connection instead of at an expiry date. The fingerprint is unique
-- across the installation: an accepted key must name ONE person.
CREATE TABLE IF NOT EXISTS dev_keys (
  id          TEXT PRIMARY KEY,
  user_id     TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  key_line    TEXT NOT NULL,
  fingerprint TEXT NOT NULL UNIQUE,
  created_at  BIGINT NOT NULL
);
CREATE INDEX IF NOT EXISTS dev_keys_user ON dev_keys(user_id);

-- One plug run as the developer tunnel saw it (DEV-13, DEV-14): what makes "who served
-- checkout on Tuesday" answerable, and the one row the replicas agree on. A run
-- spreads its connections over every replica, each of which reports its own
-- part; the trail says it once, on the row's first hold and its last release.
CREATE TABLE IF NOT EXISTS plug_sessions (
  id          TEXT PRIMARY KEY,
  who         TEXT NOT NULL DEFAULT '',
  key_fp      TEXT NOT NULL DEFAULT '',
  from_addr   TEXT NOT NULL DEFAULT '',
  version     TEXT NOT NULL DEFAULT '',
  since       BIGINT NOT NULL DEFAULT 0,
  ended_at    BIGINT NOT NULL DEFAULT 0,
  end_kind    TEXT NOT NULL DEFAULT '',
  reason      TEXT NOT NULL DEFAULT ''
);
-- Which replica holds part of a session now. The session ends with its last
-- hold; a replica that died holding one is found by its silence (devtunnel).
CREATE TABLE IF NOT EXISTS plug_session_holds (
  session_id TEXT NOT NULL REFERENCES plug_sessions(id) ON DELETE CASCADE,
  node       TEXT NOT NULL,
  held_at    BIGINT NOT NULL DEFAULT 0,
  PRIMARY KEY (session_id, node)
);

CREATE TABLE IF NOT EXISTS login_events (
  id           TEXT PRIMARY KEY,
  user_id      TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  method       TEXT NOT NULL,
  label        TEXT NOT NULL DEFAULT '',
  ip           TEXT NOT NULL DEFAULT '',
  country      TEXT NOT NULL DEFAULT '',
  browser_hash TEXT NOT NULL DEFAULT '',
  at           BIGINT NOT NULL,
  -- The TCP peer, when it is not the address above (v82, SEC-10): the proxy
  -- whose X-Forwarded-For named the client. Empty when the client was the peer.
  peer         TEXT NOT NULL DEFAULT '',
  -- The tenant the session entered (v112): set on the sign-in once it is
  -- resolved, and on a line of its own (method "tenant") for each switch.
  -- No foreign key: the line is the person's history before it is the
  -- tenant's, so deleting the tenant blanks it rather than erasing it.
  tenant_id    TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS login_events_user ON login_events(user_id, at);

-- One-shot e-mail tokens (v19, AUTH-12): address confirmation now, password
-- resets later (purpose). Only the HASH is stored; consuming deletes the row.
CREATE TABLE IF NOT EXISTS email_tokens (
  token_hash TEXT PRIMARY KEY,
  user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  purpose    TEXT NOT NULL,
  expires_at BIGINT NOT NULL,
  -- What the token carries besides its account (v68, AUTH-22): the NEW
  -- address of a change waiting for confirmation. Empty for the others.
  payload    TEXT NOT NULL DEFAULT ''
);

-- The other addresses of an account (v119, AUTH-26): what a person is also
-- known by at the authorities they sign in through, when that is not the
-- address their mail goes to. They only RECOGNISE: no mail is ever sent to
-- them. Stored lower-cased, and the key makes one address one account's.
CREATE TABLE IF NOT EXISTS user_emails (
  email      TEXT PRIMARY KEY,
  user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  created_at BIGINT NOT NULL,
  -- Whether the PERSON proved the address is theirs (v121): a code typed from
  -- that mailbox while signed in, or the account's proof on a first arrival
  -- through an authority. An administrator typing an address proves nothing.
  confirmed  BOOLEAN NOT NULL DEFAULT FALSE
);
CREATE INDEX IF NOT EXISTS user_emails_user ON user_emails(user_id);

-- The additions a person asked for and has not proved yet (v122, AUTH-26).
-- They hold NOTHING: the address stays free for whoever proves it first, and
-- two accounts may be waiting on the same one. They are only what the profile
-- shows as awaiting confirmation, and what a confirmation must still find.
CREATE TABLE IF NOT EXISTS user_email_asks (
  user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  email      TEXT NOT NULL,
  created_at BIGINT NOT NULL,
  PRIMARY KEY (user_id, email)
);

-- External authentication (v30, AUTH-19): one row per configured authority.
-- Config is kind-specific JSON and may hold ${name} vault references, so a
-- client secret or a bind password never sits here in clear.
CREATE TABLE IF NOT EXISTS auth_providers (
  id            TEXT PRIMARY KEY,
  kind          TEXT NOT NULL,                    -- oidc | ldap | saml
  name          TEXT NOT NULL,                    -- what the login page shows
  enabled       BOOLEAN NOT NULL DEFAULT FALSE,
  ord           BIGINT NOT NULL DEFAULT 0,
  config        TEXT NOT NULL DEFAULT '{}',
  -- An authority that already asks for its own second factor has no use for
  -- ours: exempt, Meerkat's is skipped after a sign-in through it (v113).
  mfa_exempt    BOOLEAN NOT NULL DEFAULT FALSE,
  -- Per-provider policy: '' inherits the application setting.
  passkeys      TEXT NOT NULL DEFAULT '',         -- '' | yes | no
  -- A first sign-in creates a PENDING local account (the self-registration
  -- path): the admin then places it in a tenant and grants roles. Off means
  -- only already-linked accounts may come in.
  -- Tri-state: '' follows the application default, 'yes'/'no' decide here.
  auto_create   TEXT NOT NULL DEFAULT '',
  -- The anti-robot check, LOCAL authority only: it guards a public form. An
  -- arrival through a directory or an identity provider already proved itself
  -- over there.
  captcha       BOOLEAN NOT NULL DEFAULT TRUE,
  created_at    BIGINT NOT NULL DEFAULT 0,
  updated_at    BIGINT NOT NULL DEFAULT 0,
  -- The revision this row is on, raised by every write. See ErrStale: a save
  -- built on a version somebody has already replaced is refused rather than
  -- winning silently.
  rev BIGINT NOT NULL DEFAULT 0
);

-- The link between a local account and what an authority calls that person.
-- Keyed by (provider, external id) because the authority's id is the only
-- stable handle: a username or an address can change upstream.
-- groups and last_seen_at are refreshed on EVERY sign-in (v31): what the
-- authority says about someone is a fact of the last sign-in, not of the day
-- the link was made, and an admin has to see the real group names before any
-- mapping can be configured against them.
CREATE TABLE IF NOT EXISTS user_identities (
  provider_id  TEXT NOT NULL REFERENCES auth_providers(id) ON DELETE CASCADE,
  external_id  TEXT NOT NULL,
  user_id      TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  groups       TEXT NOT NULL DEFAULT '',
  created_at   BIGINT NOT NULL DEFAULT 0,
  last_seen_at BIGINT NOT NULL DEFAULT 0,
  PRIMARY KEY (provider_id, external_id)
);
CREATE INDEX IF NOT EXISTS user_identities_user ON user_identities(user_id);

-- Personal API tokens (v22, AUTH-16): authenticate the owner on the data
-- plane's API routes. Each captures the tenant+group context of the session
-- it was minted in; only the token HASH is stored (shown once at creation).
-- Deleting the user cascades; disabling the user stops them (checked live).
CREATE TABLE IF NOT EXISTS api_tokens (
  id           TEXT PRIMARY KEY,
  user_id      TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  name         TEXT NOT NULL DEFAULT '',
  token_hash   TEXT NOT NULL UNIQUE,
  prefix       TEXT NOT NULL DEFAULT '',
  tenant_id    TEXT NOT NULL DEFAULT '',
  group_id     TEXT NOT NULL DEFAULT '',
  plane        TEXT NOT NULL DEFAULT 'data',
  -- The token's perimeter (v49, MCP-02): 'full' or 'readonly'. Checked on the
  -- control plane, which is where a token can rewrite a gateway.
  scope        TEXT NOT NULL DEFAULT 'full',
  -- The second axis of the perimeter (v50, MCP-02): '' the whole control
  -- plane, 'gateway' the routing plane, 'app' the application's identity. It
  -- MASKS the owner's capabilities, so a token is at most its owner.
  domain       TEXT NOT NULL DEFAULT '',
  -- Where the token may be used from (v50): comma-separated CIDR ranges,
  -- empty for anywhere. Judged on the TCP peer, never on a header.
  from_cidrs   TEXT NOT NULL DEFAULT '',
  -- The registered agent this token belongs to (v51, MCP-07), empty for one
  -- minted by hand. It is what turns the token list into a list of CONNECTED
  -- AGENTS, each revocable where it stands.
  client_id    TEXT NOT NULL DEFAULT '',
  enabled      BOOLEAN NOT NULL DEFAULT TRUE,
  created_at   BIGINT NOT NULL DEFAULT 0,
  expires_at   BIGINT NOT NULL DEFAULT 0,
  last_used_at BIGINT NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS api_tokens_user ON api_tokens(user_id);

-- The OAuth flow that connects an agent without anybody copying a secret
-- (v51, MCP-07). Three short-lived things and one registration: clients are
-- public (no secret - a CLI cannot keep one), codes live five minutes and are
-- spent once, refresh tokens rotate.
CREATE TABLE IF NOT EXISTS oauth_clients (
  id            TEXT PRIMARY KEY,
  name          TEXT NOT NULL DEFAULT '',
  redirect_uris TEXT NOT NULL DEFAULT '',
  created_at    BIGINT NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS oauth_codes (
  code_hash    TEXT PRIMARY KEY,
  client_id    TEXT NOT NULL DEFAULT '',
  user_id      TEXT NOT NULL DEFAULT '',
  redirect_uri TEXT NOT NULL DEFAULT '',
  challenge    TEXT NOT NULL DEFAULT '',
  scope        TEXT NOT NULL DEFAULT '',
  domain       TEXT NOT NULL DEFAULT '',
  resource     TEXT NOT NULL DEFAULT '',
  expires_at   BIGINT NOT NULL DEFAULT 0
);
-- The refresh token points at the api_tokens row it renews: the access token
-- IS an ordinary control-plane token, so the perimeter, the audit and the
-- revocation all work on it without a second machinery.
CREATE TABLE IF NOT EXISTS oauth_refresh (
  token_hash TEXT PRIMARY KEY,
  token_id   TEXT NOT NULL REFERENCES api_tokens(id) ON DELETE CASCADE,
  expires_at BIGINT NOT NULL DEFAULT 0,
  -- When it was first spent; 0 while it has not been. Kept RefreshReuseWindow
  -- after that, so a client that refreshed twice at once is not signed out.
  used_at    BIGINT NOT NULL DEFAULT 0
);

-- The applications this gateway signs people into as an OIDC provider (v85,
-- SAUTH-05). Apart from oauth_clients on purpose: those are agents reaching
-- the control plane, these are applications behind the data plane, and a
-- client of one kind must never be accepted by the other. Declared by an
-- administrator, so there is no registration and no consent: the secret is
-- kept as its sha256 only, shown once in clear when it is drawn.
CREATE TABLE IF NOT EXISTS oidc_clients (
  id            TEXT PRIMARY KEY,
  confidential  BOOLEAN NOT NULL DEFAULT TRUE,
  secret_hash   TEXT NOT NULL DEFAULT '',
  secret_prefix TEXT NOT NULL DEFAULT '',
  -- namespace/name/key of a Kubernetes Secret the secret is read from instead
  -- (v104): the application's deployment writes it, the hash is then empty.
  secret_ref    TEXT NOT NULL DEFAULT '',
  -- One per line, compared exactly at authorisation.
  redirect_uris TEXT NOT NULL DEFAULT '',
  audience      TEXT NOT NULL DEFAULT '',
  token_ttl     TEXT NOT NULL DEFAULT '',
  -- Where the application is told that a person's session ended (OpenID
  -- Connect Back-Channel Logout, v123). Empty: it is told nothing.
  backchannel_logout_uri TEXT NOT NULL DEFAULT '',
  -- A client read from a document the application publishes (v123): its
  -- address, which is then the client id, what was read there (JSON), when,
  -- and why the last reading failed.
  name             TEXT NOT NULL DEFAULT '',
  -- The application the client is: where its routes forward to (v123). A
  -- route on this upstream is a route of this client; one client an upstream.
  upstream         TEXT NOT NULL DEFAULT '',
  document_url     TEXT NOT NULL DEFAULT '',
  document         TEXT NOT NULL DEFAULT '',
  document_read_at BIGINT NOT NULL DEFAULT 0,
  document_error   TEXT NOT NULL DEFAULT '',
  created_at    BIGINT NOT NULL DEFAULT 0,
  updated_at    BIGINT NOT NULL DEFAULT 0
);
-- An authorisation code in flight: a minute to live, spent once. It carries
-- everything the exchange needs, because the browser that asked is gone by
-- then - the session it came from included, so a sign-out ends what it opened.
CREATE TABLE IF NOT EXISTS oidc_codes (
  code_hash    TEXT PRIMARY KEY,
  client_id    TEXT NOT NULL DEFAULT '',
  user_id      TEXT NOT NULL DEFAULT '',
  tenant_id    TEXT NOT NULL DEFAULT '',
  group_id     TEXT NOT NULL DEFAULT '',
  session_hash TEXT NOT NULL DEFAULT '',
  route_id     TEXT NOT NULL DEFAULT '',
  redirect_uri TEXT NOT NULL DEFAULT '',
  challenge    TEXT NOT NULL DEFAULT '',
  nonce        TEXT NOT NULL DEFAULT '',
  scope        TEXT NOT NULL DEFAULT '',
  expires_at   BIGINT NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_oidc_codes_client ON oidc_codes (client_id);
-- A refresh token of an application: rotating, taken on use and replaced.
CREATE TABLE IF NOT EXISTS oidc_refresh (
  token_hash   TEXT PRIMARY KEY,
  client_id    TEXT NOT NULL DEFAULT '',
  session_hash TEXT NOT NULL DEFAULT '',
  user_id      TEXT NOT NULL DEFAULT '',
  tenant_id    TEXT NOT NULL DEFAULT '',
  group_id     TEXT NOT NULL DEFAULT '',
  scope        TEXT NOT NULL DEFAULT '',
  expires_at   BIGINT NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_oidc_refresh_client ON oidc_refresh (client_id);
CREATE INDEX IF NOT EXISTS idx_oidc_refresh_session ON oidc_refresh (session_hash);
-- Which applications a session of the gateway reached (v123): one line per
-- session and client, written when a client is handed tokens and when a route
-- bound to one forwards the person. It is who is told when the session ends.
CREATE TABLE IF NOT EXISTS oidc_sessions (
  session_hash TEXT NOT NULL DEFAULT '',
  client_id    TEXT NOT NULL DEFAULT '',
  user_id      TEXT NOT NULL DEFAULT '',
  tenant_id    TEXT NOT NULL DEFAULT '',
  -- The tenant's name and the issuer, as the application's tokens said them:
  -- a logout token repeats both, and the tenant may be gone by then.
  tenant       TEXT NOT NULL DEFAULT '',
  issuer       TEXT NOT NULL DEFAULT '',
  sub          TEXT NOT NULL DEFAULT '',
  seen_at      BIGINT NOT NULL DEFAULT 0,
  PRIMARY KEY (session_hash, client_id)
);
CREATE INDEX IF NOT EXISTS idx_oidc_sessions_user ON oidc_sessions (user_id);
-- The logout tokens waiting to be sent (v123): queued where the session ends,
-- sent by one node, tried again a few times, then given up.
CREATE TABLE IF NOT EXISTS oidc_logouts (
  id         TEXT PRIMARY KEY,
  client_id  TEXT NOT NULL DEFAULT '',
  user_id    TEXT NOT NULL DEFAULT '',
  tenant_id  TEXT NOT NULL DEFAULT '',
  tenant     TEXT NOT NULL DEFAULT '',
  issuer     TEXT NOT NULL DEFAULT '',
  sub        TEXT NOT NULL DEFAULT '',
  sid        TEXT NOT NULL DEFAULT '',
  reason     TEXT NOT NULL DEFAULT '',
  attempts   BIGINT NOT NULL DEFAULT 0,
  next_at    BIGINT NOT NULL DEFAULT 0,
  created_at BIGINT NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_oidc_logouts_next ON oidc_logouts (next_at);

-- Audit trail (v25): one row per administrative mutation. actor_id/target_id
-- are NOT foreign keys - the trail must outlive a deleted actor or target
-- (knowing who did what matters most once they are gone). target_name is the
-- human label captured at write time; changes is the JSON field-level diff
-- (before/after); tenant_id scopes tenant-admin visibility ("" = global).
CREATE TABLE IF NOT EXISTS audit_events (
  id          TEXT PRIMARY KEY,
  at          BIGINT NOT NULL,
  actor_id    TEXT NOT NULL DEFAULT '',
  action      TEXT NOT NULL,
  target      TEXT NOT NULL DEFAULT '',
  target_id   TEXT NOT NULL DEFAULT '',
  target_name TEXT NOT NULL DEFAULT '',
  -- The NAME of the control-plane token that acted (v49, MCP-03), empty when a
  -- human did it from the console. "root" is who, "claude-desktop" is what.
  actor_token TEXT NOT NULL DEFAULT '',
  tenant_id   TEXT NOT NULL DEFAULT '',
  changes     TEXT NOT NULL DEFAULT '[]',
  detail      TEXT NOT NULL DEFAULT '',
  -- The address the gateway resolved, on an account's security events
  -- (v66, AUD-01): a sign-in, a refusal, a factor added. Empty on a change.
  ip          TEXT NOT NULL DEFAULT '',
  -- The TCP peer when it is not ip (v82, SEC-10): the proxy on whose word the
  -- address above was believed. A trail that showed only what a header said
  -- would be a trail the caller wrote.
  peer        TEXT NOT NULL DEFAULT '',
  -- What an audited call of the data plane carries (v74, AUD-04): the route,
  -- the operation, the status, the fields the operation names, its body. JSON,
  -- empty on every other event.
  data        TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS audit_events_at ON audit_events(at);
CREATE INDEX IF NOT EXISTS audit_events_target ON audit_events(target, at);
CREATE INDEX IF NOT EXISTS audit_events_tenant ON audit_events(tenant_id, at);
CREATE INDEX IF NOT EXISTS audit_events_actor ON audit_events(actor_id, at);

-- Issue reports (v33, ISSUE-01/02): one row per report filed from the injected
-- user-button panel. reporter_id is NOT a foreign key - the report must
-- outlive its author (reporter_name is captured at write time). tenant_id is
-- the reporter's CURRENT tenant ("" = none: visible to root/infra only). The
-- screenshot data URI lives in its own column and is only ever read on demand
-- (lists never carry it). console_log and comments are JSON arrays.
CREATE TABLE IF NOT EXISTS issues (
  id            TEXT PRIMARY KEY,
  created_at    BIGINT NOT NULL,
  updated_at    BIGINT NOT NULL,
  reporter_id   TEXT NOT NULL DEFAULT '',
  reporter_name TEXT NOT NULL DEFAULT '',
  tenant_id     TEXT NOT NULL DEFAULT '',
  status        TEXT NOT NULL DEFAULT 'open',
  description   TEXT NOT NULL,
  url           TEXT NOT NULL DEFAULT '',
  user_agent    TEXT NOT NULL DEFAULT '',
  viewport      TEXT NOT NULL DEFAULT '',
  screen        TEXT NOT NULL DEFAULT '',
  dpr           REAL NOT NULL DEFAULT 0,
  language      TEXT NOT NULL DEFAULT '',
  console_log   TEXT NOT NULL DEFAULT '[]',
  comments      TEXT NOT NULL DEFAULT '[]',
  screenshot    TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS issues_at ON issues(created_at);
CREATE INDEX IF NOT EXISTS issues_tenant ON issues(tenant_id, created_at);
CREATE INDEX IF NOT EXISTS issues_status ON issues(status, created_at);

-- Named configurations (CFG-01/02). The document is opaque here on purpose:
-- its shape belongs to internal/config, which imports this package - holding
-- the bytes rather than the structure is what keeps the dependency one-way.
--
-- The partial unique index is the "one active" rule, written where it cannot
-- be forgotten: two rows claiming to be the running configuration would make
-- every later question (what is running? what does a rollback go back to?)
-- unanswerable, and no amount of care in the handlers proves they never do.
CREATE TABLE IF NOT EXISTS configurations (
  id          TEXT PRIMARY KEY,
  name        TEXT NOT NULL UNIQUE,
  description TEXT NOT NULL DEFAULT '',
  document    TEXT NOT NULL DEFAULT '',
  -- The document's fingerprint, so "is what is running still this one?" is a
  -- comparison rather than a claim. Stored rather than computed on read: the
  -- list deliberately leaves the documents behind, and loading ten of them to
  -- hash them would undo exactly what that saves.
  digest      TEXT NOT NULL DEFAULT '',
  active      BOOLEAN NOT NULL DEFAULT FALSE,
  created_at  BIGINT NOT NULL DEFAULT 0,
  updated_at  BIGINT NOT NULL DEFAULT 0,
  -- Where this configuration came from, and goes back to (CFG-07), v70. The
  -- binding is REMEMBERED rather than asked for at every pull and push, and
  -- that is not a convenience: without it the question "has the repository
  -- moved since this row was read?" has no answer, and a push is one wrong
  -- choice in a dialog away from overwriting another customer's directory.
  remote_id   TEXT NOT NULL DEFAULT '',
  -- The revision the document was last read at or pushed to. It is what makes
  -- a commit a comparison instead of a clobber.
  remote_rev  TEXT NOT NULL DEFAULT '',
  remote_at   BIGINT NOT NULL DEFAULT 0
);
-- One active configuration at a time, enforced by the index rather than by a
-- transaction everyone has to remember.
CREATE UNIQUE INDEX IF NOT EXISTS configurations_active ON configurations(active) WHERE active = TRUE;

-- Named git locations (CFG-07), v70, Enterprise.
--
-- One row is one repository, one branch and one DIRECTORY inside it, which is
-- what lets several rows share a repository - one directory per customer
-- platform - and what makes a row name exactly one document: the layout inside
-- is config.Split's, meerkat.yaml with its assets/ beside it.
--
-- The token is a vault reference (${name}), never a value: this table is read
-- by the control plane and dumped in a snapshot, and a credential in clear
-- here would be a credential in clear in a file somebody mails to support.
-- The remote is NOT part of the configuration document and never travels in
-- one - a document that could repoint the gateway at another repository would
-- make activating a customer's configuration overwrite that customer's own
-- directory on the next push.
CREATE TABLE IF NOT EXISTS config_remotes (
  id           TEXT PRIMARY KEY,
  name         TEXT NOT NULL UNIQUE,
  url          TEXT NOT NULL DEFAULT '',
  branch       TEXT NOT NULL DEFAULT '',
  dir          TEXT NOT NULL DEFAULT '',
  token_ref    TEXT NOT NULL DEFAULT '',
  -- The HTTP basic username sent beside the token. Empty means the forge's
  -- default (confrepo.BasicUser): GitHub ignores it, GitLab wants "oauth2",
  -- Bitbucket refuses anything but "x-token-auth" - and all three answer a
  -- wrong one with the same "authentication failed" a wrong token gives.
  token_user   TEXT NOT NULL DEFAULT '',
  author_name  TEXT NOT NULL DEFAULT '',
  author_email TEXT NOT NULL DEFAULT '',
  created_at   BIGINT NOT NULL DEFAULT 0,
  updated_at   BIGINT NOT NULL DEFAULT 0,
  -- The forge picked when it was set up (confrepo.Providers): it decides the
  -- username beside the token for a self-hosted one no host gives away.
  provider     TEXT NOT NULL DEFAULT ''
);

-- Restore points (CFG-06): the gateway's own tape, written whenever a change
-- moves the configuration's fingerprint - never on purpose, never named.
--
-- A different object from a saved configuration, and keeping them apart is what
-- makes both simple: the shelf is intentional and named ("the Acme setup"), the
-- tape is automatic and timestamped ("what it looked like at 14:32"). One is
-- for switching, the other for going back.
--
-- The document is stored WITHOUT its pictures (see config.WithoutImages), which
-- is what makes a tape affordable: a few kilobytes a point instead of a
-- megabyte of base64 repeated two hundred times.
CREATE TABLE IF NOT EXISTS config_points (
  id         TEXT PRIMARY KEY,
  at         BIGINT NOT NULL,
  actor_id   TEXT NOT NULL DEFAULT '',
  label      TEXT NOT NULL DEFAULT '',
  digest     TEXT NOT NULL DEFAULT '',
  document   TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS config_points_at ON config_points(at);

-- TLS material (SSL-01), v43. One row per certificate, whichever of the four
-- doors it came through: imported, generated self-signed, or generated as a
-- signing request and adopted once an authority signed it. The material an
-- ACME authority fetches is NOT here - it lives in acme_cache, because
-- autocert owns its lifecycle and a second copy would be a second truth.
--
-- key_sealed is the private key under the vault's master key (VAULT-01). It is
-- the one field in this database that must never be readable from a stolen
-- file, and the one Archway left in clear beside its keystore.
--
-- csr_pem holds a request waiting for its answer: the row exists, serves
-- nothing, and shows in the console as pending - which is the state an offline
-- signing procedure spends its days in.
CREATE TABLE IF NOT EXISTS certificates (
  id           TEXT PRIMARY KEY,
  -- Where the material is served (v73). A certificate is made or imported
  -- once, into a pool, then placed on the console, the application, or both;
  -- neither is a certificate in reserve. Its names are its own, in dns_names
  -- and ip_addresses, read from the material rather than filed beside it.
  on_console   BOOLEAN NOT NULL DEFAULT FALSE,
  on_app       BOOLEAN NOT NULL DEFAULT FALSE,
  -- The internal plane (SSL-12): what the services behind the gateway call.
  on_internal  BOOLEAN NOT NULL DEFAULT FALSE,
  source       TEXT NOT NULL DEFAULT 'import',
  -- A certificate read from the file system (SSL-11): the two files a
  -- runtime mounted - a Kubernetes Secret, a Swarm secret, a compose volume.
  -- Only the paths are kept: the key never enters the database, and the files
  -- are read again when they change, which is how a renewal by the cluster is
  -- served. cert_pem keeps the last certificate read, for the screen and the
  -- expiry digest.
  cert_path    TEXT NOT NULL DEFAULT '',
  key_path     TEXT NOT NULL DEFAULT '',
  -- A certificate cert-manager issued on the gateway's request (SSL-13): the
  -- Certificate and its Secret, read through the API and watched. Like a file
  -- one, its key stays where it is - in the Secret, and in memory.
  secret_name  TEXT NOT NULL DEFAULT '',
  cert_pem     TEXT NOT NULL DEFAULT '',
  key_sealed   TEXT NOT NULL DEFAULT '',
  csr_pem      TEXT NOT NULL DEFAULT '',
  subject      TEXT NOT NULL DEFAULT '',
  issuer       TEXT NOT NULL DEFAULT '',
  serial       TEXT NOT NULL DEFAULT '',
  algo         TEXT NOT NULL DEFAULT '',
  key_type     TEXT NOT NULL DEFAULT '',
  dns_names    TEXT NOT NULL DEFAULT '[]',
  ip_addresses TEXT NOT NULL DEFAULT '[]',
  chain        BIGINT NOT NULL DEFAULT 0,
  self_signed  BOOLEAN NOT NULL DEFAULT FALSE,
  not_before   BIGINT NOT NULL DEFAULT 0,
  not_after    BIGINT NOT NULL DEFAULT 0,
  created_at   BIGINT NOT NULL DEFAULT 0,
  updated_at   BIGINT NOT NULL DEFAULT 0
);

-- The ACME account key and the certificates an authority issued (SSL-05).
-- This is autocert's own cache, kept in the store rather than on disk for one
-- reason: it MUST be shared. Two instances with two caches register twice and
-- request twice, and the second one meets the authority's rate limit on behalf
-- of the first. Sealed, because the account key signs on this gateway's behalf.
CREATE TABLE IF NOT EXISTS acme_cache (
  key        TEXT PRIMARY KEY,
  value      TEXT NOT NULL DEFAULT '',
  updated_at BIGINT NOT NULL DEFAULT 0
);

-- What each node has to re-read, and when it last moved (v52, STORE-03). One row
-- per topic, a counter that only goes up.
--
-- The NOTIFY that goes out with a write is a HINT, not the truth: it is lost
-- if nobody is listening at that instant, and a listening connection can drop
-- without saying so. This table is the truth - a node that reconnects, or
-- simply wakes up on its slow timer, compares the versions it acted on with
-- the ones in here and reloads what moved. That is also what makes a change
-- made straight in SQL, by a migration or by hand, eventually arrive.
-- Failed sign-in attempts, one row each (v53, AUTH-11). Shared, so a limit of
-- five is five for the installation rather than five per gateway, and a
-- restart no longer forgives whoever was being throttled.
--
-- Milliseconds rather than seconds: the window is read as "how many since a
-- moment", and two attempts inside the same second are two.
CREATE TABLE IF NOT EXISTS login_attempts (
  key TEXT NOT NULL,
  at  BIGINT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_login_attempts_key ON login_attempts (key, at);

CREATE TABLE IF NOT EXISTS change_marks (
  topic   TEXT PRIMARY KEY,
  version BIGINT NOT NULL DEFAULT 0,
  at      BIGINT NOT NULL DEFAULT 0
);

-- Scheduled calls (SCHED-01): what to call, when, and as whom.
--
-- The target is a ROUTE and a path, never a URL: a service that moves keeps
-- its schedules, and a schedule cannot name an address its roles could not
-- reach anyway. The call enters by the gateway's own front door, so every
-- rule a real caller meets applies to it.
--
-- roles is WHAT THE CALL CARRIES, and there is no account behind it: the call
-- is made as "meerkat" with these roles, so nobody has to keep a service
-- account's rights in step with the endpoints it calls. created_by records who
-- asked for the schedule, which is a different question and the audit's one.
CREATE TABLE IF NOT EXISTS schedules (
  id          TEXT PRIMARY KEY,
  name        TEXT NOT NULL DEFAULT '',
  -- The roles the CALL carries. A scheduled call is made as "meerkat" - there
  -- is no account behind it - and these are what the route's rule, the
  -- endpoint rules and the forwarded identity read.
  roles       TEXT NOT NULL DEFAULT '',
  created_by  TEXT NOT NULL DEFAULT '',
  tenant_id   TEXT NOT NULL DEFAULT '',
  route_id    TEXT NOT NULL,
  method      TEXT NOT NULL DEFAULT 'POST',
  path        TEXT NOT NULL DEFAULT '/',
  body        TEXT NOT NULL DEFAULT '',
  content_type TEXT NOT NULL DEFAULT '',
  -- Headers the call carries beyond the gateway's own. Values may be vault
  -- references, resolved at the moment of the call - so a service's own key
  -- lives in the vault and never in this row.
  headers     TEXT NOT NULL DEFAULT '',
  -- The service's own filing system: a JSON object of text values it chose,
  -- which Meerkat stores, returns and filters on without knowing what any of
  -- it means. How a service finds its own schedules again among thousands.
  metadata    TEXT NOT NULL DEFAULT '',
  -- WHEN, said one of three ways. every is an ISO duration between two runs, a
  -- CADENCE counted from the end of the last one; cron is a five-field
  -- expression, a CALENDAR - "every Monday at three" - which a duration cannot
  -- express and which does not drift; at is a single date. One of them, never
  -- two.
  every       TEXT NOT NULL DEFAULT '',
  cron        TEXT NOT NULL DEFAULT '',
  -- The third way: ONE date, RFC 3339 with its offset. The call goes out
  -- then, once, and the schedule is over - a delayed action, where the
  -- trigger is something that happened rather than a calendar.
  at          TEXT NOT NULL DEFAULT '',
  -- Where that calendar is read: three in the morning is a question about
  -- where. Empty is UTC, and it stays empty for a cadence.
  timezone    TEXT NOT NULL DEFAULT '',
  start_at    BIGINT NOT NULL DEFAULT 0,
  -- What to do when the previous run has not finished, and how late a missed
  -- run may still go out.
  overlap     TEXT NOT NULL DEFAULT 'skip',
  catch_up    BIGINT NOT NULL DEFAULT 0,
  timeout     TEXT NOT NULL DEFAULT '',
  paused      BOOLEAN NOT NULL DEFAULT FALSE,
  next_at     BIGINT NOT NULL DEFAULT 0,
  -- The CURRENT run, and the lease that makes a cluster safe: claimed_at is
  -- written when a node takes the run, when the service answers 202, and each
  -- time it reports. A run whose lease has lapsed is settled by whichever
  -- node sees it first - a node can die mid-call, and a row left 'running'
  -- for ever is a schedule that silently stops.
  run_id      TEXT NOT NULL DEFAULT '',
  run_started BIGINT NOT NULL DEFAULT 0,
  claimed_by  TEXT NOT NULL DEFAULT '',
  claimed_at  BIGINT NOT NULL DEFAULT 0,
  progress    BIGINT NOT NULL DEFAULT 0,
  -- Where the run in flight stands: 'calling' until the service answers,
  -- 'accepted' once it has taken the work (a 202, or a report since). It is
  -- what a lapsed lease is read against: a call nobody answered is sent
  -- again, a job the service took and went quiet on is lost.
  run_state   TEXT NOT NULL DEFAULT '',
  -- How many times this run has been SENT. More than one means a node
  -- stopped before the answer came; the cap is what keeps a call that brings
  -- a node down from bringing them all down in turn.
  attempts    BIGINT NOT NULL DEFAULT 0,
  -- Why this turn goes out, and what it continues: posed when the turn is
  -- armed, copied into the history when the run ends. See schedule_runs.
  run_cause   TEXT NOT NULL DEFAULT '',
  run_of      TEXT NOT NULL DEFAULT '',
  -- How many attempts the turn being armed has already had. A claim reads it
  -- and writes attempts = turn_try + 1, so "attempt 2 of 3" survives the run
  -- that ended - a retry is a new run, of the same turn.
  turn_try    BIGINT NOT NULL DEFAULT 0,
  -- How the last FINISHED run ended. Not touched while a run is in flight,
  -- so a screen can show both at once.
  last_state  TEXT NOT NULL DEFAULT '',
  last_detail TEXT NOT NULL DEFAULT '',
  last_at     BIGINT NOT NULL DEFAULT 0,
  created_at  BIGINT NOT NULL DEFAULT 0,
  updated_at  BIGINT NOT NULL DEFAULT 0,
  -- Since when the schedule's turns end badly (SCHED-06), 0 while they end
  -- well. Moved only by a turn that is SETTLED - not one about to be tried
  -- again - and each move is one line in the audit trail: failing, then
  -- recovered, rather than a line per turn.
  failing_since BIGINT NOT NULL DEFAULT 0,
  -- WHO wrote it on the internal plane, and how that was known (v90): a
  -- token's name, a ServiceAccount, the workload or container holding the
  -- caller's address, or nobody - and the address itself, which is all an
  -- unidentified caller leaves. Written at creation and kept.
  caller      TEXT NOT NULL DEFAULT '',
  caller_via  TEXT NOT NULL DEFAULT '',
  caller_addr TEXT NOT NULL DEFAULT '',
  -- What the schedule is for, in a sentence (v91): written by the service
  -- that asked for it, or by an operator when it said nothing. The name
  -- identifies, this explains.
  description TEXT NOT NULL DEFAULT '',
  -- What the service last said about the run in flight (v92): "7 233 / 9 882
  -- records". Its last progress report's own words, cleared when the run
  -- closes.
  run_detail  TEXT NOT NULL DEFAULT '',
  -- How long after a LOST run it is sent again (v92), as an ISO duration;
  -- empty sends nothing - the service took the work and went quiet, and
  -- only it knows whether picking it up again is safe.
  retry_lost  TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_schedules_due ON schedules (paused, next_at);

-- What each turn did (SCHED-03): one row per turn that ENDED, written when it
-- does, carrying which attempt ended it - a call cut short by a gateway that
-- stopped never ends, so it leaves no row of its own; the row that follows
-- says attempt 2.
--
-- The schedule itself keeps only the last result, because that is what a list
-- shows; this is where "since when is it failing", "did last night's close
-- run" and "which node made that call" are answered. A turn that never went
-- out is recorded too - dropped for being late is exactly what somebody comes
-- looking for, and exactly what they then want to replay.
--
-- cause and of_run are the CHAIN: a turn, a call sent again after a gateway
-- stopped, or a replay asked for by hand - and which run it continues. Read
-- together they say "this one is the second attempt of the turn owed at four".
CREATE TABLE IF NOT EXISTS schedule_runs (
  id          TEXT PRIMARY KEY,
  schedule_id TEXT NOT NULL,
  run_id      TEXT NOT NULL DEFAULT '',
  attempt     BIGINT NOT NULL DEFAULT 1,
  node        TEXT NOT NULL DEFAULT '',
  cause       TEXT NOT NULL DEFAULT '',
  of_run      TEXT NOT NULL DEFAULT '',
  started_at  BIGINT NOT NULL DEFAULT 0,
  ended_at    BIGINT NOT NULL DEFAULT 0,
  state       TEXT NOT NULL DEFAULT '',
  status      BIGINT NOT NULL DEFAULT 0,
  detail      TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_schedule_runs_of ON schedule_runs (schedule_id, ended_at);
CREATE INDEX IF NOT EXISTS idx_schedules_route ON schedules (route_id);
-- The notifications the services behind the gateway send their users
-- (NOTIF-05, v94). One row per notification, and one per recipient below:
-- the audience is worked out ONCE, on receipt, and frozen - a role resolved at
-- read time would show it to somebody who arrived the next day, and the trail
-- could no longer say who was told. Written by the Enterprise image only; the
-- community one carries the empty tables like it carries oidc_clients.
CREATE TABLE IF NOT EXISTS notifications (
  id           TEXT PRIMARY KEY,
  tenant_id    TEXT NOT NULL DEFAULT '',
  -- Who sent it, in the internal plane's own words (a token's name, a
  -- ServiceAccount, a workload) and how that was known. A sender withdraws its
  -- own notifications and nobody else's.
  sender       TEXT NOT NULL DEFAULT '',
  sender_via   TEXT NOT NULL DEFAULT '',
  -- The id its sender gave it (v102): required, a UUID of its choice, never
  -- made up by the gateway ('' only on what was stored before it was). One id
  -- per sender: published again under it, the first is answered. The
  -- copies of a message sent to every tenant share it. The row's own id
  -- above is the gateway's, for its pages and its console.
  ref          TEXT NOT NULL DEFAULT '',
  level        TEXT NOT NULL DEFAULT 'info',
  -- Plain text, as a JSON object by language ("" when one string was sent).
  title        TEXT NOT NULL DEFAULT '{}',
  body         TEXT NOT NULL DEFAULT '{}',
  -- Where the detail leads, already translated to its public address, and the
  -- route that serves it ("" for an external link).
  detail_url   TEXT NOT NULL DEFAULT '',
  detail_route TEXT NOT NULL DEFAULT '',
  -- The actions, a JSON list of {label, url, route}.
  actions      TEXT NOT NULL DEFAULT '',
  metadata     TEXT NOT NULL DEFAULT '',
  mail         BOOLEAN NOT NULL DEFAULT FALSE,
  recipients   BIGINT NOT NULL DEFAULT 0,
  created_at   BIGINT NOT NULL DEFAULT 0,
  expires_at   BIGINT NOT NULL DEFAULT 0,
  -- Set when its sender took it back: gone from every page at once, the rows
  -- kept until the purge so the trail can still say who had read it.
  withdrawn_at BIGINT NOT NULL DEFAULT 0,
  -- The copies of one message sent to every tenant share it (v96), empty for
  -- a message sent to one: a reader member of several tenants holds one item
  -- for them all, read and deleted at once.
  broadcast_id TEXT NOT NULL DEFAULT '',
  -- Whether its readers are asked to acknowledge it (v97): '' not asked,
  -- 'single' the first acknowledgement closes it for everybody, 'all' each
  -- reader acknowledges their own. on_ack is where the sender's service is
  -- called at each acknowledgement, a JSON {url, route}. ack_complete_at is
  -- when the request was closed (the first one, or the last reader), and
  -- ack_by who closed a 'single' one.
  ack             TEXT NOT NULL DEFAULT '',
  on_ack          TEXT NOT NULL DEFAULT '',
  ack_complete_at BIGINT NOT NULL DEFAULT 0,
  ack_by          TEXT NOT NULL DEFAULT '',
  -- How it ended (v98), with withdrawn_at as the instant: 'withdrawn' by its
  -- sender or an administrator, 'replaced' by a later one of its sender,
  -- named in replaced_by. '' with withdrawn_at set is a withdrawal written
  -- before. An ended one stays on its readers' pages, marked, out of the
  -- unread count, until it expires.
  ended_as    TEXT NOT NULL DEFAULT '',
  replaced_by TEXT NOT NULL DEFAULT '',
  -- An exercise (v99): a realistic message sent to practise, labelled
  -- EXERCISE wherever it shows. Its audience is worked out as any other's.
  exercise    BOOLEAN NOT NULL DEFAULT FALSE,
  -- When its mail outcome was written to the trail (v100): once, by the node
  -- that settled its last mail.
  mail_reported_at BIGINT NOT NULL DEFAULT 0,
  -- The audience its sender named (v101), kept: the roles and the accounts,
  -- JSON lists, neither meaning the whole tenant. An account that joins the
  -- tenant or is granted a role afterwards is given it then, when it is still
  -- live. audience_kept says these were recorded: what was stored before
  -- named nothing, and is never given to anybody afterwards.
  audience_roles TEXT NOT NULL DEFAULT '',
  audience_users TEXT NOT NULL DEFAULT '',
  audience_kept  BOOLEAN NOT NULL DEFAULT FALSE,
  -- Where it shows (v108, MOBILE-05): '' or 'web' on the pages, as before;
  -- 'mobile' pushed to the paired phones only; 'web,mobile' both. mobile_url
  -- and mobile_route are the phone's link, resolved like the detail (the
  -- detail's when the sender gave none). push_reported_at is when its push
  -- outcome was written to the trail, once.
  channels         TEXT NOT NULL DEFAULT '',
  mobile_url       TEXT NOT NULL DEFAULT '',
  mobile_route     TEXT NOT NULL DEFAULT '',
  push_reported_at BIGINT NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_notifications_expires ON notifications (expires_at);
CREATE TABLE IF NOT EXISTS notification_recipients (
  notification_id TEXT NOT NULL,
  user_id         TEXT NOT NULL,
  read_at         BIGINT NOT NULL DEFAULT 0,
  -- Closed by its reader: gone from their list, not from anybody else's,
  -- and theirs to reopen until it expires.
  hidden_at       BIGINT NOT NULL DEFAULT 0,
  -- Deleted by its reader for good (v107), which only 1.27.0 offered: such a
  -- row stays closed, and is never reopened. Nothing writes it any more;
  -- closing is the reader's one way to put a notification away.
  deleted_at      BIGINT NOT NULL DEFAULT 0,
  -- When this reader acknowledged it (v97), 0 while they have not.
  acked_at        BIGINT NOT NULL DEFAULT 0,
  -- This reader's mail, a durable queue (v100): '' when none is asked,
  -- 'pending' to send, 'sending' claimed by a node until mail_claimed_until,
  -- 'accepted' by the relay (the strongest outcome: never "delivered"),
  -- 'failed' with the relay's reply in mail_code and mail_error, 'unknown'
  -- when the connection went after the end of the data (never sent again on
  -- its own), 'cancelled' when the notification ended first, 'noaddress'
  -- when the reader has none. mail_next_at is when the next attempt is due,
  -- mail_deadline the last instant a temporary refusal is tried again, and
  -- mail_id the Message-ID every attempt carries.
  mail_state         TEXT NOT NULL DEFAULT '',
  mail_attempts      BIGINT NOT NULL DEFAULT 0,
  mail_next_at       BIGINT NOT NULL DEFAULT 0,
  mail_deadline      BIGINT NOT NULL DEFAULT 0,
  mail_code          BIGINT NOT NULL DEFAULT 0,
  mail_error         TEXT NOT NULL DEFAULT '',
  mail_id            TEXT NOT NULL DEFAULT '',
  mail_claimed_by    TEXT NOT NULL DEFAULT '',
  mail_claimed_until BIGINT NOT NULL DEFAULT 0,
  -- A digest (v101): the mails of the notifications an account was given at
  -- once, after a change of its rights, go as ONE mail. The row that sends
  -- it is 'pending', the others 'digest', all with the same mail_digest.
  mail_digest        TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (notification_id, user_id)
);
CREATE INDEX IF NOT EXISTS idx_notification_recipients_user ON notification_recipients (user_id);
-- A replacement or a withdrawal that named an id its sender has not
-- published yet (v98): the order of a sender's calls is not the order they
-- arrive in. When the id arrives, it is stored already ended, and nobody is
-- told. Kept as long as a notification would live, then purged.
CREATE TABLE IF NOT EXISTS notification_ends (
  sender      TEXT NOT NULL,
  ref         TEXT NOT NULL,
  ended_as    TEXT NOT NULL DEFAULT '',
  replaced_by TEXT NOT NULL DEFAULT '',
  at          BIGINT NOT NULL DEFAULT 0,
  expires_at  BIGINT NOT NULL DEFAULT 0,
  PRIMARY KEY (sender, ref)
);
-- The companion app's pairings (MOBILE-02, v108). A pairing token is what the
-- QR of the profile's Mobile app page carries: one use, two minutes, bound to
-- the account and its tenant; only its SHA-256 is kept. The same table keeps
-- the single-use addresses a paired device asks for (its web view's session,
-- its shortcut), and pairing_id names that device for them (v110; empty for a
-- QR's token). A pairing is one device of one account in one tenant: pending while
-- the person types the code the app shows, active once they did, and the
-- device proves itself after that by signing with its own key, whose public
-- half is here. The notification key is sealed under the master key. Written
-- by the Enterprise image only.
CREATE TABLE IF NOT EXISTS mobile_pairing_tokens (
  hash        TEXT PRIMARY KEY,
  user_id     TEXT NOT NULL,
  tenant_id   TEXT NOT NULL DEFAULT '',
  pairing_id  TEXT NOT NULL DEFAULT '',
  expires_at  BIGINT NOT NULL
);
CREATE TABLE IF NOT EXISTS mobile_pairings (
  id               TEXT PRIMARY KEY,
  user_id          TEXT NOT NULL,
  tenant_id        TEXT NOT NULL DEFAULT '',
  platform         TEXT NOT NULL DEFAULT '',
  format           TEXT NOT NULL DEFAULT '',
  name             TEXT NOT NULL DEFAULT '',
  model            TEXT NOT NULL DEFAULT '',
  public_key       TEXT NOT NULL,
  push_token       TEXT NOT NULL DEFAULT '',
  push_env         TEXT NOT NULL DEFAULT '',
  app_version      TEXT NOT NULL DEFAULT '',
  code_hash        TEXT NOT NULL DEFAULT '',
  failures         BIGINT NOT NULL DEFAULT 0,
  state            TEXT NOT NULL DEFAULT 'pending',
  notification_key TEXT NOT NULL DEFAULT '',
  created_at       BIGINT NOT NULL DEFAULT 0,
  expires_at       BIGINT NOT NULL DEFAULT 0,
  confirmed_at     BIGINT NOT NULL DEFAULT 0,
  seen_at          BIGINT NOT NULL DEFAULT 0,
  approval_key     TEXT NOT NULL DEFAULT '',
  group_id         TEXT NOT NULL DEFAULT '',
  -- The phone test address the device was paired through (v114, MOBILE-08),
  -- its host name, '' for the gateway's own address; and when that address
  -- closed, 0 while it is open. The pairing is kept, marked.
  test_host        TEXT NOT NULL DEFAULT '',
  test_closed_at   BIGINT NOT NULL DEFAULT 0,
  -- 1 when the app said it answers a sign-in through the push relay too
  -- (v115, MOBILE-06): it can approve even when the address it knows the
  -- gateway by stopped answering.
  relay_answers    BIGINT NOT NULL DEFAULT 0,
  -- What the pairing is for (v116): 'app', the companion app in a tenant
  -- (EE), or 'approval', a device of the ACCOUNT that only approves its
  -- sign-ins, paired through the relay, with no tenant and no address of the
  -- gateway (CE).
  kind             TEXT NOT NULL DEFAULT 'app'
);
CREATE INDEX IF NOT EXISTS idx_mobile_pairings_user ON mobile_pairings (user_id);
-- The signed requests of the paired devices already received: a request is
-- signed once and accepted once, so one captured on the way (a proxy's log, a
-- device's traffic) opens no second web session and calls no action twice. On
-- every node, hence a table. id is the SHA-256 of the pairing, what was signed
-- and the signature's r (an ECDSA signature has two valid forms, which share
-- r). Kept twice the clock skew a device is allowed, longer than its signed
-- time stays acceptable, then swept with the upkeep. Additive: no step.
CREATE TABLE IF NOT EXISTS mobile_requests (
  id      TEXT PRIMARY KEY,
  expires BIGINT NOT NULL
);
-- The sign-ins waiting for the paired phone (v109, MOBILE-06): one row per
-- attempt, the account's latest the only one 'pending' (a new attempt turns the
-- one before 'replaced'). session_id is the public id of the browser's pending
-- session, which alone may spend an 'approved' row ('used'). number is the two
-- digits the page shows and the phone asks for. 'denied' (Not me), 'wrong' (a
-- wrong number) and 'expired' close it too; the last of them count toward the
-- pause after three in a row. Rows past a day are swept by the upkeep.
CREATE TABLE IF NOT EXISTS login_approvals (
  id          TEXT PRIMARY KEY,
  user_id     TEXT NOT NULL,
  session_id  TEXT NOT NULL,
  number      TEXT NOT NULL,
  browser     TEXT NOT NULL DEFAULT '',
  ip          TEXT NOT NULL DEFAULT '',
  state       TEXT NOT NULL DEFAULT 'pending',
  pairing_id  TEXT NOT NULL DEFAULT '',
  created_at  BIGINT NOT NULL DEFAULT 0,
  expires_at  BIGINT NOT NULL DEFAULT 0,
  answered_at BIGINT NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_login_approvals_user ON login_approvals (user_id, created_at);
-- The pushes of the notifications to the paired phones (v108, MOBILE-04): a
-- durable queue like the mails, one row per device a notification goes to
-- ('show'), and one per device that showed it when it is taken back
-- ('withdraw', a silent push). 'pending' to send, 'sending' claimed by a node
-- until claimed_until, 'accepted' by the relay (Apple or Google took it, the
-- strongest outcome there is), 'gone' when the device forgot the app (its
-- push token is cleared), 'failed' with the relay's code, 'cancelled' when the
-- notification ended first. next_at is when the next attempt is due, deadline
-- the last instant a temporary refusal is tried again.
CREATE TABLE IF NOT EXISTS notification_pushes (
  notification_id TEXT NOT NULL,
  pairing_id      TEXT NOT NULL,
  kind            TEXT NOT NULL DEFAULT 'show',
  user_id         TEXT NOT NULL DEFAULT '',
  state           TEXT NOT NULL DEFAULT 'pending',
  attempts        BIGINT NOT NULL DEFAULT 0,
  next_at         BIGINT NOT NULL DEFAULT 0,
  deadline        BIGINT NOT NULL DEFAULT 0,
  code            TEXT NOT NULL DEFAULT '',
  claimed_by      TEXT NOT NULL DEFAULT '',
  claimed_until   BIGINT NOT NULL DEFAULT 0,
  created_at      BIGINT NOT NULL DEFAULT 0,
  PRIMARY KEY (notification_id, pairing_id, kind)
);
CREATE INDEX IF NOT EXISTS idx_notification_pushes_due ON notification_pushes (state, next_at);
-- The SAML assertions already spent (v75, AUTH-19): an assertion is a bearer
-- credential for its few minutes of validity, so the one this gateway has
-- accepted is refused a second time - on every node, hence a table and not a
-- map. Kept until it would have expired anyway, then swept with the upkeep.
CREATE TABLE IF NOT EXISTS saml_assertions (
  id      TEXT PRIMARY KEY,
  expires BIGINT NOT NULL
);
-- The authorities this gateway trusts when IT calls (SSL-09): an upstream in
-- HTTPS signed by a cluster's or a company's own CA. Public certificates only,
-- never a key - the certificates Meerkat PRESENTS are the pool above, and the
-- two are kept apart on purpose.
CREATE TABLE IF NOT EXISTS trusted_authorities (
  id         TEXT PRIMARY KEY,
  name       TEXT NOT NULL UNIQUE,
  pem        TEXT NOT NULL DEFAULT '',
  -- Where it was taken from, when the cluster published it (an issuer, a
  -- bundle, a mounted file): what keeps it from being offered again. Empty for
  -- a certificate imported by hand.
  source     TEXT NOT NULL DEFAULT '',
  created_at BIGINT NOT NULL DEFAULT 0,
  updated_at BIGINT NOT NULL DEFAULT 0
);`

// lateIndexesSQL are the indexes on columns added to an existing table, made
// once those columns exist (see migrate).
//
// The notifications' mail queue (v100): the node that sends looks for what is
// due.
// idx_notifications_sender is here and not in the DDL because v102 renames
// its column: PostgreSQL resolves an index's columns before IF NOT EXISTS
// looks at its name, so on a v101 database the DDL failed on "ref" before the
// step could rename dedup_key.
//
// The five after them follow the questions the store asks without one: a
// user's sessions (revocation, and the cascade when a user goes), a
// broadcast's notifications, a tenant's notifications newest first, whether a
// restore point already holds a configuration (by its digest), and a token's
// refresh tokens (the cascade when a token goes). Here rather than in the DDL
// because some of those columns came after their tables (broadcast_id, v96):
// on a database that predates one, it exists only once the additive pass ran.
const lateIndexesSQL = `CREATE INDEX IF NOT EXISTS idx_notification_recipients_mail
  ON notification_recipients (mail_state, mail_next_at);
CREATE INDEX IF NOT EXISTS idx_sessions_pairing ON sessions (pairing_id);
CREATE INDEX IF NOT EXISTS idx_notifications_sender ON notifications (sender, ref);
CREATE INDEX IF NOT EXISTS idx_sessions_user ON sessions (user_id);
CREATE INDEX IF NOT EXISTS idx_notifications_broadcast ON notifications (broadcast_id);
CREATE INDEX IF NOT EXISTS idx_notifications_tenant_created ON notifications (tenant_id, created_at);
CREATE INDEX IF NOT EXISTS idx_config_points_digest ON config_points (digest);
CREATE INDEX IF NOT EXISTS idx_oauth_refresh_token ON oauth_refresh (token_id);`

// postgresIndexesSQL are the indexes only PostgreSQL needs. The brute-force
// counter finds an account's addresses by a range of keys compared byte by
// byte (store.underPrefix), which PostgreSQL spells with the "C" collation -
// and an index answers a comparison only in its own collation. SQLite compares
// bytes already, and its idx_login_attempts_key serves the same range.
const postgresIndexesSQL = `CREATE INDEX IF NOT EXISTS idx_login_attempts_key_c
  ON login_attempts (key COLLATE "C", at);`

// schemaVersion is a VERSION, not a count of migrations.
//
// It reads like "seventy-one migrations" and it is the opposite: the ledger was
// empty until v71 (see migrations.go), because every change before the first
// release was folded into the DDL above and this number simply moved. v1.0.0,
// v1.0.1 and v1.0.2 all ship 69, with no step behind them.
//
// It cannot be renumbered down now that databases exist in the wild: a v1.0.2
// installation is stamped 69, and checkNotNewer refuses to open a database
// stamped higher than the build knows - so restarting the count at 1 would stop
// every existing installation from starting.
// 81 carries no step. A build of 2026-10-09 that never shipped stamped the
// databases it ran on with it (a switch that kept the JWKS on the application
// port, removed the same day); the number stays so those databases still open.
// 82 carries no step either: the peer columns of login_events and
// audit_events are additive, filled in by the additive pass.
// 83 seals the identity signing keys and the simulator's token key.
// 85 carries no step: the OIDC provider's tables (oidc_clients, oidc_codes,
// oidc_refresh) are new, created by the DDL above.
// 86 carries no step either: plug_sessions and plug_session_holds are new, and
// oauth_refresh.used_at is filled in by the additive pass.
// 87 carries no step: schedules.failing_since is filled in by the additive
// pass, at 0 - every schedule starts out well until a turn says otherwise.
// 88 carries no step: users.business_access (inherited: no window of its own)
// and sessions.hours_until (0: no window) are filled in by the additive pass.
// 89 carries no step: groups.business_access (inherited: no window of its
// own) is filled in by the additive pass.
// 90 decides who may call the internal plane on an upgrade: an installation
// holding a schedules token keeps the token mode (internal_access), one
// without gets None like a fresh one. schedules.caller, caller_via and
// caller_addr are filled in by the additive pass.
// 91 carries no step: schedules.description is filled in by the additive
// pass, empty - a schedule says what it is for when somebody writes it.
// 92 carries no step: schedules.run_detail and retry_lost are filled in by
// the additive pass, empty - nothing said, nothing sent again.
// 93 carries no step: tenants.fields is filled in by the additive pass, empty
// - an organisation carries nothing until somebody defines what it may.
// 94 carries no step: notifications and notification_recipients are new,
// created by the DDL above (NOTIF-05).
// 95 has a step: a user's zone left unchosen is empty, no longer UTC.
// 96 carries no step: notifications.broadcast_id is filled in by the additive
// pass, empty - what was sent before was sent to one tenant each time.
// 97 carries no step: notifications.ack, on_ack, ack_complete_at, ack_by and
// notification_recipients.acked_at are filled in by the additive pass, empty
// - nothing sent before asked to be acknowledged.
// 98 carries no step: notifications.ended_as and replaced_by are filled in by
// the additive pass, empty - a withdrawal written before reads as one - and
// notification_ends is new.
// 99 carries no step: notifications.exercise is filled in by the additive
// pass, false - nothing sent before was an exercise.
// 100 carries no step: the mail columns of notification_recipients and
// notifications.mail_reported_at are filled in by the additive pass, empty -
// what was mailed before went through the queue in memory, and is over.
// 101 carries no step: notifications.audience_roles, audience_users and
// audience_kept, and notification_recipients.mail_digest, are filled in by
// the additive pass, empty - what was sent before kept no audience, and is
// given to nobody after its publication.
// 102 has a step: a notification has one id for its sender, dedup_key
// becomes ref.
// 104 carries no step: oidc_clients.secret_ref is filled in by the additive
// pass, empty - every client declared before keeps its secret as a hash.
// 105 carries no step: routes.audit_stream is filled in by the additive
// pass, empty - every route follows the installation's stream.
// 106 carries no step: users.currency is filled in by the additive pass,
// empty - no account had chosen one.
// 107 carries no step: notification_recipients.deleted_at is filled in by
// the additive pass, 0 - what a reader had deleted until then was only
// closed, and stays theirs to reopen.
// 108 carries no step: mobile_pairing_tokens, mobile_pairings and
// notification_pushes are new, created by the DDL above (MOBILE-02, MOBILE-04),
// and notifications.channels, mobile_url, mobile_route and push_reported_at
// are filled in by the additive pass, empty - what was sent before went to
// the web only.
// 109 carries no step: login_approvals is new, created by the DDL above
// (MOBILE-06), and mobile_pairings.approval_key is filled in by the additive
// pass, empty - no device approved sign-ins before.
// 110 has a step: mobile_pairing_tokens.session_id becomes pairing_id, what it
// held for an opening or a shortcut address; a QR's token keeps none.
// 111 carries no step: mobile_pairings.group_id is filled in by the additive
// pass, empty - a device paired before acts in its account's lone group, and
// one with several lands on the group chooser, which records its choice.
// 112 carries no step: login_events.tenant_id is filled in by the additive
// pass, empty - a sign-in recorded before named no tenant, and stays in the
// account's whole history only.
// 113 has a step: an authority's second-factor policy is an exemption,
// auth_providers.mfa_required (empty, yes or no) becomes mfa_exempt (true where
// it said no).
// 114 carries no step: mobile_pairings.test_host and test_closed_at are filled
// in by the additive pass, empty - no device was paired through a phone test
// address before (MOBILE-08).
// 115 carries no step: mobile_pairings.relay_answers is filled in by the
// additive pass, 0 - no app said it answers through the relay before.
// 116 carries no step: mobile_pairings.kind is filled in by the additive
// pass, 'app' - every pairing before it was the companion app's.
// 117 carries no step: tenants.own_fields, own_values and member_fields, and
// memberships.fields, are filled in by the additive pass, empty - no tenant
// defined a field of its own before.
// 118 carries no step: tenants.restricted is filled in by the additive pass,
// false - no tenant was closed to the routes that do not name it before.
// 119 carries no step: user_emails is a new table - no account had a second
// address before (AUTH-26).
// 120 carries a step: the groups left behind by removed members are dropped.
// 121 carries no step: user_emails.confirmed is filled in by the additive
// pass, false - the addresses there were typed by an administrator, and
// nobody has proved them.
// 122 carries no step: user_email_asks is a new table - nothing was waiting
// before.
// 123 carries no step: oidc_sessions and oidc_logouts are new tables, and the
// columns added to oidc_clients are filled in by the additive pass, empty -
// no client was told of a sign-out or read from a document before. A client's
// upstream is then read from the routes that named it (AdoptOIDCUpstreams),
// after the additive pass, since the column is one it adds.
const schemaVersion = 123

func (s *Store) migrate(check MigrationCheck) error {
	v, err := s.db.schemaVersion()
	if err != nil {
		return err
	}
	// Before anything is written to it. A database a LATER build wrote is one
	// this one cannot maintain, and finding that out after the first INSERT is
	// finding it out too late.
	if err := checkNotNewer(v, schemaVersion); err != nil {
		return err
	}
	// A database that has never been opened: v is zero, and the DDL below is
	// already the end state. The ledger says how OLDER databases reach it, and
	// there is no older database here - running its steps would ask a fresh
	// schema to undo changes it never had.
	fresh := v == 0
	// The last moment the database is still the one the running build wrote.
	if check != nil && !fresh && v < schemaVersion {
		if err := check(context.Background(), v, schemaVersion, s); err != nil {
			return err
		}
	}
	if _, err := s.db.Exec(schemaSQL); err != nil {
		return fmt.Errorf("store: migrate: %w", err)
	}
	// THE ORDER IS: create what is new, RESHAPE what changed, then top up the
	// columns nobody reshaped.
	//
	// The ledger used to run last, and that made a reshape impossible to
	// express: v71 turned roles.id into roles.name and group_roles.role_id into
	// group_roles.role, so the additive pass - which only knows how to ADD a
	// column to the table it finds - tried to bolt a NOT NULL column onto the
	// old shape and failed before any step could run. A step that rebuilds a
	// table has to go first, by definition: nothing can usefully add columns to
	// a table that is about to be replaced.
	//
	// The counterpart, and the discipline it imposes: a step that needs a
	// column the additive pass would have added must add it itself. That is the
	// ordinary rule of a migration ledger - a step describes the schema AT ITS
	// OWN version and depends on nothing that runs after it.
	//
	// Skipped on a fresh database: its DDL above is already the end state, and
	// running the steps would ask it to undo changes it never had.
	if !fresh {
		if err := s.runMigrations(migrations, v); err != nil {
			return err
		}
	}
	// The columns a build added since this database was created: CREATE TABLE
	// IF NOT EXISTS is silent on an existing table, so they are added here.
	if err := s.addMissingColumns(); err != nil {
		return err
	}
	// The indexes on columns the additive pass may have just added: the DDL
	// above runs before it, on a table that does not have them yet.
	if _, err := s.db.Exec(lateIndexesSQL); err != nil {
		return fmt.Errorf("store: migrate: %w", err)
	}
	// A client is the application behind an upstream (v123): one a route
	// named, before, takes that route's. After the additive pass, which is
	// what adds the column.
	if err := s.AdoptOIDCUpstreams(context.Background()); err != nil {
		return fmt.Errorf("store: migrate: %w", err)
	}
	if s.db.dialect == dialectPostgres {
		if _, err := s.db.Exec(postgresIndexesSQL); err != nil {
			return fmt.Errorf("store: migrate: %w", err)
		}
	}
	// The design phase's leftovers (certificates without a host, v44; the
	// users' dev_cert and dev_key, v46 and v67) were cleaned here on every
	// start until the first release, whose baseline (69) cannot hold either
	// shape. Since v73 the certificates have no host column at all.
	if err := s.seedDefaultSettings(); err != nil {
		return err
	}
	if err := s.seedThemes(); err != nil {
		return err
	}
	if err := s.seedDefaultTenant(); err != nil {
		return err
	}
	if err := s.seedLocalProvider(); err != nil {
		return err
	}
	return s.db.setSchemaVersion(schemaVersion)
}

// The token planes (must match session.DataPlane/AdminPlane, same string
// values): a data token authenticates on the data plane, an admin
// (control-plane) token on the admin port, and the resolver only ever accepts
// a token on its own plane.
const (
	PlaneData  = "data"
	PlaneAdmin = "admin"
)

// Route is a routing rule: declarative predicates decide the match,
// declarative filters transform request and response, the upstream receives
// the traffic (routing.Spec is the single shape shared with exports, the
// admin API and the console).

// RouteAPI holds the API-route options: the OpenAPI spec this route exposes,
// and the endpoint-level security (RBAC-07) posed on that spec's operations,
// which secures an upstream that does not enforce access itself.
type RouteAPI struct {
	Spec     *RouteSpec        `json:"spec,omitempty"`
	Security *EndpointSecurity `json:"security,omitempty"`
	// Audit names the operations whose calls are audited (AUD-04). Kept apart
	// from Security on purpose: auditing observes, it never decides who
	// passes, so an audited operation can never become an access override by
	// accident.
	Audit []EndpointAudit `json:"audit,omitempty"`
	// RoleMap ties each role the APPLICATION declares in its spec (its own
	// name, e.g. ROLE_ADMIN) to the catalogue role that grants it here. Read by
	// the role expression's .Declared, which forwards a declared role, under
	// the application's name, to whoever holds the catalogue role. A declared
	// role absent from the map is never forwarded.
	RoleMap map[string]string `json:"roleMap,omitempty"`
}

// Access levels (RBAC-06), the BELONGING axis of an access rule. They are
// ordered, and each one is the previous plus one requirement:
//
//	""          delegated - the gateway poses no condition and lets the request
//	            through, session or not. There was a "public" level beside this
//	            one for a while; it did exactly the same thing, so it is gone.
//	            "Delegated" is the honest name: the upstream is ALWAYS free to
//	            apply its own rules on top, at every level below as well. What
//	            Meerkat gates, it gates in ADDITION to the service, never
//	            instead of it.
//	auth        a valid session. Says who it is, nothing more - a person whose
//	            account is confirmed but who belongs to no organisation yet
//	            (AUTH-12's waiting room) passes here, and that is deliberate:
//	            it is how one serves the page explaining how to ask for access.
//	tenant      a session with an ACTIVE organisation. This is what the waiting
//	            room does not pass, and what someone who belongs to several
//	            organisations must choose before passing.
//	tenants     the active organisation is one of AccessLevelTenants' names.
//
// The reason "tenant" exists at all: roles are granted by groups, groups belong
// to an organisation, so without one a caller has NO role - they used to reach
// a route gated on "authenticated" carrying an identity stripped of everything
// that decides anything.
const (
	AccessDelegated = ""
	AccessAuth      = "auth"
	AccessTenant    = "tenant"
	AccessTenants   = "tenants"
	// capabilities: the account holds one of the rule's Capabilities - what
	// the account IS (root, an administrator, a developer, the administrator
	// of the active tenant), not a role a tenant's groups give. The level an
	// administration screen asks for: a tenant administrator composes his
	// groups, ROLE_ADMIN included, and gives himself no capability. Posed on a
	// whole route only (see NoCapabilities).
	AccessCapable = "capabilities"
	// mapped: the caller holds, in the active tenant, one of the catalogue
	// roles the route's role mapping names (RouteAPI.RoleMap): somebody the
	// application knows a role for. The list is the mapping's, read each time
	// the route is: mapping one more role opens the route to its holders with
	// nothing to change here. No role mapped, nobody passes. Posed on a whole
	// route only (see NoCapabilities).
	AccessMapped = "mapped"
	// deny: nobody, except the users named on the rule. The closed end of the
	// scale, and what makes Users mean something - an exception needs a
	// condition to be an exception TO.
	AccessDeny = "deny"
)

// Access is a unified access rule (RBAC-06/07), used both as a route-wide
// default and as a per-endpoint override.
//
// TWO INDEPENDENT AXES, and they are ANDed:
//
//   - Level (+ Tenants when it is "tenants") says what belonging is required;
//   - Roles filters on what the caller HOLDS in the active organisation.
//
// They cross on purpose. The role catalogue is global while groups are
// per-organisation, so `roles: [admin]` alone means "an admin of ANY
// organisation" - a cross-org administration UI - while `tenants: [acme] +
// roles: [admin]` means "an admin OF ACME". Neither could be expressed before.
//
// Users is the exception, not a level: whoever is named passes whatever the
// level requires (a service account, a support login, a UI dedicated to one
// person). It is ORed with the rest.
//
// Capabilities (+ AdminTenants) belong to the "capabilities" level, and
// nowhere else; that level poses no role.
type Access struct {
	Level        string   `json:"level,omitempty"`
	Tenants      []string `json:"tenants,omitempty"`      // tenant ids, when Level is "tenants"
	Roles        []string `json:"roles,omitempty"`        // allowed effective role names
	Capabilities []string `json:"capabilities,omitempty"` // when Level is "capabilities" (CapabilityNames)
	// AdminTenants narrows the tenantAdmin capability to the administrators of
	// these tenants (ids); empty, the administrator of any tenant passes. The
	// tenant administered is always the ACTIVE one.
	AdminTenants []string `json:"adminTenants,omitempty"`
	Users        []string `json:"users,omitempty"` // always allowed, whatever the level
	// MappedRoles are the catalogue roles the route's role mapping names, set
	// when the route is read and never stored: what the "mapped" level reads.
	MappedRoles []string `json:"-"`
}

// Wanted are the roles a caller must hold one of: those the rule names, or at
// the "mapped" level those the route's role mapping names.
func (a Access) Wanted() []string {
	if a.Level == AccessMapped {
		return a.MappedRoles
	}
	return a.Roles
}

// The capabilities a route may ask for. Root passes wherever one is asked.
const (
	CapRoot        = "root"
	CapInfraAdmin  = "infraAdmin"
	CapAppAdmin    = "appAdmin"
	CapDev         = "dev"
	CapTenantAdmin = "tenantAdmin" // owner or ADMIN member of the active tenant
)

// CapabilityNames is the roster, named in every refusal.
var CapabilityNames = []string{CapRoot, CapInfraAdmin, CapAppAdmin, CapDev, CapTenantAdmin}

// UserCapabilities lists what an account holds among CapabilityNames,
// tenantAdmin aside: that one depends on the active tenant, not on the
// account. Root implies the two administrations, as everywhere else.
func UserCapabilities(u User) []string {
	var out []string
	if u.Root {
		out = append(out, CapRoot)
	}
	if u.Root || u.InfraAdmin {
		out = append(out, CapInfraAdmin)
	}
	if u.Root || u.AppAdmin {
		out = append(out, CapAppAdmin)
	}
	if u.Dev {
		out = append(out, CapDev)
	}
	return out
}

// NoCapabilities refuses capabilities where a rule may not pose them: they
// gate a whole route, not one operation and not the callers a limit counts.
func NoCapabilities(a Access) error {
	if a.Level == AccessCapable || a.Level == AccessMapped {
		return fmt.Errorf("the level %q is posed on the whole route, not here: use another level, or roles", a.Level)
	}
	return nil
}

// Caller is what a rule is evaluated against: the resolved session, or the
// zero value for an anonymous request.
type Caller struct {
	Authenticated bool
	Username      string
	TenantID      string   // the ACTIVE organisation, "" when none is chosen
	Roles         []string // effective role names IN that organisation
	// Capabilities are what the account holds among CapabilityNames, plus
	// tenantAdmin when it administers the ACTIVE tenant.
	Capabilities []string
	// Memberships are the organisations this caller could switch to. They do
	// not grant anything by themselves; they are what tells a refusal that is
	// final ("you are not in Acme") from one a tenant switch would fix.
	Memberships []string
	// Restricted says the ACTIVE organisation opens only the routes that
	// name it (Tenant.Restricted). Read by Shut, on a route's own rule only.
	Restricted bool
}

// Empty reports whether NO gateway rule is set (the request is then delegated
// to the upstream, not made public).
func (a Access) Empty() bool {
	// Named users are an EXCEPTION, and an exception needs a condition to be an
	// exception to. Delegated with no role asked poses no condition, so the
	// list has nothing to let anyone past and the rule conditions nothing -
	// which is what empty means. "Only these people" is deny plus the names.
	//
	// Counting such a rule as posed cost more than a mark in the console: the
	// route required a session to be SELECTED, so an anonymous caller was
	// passed over and served by whatever matched next - the catch-all, in
	// practice, silently and with nothing on screen to say so.
	return a.Level == AccessDelegated && len(a.Roles) == 0
}

// AccessLevels are the levels a rule may take, in the order a form offers
// them: from the one that poses no condition to the one that refuses everyone.
var AccessLevels = []string{AccessDelegated, AccessAuth, AccessMapped, AccessTenant, AccessTenants, AccessCapable, AccessDeny}

// SanitizeAccess drops what a rule cannot use, so the stored rule says exactly
// what the engine reads - and the screens showing it stop describing a
// restriction nobody applies.
//
// The one that bit: NAMED USERS on a rule that poses no condition. Users are
// an exception, and an exception needs something to be an exception TO (see
// Empty), so the engine ignores such a name entirely - while the routes table
// lit a badge saying "Users: alice" on a route delegated to its service. Worse
// than the wrong badge: raise the level later and that forgotten name comes
// silently back to life as a way in.
//
// Cleaning happens on SAVE rather than on read, because a value nobody can see
// and nobody can remove is the actual defect; a rule saved once is then true
// on disk, and an import or an agent cannot reintroduce one.
func SanitizeAccess(a *Access) error {
	a.Level = strings.ToLower(strings.TrimSpace(a.Level))
	if !slices.Contains(AccessLevels, a.Level) {
		return fmt.Errorf("access level %q: allowed are %s (or none, to delegate to the service)",
			a.Level, strings.Join(AccessLevels[1:], ", "))
	}
	a.Roles = nonEmpty(a.Roles)
	a.Users = nonEmpty(a.Users)
	a.Tenants = nonEmpty(a.Tenants)
	a.Capabilities = nonEmpty(a.Capabilities)
	a.AdminTenants = nonEmpty(a.AdminTenants)
	if a.Level == AccessCapable {
		if len(a.Capabilities) == 0 {
			return fmt.Errorf("access level %q names at least one capability: allowed are %s",
				AccessCapable, strings.Join(CapabilityNames, ", "))
		}
		for _, c := range a.Capabilities {
			if !slices.Contains(CapabilityNames, c) {
				return fmt.Errorf("capability %q: allowed are %s", c, strings.Join(CapabilityNames, ", "))
			}
		}
		// What the account is decides: a role filter beside it would be a
		// second rule nobody sees on the screen.
		a.Roles = nil
	} else {
		a.Capabilities = nil
	}
	// The role mapping is the list: a second one beside it would be a rule
	// that stays behind when the mapping moves.
	if a.Level == AccessMapped {
		a.Roles = nil
	}
	// The tenants narrow the tenant administrators, and nobody else.
	if !slices.Contains(a.Capabilities, CapTenantAdmin) {
		a.AdminTenants = nil
	}
	// A tenant list belongs to the level that reads it, and nowhere else.
	if a.Level != AccessTenants {
		a.Tenants = nil
	}
	if a.Empty() {
		a.Users = nil
	}
	return nil
}

// nonEmpty drops blank entries and keeps nil nil: a rule with an empty list
// and a rule with no list are the same rule, and they should serialize alike.
func nonEmpty(in []string) []string {
	var out []string
	for _, v := range in {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// Grants reports whether the gateway lets a caller through.
func (a Access) Grants(c Caller) bool {
	if a.Empty() {
		return true
	}
	// The exception is read FIRST: it is what a named user passes on, up to and
	// including a route closed to everyone else.
	if c.Authenticated && slices.Contains(a.Users, c.Username) {
		return true
	}
	if a.Level == AccessDeny {
		return false
	}
	if !c.Authenticated {
		return false
	}
	switch a.Level {
	case AccessTenant:
		if c.TenantID == "" {
			return false
		}
	case AccessTenants:
		if c.TenantID == "" || !slices.Contains(a.Tenants, c.TenantID) {
			return false
		}
	case AccessCapable:
		return a.capabilityGrants(c)
	case AccessMapped:
		// Roles are held in a tenant, so an empty one holds none; and a
		// mapping that names no role lets nobody through.
		return slices.ContainsFunc(a.MappedRoles, func(r string) bool { return slices.Contains(c.Roles, r) })
	}
	// Roles are the second axis: named, the caller must hold one of them IN the
	// active organisation (which is why an empty TenantID holds no role).
	if len(a.Roles) > 0 {
		for _, r := range a.Roles {
			if slices.Contains(c.Roles, r) {
				return true
			}
		}
		return false
	}
	return true
}

// Shut reports whether this rule, as the rule of a ROUTE, is closed to the
// caller because the organisation they are signed in under is restricted and
// the rule does not name it.
//
// A restricted organisation is closed by default: its people open the routes
// that say so, and no other, whatever role or capability they hold. Naming it
// is the tenants level listing it; a person the rule names is cited more
// precisely still, and passes. A rule that poses no condition is shut too:
// restricted means restricted, and a session meant to show one thing shows
// nothing else. That is a matter of what the session is offered, not of
// secrecy - the same person signed out walks through such a route like anyone.
//
// It is asked of the route's rule and of nothing below it: an operation's
// override, a rate limit's "applies to" and an injection's condition filter
// inside a route that is already open, and they keep reading Grants.
func (a Access) Shut(c Caller) bool {
	if !c.Restricted {
		return false
	}
	if c.Authenticated && slices.Contains(a.Users, c.Username) {
		return false
	}
	return a.Level != AccessTenants || !slices.Contains(a.Tenants, c.TenantID)
}

// Admits is the whole decision for a route: its rule grants the caller, and
// the caller's organisation is not shut out of it. Everything that asks "may
// this person open this route" asks this - the gate, the portal, a menu.
func (a Access) Admits(c Caller) bool {
	return !a.Shut(c) && a.Grants(c)
}

// capabilityGrants reports whether the caller holds one of the capabilities
// the rule asks for. Root passes wherever one is asked.
func (a Access) capabilityGrants(c Caller) bool {
	if len(a.Capabilities) == 0 {
		return false
	}
	if slices.Contains(c.Capabilities, CapRoot) {
		return true
	}
	for _, want := range a.Capabilities {
		if !slices.Contains(c.Capabilities, want) {
			continue
		}
		// The tenant administered is the ACTIVE one: no tenant, no
		// administrator of it.
		if want == CapTenantAdmin && (c.TenantID == "" ||
			len(a.AdminTenants) > 0 && !slices.Contains(a.AdminTenants, c.TenantID)) {
			continue
		}
		return true
	}
	return false
}

// Switchable reports whether a refusal would be lifted by choosing another
// organisation: the caller belongs to one the rule accepts but is active
// somewhere else. A UI route then offers the choice instead of a dead end.
// The tenants worth offering are returned; empty means the refusal is final.
func (a Access) Switchable(c Caller) []string {
	if !c.Authenticated || len(c.Memberships) == 0 {
		return nil
	}
	switch a.Level {
	case AccessTenant:
		if c.TenantID == "" {
			return c.Memberships
		}
	case AccessTenants:
		var offer []string
		for _, id := range c.Memberships {
			if id != c.TenantID && slices.Contains(a.Tenants, id) {
				offer = append(offer, id)
			}
		}
		return offer
	}
	return nil
}

// EndpointSecurity secures the operations of a route's OpenAPI spec (RBAC-07),
// the way to gate an upstream one does not control without touching its code.
type EndpointSecurity struct {
	// Endpoints override the route's base Access (Route.Access) for specific
	// operations (method+path, OpenAPI coordinates, {var} templating). First
	// match wins, in list order. The whole-route default is the route's own
	// Access, not a field here.
	Endpoints []EndpointPolicy `json:"endpoints,omitempty"`
}

// EndpointPolicy is one operation's access override. Method is an upper-case
// verb or "*" (any verb on the path). The access fields are embedded.
type EndpointPolicy struct {
	Method string `json:"method"`
	Path   string `json:"path"`
	Access
	// Inherit says this entry poses NO access rule: the route's applies (or
	// the refusal, when the route closes what it does not list). It is how an
	// operation carries only a bound. Without it an empty Access READS as a
	// rule - the deliberate reopening to whatever the upstream decides - and an
	// operation posed for its rate limit alone was silently opened to anyone
	// on a route that asked for a sign-in.
	Inherit bool `json:"inherit,omitempty"`
	// Limits bounds this operation on its own (QUOTA-05), on top of whatever
	// the route carries. Chosen operation by operation and never a default
	// over the whole inventory: a bound is a counter per (operation, caller),
	// so a spec with two hundred of them and ten thousand keys is two million
	// counters - the cardinality lesson, one level down.
	Limits []RateLimit `json:"limits,omitempty"`
}

// Validate checks an endpoint-security block: every override path must compile
// and every method be a real verb (or *). Methods are upper-cased in place.
func (s *EndpointSecurity) Validate() error {
	if s == nil {
		return nil
	}
	for i := range s.Endpoints {
		e := &s.Endpoints[i]
		if err := SanitizeRateLimits(e.Limits); err != nil {
			return fmt.Errorf("endpoint %s %s: %w", e.Method, e.Path, err)
		}
		e.Method = strings.ToUpper(strings.TrimSpace(e.Method))
		if e.Method != "*" && !validHTTPMethod(e.Method) {
			return fmt.Errorf("endpoint %d (%s %s): invalid method %q", i, e.Method, e.Path, e.Method)
		}
		if _, err := routing.CompilePath(e.Path); err != nil {
			return fmt.Errorf("endpoint %d: %w", i, err)
		}
	}
	return nil
}

// validHTTPMethod reports whether m is one of the OpenAPI-supported verbs.
func validHTTPMethod(m string) bool {
	switch m {
	case "GET", "PUT", "POST", "DELETE", "OPTIONS", "HEAD", "PATCH", "TRACE":
		return true
	default:
		return false
	}
}

// UserButton configures the <meerkat-user-button> web component injected into
// a UI route's pages: pixel height, whether the username shows beside the
// avatar, and a two-word position whose FIRST word is the anchored edge - it
// decides where the menu opens (top-left drops the menu downward, left-top
// opens it to the right).
type UserButton struct {
	Enabled  bool   `json:"enabled"`
	Height   int    `json:"height,omitempty"`   // px, default 24
	Position string `json:"position,omitempty"` // default top-right
	Shape    string `json:"shape,omitempty"`    // round (default) | square
	Name     string `json:"name,omitempty"`     // "" (hidden) | before | after
	// Gaps from the anchored corner's edges, px (default 12 each): PadY from
	// the top/bottom edge, PadX from the left/right one.
	PadX int `json:"padX,omitempty"`
	PadY int `json:"padY,omitempty"`
	// Show it even when the page is framed. A frame means a portal, and a
	// portal carries its own chrome: by default the button stays out of it,
	// because signing out from inside would end a session the portal still
	// shows as open. Set for a frame that carries no identity of its own.
	InFrame bool `json:"inFrame,omitempty"`
}

// UserButtonPositions are the four corners; the menu opens away from the
// anchored edge (top-* drops it downward, bottom-* opens it upward).
var UserButtonPositions = []string{
	"top-left", "top-right", "bottom-left", "bottom-right",
}

// SchemeConfig answers one question first: does the gateway DRIVE this
// application's light and dark?
//
//   - Driven: the gateway applies the visitor's choice to the page, through
//     the mechanism below, and the switch is offered wherever it is drawn -
//     the user button, the portal bar, the phone. A route that drives its
//     application and hides the switch would follow a choice nobody can make
//     on it, which is why there is no setting for that.
//   - Not driven: the page is left alone. Either the application handles its
//     look itself (its own switch), or it has only one. The gateway then only
//     dresses its own chrome - the user button and the portal bar - in Chrome:
//     light, dark, or the visitor's system.
//
// When driven, the mechanism says how. The empty one is the CSS color-scheme
// alone; the others put the choice on a tag of the route's choosing. One of
// them names an attribute and gives it two values; the other two name the two
// things themselves and put whichever is current on the tag:
//
//   - attribute: ONE attribute, named in Attribute, always written - to Light
//     or to Dark. <body data-theme="dark">
//   - add-attribute: Light and Dark are attribute NAMES, added bare and
//     removed like classes. <body dark-theme>
//   - class: Light and Dark are class names, the two removed and the current
//     one added. <body class="dark">
//
// Which makes an empty value mean something in the last two - nothing on the
// tag in that state, the common shape: nothing in light, dark in dark.
//
// The form before 1.31 (select, button and a "none" mechanism) is still READ,
// and translated (UnmarshalJSON): an export in a git repository, a saved
// configuration and a restore point all carry it, and refusing them would
// turn an upgrade into a hand edit of every one. It is never written.
type SchemeConfig struct {
	// Driven: the gateway applies the visitor's choice to the page, and offers
	// the switch. Everything below but Chrome is read only when it is set.
	Driven bool `json:"driven,omitempty"`
	// Chrome is what the user button and the portal bar wear on a page the
	// gateway does not drive: "" follows the visitor's system, or light, or
	// dark. Read only when Driven is off: a driven page wears the choice.
	Chrome    string `json:"chrome,omitempty"`
	Mechanism string `json:"mechanism,omitempty"` // "" (color-scheme only) | attribute | add-attribute | class | script
	Tag       string `json:"tag,omitempty"`       // target tag, default html
	Attribute string `json:"attribute,omitempty"` // the attribute written (mechanism=attribute)
	Light     string `json:"light,omitempty"`     // value, attribute name or class for light
	Dark      string `json:"dark,omitempty"`      // value, attribute name or class for dark
	// Storage is the localStorage key the application remembers ITS OWN choice
	// under ("theme", "color-mode", "vuetify:theme"...). An application that
	// keeps one restores it on load, over what the gateway just applied - the
	// visitor's choice held until the app's script ran, then snapped back. It
	// is why the same portal looked right in one browser and wrong in another:
	// what differed was what that browser had in store.
	//
	// The entry is REMOVED, never written: the value is the application's own
	// vocabulary ("dark", "night", "2", a JSON blob) and guessing it would be
	// writing a dialect we do not speak. With nothing stored, the app falls
	// back to reading the document - which is what the gateway dresses.
	// StorageOverride turns the whole thing on: without it the gateway does not
	// touch the application's storage, whatever the fields below hold.
	StorageOverride bool   `json:"storageOverride,omitempty"`
	Storage         string `json:"storage,omitempty"`
	// What to WRITE under that key for each scheme, in the application's own
	// words: "light"/"dark" by default, which is what most of them keep (and
	// what ng-m3-theme reads), but an application is free to say "night" or "1".
	// Empty falls back to the defaults. On auto the entry is removed instead -
	// the application's own default is what "follow the system" means to it.
	StorageLight string `json:"storageLight,omitempty"`
	StorageDark  string `json:"storageDark,omitempty"`
	// StorageAuto is what "follow the system" is called in that application -
	// ng-m3-theme writes "system". Empty REMOVES the entry instead, which for an
	// application whose default is already the system comes to the same thing.
	StorageAuto string `json:"storageAuto,omitempty"`
	// NoAuto says this application has NO follow-the-system state: it knows
	// light and dark and nothing else. Jaeger is the case that named it.
	//
	// What changes when it is set: the visitor's "auto" is RESOLVED before it
	// reaches the application - the agent writes the system's current answer
	// rather than clearing the attribute or dropping the stored key - and the
	// button's switch stops offering a third state nobody behind it can honour.
	// The choice itself stays auto on the account and in the cookie, so the
	// page keeps following the system as it changes, and a route that does
	// have an auto still gets one.
	NoAuto bool `json:"noAuto,omitempty"`
	// Script is the BODY of a function the agent calls whenever the scheme
	// changes, for the application whose own switch is none of the shapes
	// above. It is called as function(colorScheme) with "light", "dark" or
	// "auto" - auto being the visitor asking to follow their system, which the
	// body answers by putting the application BACK on the system rather than by
	// picking a side.
	//
	// Why a body and not more settings: the shapes above cover an attribute and
	// a class on one element, and the next application always consumes light
	// and dark one notch outside them - RabbitMQ swaps the media attribute of
	// two stylesheet links, another dispatches an event, another calls a global
	// its bundle exported. Naming each as a mechanism would be a setting per
	// vendor forever. Read only when Mechanism is "script".
	//
	// It is the integrator's own code running on the integrator's own page, the
	// same trust as the pages they configure the gateway to serve - and no more
	// than that: it is written by an admin who can already inject a bar, a
	// button and a theme into these pages. It is SERVED as its own same-origin
	// script (/meerkat/scheme.js) rather than evaluated from the page: the
	// applications worth a gateway send a Content-Security-Policy, and the
	// ordinary one refuses new Function while allowing that script.
	Script string `json:"script,omitempty"`
}

// SchemeMechanisms are the ways a driven application's own light/dark switch
// is worked, "" (the CSS color-scheme alone) aside.
var SchemeMechanisms = []string{"attribute", "add-attribute", "class", SchemeScript}

// SchemeChromes are what the chrome may wear on a page the gateway does not
// drive, "" (the visitor's system) aside.
var SchemeChromes = []string{"light", "dark"}

// UnmarshalJSON reads both forms: this one, and the one before 1.31 - select
// (offer the switch), button (what the button wore without one) and a "none"
// mechanism (an application with one look). Unknown fields are refused as
// everywhere else: a typo in a hand-written file must not pass as a setting.
func (c *SchemeConfig) UnmarshalJSON(data []byte) error {
	type plain SchemeConfig
	var in struct {
		plain
		Select *bool  `json:"select"`
		Button string `json:"button"`
	}
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		return err
	}
	*c = SchemeConfig(in.plain)
	legacy := in.Select != nil || in.Button != "" || c.Mechanism == "none"
	if !legacy || c.Driven || c.Chrome != "" {
		return nil
	}
	// The old form drove the page when it offered the switch, named a
	// mechanism other than none, or wrote the application's stored key; the
	// button then wore the visitor's choice. Otherwise the page was left
	// alone and the button wore what "button" said.
	switch {
	case c.Mechanism == "none":
		c.Mechanism, c.Chrome = "", in.Button
	case (in.Select != nil && *in.Select) || c.Mechanism != "" || (c.StorageOverride && c.Storage != ""):
		c.Driven = true
	default:
		c.Chrome = in.Button
	}
	return nil
}

// SchemeScript is the escape hatch: the integrator writes the body of the
// function that dresses their application, and the agent calls it. See
// SchemeConfig.Script.
const SchemeScript = "script"

// SchemeScriptMax is how long that body may be. A limit rather than none
// because it is fetched by every page this route serves: a few lines reaching
// into the application is the shape this is for, and a bundle pasted into it
// would be a bundle the gateway serves.
const SchemeScriptMax = 4000

// SchemeSetsAttribute says whether a mechanism carries an attribute NAME of
// its own. The other two spell their two names out in Light and Dark.
func SchemeSetsAttribute(mechanism string) bool {
	return mechanism == "attribute"
}

// RolesConfig puts the user's EFFECTIVE role names on the page - as classes
// (default) or one attribute on a chosen tag (default body), or as a <meta>
// tag - so the application can gate elements on roles with pure CSS.
type RolesConfig struct {
	Enabled   bool   `json:"enabled"`
	Mechanism string `json:"mechanism,omitempty"` // class (default) | attribute | meta
	Tag       string `json:"tag,omitempty"`       // target tag for class/attribute, default body
	Attribute string `json:"attribute,omitempty"` // attribute/meta name (defaults data-roles / meerkat-roles)
}

// PageUserFields are the signed-in user's facts a UI route may stamp on its
// pages. Each one's attribute/meta name is configurable and DEFAULTS TO THE
// FIELD ITSELF - `tenantid="acme"`, not `data-tenantid` (roles are the ones
// that carry a prefix, see RolesConfig).
//
// Hence the lower case, which is not a slip: these values are written into the
// page as attribute names, and an HTML attribute is case-insensitive and
// normalised to lower case by the DOM. Spelling one "tenantId" here would
// promise a casing the browser does not keep.
var PageUserFields = []string{"username", "userid", "fullname", "email", "tenant", "tenantid", "timezone", "currency", "locale"}

// UserInfoConfig exposes the signed-in user's identity to the page, as
// attributes on a chosen tag (default body) or as <meta> tags. WHICH facts,
// and under which names, is the route's Identity section: the one place a
// route says what it knows about the caller, so the page and the server behind
// it read the same names. This only says where they land.
//
// Before 1.32 the page had its own list (fields, each with its own name). A
// route stored or exported that way is still read: the list becomes the
// Identity section of a route that had none (LiftPageFields), and is dropped
// otherwise.
type UserInfoConfig struct {
	Enabled   bool   `json:"enabled"`
	Mechanism string `json:"mechanism,omitempty"` // attribute (default) | meta
	Tag       string `json:"tag,omitempty"`       // target tag for attributes, default body
}

// PageField says whether a fact may be written on a page: a PageUserFields
// one, or a custom field. Not roles (their own block) nor capabilities.
func PageField(field string) bool {
	return slices.Contains(PageUserFields, field) || !slices.Contains(IdentityFields, field)
}

// LiftPageFields reads the page field list written before 1.32 (ui.userInfo.
// fields, field to name) into the route's Identity section, which now says
// what a page carries. Only on a route whose Identity declares nothing and
// forwards nothing: there the list is all the route said, and lifting it
// changes nothing on the wire. Elsewhere Identity already speaks for the page
// and the old list is dropped.
func LiftPageFields(r *Route, fields map[string]string) {
	if len(fields) == 0 {
		return
	}
	if r.Identity != nil && (r.Identity.Mechanism != "" || len(r.Identity.Attributes) > 0) {
		return
	}
	names := make([]string, 0, len(fields))
	for f := range fields {
		names = append(names, f)
	}
	// The built-in facts in their usual order, then the custom ones by name:
	// a stable order, so a route read twice is the same route.
	order := func(f string) int {
		if i := slices.Index(PageUserFields, f); i >= 0 {
			return i
		}
		return len(PageUserFields)
	}
	slices.SortFunc(names, func(a, b string) int {
		if d := order(a) - order(b); d != 0 {
			return d
		}
		return strings.Compare(a, b)
	})
	id := IdentityForward{}
	if r.Identity != nil {
		id = *r.Identity
	}
	for _, f := range names {
		a := IdentityAttr{Field: f}
		if n := fields[f]; n != "" && n != f {
			a.As = n
		}
		id.Attributes = append(id.Attributes, a)
	}
	r.Identity = &id
}

// LocalesConfig says how a route carries the user's language, and how a page
// of it follows a change. ONE mechanism, not a set: the list used to hold
// transports only, where cumulating meant something, and it now decides the
// page's behaviour too - declaring both "the language is in the path" and "the
// application applies it itself" is declaring two contradictory answers to the
// same question.
//
//	accept  Accept-Language alone (always sent anyway); the page reloads
//	custom  plus the Header header;                     the page reloads
//	query   plus the Param parameter (default lg);      the page reloads
//	path    plus /<locale> after what the route matched; the page navigates
//	script  Accept-Language alone; the page applies it in place, no reload
//
// Accept-Language ALWAYS goes, rewritten with the resolved locale in front:
// it is not one of the choices, it is the floor.
type LocalesConfig struct {
	Mechanism string `json:"mechanism,omitempty"`
	// Mechanisms is the retired cumulative form, read once so an instance
	// configured before the choice became exclusive keeps working; the first
	// value wins and the field is dropped on the next save.
	Mechanisms []string `json:"mechanisms,omitempty"`
	Header     string   `json:"header,omitempty"` // custom header name
	Param      string   `json:"param,omitempty"`  // query parameter name
	// Speaks is the languages THIS route's UI is written in - the only place a
	// language is declared in this product.
	//
	// It used to be the other way round: a gateway-wide pool of locales, and
	// each route SUBTRACTING the ones it does not support. That reads
	// backwards. Nobody knows what a gateway speaks - the applications behind
	// it do, one by one, and they are what gets deployed and redeployed. A
	// route arriving with a new language had to wait for somebody to widen a
	// list somewhere else before it could be used, and a route leaving left
	// its language in the pool with nothing serving it.
	//
	// So the declaration lives where the knowledge is, and the gateway's own
	// offer - the flow pages, the account menu - is the UNION of what its
	// routes say (SpokenLanguages). Nothing to keep in step: deploy a route
	// that speaks Polish and the sign-in page offers Polish.
	Speaks []string `json:"speaks,omitempty"`
	// OnChange is the "script" mechanism's body: JavaScript run with the
	// person's language in `locale`, whenever it changes - here, or in another
	// tab of the same browser - and once when a page loads, so an application
	// never has to read or store the language itself. It applies it IN PLACE:
	// reloading is not allowed, since the same call happens at every load.
	OnChange string `json:"onChange,omitempty"`
}

// Mode returns the one mechanism in force, reading the retired cumulative
// field when a route predates the exclusive choice.
func (l LocalesConfig) Mode() string {
	if l.Mechanism != "" {
		return l.Mechanism
	}
	if len(l.Mechanisms) > 0 {
		return l.Mechanisms[0]
	}
	return LocaleAccept
}

// The mechanisms, in the order the console offers them.
const (
	LocaleAccept = "accept"
	LocaleCustom = "custom"
	LocaleQuery  = "query"
	LocalePath   = "path"
	LocaleScript = "script"
)

// LocaleMechanisms is the roster, for the console and for validation.
var LocaleMechanisms = []string{LocaleAccept, LocaleCustom, LocaleQuery, LocalePath, LocaleScript}

// LocaleHookName is where OnChange lands on the page, and the name the injected
// user button looks up before deciding whether to reload. It lives here, with
// the field it serves, because the two ends are in different packages and a
// name written twice is a name that drifts.
const LocaleHookName = "meerkatOnLocaleChange"

// RouteUI holds the UI-route options: the application's color-scheme
// mechanism, the roles/user-info page injections, the user button, the
// locale offer, and free CSS/JS blocks injected into the pages (UIF-02).
type RouteUI struct {
	Scheme     *SchemeConfig   `json:"scheme,omitempty"`
	Roles      *RolesConfig    `json:"roles,omitempty"`
	UserInfo   *UserInfoConfig `json:"userInfo,omitempty"`
	UserButton UserButton      `json:"userButton"`
	// Injections are the route's own CSS and JavaScript, in the order they
	// land in each place of the page (see Injection).
	Injections []Injection `json:"injections,omitempty"`
	// RootPaths says the application writes its addresses from the root
	// ("/static/app.js", fetch("/api/x")) although the route publishes it
	// under a prefix it strips. The gateway then puts the prefix back: in the
	// links of its pages and stylesheets, and in the calls its scripts make
	// (routing/rootpaths.go). Without effect on a route that strips nothing:
	// there the application knows its path.
	RootPaths bool `json:"rootPaths,omitempty"`
}

// IdentityFields are the signed-in user's facts a route may forward to its
// upstream service. "roles" and "capabilities" are the multi-valued ones (see
// IdentityAttr): a list in a token, comma-separated in a header.
var IdentityFields = []string{"username", "userid", "fullname", "tenant", "tenantid", "email", "timezone", "currency", "locale", "roles", "capabilities"}

// IdentityForward sends the signed-in caller to the upstream service. Mechanism
// picks the transport; the SAME selected Attributes (and their per-attribute
// mapping) feed every transport: the "headers" mechanism writes one header per
// attribute, the "jwt"/"signed-jwt" mechanisms write one claim per attribute in
// a token carried by Authorization: Bearer. An empty Mechanism forwards nothing.
//
// The "oidc" mechanism is the other way round: nothing is added to the
// request. The application signs its users in against this gateway as an
// OpenID provider (SAUTH-05), through Client, and its tokens carry what a
// JWT of this route would: the Attributes under their names, and Fixed. The Authorization header it sends is its own access token, so it
// travels untouched.
type IdentityForward struct {
	Mechanism  string         `json:"mechanism,omitempty"` // "" (off) | headers | jwt | signed-jwt | oidc
	Attributes []IdentityAttr `json:"attributes,omitempty"`
	// TTL is the token lifetime (exp) for the jwt/signed-jwt transports, an
	// ISO-8601 duration; empty means the default (2 minutes). Not used by oidc:
	// the client says how long its tokens live.
	TTL string `json:"ttl,omitempty"`
	// Audience is the "aud" of the jwt/signed-jwt tokens; empty means the
	// route's name. Set it when the application checks for a value of its own,
	// or so that renaming the route does not change what its tokens say. Not
	// used by oidc: there the client holds the audience.
	Audience string `json:"audience,omitempty"`
	// Algorithm is the signature algorithm for signed-jwt (ES256|EdDSA|RS256);
	// unused by the header and unsigned-jwt transports, and by oidc.
	Algorithm string `json:"algorithm,omitempty"`
	// Client is the OIDC client this route signs people into (oidc only): an
	// OIDCClient id. Several routes may name the same client - one per level
	// of access - and the first whose access rule grants the person wins.
	Client string `json:"client,omitempty"`
	// Fixed are values every caller gets, the same for all: a header or a
	// claim the application expects, which no fact of the person fills (a
	// level of access, a tier). Every mechanism sends them, beside Attributes.
	Fixed []FixedValue `json:"fixed,omitempty"`
	// Claims is how the oidc mechanism used to say what its tokens carry: a
	// second mapping beside Attributes. Still read, never written: Fold moves
	// it into Attributes and Fixed.
	Claims []OIDCClaim `json:"claims,omitempty"`
	// Issuer replaces the "iss" of this route's tokens (jwt, signed-jwt,
	// oidc). Empty, the gateway's own: the internal issuer for a route's JWT
	// and for an OIDC token asked on the internal plane, the public one for a
	// token asked on the application plane. Set it for an application that
	// expects a value written in its own configuration.
	Issuer string `json:"issuer,omitempty"`
}

// IdentityOIDC is the mechanism that makes a route's application a client of
// this gateway as an OpenID provider.
const IdentityOIDC = "oidc"

// IdentityMechanisms is the roster, named in every refusal.
var IdentityMechanisms = []string{"headers", "jwt", "signed-jwt", IdentityOIDC}

// FixedValue is one value a route sends for every caller: Name is the header
// or the claim, Value what it holds.
type FixedValue struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// OIDCClaim is one claim of the former oidc mapping (see IdentityForward.Claims
// and Fold): a fact of the Identity section under a name, or a fixed Value.
type OIDCClaim struct {
	Name  string `json:"name"`
	Field string `json:"field,omitempty"`
	Value string `json:"value,omitempty"`
}

// Fold rewrites the former oidc mapping into the one every mechanism reads: a
// claim that named a fact becomes that attribute's As, a fixed one a Fixed
// value. A fact that was sent under two names keeps the first; a name already
// taken is not written twice. Called wherever a route is read - the store, a
// configuration, the API - so nothing downstream sees Claims.
func (id *IdentityForward) Fold() {
	if id == nil || len(id.Claims) == 0 {
		return
	}
	renamed := map[string]bool{}
	taken := map[string]bool{}
	for _, f := range id.Fixed {
		taken[f.Name] = true
	}
	for _, c := range id.Claims {
		if c.Name == "" || taken[c.Name] {
			continue
		}
		if c.Field == "" {
			id.Fixed = append(id.Fixed, FixedValue{Name: c.Name, Value: c.Value})
			taken[c.Name] = true
			continue
		}
		for i := range id.Attributes {
			if id.Attributes[i].Field == c.Field && !renamed[c.Field] {
				id.Attributes[i].As = c.Name
				if c.Name == c.Field {
					id.Attributes[i].As = ""
				}
				renamed[c.Field] = true
				taken[c.Name] = true
				break
			}
		}
	}
	id.Claims = nil
}

// OIDCReservedClaims are the claims the provider writes itself. A route that
// could set them could forge who issued a token, for whom, or until when -
// so they are refused by name. sub is NOT here: a fixed subject is a
// legitimate wish (one shared identity for an application).
var OIDCReservedClaims = []string{"iss", "aud", "exp", "iat", "nbf", "nonce", "azp",
	"auth_time", "at_hash", "jti", "client_id", "scope", "sid", "events"}

// IdentityAttr is one caller fact to forward, optionally renamed on the way out
// (As is the target header name or claim name; the field name is the default).
// AsJSON only bears on the multi-valued "roles": true renders a JSON array,
// false a comma-separated string.
type IdentityAttr struct {
	Field  string `json:"field"`
	As     string `json:"as,omitempty"`
	AsJSON bool   `json:"asJson,omitempty"`
	// Expr shapes the ROLES this route sends, as a pipeline:
	//
	//	{{.Roles | .Keep "tag:BILLING" "ROLE_USER" | cut "ROLE_" | join ","}}
	//
	// Empty means the plain list, comma-separated. One expression rather than
	// a switch per wish (a JSON toggle, a prefix to trim, a tag filter): every
	// estate wants a different shape, and the weight is the point - 320 roles
	// is 9 KB of header on every request for a service that uses three.
	Expr string `json:"expr,omitempty"`
}

// Route is one declarative routing rule: predicates match a request, filters
// transform it, and the upstream (or a terminal filter) answers it.
type Route struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Rev is the revision this route was READ at, and the one a write says it
	// is built on. Sent back by every read, carried by a save, and refused when
	// the stored row has moved on - see SaveRoute. Zero means "I read no
	// version": the write then wins, which is what a seed, an import or a
	// server-side read-modify-write legitimately does.
	Rev     int64 `json:"rev,omitempty"`
	Order   int   `json:"order"`
	Enabled bool  `json:"enabled"`
	// Access is the route's base security (RBAC-06): the unified rule applied to
	// the whole route (authenticated + users + roles, OR-combined). Empty means
	// delegated to the upstream. Endpoint-security overrides refine it per
	// operation. It is edited both in the route's Security section and as the
	// "whole route" default of the endpoint-security screen.
	Access Access `json:"access"`
	// IsUI toggles the UI-only options (user button, page injections, path
	// locales): a route is always a service, UI comes on top (ROUTE-02).
	IsUI bool `json:"isUi"`
	// Telemetry says whether this gateway reports on what this route answers
	// (OBS-04). THREE STATES, and that is why it is a pointer:
	//
	//   nil    not said - traced, which is what a gateway does by default
	//   true   traced, said out loud
	//   false  out of the telemetry: no span of ours, nothing injected
	//
	// Positive rather than a `noTelemetry` negative, which read as a double
	// negative everywhere it was used - and nil rather than a false default,
	// so a route that arrives from an import or a seed without the field is
	// traced rather than silently dropped out of the backend.
	//
	// WHY A ROUTE NEEDS TO SAY NO. A gateway sees every request that crosses
	// it, so without a per-route answer its spans are mostly nobody's journey:
	// an operator reading a proxied RabbitMQ admin, somebody browsing Jaeger,
	// a probe every ten seconds - volume in a backend whose whole value is
	// that ONE story can be found in it.
	//
	// Off, the context still travels: what a caller sent is forwarded
	// untouched, and the identifier still joins the access log to a service's
	// own audit. What stops is us reporting on this route.
	Telemetry *bool `json:"telemetry,omitempty"`
	// TelemetryUI starts the journey IN THE PAGE rather than at this gateway:
	// a plain bool, because "not said" and "no" are the same answer here - a
	// page is not instrumented until somebody asks for it.
	// the OpenTelemetry bundle is injected into this route's pages, so the
	// first span is the click - the network before us, the browser's queueing,
	// the rendering, and the calls that never reach us at all - and our own
	// crossing becomes a child of it.
	//
	// A UI route only, and off unless somebody asked: this INJECTS CODE into
	// an application the gateway does not own, and an application that already
	// carries its own agent would then produce two traces for one click, with
	// neither the whole story.
	TelemetryUI bool `json:"telemetryUi,omitempty"`
	// AuditStream is the stream value of this route's audited calls, when it
	// is not the installation's template (TelemetryConfig.AuditStream). Empty
	// follows the installation. {servicename} in it is the service behind this route. It
	// is what a log backend selects and keeps on: one route's audit can be
	// kept a year and another's a month. A route has no logs of its own to
	// label - the application's are collected where it runs.
	AuditStream string         `json:"auditStream,omitempty"`
	Upstream    string         `json:"upstream"`
	Predicates  []routing.Spec `json:"predicates"`
	Filters     []routing.Spec `json:"filters"`
	API         *RouteAPI      `json:"api,omitempty"`
	UI          *RouteUI       `json:"ui,omitempty"`
	// Identity forwards the signed-in user to the upstream service - valid
	// for both route types (an API service wants the caller too).
	Identity *IdentityForward `json:"identity,omitempty"`
	// Locales is the route's language offer (inherited from the application
	// languages by default) and its forwarding mechanism - both types too:
	// an API takes the locale as a header or query parameter.
	Locales *LocalesConfig `json:"locales,omitempty"`
	// Timeouts bounds how long this upstream may take (ROUTE-07). Nil means
	// the installation's defaults, which is what every route ran with when the
	// bounds were global.
	Timeouts *RouteTimeouts `json:"timeouts,omitempty"`
	// Breaker stops calling an upstream that has stopped answering (ROUTE-09).
	// Nil, or present and off, is off - the state of every route until
	// somebody turns it on.
	Breaker *CircuitBreaker `json:"breaker,omitempty"`
	// Limits bounds how much this route carries (ROUTE-08). Several at once,
	// each keyed on something different - the whole route, a user, a token, an
	// organisation, an address - because they are bounds and you want all of
	// them. See ratelimit.go.
	Limits []RateLimit `json:"limits,omitempty"`
}

// ListRoutes returns every route ordered by ascending Order.
func (s *Store) ListRoutes(ctx context.Context) ([]Route, error) {
	routes, err := s.listRoutesStored(ctx)
	if err != nil {
		return nil, err
	}
	// After the rows are closed: one connection may be all there is.
	s.bindRouteClients(ctx, routes)
	return routes, nil
}

// listRoutesStored is the routes as their rows say, the OIDC client a route
// named itself (before v123) included.
func (s *Store) listRoutesStored(ctx context.Context) ([]Route, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, name, ord, enabled, is_ui, telemetry, telemetry_ui, audit_stream, upstream, predicates, filters, api, ui, identity, locales, access, timeouts, breaker, rate_limits, rev
		 FROM routes ORDER BY ord ASC, name ASC`)
	if err != nil {
		return nil, fmt.Errorf("store: list routes: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var routes []Route
	for rows.Next() {
		var r Route
		var preds, filts, api, ui, identity, locales, access, timeouts, breaker, rateLimits string
		if err := rows.Scan(&r.ID, &r.Name, &r.Order, &r.Enabled,
			&r.IsUI, &r.Telemetry, &r.TelemetryUI, &r.AuditStream, &r.Upstream, &preds, &filts, &api, &ui, &identity, &locales, &access, &timeouts, &breaker, &rateLimits, &r.Rev); err != nil {
			return nil, fmt.Errorf("store: scan route: %w", err)
		}
		if err := json.Unmarshal([]byte(preds), &r.Predicates); err != nil {
			return nil, fmt.Errorf("store: route %q: bad predicates: %w", r.Name, err)
		}
		if err := json.Unmarshal([]byte(filts), &r.Filters); err != nil {
			return nil, fmt.Errorf("store: route %q: bad filters: %w", r.Name, err)
		}
		if err := decodeRouteOptions(&r, routeColumns{api: api, ui: ui, identity: identity,
			locales: locales, access: access, timeouts: timeouts, breaker: breaker, rateLimits: rateLimits}); err != nil {
			return nil, fmt.Errorf("store: route %q: %w", r.Name, err)
		}
		routes = append(routes, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list routes: %w", err)
	}
	return routes, nil
}

// SaveRoute inserts or replaces a route by ID.
func (s *Store) SaveRoute(ctx context.Context, r Route) error {
	// A route that names its client, as routes did before v123.
	s.AdoptOIDCUpstream(ctx, r)
	// Here rather than in the handlers: six callers write routes - the console,
	// the agent, three OpenAPI paths and a configuration import - and a rule
	// cleaned in five of them is a rule nobody can trust.
	if err := SanitizeAccess(&r.Access); err != nil {
		return invalidf(err)
	}
	if err := SanitizeRateLimits(r.Limits); err != nil {
		return invalidf(err)
	}
	if err := SanitizeRouteTimeouts(r.Timeouts); err != nil {
		return invalidf(fmt.Errorf("route %q: %w", r.Name, err))
	}
	if err := SanitizeCircuitBreaker(r.Breaker); err != nil {
		return invalidf(fmt.Errorf("route %q: %w", r.Name, err))
	}
	if err := SanitizeStream("auditStream", &r.AuditStream); err != nil {
		return invalidf(fmt.Errorf("route %q: %w", r.Name, err))
	}
	if r.UI != nil {
		if err := CheckInjections(r.UI.Injections); err != nil {
			return invalidf(fmt.Errorf("route %q: %w", r.Name, err))
		}
	}
	if r.API != nil && r.API.Security != nil {
		for i := range r.API.Security.Endpoints {
			e := &r.API.Security.Endpoints[i]
			err := SanitizeAccess(&e.Access)
			if err == nil {
				err = NoCapabilities(e.Access)
			}
			if err != nil {
				return invalidf(fmt.Errorf("%s %s: %w", e.Method, e.Path, err))
			}
		}
	}
	// The name is unique (routes_name_key). Said here, in words, rather than
	// left to the constraint: the database's refusal reached the console as an
	// internal error, which tells nobody that a name is taken.
	var other string
	switch err := s.db.QueryRowContext(ctx, `SELECT id FROM routes WHERE name = ? AND id <> ?`, r.Name, r.ID).Scan(&other); {
	case err == nil:
		return invalidf(fmt.Errorf("route %q: another route already has this name - names are unique", r.Name))
	case !errors.Is(err, sql.ErrNoRows):
		return fmt.Errorf("store: route %q: %w", r.Name, err)
	}
	preds, err := json.Marshal(orEmpty(r.Predicates))
	if err != nil {
		return fmt.Errorf("store: route %q: %w", r.Name, err)
	}
	filts, err := json.Marshal(orEmpty(r.Filters))
	if err != nil {
		return fmt.Errorf("store: route %q: %w", r.Name, err)
	}
	api, ui, identity, locales := "{}", "{}", "{}", "{}"
	if r.API != nil {
		b, err := json.Marshal(r.API)
		if err != nil {
			return fmt.Errorf("store: route %q: %w", r.Name, err)
		}
		api = string(b)
	}
	if r.UI != nil {
		b, err := json.Marshal(r.UI)
		if err != nil {
			return fmt.Errorf("store: route %q: %w", r.Name, err)
		}
		ui = string(b)
	}
	if r.Identity != nil {
		b, err := json.Marshal(r.Identity)
		if err != nil {
			return fmt.Errorf("store: route %q: %w", r.Name, err)
		}
		identity = string(b)
	}
	if r.Locales != nil {
		b, err := json.Marshal(r.Locales)
		if err != nil {
			return fmt.Errorf("store: route %q: %w", r.Name, err)
		}
		locales = string(b)
	}
	timeouts := "{}"
	if r.Timeouts != nil {
		b, err := json.Marshal(r.Timeouts)
		if err != nil {
			return fmt.Errorf("store: route %q: %w", r.Name, err)
		}
		timeouts = string(b)
	}
	breaker := "{}"
	if r.Breaker != nil {
		b, err := json.Marshal(r.Breaker)
		if err != nil {
			return fmt.Errorf("store: route %q: %w", r.Name, err)
		}
		breaker = string(b)
	}
	access, err := json.Marshal(r.Access)
	if err != nil {
		return fmt.Errorf("store: route %q: %w", r.Name, err)
	}
	rateLimits := "[]"
	if len(r.Limits) > 0 {
		b, mErr := json.Marshal(r.Limits)
		if mErr != nil {
			return fmt.Errorf("store: route %q: %w", r.Name, mErr)
		}
		rateLimits = string(b)
	}
	// See rev.go: a write built on a version somebody has replaced is refused.
	if err := s.checkRev(ctx, "routes", "route", r.ID, r.Rev); err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO routes (id, name, ord, enabled, is_ui, telemetry, telemetry_ui, audit_stream, upstream, predicates, filters, api, ui, identity, locales, access, timeouts, breaker, rate_limits, rev)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1)
		 ON CONFLICT(id) DO UPDATE SET
		   name = excluded.name, ord = excluded.ord, enabled = excluded.enabled,
		   is_ui = excluded.is_ui, telemetry = excluded.telemetry,
		   telemetry_ui = excluded.telemetry_ui, audit_stream = excluded.audit_stream,
		   upstream = excluded.upstream,
		   predicates = excluded.predicates, filters = excluded.filters,
		   api = excluded.api, ui = excluded.ui, identity = excluded.identity, locales = excluded.locales,
		   access = excluded.access, timeouts = excluded.timeouts, breaker = excluded.breaker,
		   rate_limits = excluded.rate_limits, rev = routes.rev + 1`,
		r.ID, r.Name, r.Order, r.Enabled, r.IsUI, r.Telemetry, r.TelemetryUI, r.AuditStream, r.Upstream,
		string(preds), string(filts), api, ui, identity, locales, string(access), timeouts, breaker, rateLimits)
	if err != nil {
		return fmt.Errorf("store: save route %q: %w", r.Name, err)
	}
	return nil
}

// ReorderRoutes sets each route's ord to its position in ids - route matching
// is first-match-wins, so this ordering is significant (ROUTE order). Runs in a
// transaction so a partial reorder never lands.
func (s *Store) ReorderRoutes(ctx context.Context, ids []string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: reorder routes: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for i, id := range ids {
		if _, err := tx.ExecContext(ctx, `UPDATE routes SET ord = ? WHERE id = ?`, i, id); err != nil {
			return fmt.Errorf("store: reorder route %q: %w", id, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: reorder routes: %w", err)
	}
	return nil
}

// GetRoute returns one route by ID, or an error wrapping sql.ErrNoRows.
func (s *Store) GetRoute(ctx context.Context, id string) (Route, error) {
	var r Route
	var preds, filts, api, ui, identity, locales, access, timeouts, breaker, rateLimits string
	err := s.db.QueryRowContext(ctx,
		`SELECT id, name, ord, enabled, is_ui, telemetry, telemetry_ui, audit_stream, upstream, predicates, filters, api, ui, identity, locales, access, timeouts, breaker, rate_limits, rev
		 FROM routes WHERE id = ?`, id).
		Scan(&r.ID, &r.Name, &r.Order, &r.Enabled, &r.IsUI, &r.Telemetry, &r.TelemetryUI, &r.AuditStream, &r.Upstream, &preds, &filts, &api, &ui, &identity, &locales, &access, &timeouts, &breaker, &rateLimits, &r.Rev)
	if err != nil {
		return Route{}, fmt.Errorf("store: get route %q: %w", id, err)
	}
	if err := json.Unmarshal([]byte(preds), &r.Predicates); err != nil {
		return Route{}, fmt.Errorf("store: route %q: bad predicates: %w", id, err)
	}
	if err := json.Unmarshal([]byte(filts), &r.Filters); err != nil {
		return Route{}, fmt.Errorf("store: route %q: bad filters: %w", id, err)
	}
	if err := decodeRouteOptions(&r, routeColumns{api: api, ui: ui, identity: identity,
		locales: locales, access: access, timeouts: timeouts, breaker: breaker, rateLimits: rateLimits}); err != nil {
		return Route{}, fmt.Errorf("store: route %q: %w", id, err)
	}
	one := []Route{r}
	s.bindRouteClients(ctx, one)
	return one[0], nil
}

// DeleteRoute removes a route and reports whether it existed.
func (s *Store) DeleteRoute(ctx context.Context, id string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM routes WHERE id = ?`, id)
	if err != nil {
		return false, fmt.Errorf("store: delete route %q: %w", id, err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// decodeRouteOptions hydrates the per-type option objects; "{}" stays nil so
// the JSON API omits what was never configured.
// routeColumns is a route's JSON columns as they come out of the database.
//
// A struct rather than eight positional strings, for the reason NewToken gives
// two hundred lines up: two of them swapped compiles, runs, and turns a
// route's access rule into its timeouts. They are all the same type, so the
// compiler has nothing to say about the order.
type routeColumns struct {
	api, ui, identity, locales, access, timeouts, breaker, rateLimits string
}

func decodeRouteOptions(r *Route, c routeColumns) error {
	api, ui, identity := c.api, c.ui, c.identity
	locales, access, timeouts, breaker := c.locales, c.access, c.timeouts, c.breaker
	// Every spelling of "nothing here" is accepted, and that is not laxity: a
	// column added to an existing database carries whatever default the
	// ALTER gave it, which is not something the row's writer chose.
	switch c.rateLimits {
	case "", "[]", "{}", "null":
	default:
		if err := json.Unmarshal([]byte(c.rateLimits), &r.Limits); err != nil {
			return fmt.Errorf("bad rate limits: %w", err)
		}
	}
	if access != "" && access != "{}" {
		if err := json.Unmarshal([]byte(access), &r.Access); err != nil {
			return fmt.Errorf("bad access options: %w", err)
		}
	}
	if api != "" && api != "{}" {
		r.API = &RouteAPI{}
		if err := json.Unmarshal([]byte(api), r.API); err != nil {
			return fmt.Errorf("bad api options: %w", err)
		}
	}
	r.Access.MappedRoles = r.MappedRoles()
	if ui != "" && ui != "{}" {
		r.UI = &RouteUI{}
		if err := json.Unmarshal([]byte(ui), r.UI); err != nil {
			return fmt.Errorf("bad ui options: %w", err)
		}
	}
	if breaker != "" && breaker != "{}" {
		r.Breaker = &CircuitBreaker{}
		if err := json.Unmarshal([]byte(breaker), r.Breaker); err != nil {
			return fmt.Errorf("bad breaker: %w", err)
		}
	}
	if timeouts != "" && timeouts != "{}" {
		r.Timeouts = &RouteTimeouts{}
		if err := json.Unmarshal([]byte(timeouts), r.Timeouts); err != nil {
			return fmt.Errorf("bad timeouts: %w", err)
		}
	}
	if identity != "" && identity != "{}" {
		r.Identity = &IdentityForward{}
		if err := json.Unmarshal([]byte(identity), r.Identity); err != nil {
			return fmt.Errorf("bad identity options: %w", err)
		}
		r.Identity.Fold()
	}
	// The page's own field list, written before 1.32: read once more from
	// the column, now that the struct no longer has it.
	if ui != "" && ui != "{}" {
		var legacy struct {
			UserInfo *struct {
				Fields map[string]string `json:"fields"`
			} `json:"userInfo"`
		}
		if json.Unmarshal([]byte(ui), &legacy) == nil && legacy.UserInfo != nil {
			LiftPageFields(r, legacy.UserInfo.Fields)
		}
	}
	if locales != "" && locales != "{}" {
		r.Locales = &LocalesConfig{}
		if err := json.Unmarshal([]byte(locales), r.Locales); err != nil {
			return fmt.Errorf("bad locales options: %w", err)
		}
		// Normalised on the way OUT of the store, so nothing downstream has to
		// know the mechanism was once a list - the console above all: it would
		// show "accept" for a route stored as "path", and saving that screen
		// would quietly take the mechanism away.
		if r.Locales.Mechanism == "" && len(r.Locales.Mechanisms) > 0 {
			r.Locales.Mechanism = r.Locales.Mechanisms[0]
		}
		r.Locales.Mechanisms = nil
	}
	return nil
}

func orEmpty(specs []routing.Spec) []routing.Spec {
	if specs == nil {
		return []routing.Spec{}
	}
	return specs
}

// CountRoutes reports how many routes exist (seed decision at first start).
func (s *Store) CountRoutes(ctx context.Context) (int, error) {
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM routes`).Scan(&n); err != nil {
		return 0, fmt.Errorf("store: count routes: %w", err)
	}
	return n, nil
}

// User is a local Meerkat account (the nominal identity model - §1.3 of the
// requirements). Password is stored as a bcrypt hash, never in clear. The
// boolean flags are the cross-cutting SUPERPOWERS (RBAC-05): root administers
// the gateway, dev unlocks the developer tooling, tenant_creator may create
// tenants. Tenant administration is not a superpower - it is the membership
// type (TENANT-02).
type User struct {
	ID            string `json:"id"`
	Username      string `json:"username"`
	PasswordHash  string `json:"-"`
	Fullname      string `json:"fullname"`
	Email         string `json:"email"`
	Enabled       bool   `json:"enabled"`
	Root          bool   `json:"root"`
	Dev           bool   `json:"dev"`
	TenantCreator bool   `json:"tenantCreator"`
	// Split administration (RBAC-05): InfraAdmin runs the routing plane
	// (routes, built-in pages), AppAdmin runs the application's identity
	// (users, roles, settings). Root implies both.
	InfraAdmin bool   `json:"infraAdmin"`
	AppAdmin   bool   `json:"appAdmin"`
	Locale     string `json:"locale"`
	// Scheme is the person's light/dark choice ("" = follow the system). Like
	// the language it is written by the person alone (SetUserScheme), and
	// deliberately absent from UpdateUser: an administrator's save carries no
	// value for it, and would blank what its owner picked.
	Scheme   string `json:"scheme"`
	Timezone string `json:"timezone"`
	// Currency is the person's ISO 4217 code ("EUR"), "" for none: a
	// preference like the zone, offered when Infra > Model turns it on
	// (AccountPreferences), and forwarded like any other fact.
	Currency         string `json:"currency"`
	CreatedAt        int64  `json:"createdAt"`
	UpdatedAt        int64  `json:"updatedAt"`
	LastConnectionAt int64  `json:"lastConnectionAt"`
	// MustChangePassword forces the update-password step at next login
	// (temporary passwords from creation or reset - AUTH-05 step 1).
	MustChangePassword bool `json:"mustChangePassword"`
	// MFARequired is the per-user second-factor policy (MFA-04): "" inherits the
	// global setting, "true"/"false" force it for this user.
	MFARequired string `json:"mfaRequired"`
	// EmailVerified is false only for a self-registered account that has not
	// confirmed its address yet (AUTH-12) - such an account cannot sign in.
	EmailVerified bool `json:"emailVerified"`
	// SelfRegistered marks accounts born on /register (purge + admin display).
	SelfRegistered bool `json:"selfRegistered"`
	// HasPassword is derived, never stored: an account born at an authority
	// holds no local password, and the console must say so rather than offer
	// to "reset" one that does not exist. The hash itself never travels.
	HasPassword bool `json:"hasPassword"`
	// PasswordChangedAt feeds the expiry rule (AUTH-10). Zero means NOT KNOWN,
	// not 1970: an account whose password predates the column must not be
	// expired at its next sign-in because the column says the epoch.
	PasswordChangedAt int64 `json:"passwordChangedAt,omitempty"`
	// PasswordTemporary: the password was issued by an administrator and has
	// not been replaced by its owner yet (CONSOLE-07). It stops working after
	// the policy's TemporaryHours.
	PasswordTemporary bool `json:"passwordTemporary,omitempty"`
	// Fields are the custom identity fields' values, by name. Read and written
	// like any other column; validated against the definitions by the caller
	// that saves, because only it knows what the settings say.
	Fields map[string]string `json:"fields,omitempty"`
	// The validity window, unix seconds, 0 = no bound on that side.
	ValidFrom  int64 `json:"validFrom,omitempty"`
	ValidUntil int64 `json:"validUntil,omitempty"`
	// BusinessAccess is the account's own working hours (TENANT-04,
	// Enterprise): set, they replace its organisations' and the gateway's, a
	// membership's or a group's own replacing them in turn. Inherited means
	// none of its own. Root is never held to one.
	BusinessAccess BusinessAccess `json:"businessAccess"`
	// Rev is the revision this row was READ at, carried back by a save so a
	// write built on a version somebody has replaced is refused. Zero means "I
	// read no version" and still wins - see rev.go.
	Rev int64 `json:"rev,omitempty"`
}

const userCols = `id, username, password_hash, fullname, email, enabled,
	root, dev, tenant_creator, infra_admin, app_admin, locale, scheme, timezone, currency,
	created_at, updated_at, last_connection_at, must_change_password, mfa_required,
	email_verified, self_registered, password_changed_at, password_temporary, fields, valid_from, valid_until, business_access, rev`

func scanUser(row interface{ Scan(...any) error }) (User, error) {
	var u User
	var fields, ba string
	err := row.Scan(&u.ID, &u.Username, &u.PasswordHash, &u.Fullname, &u.Email, &u.Enabled,
		&u.Root, &u.Dev, &u.TenantCreator, &u.InfraAdmin, &u.AppAdmin, &u.Locale, &u.Scheme, &u.Timezone, &u.Currency,
		&u.CreatedAt, &u.UpdatedAt, &u.LastConnectionAt, &u.MustChangePassword, &u.MFARequired,
		&u.EmailVerified, &u.SelfRegistered, &u.PasswordChangedAt, &u.PasswordTemporary, &fields, &u.ValidFrom, &u.ValidUntil, &ba, &u.Rev)
	u.Fields = decodeFields(fields)
	u.BusinessAccess = decodeBusinessAccess(ba)
	// Derived here so every read carries it and no caller has to remember: the
	// hash is json:"-", this boolean is what the console is allowed to know.
	u.HasPassword = u.PasswordHash != ""
	return u, err
}

// CreateUser inserts a new user.
func (s *Store) CreateUser(ctx context.Context, u User) error {
	if err := validTristate(u.MFARequired); err != nil {
		return fmt.Errorf("store: create user %q: mfaRequired: %w", u.Username, err)
	}
	now := time.Now().Unix()
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO users (id, username, password_hash, fullname, email, enabled,
		   root, dev, tenant_creator, infra_admin, app_admin, locale, timezone, currency,
		   created_at, updated_at, must_change_password, mfa_required,
		   email_verified, self_registered, fields, valid_from, valid_until,
		   password_changed_at, password_temporary, business_access, rev)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1)`,
		u.ID, u.Username, u.PasswordHash, u.Fullname, u.Email, u.Enabled,
		u.Root, u.Dev, u.TenantCreator, u.InfraAdmin, u.AppAdmin, u.Locale, u.Timezone, u.Currency,
		now, now, u.MustChangePassword, u.MFARequired,
		u.EmailVerified, u.SelfRegistered, encodeFields(u.Fields), u.ValidFrom, u.ValidUntil,
		// A password set at creation has a known age from now on; and one an
		// administrator issued (must change) is temporary (CONSOLE-07).
		changedAt(u.PasswordHash, now), u.PasswordHash != "" && u.MustChangePassword,
		encodeBusinessAccess(u.BusinessAccess))
	if err != nil {
		return fmt.Errorf("store: create user %q: %w", u.Username, err)
	}
	return nil
}

// UpdateUser saves the editable identity fields and superpower flags of an
// existing user. The password travels through SetUserPassword only.
func (s *Store) UpdateUser(ctx context.Context, u User) error {
	if err := validTristate(u.MFARequired); err != nil {
		return fmt.Errorf("store: update user %q: mfaRequired: %w", u.Username, err)
	}
	// See rev.go: a write built on a version somebody has replaced is refused.
	if err := s.checkRev(ctx, "users", "account", u.ID, u.Rev); err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE users SET username = ?, fullname = ?, email = ?, enabled = ?,
		   root = ?, dev = ?, tenant_creator = ?, infra_admin = ?, app_admin = ?,
		   locale = ?, timezone = ?, currency = ?, mfa_required = ?, updated_at = ?,
		   fields = ?, valid_from = ?, valid_until = ?, business_access = ?, rev = rev + 1
		 WHERE id = ?`,
		u.Username, u.Fullname, u.Email, u.Enabled,
		u.Root, u.Dev, u.TenantCreator, u.InfraAdmin, u.AppAdmin, u.Locale, u.Timezone, u.Currency,
		u.MFARequired, time.Now().Unix(), encodeFields(u.Fields), u.ValidFrom, u.ValidUntil,
		encodeBusinessAccess(u.BusinessAccess), u.ID)
	if err != nil {
		return fmt.Errorf("store: update user %q: %w", u.Username, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("store: update user %q: %w", u.ID, sql.ErrNoRows)
	}
	// A disabled account keeps no device: enabling it again means pairing again.
	if !u.Enabled {
		return s.dropMobilePairings(ctx, "account "+u.ID, "user_id = ?", u.ID)
	}
	return nil
}

// RehashUserPassword replaces a hash by a stronger one of the SAME password
// (SEC-05): at sign-in, the only moment the clear password is known. Not a
// change of password, so none of what a change does - no history row, no new
// changed-at (which would restart the expiry), no forced step cleared. A
// compare-and-swap on the old hash: a password changed meanwhile wins.
func (s *Store) RehashUserPassword(ctx context.Context, id, oldHash, newHash string) (bool, error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE users SET password_hash = ? WHERE id = ? AND password_hash = ?`, newHash, id, oldHash)
	if err != nil {
		return false, fmt.Errorf("store: rehash password for user %q: %w", id, err)
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// changedAt is when a password set at creation was set: now, or not known
// when there is none.
func changedAt(hash string, now int64) int64 {
	if hash == "" {
		return 0
	}
	return now
}

// TemporaryPasswordExpired says whether an administrator-issued password has
// outlived hours (CONSOLE-07). Checked at sign-in, like the age limit; zero
// hours means a temporary password never expires.
func (u User) TemporaryPasswordExpired(hours int, now time.Time) bool {
	if !u.PasswordTemporary || hours <= 0 || u.PasswordHash == "" {
		return false
	}
	issued := u.PasswordChangedAt
	if issued <= 0 {
		issued = u.CreatedAt
	}
	return now.Sub(time.Unix(issued, 0)) > time.Duration(hours)*time.Hour
}

// SetUserPassword replaces a user's password hash. mustChange marks the new
// password as temporary (an admin reset - the next login forces the
// update-password step); a user changing their own password clears it.
//
// The OUTGOING hash is remembered here, and the change is stamped, so the
// history and expiry rules (AUTH-10) hold wherever a password is set: the
// profile, a reset link, the forced change, an admin reset. Doing it in the
// four callers instead would mean four chances to forget, and the one that
// forgot would be the hole.
func (s *Store) SetUserPassword(ctx context.Context, id, passwordHash string, mustChange bool) error {
	now := time.Now().Unix()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: set password for user %q: %w", id, err)
	}
	defer func() { _ = tx.Rollback() }()

	var previous string
	if err := tx.QueryRowContext(ctx, `SELECT password_hash FROM users WHERE id = ?`, id).
		Scan(&previous); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("store: set password for user %q: %w", id, sql.ErrNoRows)
		}
		return fmt.Errorf("store: set password for user %q: %w", id, err)
	}
	// An account born at an authority has no local hash to remember, and the
	// same password set twice in a row would otherwise be filed twice.
	if previous != "" && previous != passwordHash {
		if _, err := tx.ExecContext(ctx,
			// In MILLISECONDS, unlike the users' changed-at: this column only
			// orders the history, and at a second's resolution two changes in
			// one second tied - the newest was then picked by the hash, at
			// random, and a password out of the window could still be refused.
			`INSERT INTO password_history (user_id, password_hash, changed_at) VALUES (?, ?, ?)`,
			id, previous, time.Now().UnixMilli()); err != nil {
			return fmt.Errorf("store: set password for user %q: %w", id, err)
		}
		// Trimmed to the ceiling the policy can ask for: history is a rule
		// about the RECENT past, and rows nobody will ever compare against are
		// hashes kept for no reason.
		if _, err := tx.ExecContext(ctx,
			// By the hash, because this table has no id of its own and rowid
			// is SQLite's alone. Not by changed_at: it has a second's
			// resolution, and several passwords changed within one second
			// would share a value - the subquery would then keep every row of
			// that second instead of the count asked for, and a password long
			// out of the window would go on being refused.
			`DELETE FROM password_history WHERE user_id = ? AND password_hash NOT IN (
			   SELECT password_hash FROM password_history WHERE user_id = ?
			   ORDER BY changed_at DESC, password_hash DESC LIMIT ?)`,
			id, id, maxPasswordHistory); err != nil {
			return fmt.Errorf("store: set password for user %q: %w", id, err)
		}
	}
	res, err := tx.ExecContext(ctx,
		`UPDATE users SET password_hash = ?, must_change_password = ?, password_temporary = ?, password_changed_at = ?, updated_at = ? WHERE id = ?`,
		passwordHash, mustChange, mustChange, now, now, id)
	if err != nil {
		return fmt.Errorf("store: set password for user %q: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("store: set password for user %q: %w", id, sql.ErrNoRows)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: set password for user %q: %w", id, err)
	}
	return nil
}

// maxPasswordHistory is the ceiling PasswordPolicy.Sanitize enforces: the
// table never holds more than a policy could ever ask to compare.
const maxPasswordHistory = 24

// SetMustChangePassword makes an account change its password at the next
// sign-in, KEEPING the one it has. Distinct from a reset, which replaces the
// password with a temporary one somebody then has to carry to its owner.
func (s *Store) SetMustChangePassword(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE users SET must_change_password = ?, updated_at = ? WHERE id = ? AND password_hash != ''`,
		true, time.Now().Unix(), id)
	if err != nil {
		return fmt.Errorf("store: flag password change for user %q: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("store: flag password change for user %q: %w", id, sql.ErrNoRows)
	}
	return nil
}

// SetMustChangePasswordForAll flags every LOCAL account and returns how many.
// except is spared - the administrator firing this from the console.
//
// Accounts with no local password are left alone: their credentials live at
// their authority, and sending them to a change page would be sending them to
// a form that cannot help them.
func (s *Store) SetMustChangePasswordForAll(ctx context.Context, except string) (int64, error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE users SET must_change_password = ?, updated_at = ? WHERE password_hash != '' AND id != ?`,
		true, time.Now().Unix(), except)
	if err != nil {
		return 0, fmt.Errorf("store: flag password change for every account: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// RecentPasswordHashes returns the last n retired hashes for a user, newest
// first. The COMPARISON lives in the auth layer: bcrypt is how a password is
// checked, not how it is stored, and the store has no business holding that
// opinion.
func (s *Store) RecentPasswordHashes(ctx context.Context, userID string, n int) ([]string, error) {
	if n <= 0 {
		return nil, nil
	}
	if n > maxPasswordHistory {
		n = maxPasswordHistory
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT password_hash FROM password_history WHERE user_id = ?
		 ORDER BY changed_at DESC, password_hash DESC LIMIT ?`, userID, n)
	if err != nil {
		return nil, fmt.Errorf("store: password history for user %q: %w", userID, err)
	}
	out, err := scanStrings(rows)
	if err != nil {
		return nil, fmt.Errorf("store: password history for user %q: %w", userID, err)
	}
	return out, nil
}

// AnotherRootThan says whether an enabled root other than id exists: the
// question asked before demoting, disabling or deleting a root, answered by
// counting rather than by reading every account.
func (s *Store) AnotherRootThan(ctx context.Context, id string) (bool, error) {
	var n int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM users WHERE root = ? AND enabled = ? AND id <> ?`, true, true, id).Scan(&n); err != nil {
		return false, fmt.Errorf("store: look for another root than %q: %w", id, err)
	}
	return n > 0, nil
}

// DeleteUser removes a user (memberships and sessions cascade) and reports
// whether it existed.
func (s *Store) DeleteUser(ctx context.Context, id string) (bool, error) {
	s.queueOIDCLogouts(ctx, OIDCLogoutAccount, false, `user_id = ?`, id)
	gone := false
	err := s.inTx(ctx, "delete user "+id, func(tx *transaction) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, id)
		if err != nil {
			return fmt.Errorf("store: delete user %q: %w", id, err)
		}
		n, _ := res.RowsAffected()
		gone = n > 0
		if !gone {
			return nil
		}
		return dropMobilePairingsOn(ctx, tx, "account "+id, "user_id = ?", id)
	})
	if err != nil || !gone {
		return false, err
	}
	s.sessionsChanged()
	// After the commit, on its own: a pending sign-in approval lives minutes
	// and answers to nobody once the account is gone, so one left behind by a
	// failure here is noise rather than a device that still opens something.
	if err := s.dropLoginApprovals(ctx, id); err != nil {
		return true, err
	}
	return true, nil
}

// ListUsers returns every user ordered by username.
func (s *Store) ListUsers(ctx context.Context) ([]User, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+userCols+` FROM users ORDER BY username ASC`)
	if err != nil {
		return nil, fmt.Errorf("store: list users: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var users []User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan user: %w", err)
		}
		users = append(users, u)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list users: %w", err)
	}
	return users, nil
}

// GetUserByUsername returns the user or sql.ErrNoRows wrapped.
func (s *Store) GetUserByUsername(ctx context.Context, username string) (User, error) {
	u, err := scanUser(s.db.QueryRowContext(ctx,
		`SELECT `+userCols+` FROM users WHERE username = ?`, username))
	if err != nil {
		return User{}, fmt.Errorf("store: get user %q: %w", username, err)
	}
	return u, nil
}

// SanitizeAvatar validates a profile photo: an image data URI (png, jpeg or
// webp - a photo, not a logo) of reasonable size; "" clears it. It lands in a
// src attribute, nothing else may.
func SanitizeAvatar(avatar string) error {
	if avatar == "" {
		return nil
	}
	if len(avatar) > 300_000 {
		return fmt.Errorf("avatar is too large (%d bytes): keep it under ~200 KiB", len(avatar))
	}
	for _, prefix := range []string{"data:image/png;base64,", "data:image/jpeg;base64,", "data:image/webp;base64,"} {
		if strings.HasPrefix(avatar, prefix) {
			return nil
		}
	}
	return fmt.Errorf("avatar must be a base64 data URI of type png, jpeg or webp")
}

// SetUserAvatar stores (or clears, with "") a user's profile photo. The
// avatar lives in its own column and is only ever read on demand - user
// LISTS never carry it.
func (s *Store) SetUserAvatar(ctx context.Context, id, avatar string) error {
	if err := SanitizeAvatar(avatar); err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE users SET avatar = ? WHERE id = ?`, avatar, id)
	if err != nil {
		return fmt.Errorf("store: set avatar: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoRows
	}
	return nil
}

// SetUserLocale stores a user's own language (self-service, from the language
// menu of the injected user button - I18N-04). The CODE is validated by the
// caller against the application's offer; "" is allowed here and means "follow
// the browser", which is what a user who never chose has.
func (s *Store) SetUserLocale(ctx context.Context, id, locale string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE users SET locale = ? WHERE id = ?`, strings.TrimSpace(locale), id)
	if err != nil {
		return fmt.Errorf("store: set locale: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoRows
	}
	return nil
}

// Schemes are the colour-scheme choices a person may store. "" is the fourth
// and the default: follow the system, which is what someone who never chose
// has - and what "auto" means on the pages.
var Schemes = []string{"light", "dark"}

// SetUserScheme stores a user's own light/dark choice (self-service, from the
// scheme switch of the flow pages and of the injected user button - THEME-05).
// "" is allowed and means "follow the system".
func (s *Store) SetUserScheme(ctx context.Context, id, scheme string) error {
	scheme = strings.TrimSpace(scheme)
	if scheme == "auto" {
		// What the pages call auto is what the account calls nothing: storing
		// the word would make "chose to follow the system" and "never chose"
		// two different states nobody can tell apart.
		scheme = ""
	}
	if scheme != "" && !slices.Contains(Schemes, scheme) {
		return fmt.Errorf("store: set scheme %q: allowed are %s, or empty to follow the system",
			scheme, strings.Join(Schemes, ", "))
	}
	res, err := s.db.ExecContext(ctx, `UPDATE users SET scheme = ? WHERE id = ?`, scheme, id)
	if err != nil {
		return fmt.Errorf("store: set scheme: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoRows
	}
	return nil
}

// SetUserTimezone stores a user's own timezone (self-service, from the profile
// page). The NAME is validated by the caller against the platform's zone
// database; empty is "no choice": the screens use the browser's zone.
func (s *Store) SetUserTimezone(ctx context.Context, id, tz string) error {
	tz = strings.TrimSpace(tz)
	res, err := s.db.ExecContext(ctx, `UPDATE users SET timezone = ? WHERE id = ?`, tz, id)
	if err != nil {
		return fmt.Errorf("store: set timezone: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoRows
	}
	return nil
}

// SetUserCurrency stores a user's own currency (self-service, from the profile
// page). The code is validated by the caller (ValidCurrency); empty is "no
// choice".
func (s *Store) SetUserCurrency(ctx context.Context, id, code string) error {
	code = strings.TrimSpace(code)
	res, err := s.db.ExecContext(ctx, `UPDATE users SET currency = ? WHERE id = ?`, code, id)
	if err != nil {
		return fmt.Errorf("store: set currency: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoRows
	}
	return nil
}

// GetUserAvatar returns the user's photo data URI ("" = none).
func (s *Store) GetUserAvatar(ctx context.Context, id string) (string, error) {
	var avatar string
	err := s.db.QueryRowContext(ctx, `SELECT avatar FROM users WHERE id = ?`, id).Scan(&avatar)
	if err != nil {
		return "", fmt.Errorf("store: get avatar: %w", err)
	}
	return avatar, nil
}

// GetUserByID returns the user or an error wrapping sql.ErrNoRows.
func (s *Store) GetUserByID(ctx context.Context, id string) (User, error) {
	u, err := scanUser(s.db.QueryRowContext(ctx,
		`SELECT `+userCols+` FROM users WHERE id = ?`, id))
	if err != nil {
		return User{}, fmt.Errorf("store: get user id %q: %w", id, err)
	}
	return u, nil
}

// TouchLastConnection stamps a successful login (AUTH-13 will build on it).
func (s *Store) TouchLastConnection(ctx context.Context, id string) error {
	if _, err := s.db.ExecContext(ctx,
		`UPDATE users SET last_connection_at = ? WHERE id = ?`, time.Now().Unix(), id); err != nil {
		return fmt.Errorf("store: touch last connection of %q: %w", id, err)
	}
	return nil
}

// CountUsers reports how many users exist (admin seed decision).
func (s *Store) CountUsers(ctx context.Context) (int, error) {
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&n); err != nil {
		return 0, fmt.Errorf("store: count users: %w", err)
	}
	return n, nil
}

// Session is the persisted server-side state behind an opaque cookie. Only a
// hash of the token is stored - a database leak reveals no usable cookies.
// TenantID is the active tenant (TENANT-03): "" when the user has no
// membership or has not selected one yet.
type Session struct {
	TokenHash string
	UserID    string
	TenantID  string
	// GroupID is the ACTIVE group when the tenant's effective group mode is
	// SINGLE (RBAC-03): "" = none chosen (or cumulative mode). Reset on every
	// tenant change - groups are per tenant.
	GroupID string
	Pending string // login-flow step to complete ("" = none - AUTH-05)
	// Next is the post-login destination, carried on the session across the
	// multi-step flow so it need not ride in the URL. Validated (safeNext) before
	// it is stored, immutable by the client thereafter.
	Next      string
	ExpiresAt int64 // unix seconds
	// Method is how the FIRST factor was answered: it rides across the login
	// steps so the history can name it at the end.
	Method string
	// TTL is the lifetime this session was issued with, in seconds - the
	// value RESOLVED at login (membership, then tenant, then global). Kept on
	// the row because the deadline slides: every request pushes ExpiresAt to
	// now + TTL, and the resolution that produced it is not available on the
	// hot path.
	TTL int64
	// Plane isolates the two ports' sessions: cookies are not port-scoped, so
	// each plane uses its own cookie name AND every resolve checks the plane -
	// a data-plane token pasted into the admin cookie dies here.
	Plane string // "data" | "admin"
	// CreatedAt, IP and Agent are what a list of sessions shows: when it was
	// opened, from where, with which browser (AUTH-14). Set at issue.
	CreatedAt int64
	IP        string
	Agent     string
	// The three fields below are NOT columns: they exist only on the session
	// SYNTHESIZED for an "Authorization: Bearer" call, and they are what tells
	// the guard that this caller is a token rather than a person - which token
	// (the audit names it, MCP-03) and how far it may go (MCP-02).
	TokenID    string
	TokenName  string
	TokenScope string
	// HoursUntil is when the working hours this session was let in under
	// close (TENANT-04), unix seconds, 0 = no window: the sliding deadline
	// never goes past it.
	HoursUntil int64
	// PairingID is the paired device whose app opened the session (MOBILE-02),
	// "" for a sign-in. Removing the pairing ends the session.
	PairingID string
}

// CreateSession persists a session.
func (s *Store) CreateSession(ctx context.Context, sess Session) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO sessions (token_hash, user_id, tenant_id, group_id, pending, next, method, expires_at, ttl, plane, created_at, ip, agent, hours_until, pairing_id)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		sess.TokenHash, sess.UserID, sess.TenantID, sess.GroupID, sess.Pending, sess.Next, sess.Method, sess.ExpiresAt, sess.TTL, sess.Plane,
		sess.CreatedAt, sess.IP, sess.Agent, sess.HoursUntil, sess.PairingID)
	if err != nil {
		return fmt.Errorf("store: create session: %w", err)
	}
	s.sessionsChanged()
	return nil
}

// GetSession returns the session for a token hash, or an error wrapping
// sql.ErrNoRows when absent (revoked or never issued).
func (s *Store) GetSession(ctx context.Context, tokenHash string) (Session, error) {
	var sess Session
	err := s.db.QueryRowContext(ctx,
		`SELECT token_hash, user_id, tenant_id, group_id, pending, next, method, expires_at, ttl, plane, hours_until, pairing_id FROM sessions WHERE token_hash = ?`, tokenHash).
		Scan(&sess.TokenHash, &sess.UserID, &sess.TenantID, &sess.GroupID, &sess.Pending, &sess.Next, &sess.Method, &sess.ExpiresAt, &sess.TTL, &sess.Plane, &sess.HoursUntil, &sess.PairingID)
	if err != nil {
		return Session{}, fmt.Errorf("store: get session: %w", err)
	}
	return sess, nil
}

// ExtendSession pushes a session's deadline. The WHERE clause carries the
// expiry the caller believed in: a session another node (or a logout) has
// already ended must not come back to life because a request was in flight.
func (s *Store) ExtendSession(ctx context.Context, tokenHash string, was, until int64) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE sessions SET expires_at = ? WHERE token_hash = ? AND expires_at = ?`, until, tokenHash, was)
	if err != nil {
		return fmt.Errorf("store: extend session: %w", err)
	}
	return nil
}

// SetSessionPending records the login-flow step a session still has to
// complete; "" marks the flow done (AUTH-05).
func (s *Store) SetSessionPending(ctx context.Context, tokenHash, pending string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE sessions SET pending = ? WHERE token_hash = ?`, pending, tokenHash)
	if err != nil {
		return fmt.Errorf("store: set session pending: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("store: set session pending: %w", sql.ErrNoRows)
	}
	s.sessionsChanged()
	return nil
}

// SetSessionTenant records the active tenant of a session (login with a single
// membership, or the select-tenant page - TENANT-03).
func (s *Store) SetSessionTenant(ctx context.Context, tokenHash, tenantID string) error {
	// Groups are PER TENANT: changing the tenant always resets the active
	// group - the handler re-runs the group decision for the new tenant.
	res, err := s.db.ExecContext(ctx,
		`UPDATE sessions SET tenant_id = ?, group_id = '' WHERE token_hash = ?`, tenantID, tokenHash)
	if err != nil {
		return fmt.Errorf("store: set session tenant: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("store: set session tenant: %w", sql.ErrNoRows)
	}
	// The applications this session reached were told who the person is under
	// the tenant it just left.
	s.queueOIDCLogouts(ctx, OIDCLogoutTenant, true, `session_hash = ? AND tenant_id <> ?`, tokenHash, tenantID)
	s.sessionsChanged()
	return nil
}

// SetSessionHours records when the working hours a session was let in under
// close (TENANT-04), 0 for no window, and brings its deadline back to that
// instant if it lies beyond. It answers the deadline the session now has.
func (s *Store) SetSessionHours(ctx context.Context, tokenHash string, until int64) (int64, error) {
	if _, err := s.db.ExecContext(ctx,
		`UPDATE sessions SET hours_until = ?,
		   expires_at = CASE WHEN ? > 0 AND expires_at > ? THEN ? ELSE expires_at END
		 WHERE token_hash = ?`, until, until, until, until, tokenHash); err != nil {
		return 0, fmt.Errorf("store: set session hours: %w", err)
	}
	var expires int64
	if err := s.db.QueryRowContext(ctx,
		`SELECT expires_at FROM sessions WHERE token_hash = ?`, tokenHash).Scan(&expires); err != nil {
		return 0, fmt.Errorf("store: set session hours: %w", err)
	}
	s.sessionsChanged()
	return expires, nil
}

// SetSessionGroup records the ACTIVE group of a session (SINGLE mode,
// RBAC-03). The handler validates membership of the group beforehand.
func (s *Store) SetSessionGroup(ctx context.Context, tokenHash, groupID string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE sessions SET group_id = ? WHERE token_hash = ?`, groupID, tokenHash)
	if err != nil {
		return fmt.Errorf("store: set session group: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("store: set session group: %w", sql.ErrNoRows)
	}
	// The active group decides the roles: what the applications were told
	// no longer holds.
	s.queueOIDCLogouts(ctx, OIDCLogoutRights, true, `session_hash = ?`, tokenHash)
	return nil
}

// DeleteSessionsForUser revokes EVERY session of a user (both planes) - a
// password reset kills whatever a possible intruder still holds.
func (s *Store) DeleteSessionsForUser(ctx context.Context, userID string) (int64, error) {
	s.queueOIDCLogouts(ctx, OIDCLogoutAccount, false, `user_id = ?`, userID)
	res, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ?`, userID)
	if err != nil {
		return 0, fmt.Errorf("store: delete sessions for %q: %w", userID, err)
	}
	n, _ := res.RowsAffected()
	if n > 0 {
		s.sessionsChanged()
	}
	return n, nil
}

// SessionID is the public name of a session: the head of its token's hash.
// Never the token, never the whole hash - a list shows it and a revoke button
// sends it back, and neither is enough to forge a cookie. Sixteen hex digits
// are sixty-four bits: no two live sessions share one.
func SessionID(tokenHash string) string {
	if len(tokenHash) < 16 {
		return tokenHash
	}
	return tokenHash[:16]
}

// SessionInfo is one live session as a list shows it (AUTH-14, CONSOLE-08).
type SessionInfo struct {
	ID         string `json:"id"`
	UserID     string `json:"userId"`
	Username   string `json:"username"`
	Plane      string `json:"plane"`
	TenantID   string `json:"tenantId,omitempty"`
	TenantName string `json:"tenantName,omitempty"`
	CreatedAt  int64  `json:"createdAt"`
	ExpiresAt  int64  `json:"expiresAt"`
	IP         string `json:"ip,omitempty"`
	Agent      string `json:"agent,omitempty"`
	// Pending is a sign-in step still owed: the session exists, it opens nothing yet.
	Pending string `json:"pending,omitempty"`
	hash    string
}

// SessionFilter narrows ListSessions. Search matches the username.
type SessionFilter struct {
	UserID string
	Plane  string
	// Tenants narrows to sessions whose active organisation is one of these
	// (an organisation's administrator), when Narrowed. A session with no
	// active organisation belongs to none of them.
	Tenants  []string
	Narrowed bool
	Search   string
	Limit    int
	Offset   int
}

// ListSessions lists the live sessions, newest first, and how many match.
func (s *Store) ListSessions(ctx context.Context, f SessionFilter, now int64) ([]SessionInfo, int, error) {
	where := []string{"s.expires_at >= ?"}
	args := []any{now}
	if f.UserID != "" {
		where = append(where, "s.user_id = ?")
		args = append(args, f.UserID)
	}
	if f.Plane != "" {
		where = append(where, "s.plane = ?")
		args = append(args, f.Plane)
	}
	if q := strings.TrimSpace(f.Search); q != "" {
		where = append(where, `LOWER(u.username) LIKE ? ESCAPE '\'`)
		args = append(args, likeContains(strings.ToLower(q)))
	}
	if f.Narrowed {
		if len(f.Tenants) == 0 {
			where = append(where, "1 = 0")
		} else {
			where = append(where, "s.tenant_id IN ("+placeholders(len(f.Tenants))+")")
			for _, t := range f.Tenants {
				args = append(args, t)
			}
		}
	}
	from := ` FROM sessions s JOIN users u ON u.id = s.user_id LEFT JOIN tenants t ON t.id = s.tenant_id
	          WHERE ` + strings.Join(where, " AND ")
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*)`+from, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("store: count sessions: %w", err)
	}
	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT s.token_hash, s.user_id, u.username, s.plane, s.tenant_id, COALESCE(t.name, ''),
		        s.created_at, s.expires_at, s.ip, s.agent, s.pending`+from+
			` ORDER BY s.created_at DESC, s.token_hash LIMIT ? OFFSET ?`,
		append(args, limit, f.Offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("store: list sessions: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []SessionInfo
	for rows.Next() {
		var si SessionInfo
		if err := rows.Scan(&si.hash, &si.UserID, &si.Username, &si.Plane, &si.TenantID, &si.TenantName,
			&si.CreatedAt, &si.ExpiresAt, &si.IP, &si.Agent, &si.Pending); err != nil {
			return nil, 0, fmt.Errorf("store: list sessions: %w", err)
		}
		si.ID = SessionID(si.hash)
		out = append(out, si)
	}
	return out, total, rows.Err()
}

// SessionRef is one session found by its public id: its key in the store,
// whose it is, on which plane, in which tenant.
type SessionRef struct {
	Hash, UserID, Plane, TenantID string
}

// sessionIDShape is a public session id: the first sixteen hex digits of the
// token's hash (SessionID).
var sessionIDShape = regexp.MustCompile(`^[0-9a-f]{16}$`)

// SessionByID finds a session by its public id, or an error wrapping
// sql.ErrNoRows. The id is checked against its shape before it reaches SQL:
// it used to be matched with LIKE id||'%', where a "%" or "_" in a sent id
// was a wildcard.
func (s *Store) SessionByID(ctx context.Context, id string) (SessionRef, error) {
	if !sessionIDShape.MatchString(id) {
		return SessionRef{}, fmt.Errorf("store: session %q: a session id is 16 lowercase hex digits: %w", id, sql.ErrNoRows)
	}
	var ref SessionRef
	err := s.db.QueryRowContext(ctx,
		`SELECT token_hash, user_id, plane, tenant_id FROM sessions WHERE substr(token_hash, 1, 16) = ?`, id).
		Scan(&ref.Hash, &ref.UserID, &ref.Plane, &ref.TenantID)
	if err != nil {
		return SessionRef{}, fmt.Errorf("store: session %q: %w", id, err)
	}
	return ref, nil
}

// SessionHashByID finds a live session by its public id, and whose it is.
func (s *Store) SessionHashByID(ctx context.Context, id string) (hash, userID, plane string, err error) {
	ref, err := s.SessionByID(ctx, id)
	return ref.Hash, ref.UserID, ref.Plane, err
}

// DeletePairingSessions ends every session a paired device's app opened
// (MOBILE-02) and returns their token hashes, so the caches can drop them.
func (s *Store) DeletePairingSessions(ctx context.Context, pairingID string) ([]string, error) {
	if pairingID == "" {
		return nil, nil
	}
	rows, err := s.db.QueryContext(ctx, `SELECT token_hash FROM sessions WHERE pairing_id = ?`, pairingID)
	if err != nil {
		return nil, fmt.Errorf("store: the sessions of device %q: %w", pairingID, err)
	}
	var hashes []string
	for rows.Next() {
		var h string
		if err := rows.Scan(&h); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("store: the sessions of device %q: %w", pairingID, err)
		}
		hashes = append(hashes, h)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: the sessions of device %q: %w", pairingID, err)
	}
	for _, h := range hashes {
		s.queueOIDCLogouts(ctx, OIDCLogoutSignOut, false, `session_hash = ?`, h)
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE pairing_id = ?`, pairingID); err != nil {
		return nil, fmt.Errorf("store: end the sessions of device %q: %w", pairingID, err)
	}
	if len(hashes) > 0 {
		s.sessionsChanged()
	}
	return hashes, nil
}

// DeleteSession revokes a single session. Deleting an absent session is not
// an error.
func (s *Store) DeleteSession(ctx context.Context, tokenHash string) error {
	s.queueOIDCLogouts(ctx, OIDCLogoutSignOut, false, `session_hash = ?`, tokenHash)
	if _, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, tokenHash); err != nil {
		return fmt.Errorf("store: delete session: %w", err)
	}
	s.sessionsChanged()
	return nil
}

// PurgeExpiredSessions removes every session past its expiry (TTL upkeep,
// STORE-04) and reports how many were removed.
func (s *Store) PurgeExpiredSessions(ctx context.Context, now int64) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at < ?`, now)
	if err != nil {
		return 0, fmt.Errorf("store: purge sessions: %w", err)
	}
	n, _ := res.RowsAffected()
	if n > 0 {
		s.sessionsChanged()
	}
	return n, nil
}

// addMissingColumns brings an existing database up to the schema above.
//
// Design phase: columns come and go, and nobody writes a migration for each
// one. But CREATE TABLE IF NOT EXISTS does nothing to a table that already
// exists, so a database created two weeks ago keeps the columns it was born
// with and fails at the worst moment - an INSERT naming a column that is not
// there, surfacing as an SQL error three layers up.
//
// So the schema itself is the reference: it is applied to an in-memory
// database, the two are compared table by table, and whatever is missing is
// added. Nothing is ever dropped or rewritten - a column that disappears from
// the schema simply stays behind, unused, which costs nothing and loses no
// data.
func (s *Store) addMissingColumns() error {
	// The reference is the schema THIS BUILD carries, read from a throwaway
	// SQLite: we are only parsing our own DDL, so it stays SQLite whatever the
	// live database is. What has to be dialectal is reading the LIVE one.
	raw, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return fmt.Errorf("store: reference schema: %w", err)
	}
	defer func() { _ = raw.Close() }()
	if _, err := raw.Exec(schemaSQL); err != nil {
		return fmt.Errorf("store: reference schema: %w", err)
	}
	ref := &database{DB: raw, dialect: dialectSQLite}
	tables, err := ref.tableNames()
	if err != nil {
		return err
	}
	for _, table := range tables {
		want, err := ref.columnsOf(table)
		if err != nil {
			return err
		}
		got, err := s.db.columnsOf(table)
		if err != nil {
			return err
		}
		have := make(map[string]bool, len(got))
		for _, c := range got {
			have[c.name] = true
		}
		for _, c := range want {
			if have[c.name] {
				continue
			}
			// SQLite refuses ADD COLUMN for NOT NULL without a default, and for
			// anything unique or primary. Those need a fresh database, and
			// saying so beats a raw SQLite error.
			if _, err := s.db.Exec(`ALTER TABLE ` + table + ` ADD COLUMN ` + c.definition()); err != nil {
				return fmt.Errorf("store: %s.%s could not be added to this database "+
					"(delete the data directory to start from the current schema): %w", table, c.name, err)
			}
			slog.Info("schema caught up", "table", table, "column", c.name)
		}
	}
	return nil
}

type column struct {
	name     string
	dataType string
	notNull  bool
	dflt     sql.NullString
}

// definition rebuilds what ALTER TABLE ADD COLUMN needs from what PRAGMA
// table_info reports.
func (c column) definition() string {
	def := c.name + " " + c.dataType
	if c.notNull {
		def += " NOT NULL"
	}
	if c.dflt.Valid {
		def += " DEFAULT " + c.dflt.String
	}
	return def
}

// SpokenLanguages is every language this gateway's routes say they are written
// in, deduplicated and sorted.
//
// THE OFFER IS DERIVED, never declared. It used to be a setting - a pool an
// operator typed into a screen - with each route subtracting from it, and that
// asked somebody to know something nobody knows: what a gateway speaks. The
// applications behind it know, one at a time, and they are what gets deployed.
// Deriving it means a route that arrives speaking Polish makes the sign-in page
// offer Polish, and a route that leaves takes its language with it.
//
// Disabled routes are out: a route nobody can reach speaks to nobody. Case is
// folded for the comparison and the first spelling seen is the one kept, since
// a tag is compared case-insensitively but displayed as written.
func (s *Store) SpokenLanguages(ctx context.Context) ([]string, error) {
	routes, err := s.ListRoutes(ctx)
	if err != nil {
		return nil, err
	}
	seen := map[string]string{}
	for _, r := range routes {
		if !r.Enabled || r.Locales == nil {
			continue
		}
		for _, code := range r.Locales.Speaks {
			code = strings.TrimSpace(code)
			if code == "" {
				continue
			}
			if _, already := seen[strings.ToLower(code)]; !already {
				seen[strings.ToLower(code)] = code
			}
		}
	}
	out := make([]string, 0, len(seen))
	for _, code := range seen {
		out = append(out, code)
	}
	sort.Strings(out)
	return out, nil
}
