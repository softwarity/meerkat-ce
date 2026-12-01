package store

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/softwarity/meerkat/internal/store/dbtest"
)

func openPairings(t *testing.T) *Store {
	t.Helper()
	st, err := OpenAt(t.TempDir(), dbtest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestAPairingTokenIsSpentOnceAndNeverLate(t *testing.T) {
	st, ctx := openPairings(t), context.Background()
	if err := st.CreateMobilePairingToken(ctx, MobilePairingToken{Hash: "h1", UserID: "bob", TenantID: "acme", ExpiresAt: 200}, 100); err != nil {
		t.Fatal(err)
	}
	tok, err := st.TakeMobilePairingToken(ctx, "h1", 150)
	if err != nil || tok.UserID != "bob" || tok.TenantID != "acme" {
		t.Fatalf("first spend: %+v %v", tok, err)
	}
	if _, err := st.TakeMobilePairingToken(ctx, "h1", 150); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("a token spends once, got %v", err)
	}
	_ = st.CreateMobilePairingToken(ctx, MobilePairingToken{Hash: "h2", UserID: "bob", ExpiresAt: 200}, 100)
	if _, err := st.TakeMobilePairingToken(ctx, "h2", 201); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("a token past its time spends nothing, got %v", err)
	}
}

func TestAPairingIsConfirmedOnceAndItsKeyIsSealed(t *testing.T) {
	st, ctx := openPairings(t), context.Background()
	key := bytes.Repeat([]byte{7}, 32)
	p := MobilePairing{ID: "p1", UserID: "bob", TenantID: "acme", Platform: "ios", Format: "phone", Name: "iPhone",
		PublicKey: "pk", CodeHash: "c", CreatedAt: 100, ExpiresAt: 400}
	if err := st.CreateMobilePairing(ctx, p, key); err != nil {
		t.Fatal(err)
	}
	var stored string
	_ = st.db.QueryRowContext(ctx, `SELECT notification_key FROM mobile_pairings WHERE id = 'p1'`).Scan(&stored)
	if stored == "" || bytes.Contains([]byte(stored), []byte("BwcH")) {
		t.Fatalf("the notification key must be sealed at rest, got %q", stored)
	}
	got, err := st.MobileNotificationKey(ctx, "p1")
	if err != nil || !bytes.Equal(got, key) {
		t.Fatalf("key opens to what was given: %x %v", got, err)
	}
	if err := st.ConfirmMobilePairing(ctx, "p1", "", 500); !errors.Is(err, ErrMobileNotPending) {
		t.Fatalf("a pending pairing past its time cannot be confirmed, got %v", err)
	}
	if err := st.ConfirmMobilePairing(ctx, "p1", "", 300); err != nil {
		t.Fatal(err)
	}
	if err := st.ConfirmMobilePairing(ctx, "p1", "", 300); !errors.Is(err, ErrMobileNotPending) {
		t.Fatalf("confirmed twice: %v", err)
	}
	list, _ := st.ListMobilePairings(ctx, "bob", 10_000)
	if len(list) != 1 || list[0].State != MobileActive || list[0].ConfirmedAt != 300 {
		t.Fatalf("the active pairing stays listed: %+v", list)
	}
}

func TestFiveWrongCodesCancelAPairing(t *testing.T) {
	st, ctx := openPairings(t), context.Background()
	_ = st.CreateMobilePairing(ctx, MobilePairing{ID: "p2", UserID: "bob", PublicKey: "pk", ExpiresAt: 1000}, make([]byte, 32))
	for i := MobileMaxFailures - 1; i >= 0; i-- {
		left, err := st.FailMobilePairingCode(ctx, "p2")
		if err != nil || left != i {
			t.Fatalf("after a wrong code, want %d left, got %d (%v)", i, left, err)
		}
	}
	if p, _ := st.GetMobilePairing(ctx, "p2"); p.State != MobileCancelled {
		t.Fatalf("five wrong codes cancel: %s", p.State)
	}
	if err := st.ConfirmMobilePairing(ctx, "p2", "", 10); !errors.Is(err, ErrMobileNotPending) {
		t.Fatalf("a cancelled pairing cannot be confirmed: %v", err)
	}
	// Guesses in parallel: the fifth wrong one counted, its cancel not
	// written yet. The right code read meanwhile confirms nothing.
	_ = st.CreateMobilePairing(ctx, MobilePairing{ID: "p3", UserID: "bob", PublicKey: "pk", ExpiresAt: 1000}, make([]byte, 32))
	if _, err := st.db.ExecContext(ctx, `UPDATE mobile_pairings SET failures = ? WHERE id = 'p3'`, MobileMaxFailures); err != nil {
		t.Fatal(err)
	}
	if err := st.ConfirmMobilePairing(ctx, "p3", "", 10); !errors.Is(err, ErrMobileNotPending) {
		t.Fatalf("a pairing that took %d wrong codes cannot be confirmed: %v", MobileMaxFailures, err)
	}
}

