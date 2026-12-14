package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/softwarity/meerkat/internal/m3color"
	"github.com/softwarity/meerkat/internal/vault"
)

// The ledger: what a CREATE cannot say.
//
// Two halves keep a database current, and they answer different questions.
//
// The ADDITIVE half runs on every start and needs no ledger: the build's own
// DDL is applied with CREATE TABLE IF NOT EXISTS, then addMissingColumns adds
// any column the live database has not got. A new table, a new column, a new
// index - all of it lands without anybody writing a step, which is why the
// design phase needed nothing else.
//
// The other half is everything that half cannot express: a column renamed, a
// type changed, a value reshaped, a row backfilled, something dropped. Those
// are ORDERED, run ONCE, and recorded as they go - so an upgrade interrupted
// halfway resumes where it stopped rather than starting over on a database
// that is already part way there.
//
// THE DAY HAS COME. This comment used to say the ledger was empty because no
// version had ever shipped, and that every non-additive change would be a step
// here from the first release on. v1.0.0 shipped on 2026-10-02 and v71 is the
// first such change, so the first step is below.
//
// The two halves run in this order: the build's own DDL, then the ledger, then
// the additive top-up (see migrate). A step that rebuilds a table has to come
// before anything tries to add columns to the shape it is replacing.
type migration struct {
	// Version is what the database is stamped with once this step has run. It
	// must be greater than the schemaVersion of the build that shipped before
	// it, and the steps must be in increasing order.
	Version int
	// Name says what it does, in the log line an operator reads while their
	// gateway is down for the length of it.
	Name string
	Up   func(ctx context.Context, tx *transaction) error
}

var migrations = []migration{
	{Version: 71, Name: "a role is its name", Up: rolesKeyedByName},
	{Version: 73, Name: "certificates are a pool, placed on planes", Up: certificatesPlaced},
	{Version: 77, Name: "a theme is its source colours", Up: themesFromColours},
	{Version: 80, Name: "a route's custom code is an ordered list", Up: injectionsFromBlocks},
	{Version: 83, Name: "the signing keys are sealed", Up: signingKeysSealed},
	{Version: 90, Name: "the internal plane keeps asking for the tokens it handed out", Up: internalAccessKept},
	{Version: 95, Name: "a zone nobody chose follows the browser", Up: zoneUnchosen},
	{Version: 102, Name: "a notification has one id for its sender", Up: notificationRefs},
	{Version: 103, Name: "an application's secret is recognised by its hash, not its start", Up: oidcSecretFingerprints},
	{Version: 110, Name: "a device's single-use address names its pairing", Up: pairingTokensNamePairing},
	{Version: 113, Name: "an authority's second factor is an exemption", Up: providersExemptFromMFA},
	{Version: 120, Name: "groups leave with the membership", Up: groupsOfFormerMembersDropped},
}

// groupsOfFormerMembersDropped removes the groups still held by accounts that
// are no longer members of the tenant (v120). Removing a member used to leave
// its groups behind: the members' table showed them ticked on an account that
// was out, and they came back the day it joined again.
func groupsOfFormerMembersDropped(ctx context.Context, tx *transaction) error {
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM member_groups WHERE NOT EXISTS (
		   SELECT 1 FROM memberships m
		   WHERE m.user_id = member_groups.user_id AND m.tenant_id = member_groups.tenant_id)`); err != nil {
		return fmt.Errorf("groups of former members: %w", err)
	}
	return nil
}

// providersExemptFromMFA turns an authority's tri-state second-factor policy
// into an exemption (v113). "no" said Meerkat's own factor was not asked after
// a sign-in through it: that is an exemption. "" (inherit) and "yes" both let
// Meerkat's rules decide, which is what not exempt means now. The column it
// needs is added here: the additive pass runs after the ledger.
func providersExemptFromMFA(ctx context.Context, tx *transaction) error {
	old, err := tx.hasColumn(ctx, "auth_providers", "mfa_required")
	if err != nil || !old {
		return err
	}
	has, err := tx.hasColumn(ctx, "auth_providers", "mfa_exempt")
	if err != nil {
		return err
	}
	var steps []string
	if !has {
		steps = append(steps, `ALTER TABLE auth_providers ADD COLUMN mfa_exempt BOOLEAN NOT NULL DEFAULT FALSE`)
	}
	steps = append(steps,
		`UPDATE auth_providers SET mfa_exempt = TRUE WHERE mfa_required = 'no'`,
		`ALTER TABLE auth_providers DROP COLUMN mfa_required`)
	for _, q := range steps {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return fmt.Errorf("auth providers: %w (running: %s)", err, firstLine(q))
		}
	}
	return nil
}

// pairingTokensNamePairing renames mobile_pairing_tokens.session_id to
// pairing_id (v110): for the addresses a paired device asks for (its web
// view's session, its shortcut) the column held that pairing's id, and a QR's
// token is bound to an account and a tenant, never read by its web session.
// What a QR's token kept there, a web session's id, is emptied: pairing ids
// start with mp_. The rows live minutes, the column alone matters.
func pairingTokensNamePairing(ctx context.Context, tx *transaction) error {
	has, err := tx.hasColumn(ctx, "mobile_pairing_tokens", "session_id")
	if err != nil {
		return fmt.Errorf("mobile_pairing_tokens: %w", err)
	}
	if !has {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `ALTER TABLE mobile_pairing_tokens RENAME COLUMN session_id TO pairing_id`); err != nil {
		return fmt.Errorf("mobile_pairing_tokens: renaming session_id to pairing_id: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE mobile_pairing_tokens SET pairing_id = '' WHERE substr(pairing_id, 1, 3) <> 'mp_'`); err != nil {
		return fmt.Errorf("mobile_pairing_tokens: emptying the web sessions a QR kept: %w", err)
	}
	return nil
}

