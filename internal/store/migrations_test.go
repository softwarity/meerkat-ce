package store

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/softwarity/meerkat/internal/store/dbtest"
)

// A database a LATER build wrote is refused, and the refusal names both
// versions. Rolling a binary back is a normal thing to do when a release goes
// wrong, and it is exactly when this matters.
func TestARollbackRefusesToOpenANewerDatabase(t *testing.T) {
	if err := checkNotNewer(55, 55); err != nil {
		t.Errorf("same version must open: %v", err)
	}
	if err := checkNotNewer(40, 55); err != nil {
		t.Errorf("an older database must open, that is the whole point: %v", err)
	}
	err := checkNotNewer(56, 55)
	if err == nil {
		t.Fatal("a database written by a newer build must be refused")
	}
	for _, want := range []string{"v56", "v55"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal must name %s: %q", want, err)
		}
	}
}

func TestOnlyPendingStepsRun(t *testing.T) {
	steps := []migration{{Version: 10}, {Version: 20}, {Version: 30}}
	got := pending(steps, 20)
	if len(got) != 1 || got[0].Version != 30 {
		t.Errorf("from 20: %v, want only 30", versions(got))
	}
	if n := len(pending(steps, 0)); n != 3 {
		t.Errorf("from 0: %d steps, want 3", n)
	}
	if n := len(pending(steps, 30)); n != 0 {
		t.Errorf("from 30: %d steps, want none", n)
	}
}

func versions(ms []migration) []int {
	out := make([]int, len(ms))
	for i, m := range ms {
		out[i] = m.Version
	}
	return out
}

// The upgrade, run for real: an existing database, a step that reshapes data,
// and the proof that it happened exactly once - because the version is
// recorded as it goes, and a second start must not run it again.
func TestAStepRunsOnceAndIsRecorded(t *testing.T) {
	dir := t.TempDir()
	st, err := OpenAt(dir, dbtest.URL(t))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer func() { _ = st.Close() }()

	// Pretend this database predates the step.
	before := schemaVersion
	if err := st.db.setSchemaVersion(before - 1); err != nil {
		t.Fatalf("stamp: %v", err)
	}

	runs := 0
	steps := []migration{{
		Version: before,
		Name:    "count the times it ran",
		Up: func(ctx context.Context, tx *transaction) error {
			runs++
			// A real step writes; this one proves the transaction works.
			_, err := tx.ExecContext(ctx, `DELETE FROM settings WHERE key = ?`, "does-not-exist")
			return err
		},
	}}

	v, err := st.db.schemaVersion()
	if err != nil {
		t.Fatalf("read version: %v", err)
	}
	if err := st.runMigrations(steps, v); err != nil {
		t.Fatalf("first upgrade: %v", err)
	}
	if runs != 1 {
		t.Fatalf("ran %d times on the first upgrade, want 1", runs)
	}
	if got, _ := st.db.schemaVersion(); got != before {
		t.Fatalf("version %d after the step, want %d recorded as it went", got, before)
	}

	// The second start: the step is behind us now, and running it again is
	// how an upgrade that reshapes data reshapes it twice.
	v, _ = st.db.schemaVersion()
	if err := st.runMigrations(steps, v); err != nil {
		t.Fatalf("second start: %v", err)
	}
	if runs != 1 {
		t.Errorf("ran %d times over two starts, want 1", runs)
	}
}

// A failing step leaves the version where it was, so the next start retries it
// rather than stepping over a database it never finished changing.
func TestAFailedStepIsNotRecorded(t *testing.T) {
	dir := t.TempDir()
	st, err := OpenAt(dir, dbtest.URL(t))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer func() { _ = st.Close() }()

	before := schemaVersion
	if err := st.db.setSchemaVersion(before - 1); err != nil {
		t.Fatalf("stamp: %v", err)
	}
	steps := []migration{{
		Version: before,
		Name:    "one that cannot work",
		Up: func(ctx context.Context, tx *transaction) error {
			_, err := tx.ExecContext(ctx, `UPDATE no_such_table SET x = 1`)
			return err
		},
	}}
	err = st.runMigrations(steps, before-1)
	if err == nil {
		t.Fatal("a step that fails must stop the upgrade")
	}
	if !strings.Contains(err.Error(), "one that cannot work") {
		t.Errorf("the error must name the step: %q", err)
	}
	if got, _ := st.db.schemaVersion(); got != before-1 {
		t.Errorf("version %d after a failed step, want %d left alone", got, before-1)
	}
}