// A device outlives none of what made it legitimate (spec 4.6): its account
// disabled or deleted, its membership removed, its tenant deleted.
func TestDevicesGoWithTheRightsThatPairedThem(t *testing.T) {
	st, ctx := openPairings(t), context.Background()
	if err := st.SaveTenant(ctx, Tenant{ID: "acme", Name: "Acme", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveTenant(ctx, Tenant{ID: "globex", Name: "Globex", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"bob", "eve", "ann"} {
		if err := st.CreateUser(ctx, User{ID: id, Username: id, PasswordHash: "x", Enabled: true}); err != nil {
			t.Fatal(err)
		}
	}
	pair := func(id, user, tenant string) {
		t.Helper()
		p := MobilePairing{ID: id, UserID: user, TenantID: tenant, Platform: "ios", Format: "phone", PublicKey: "pk",
			CodeHash: "c", CreatedAt: 100, ExpiresAt: 1 << 40}
		if err := st.CreateMobilePairing(ctx, p, bytes.Repeat([]byte{1}, 32)); err != nil {
			t.Fatal(err)
		}
	}
	exists := func(id string) bool {
		_, err := st.GetMobilePairing(ctx, id)
		return err == nil
	}
	pair("bob-acme", "bob", "acme")
	pair("bob-globex", "bob", "globex")
	pair("eve-acme", "eve", "acme")
	pair("ann-globex", "ann", "globex")
	_ = st.CreateMobilePairingToken(ctx, MobilePairingToken{Hash: "eve-code", UserID: "eve", TenantID: "acme", ExpiresAt: 1 << 40}, 100)

	if err := st.SaveMembership(ctx, Membership{UserID: "bob", TenantID: "acme", Type: "USER", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DeleteMembership(ctx, "bob", "acme"); err != nil {
		t.Fatal(err)
	}
	if exists("bob-acme") || !exists("bob-globex") {
		t.Fatal("leaving a tenant forgets that tenant's device only")
	}

	eve, _ := st.GetUserByID(ctx, "eve")
	eve.Enabled = false
	if err := st.UpdateUser(ctx, eve); err != nil {
		t.Fatal(err)
	}
	if exists("eve-acme") {
		t.Fatal("a disabled account keeps no device")
	}
	if _, err := st.TakeMobilePairingToken(ctx, "eve-code", 150); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("nor a code still to scan, got %v", err)
	}

	if _, err := st.DeleteTenant(ctx, "globex"); err != nil {
		t.Fatal(err)
	}
	if exists("bob-globex") || exists("ann-globex") {
		t.Fatal("a deleted tenant takes its devices with it")
	}
}

// A device paired through a phone test address (MOBILE-08) remembers it, and
// is marked, never removed, when that address closes.
func TestATestAddressPairingIsMarkedAtTheCloseAndKept(t *testing.T) {
	st, ctx := openPairings(t), context.Background()
	key := bytes.Repeat([]byte{7}, 32)
	for _, p := range []MobilePairing{
		{ID: "own", UserID: "bob", TenantID: "acme", Platform: "ios", Format: "phone", PublicKey: "pk", State: MobileActive, CreatedAt: 100},
		{ID: "test", UserID: "bob", TenantID: "acme", Platform: "ios", Format: "phone", PublicKey: "pk", State: MobileActive,
			CreatedAt: 200, TestHost: "fake-test.trycloudflare.com"},
	} {
		if err := st.CreateMobilePairing(ctx, p, key); err != nil {
			t.Fatal(err)
		}
	}
	got, err := st.GetMobilePairing(ctx, "test")
	if err != nil || got.TestAddress != "https://fake-test.trycloudflare.com" || got.TestClosedAt != "" {
		t.Fatalf("the test address is kept with the pairing: %+v %v", got, err)
	}
	n, err := st.CloseMobileTestHost(ctx, "fake-test.trycloudflare.com", 1_800_000_000)
	if err != nil || n != 1 {
		t.Fatalf("one pairing marked: %d %v", n, err)
	}
	if n, _ := st.CloseMobileTestHost(ctx, "fake-test.trycloudflare.com", 1_900_000_000); n != 0 {
		t.Fatalf("a pairing is marked once, its first date kept: %d", n)
	}
	list, err := st.ListMobilePairings(ctx, "bob", 300)
	if err != nil || len(list) != 2 {
		t.Fatalf("both devices still listed: %+v %v", list, err)
	}
	for _, p := range list {
		switch p.ID {
		case "test":
			if p.TestClosedAt != "2027-01-15T08:00:00Z" || p.TestClosed != 1_800_000_000 {
				t.Fatalf("the test pairing is marked closed: %+v", p)
			}
		case "own":
			if p.TestAddress != "" || p.TestClosedAt != "" {
				t.Fatalf("a pairing through the gateway's own address is untouched: %+v", p)
			}
		}
	}
	if n, _ := st.CloseMobileTestHost(ctx, "", 1); n != 0 {
		t.Fatal("no host marks nothing")
	}
}