// zoneUnchosen empties the zone of the accounts that hold UTC (v95). UTC was
// what an account got when nobody chose, so a stored UTC cannot tell a choice
// from the default; following the browser is the better guess, and whoever
// really wants UTC picks it again on their profile.
// notificationRefs gives a notification one id for its sender (v102): the key
// a sender gave was a second name for the same thing, so dedup_key becomes
// ref - in the notifications and in what a replacement or a withdrawal kept
// for later. A notification its sender gave no key keeps an empty one: the
// gateway never hands a sender an id of its own.
func notificationRefs(ctx context.Context, tx *transaction) error {
	for _, table := range []string{"notifications", "notification_ends"} {
		has, err := tx.hasColumn(ctx, table, "dedup_key")
		if err != nil {
			return fmt.Errorf("%s: %w", table, err)
		}
		if !has {
			continue
		}
		if _, err := tx.ExecContext(ctx, `ALTER TABLE `+table+` RENAME COLUMN dedup_key TO ref`); err != nil {
			return fmt.Errorf("%s: renaming dedup_key to ref: %w", table, err)
		}
	}
	return nil
}

// oidcSecretFingerprints stops keeping the first four characters of a secret an
// application brings (v103): they are replaced by the start of its hash, which
// recognises it as well and reveals nothing. The audit lines of a secret
// changed named those characters too; they say now which kind of secret it
// was, and nothing of it. A drawn secret (mko_) keeps its prefix.
func oidcSecretFingerprints(ctx context.Context, tx *transaction) error {
	if _, err := tx.ExecContext(ctx, `UPDATE oidc_clients SET secret_prefix = 'sha256:' || substr(secret_hash, 1, 8)
		WHERE secret_prefix <> '' AND secret_hash <> '' AND substr(secret_prefix, 1, 4) <> 'mko_'`); err != nil {
		return fmt.Errorf("oidc clients: the secrets' fingerprints: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE audit_events SET detail = CASE
		WHEN detail LIKE 'new secret%' THEN 'new secret drawn' ELSE 'secret given by the application' END
		WHERE action = 'oidc.client.secret'`); err != nil {
		return fmt.Errorf("audit: the secrets named in it: %w", err)
	}
	return nil
}

func zoneUnchosen(ctx context.Context, tx *transaction) error {
	if _, err := tx.ExecContext(ctx, `UPDATE users SET timezone = '' WHERE timezone = 'UTC'`); err != nil {
		return fmt.Errorf("users: emptying the zones left at UTC: %w", err)
	}
	return nil
}

// signingKeysSealed seals, under the master key, the two settings that were
// stored in clear (v83): the identity signing keys and the simulator's token
// key. Whoever read a dump of the database could sign a JWT every service
// trusts, or a simulated identity the data plane believes. The keys do not
// change, only how they are stored, so every token signed before still
// verifies.
func signingKeysSealed(ctx context.Context, tx *transaction) error {
	return sealPlainSettings(ctx, tx, tx.cipher)
}

// settingsDB is what sealing a setting needs, inside a transaction or not.
type settingsDB interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// sealPlainSettings seals the signing keys and the simulator's key where they
// are still in clear. The v83 step runs it once; every start runs it again
// (sealAtRest), because during a rolling upgrade a node of the previous build
// still runs beside the migrated database, and one asked for a simulated token
// finds the sealed key unreadable and writes a fresh one in clear. A row is
// only rewritten if it still holds what was read.
func sealPlainSettings(ctx context.Context, db settingsDB, cipher *vault.Cipher) error {
	for _, key := range []string{SettingSigningKeys, SettingSimulationKey} {
		var stored string
		err := db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&stored)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return fmt.Errorf("setting %s: %w", key, err)
		}
		// The signing keys were a JSON object, the simulator's key a JSON
		// string: the plain value is what the readers parse.
		plain := stored
		var text string
		if json.Unmarshal([]byte(stored), &text) == nil {
			if strings.HasPrefix(text, sealedSetting) {
				continue
			}
			plain = text
		}
		blob, err := cipher.Seal(plain)
		if err != nil {
			return fmt.Errorf("setting %s: %w", key, err)
		}
		encoded, err := json.Marshal(sealedSetting + blob)
		if err != nil {
			return fmt.Errorf("setting %s: %w", key, err)
		}
		if _, err := db.ExecContext(ctx, `UPDATE settings SET value = ? WHERE key = ? AND value = ?`,
			string(encoded), key, stored); err != nil {
			return fmt.Errorf("setting %s: %w", key, err)
		}
	}
	return nil
}

// injectionsFromBlocks turns the two free blocks of a UI route (customCss,
// customJs) into the ordered list that replaced them (v80), at the place they
// used to land, so no page changes. RouteUI's reader does the conversion -
// it has to for packages exported by v1.0 - and this step writes its result,
// so no row keeps a shape nothing else writes.
func injectionsFromBlocks(ctx context.Context, tx *transaction) error {
	rows, err := tx.QueryContext(ctx, `SELECT id, ui FROM routes`)
	if err != nil {
		return err
	}
	type row struct{ id, ui string }
	var todo []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.ui); err != nil {
			_ = rows.Close()
			return err
		}
		if strings.Contains(r.ui, `"customCss"`) || strings.Contains(r.ui, `"customJs"`) {
			todo = append(todo, r)
		}
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, r := range todo {
		var ui RouteUI
		if err := json.Unmarshal([]byte(r.ui), &ui); err != nil {
			return fmt.Errorf("route %s: its ui block does not read: %w", r.id, err)
		}
		b, err := json.Marshal(ui)
		if err != nil {
			return fmt.Errorf("route %s: %w", r.id, err)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE routes SET ui = ?, rev = rev + 1 WHERE id = ?`, string(b), r.id); err != nil {
			return fmt.Errorf("route %s: %w", r.id, err)
		}
	}
	return nil
}