// The ledger's own shape: increasing, and never below the schema the current
// build carries minus itself. A step numbered under an already-shipped version
// never runs on the databases that needed it.
func TestTheLedgerIsOrdered(t *testing.T) {
	last := 0
	for _, m := range migrations {
		if m.Version <= last {
			t.Errorf("step %d (%s) does not come after %d: the order IS the contract",
				m.Version, m.Name, last)
		}
		if m.Name == "" {
			t.Errorf("step %d has no name, and its name is what an operator reads while it runs", m.Version)
		}
		if m.Up == nil {
			t.Errorf("step %d (%s) does nothing", m.Version, m.Name)
		}
		last = m.Version
	}
	if last > schemaVersion {
		t.Errorf("the ledger reaches v%d and the build carries v%d: bump schemaVersion", last, schemaVersion)
	}
}

// v80: a route's two free blocks become the ordered list, where they used to
// land, and the row stops carrying the old keys.
func TestTheFreeBlocksBecomeTheList(t *testing.T) {
	st, err := OpenAt(t.TempDir(), dbtest.URL(t))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer func() { _ = st.Close() }()
	ctx := context.Background()
	if err := st.SaveRoute(ctx, Route{ID: "ui", Name: "ui", Enabled: true, IsUI: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.ExecContext(ctx, `UPDATE routes SET ui = ? WHERE id = ?`,
		`{"userButton":{"enabled":true},"customCss":"a { color: red }","customJs":"go()"}`, "ui"); err != nil {
		t.Fatal(err)
	}
	if err := st.runMigrations([]migration{{Version: schemaVersion, Name: "v80", Up: injectionsFromBlocks}}, schemaVersion-1); err != nil {
		t.Fatal(err)
	}
	var raw string
	if err := st.db.QueryRowContext(ctx, `SELECT ui FROM routes WHERE id = ?`, "ui").Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(raw, "customCss") || strings.Contains(raw, "customJs") {
		t.Errorf("the old keys survived: %s", raw)
	}
	r, err := st.GetRoute(ctx, "ui")
	if err != nil {
		t.Fatal(err)
	}
	want := []Injection{{Kind: "css", Code: "a { color: red }", Position: "head-start"}, {Kind: "js", Code: "go()", Position: "head-start"}}
	if !r.UI.UserButton.Enabled || len(r.UI.Injections) != 2 || r.UI.Injections[0] != want[0] || r.UI.Injections[1] != want[1] {
		t.Errorf("%+v", r.UI)
	}
}

// v102: a notification has one id for its sender. The key column becomes
// ref, and a notification its sender gave no key keeps an empty one.
func TestANotificationGetsOneID(t *testing.T) {
	st, err := OpenAt(t.TempDir(), dbtest.URL(t))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer func() { _ = st.Close() }()
	ctx := context.Background()
	for _, table := range []string{"notifications", "notification_ends"} {
		if _, err := st.db.ExecContext(ctx, `ALTER TABLE `+table+` RENAME COLUMN ref TO dedup_key`); err != nil {
			t.Fatal(err)
		}
	}
	for _, row := range [][3]string{{"ntf_a", "", ""}, {"ntf_b", "kept-1", ""}, {"ntf_c", "", "ntb_x"}} {
		if _, err := st.db.ExecContext(ctx, `INSERT INTO notifications (id, dedup_key, broadcast_id, sender)
			VALUES (?, ?, ?, 'svc')`, row[0], row[1], row[2]); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.runMigrations([]migration{{Version: 102, Name: "v102", Up: notificationRefs}}, 101); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"ntf_a": "", "ntf_b": "kept-1", "ntf_c": ""} {
		var ref string
		if err := st.db.QueryRowContext(ctx, `SELECT ref FROM notifications WHERE id = ?`, id).Scan(&ref); err != nil || ref != want {
			t.Errorf("%s: ref %q (%v), want %q", id, ref, err, want)
		}
	}
	if err := st.RememberEnd(ctx, "svc", "late", EndedWithdrawn, "", 1<<40); err != nil {
		t.Errorf("notification_ends keyed by ref: %v", err)
	}
}

// v103: an application's secret is no longer kept by its first characters but
// by the start of its hash, and the audit lines that named them say only which
// kind of secret it was. A drawn secret keeps its prefix.
func TestAnApplicationsSecretIsKeptByItsHash(t *testing.T) {
	st, err := OpenAt(t.TempDir(), dbtest.URL(t))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer func() { _ = st.Close() }()
	ctx := context.Background()
	for _, row := range [][3]string{{"given", "abcd", "0123456789abcdef"}, {"drawn", "mko_A1B2C3D4", "fedcba9876543210"}} {
		if _, err := st.db.ExecContext(ctx, `INSERT INTO oidc_clients (id, confidential, secret_hash, secret_prefix,
			audience, token_ttl, created_at, updated_at) VALUES (?, ?, ?, ?, '', '', 0, 0)`, row[0], true, row[2], row[1]); err != nil {
			t.Fatal(err)
		}
	}
	for i, detail := range []string{"secret given abcd...", "new secret mko_A1B2C3D4..."} {
		if _, err := st.db.ExecContext(ctx, `INSERT INTO audit_events (id, at, action, detail) VALUES (?, 1, 'oidc.client.secret', ?)`,
			fmt.Sprintf("evt_%d", i), detail); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.runMigrations([]migration{{Version: schemaVersion, Name: "v103", Up: oidcSecretFingerprints}}, schemaVersion-1); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"given": "sha256:01234567", "drawn": "mko_A1B2C3D4"} {
		var prefix string
		if err := st.db.QueryRowContext(ctx, `SELECT secret_prefix FROM oidc_clients WHERE id = ?`, id).Scan(&prefix); err != nil || prefix != want {
			t.Errorf("%s: %q (%v), want %q", id, prefix, err, want)
		}
	}
	for id, want := range map[string]string{"evt_0": "secret given by the application", "evt_1": "new secret drawn"} {
		var detail string
		if err := st.db.QueryRowContext(ctx, `SELECT detail FROM audit_events WHERE id = ?`, id).Scan(&detail); err != nil || detail != want {
			t.Errorf("%s: %q (%v), want %q", id, detail, err, want)
		}
	}
}

// v110: a device's single-use address names its pairing. The column that held
// it is renamed, and what a QR's token kept there (a web session) is emptied.
func TestADevicesAddressNamesItsPairing(t *testing.T) {
	st, err := OpenAt(t.TempDir(), dbtest.URL(t))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer func() { _ = st.Close() }()
	ctx := context.Background()
	if _, err := st.db.ExecContext(ctx, `ALTER TABLE mobile_pairing_tokens RENAME COLUMN pairing_id TO session_id`); err != nil {
		t.Fatal(err)
	}
	for _, row := range [][2]string{{"open", "mp_abcdefgh"}, {"qr", "web-session-1"}} {
		if _, err := st.db.ExecContext(ctx, `INSERT INTO mobile_pairing_tokens (hash, user_id, tenant_id, session_id, expires_at)
			VALUES (?, 'bob', 't1', ?, ?)`, row[0], row[1], int64(1)<<40); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.runMigrations([]migration{{Version: 110, Name: "v110", Up: pairingTokensNamePairing}}, 109); err != nil {
		t.Fatal(err)
	}
	for hash, want := range map[string]string{"open": "mp_abcdefgh", "qr": ""} {
		tok, err := st.ReadMobilePairingToken(ctx, hash, 0)
		if err != nil || tok.PairingID != want {
			t.Errorf("%s: pairing %q (%v), want %q", hash, tok.PairingID, err, want)
		}
	}
}

// v113: an authority's tri-state second-factor policy becomes an exemption.
// "no" (Meerkat's factor not asked) is exempt; "" and "yes" both let
// Meerkat's rules decide, which is not exempt. The old column is gone after.
func TestAnAuthorityPolicyBecomesAnExemption(t *testing.T) {
	st, err := OpenAt(t.TempDir(), dbtest.URL(t))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer func() { _ = st.Close() }()
	ctx := context.Background()
	// Back to the v112 shape: the tri-state column, no exemption.
	for _, q := range []string{
		`ALTER TABLE auth_providers DROP COLUMN mfa_exempt`,
		`ALTER TABLE auth_providers ADD COLUMN mfa_required TEXT NOT NULL DEFAULT ''`,
	} {
		if _, err := st.db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	for _, row := range [][2]string{{"inherit", ""}, {"asked", "yes"}, {"spared", "no"}} {
		if _, err := st.db.ExecContext(ctx, `INSERT INTO auth_providers (id, kind, name, enabled, mfa_required)
			VALUES (?, 'oidc', ?, ?, ?)`, row[0], row[0], true, row[1]); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.runMigrations([]migration{{Version: 113, Name: "v113", Up: providersExemptFromMFA}}, 112); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]bool{"inherit": false, "asked": false, "spared": true} {
		p, err := st.GetAuthProvider(ctx, id)
		if err != nil || p.MFAExempt != want {
			t.Errorf("%s: exempt %v (%v), want %v", id, p.MFAExempt, err, want)
		}
	}
	tx, err := st.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if has, err := tx.hasColumn(ctx, "auth_providers", "mfa_required"); err != nil || has {
		t.Errorf("the tri-state column is still there (%v)", err)
	}
}