// themesFromColours turns every theme typed token by token into the six
// colours that make it (v77), and stores what those make.
//
// The typed form has no future: the editor makes themes from colours, the
// builder's JSON carries colours, and a second shape kept alive for old rows
// is a second shape every reader has to handle. So the old rows are converted
// rather than tolerated - ColorsFromTokens picks the colours, Generate writes
// the schemes, and the look moves as little as Material 3 allows: a primary
// comes back almost exactly, surfaces and outlines take the spec's tones.
//
// The columns may already be there: v76 added them without a step, and a
// database that ran v76 has them; one coming from v75 or earlier does not, and
// this step adds them itself - it cannot lean on the additive pass, which runs
// after it.
func themesFromColours(ctx context.Context, tx *transaction) error {
	for _, col := range []struct{ name, ddl string }{
		{"colors", `ALTER TABLE themes ADD COLUMN colors TEXT NOT NULL DEFAULT '{}'`},
		{"contrast", `ALTER TABLE themes ADD COLUMN contrast TEXT NOT NULL DEFAULT ''`},
		{"color_match", `ALTER TABLE themes ADD COLUMN color_match BOOLEAN NOT NULL DEFAULT FALSE`},
	} {
		has, err := tx.hasColumn(ctx, "themes", col.name)
		if err != nil {
			return err
		}
		if !has {
			if _, err := tx.ExecContext(ctx, col.ddl); err != nil {
				return fmt.Errorf("%s: %w", firstLine(col.ddl), err)
			}
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT id, name, colors, dark, light FROM themes`)
	if err != nil {
		return err
	}
	type typed struct{ id, name, dark, light string }
	var todo []typed
	for rows.Next() {
		var r typed
		var colors string
		if err := rows.Scan(&r.id, &r.name, &colors, &r.dark, &r.light); err != nil {
			_ = rows.Close()
			return err
		}
		var c m3color.Core
		_ = json.Unmarshal([]byte(colors), &c)
		if c.Primary == "" {
			todo = append(todo, r)
		}
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, r := range todo {
		t := Theme{Name: r.name}
		_ = json.Unmarshal([]byte(r.dark), &t.Dark)
		_ = json.Unmarshal([]byte(r.light), &t.Light)
		if err := t.Normalize(); err != nil {
			// A row with no readable primary: it starts again from the default's
			// colours rather than stopping every gateway that holds one.
			def := DefaultTheme()
			t.Colors, t.Contrast, t.ColorMatch = def.Colors, def.Contrast, def.ColorMatch
			if err := t.Generate(); err != nil {
				return fmt.Errorf("theme %q: %w", r.name, err)
			}
		}
		cj, _ := json.Marshal(t.Colors)
		dj, _ := json.Marshal(t.Dark)
		lj, _ := json.Marshal(t.Light)
		if _, err := tx.ExecContext(ctx,
			`UPDATE themes SET colors = ?, contrast = ?, color_match = ?, dark = ?, light = ?, rev = rev + 1 WHERE id = ?`,
			string(cj), t.Contrast, t.ColorMatch, string(dj), string(lj), r.id); err != nil {
			return fmt.Errorf("theme %q: %w", r.name, err)
		}
	}
	return nil
}

// certificatesPlaced turns the certificate of a NAME into material PLACED on
// a plane (v73).
//
// Before: certificates(plane, host) - one row per declared name, material two
// planes shared imported twice. After: certificates(on_console, on_app) and
// the names read from the material itself. Each row keeps the plane it was
// filed under; two rows holding the same certificate become one, placed on
// both - the oldest kept, so the fallback a plane presents does not change.
// The declared names leave with the columns: the TLS settings carry them
// until their next read (certs.Settings.Normalized), and the marker that
// seeded them has nothing left to mark.
func certificatesPlaced(ctx context.Context, tx *transaction) error {
	steps := []string{
		`ALTER TABLE certificates ADD COLUMN on_console BOOLEAN NOT NULL DEFAULT FALSE`,
		`ALTER TABLE certificates ADD COLUMN on_app BOOLEAN NOT NULL DEFAULT FALSE`,
		`UPDATE certificates SET on_console = (plane = 'console'), on_app = (plane = 'app') WHERE csr_pem = '' OR cert_pem <> ''`,
	}
	for _, q := range steps {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return fmt.Errorf("%s: %w", firstLine(q), err)
		}
	}
	rows, err := tx.QueryContext(ctx,
		`SELECT id, cert_pem, plane FROM certificates WHERE cert_pem <> '' ORDER BY created_at, id`)
	if err != nil {
		return err
	}
	first := map[string]string{}
	var merges [][3]string // keep, drop, plane
	for rows.Next() {
		var id, pem, plane string
		if err := rows.Scan(&id, &pem, &plane); err != nil {
			_ = rows.Close()
			return err
		}
		if keep, ok := first[pem]; ok {
			merges = append(merges, [3]string{keep, id, plane})
			continue
		}
		first[pem] = id
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, m := range merges {
		col := "on_app"
		if m[2] == "console" {
			col = "on_console"
		}
		if _, err := tx.ExecContext(ctx, `UPDATE certificates SET `+col+` = TRUE WHERE id = ?`, m[0]); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM certificates WHERE id = ?`, m[1]); err != nil {
			return err
		}
	}
	for _, q := range []string{
		`ALTER TABLE certificates DROP COLUMN host`,
		`ALTER TABLE certificates DROP COLUMN plane`,
		`DELETE FROM settings WHERE key = 'tls_seeded'`,
	} {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return fmt.Errorf("%s: %w", firstLine(q), err)
		}
	}
	return nil
}

// rolesKeyedByName rebuilds the catalogue around the name (v71).
//
// Before: roles(id PK, name UNIQUE, parent_id -> roles.id) and
// group_roles(group_id, role_id -> roles.id). After: roles(name PK, parent ->
// roles.name) and group_roles(group_id, role -> roles.name), both cascading on
// update so a rename stays one statement.
//
// The classic rebuild, because neither SQLite nor a primary key change is
// something ALTER can do: move the old tables aside, create the new shape,
// copy through the id->name join, drop the old ones. The DDL is written out
// here rather than taken from schemaSQL on purpose - a step describes the
// schema AT ITS OWN version, and borrowing the current one would make this
// step produce whatever shape a later version invents.
//
// The order of the drops matters with foreign keys on (the DSN turns them on,
// and PRAGMA cannot be changed inside a transaction): group_roles_old goes
// first, so that nothing references roles_old when it goes.
func rolesKeyedByName(ctx context.Context, tx *transaction) error {
	steps := []string{
		`ALTER TABLE group_roles RENAME TO group_roles_old`,
		`ALTER TABLE roles RENAME TO roles_old`,
		`CREATE TABLE roles (
		   name        TEXT PRIMARY KEY,
		   description TEXT NOT NULL DEFAULT '',
		   parent      TEXT REFERENCES roles(name) ON DELETE SET NULL,
		   tags        TEXT NOT NULL DEFAULT '[]',
		   system      BOOLEAN NOT NULL DEFAULT FALSE,
		   created_at  BIGINT NOT NULL DEFAULT 0,
		   updated_at  BIGINT NOT NULL DEFAULT 0,
		   rev         BIGINT NOT NULL DEFAULT 0
		 )`,
		// The parent comes through a self-join on the OLD table: what was an id
		// is now the name that id pointed at. A parent whose row is gone lands
		// NULL, which is what ON DELETE SET NULL meant anyway.
		`INSERT INTO roles (name, description, parent, tags, system, created_at, updated_at, rev)
		 SELECT r.name, r.description, p.name, r.tags, r.system, r.created_at, r.updated_at, r.rev
		   FROM roles_old r LEFT JOIN roles_old p ON p.id = r.parent_id`,
		`CREATE TABLE group_roles (
		   group_id TEXT NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
		   role     TEXT NOT NULL REFERENCES roles(name) ON DELETE CASCADE,
		   PRIMARY KEY (group_id, role)
		 )`,
		// An INNER join: a link to a role that no longer exists granted nothing
		// and cannot be expressed any more.
		`INSERT INTO group_roles (group_id, role)
		 SELECT gr.group_id, r.name FROM group_roles_old gr JOIN roles_old r ON r.id = gr.role_id`,
		`DROP TABLE group_roles_old`,
		`DROP TABLE roles_old`,
	}
	for _, q := range steps {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return fmt.Errorf("%w (running: %s)", err, firstLine(q))
		}
	}
	return nil
}

// firstLine names the statement that failed without printing a whole CREATE.
func firstLine(q string) string {
	q = strings.TrimSpace(q)
	if i := strings.IndexByte(q, '\n'); i > 0 {
		return q[:i] + " ..."
	}
	return q
}

// pending returns the steps a database at version `from` has not run, in the
// order they have to run in.
func pending(steps []migration, from int) []migration {
	var out []migration
	for _, m := range steps {
		if m.Version > from {
			out = append(out, m)
		}
	}
	return out
}

// runMigrations applies the pending steps, each in its own transaction, each
// recorded before the next begins.
//
// One transaction per step and not one for all of them: a step that has run is
// a fact, and wrapping ten of them in a single transaction means the tenth
// failing undoes nine that worked - on SQLite, where DDL is transactional but
// a long write blocks every reader, that is a worse outcome than stopping
// halfway and saying where.
func (s *Store) runMigrations(steps []migration, from int) error {
	for _, m := range pending(steps, from) {
		ctx := context.Background()
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("store: migration %d (%s): %w", m.Version, m.Name, err)
		}
		tx.cipher = s.vaultCipher
		if err := m.Up(ctx, tx); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("store: migration %d (%s): %w", m.Version, m.Name, err)
		}
		// Recorded with the step, in its transaction: a step that committed
		// without its version would run again at the next start, and most
		// steps cannot run twice.
		if err := tx.setSchemaVersion(ctx, m.Version); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("store: migration %d (%s): recording it: %w", m.Version, m.Name, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("store: migration %d (%s): commit: %w", m.Version, m.Name, err)
		}
	}
	return nil
}

// checkNotNewer refuses to open a database a LATER build wrote.
//
// Rolling a binary back is a normal thing to do when a release goes wrong, and
// it is exactly when this matters: the older binary does not know the columns
// the newer one added, would write rows missing them, and would leave the
// database in a shape neither version can read. Refusing costs a restart;
// carrying on costs the data.
func checkNotNewer(found, known int) error {
	if found <= known {
		return nil
	}
	return fmt.Errorf(
		"store: this database was written by a newer Meerkat (schema v%d) and this build knows v%d. "+
			"Run the newer version, or restore the backup taken before the upgrade: "+
			"an older build cannot write a schema it does not know without losing what the newer one added",
		found, known)
}
