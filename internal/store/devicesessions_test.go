package store

import (
	"context"
	"database/sql"
	"errors"
	"testing"
)

// Deleting a tenant, a membership or an account forgets the devices paired
// there, and the web view sessions their apps opened with them: a session
// left behind would slide on for as long as the app is used.
func TestDeletesEndTheSessionsOfTheDevicesTheyForget(t *testing.T) {
	cases := []struct {
		name string
		del  func(st *Store, ctx context.Context) (bool, error)
	}{
		{"tenant", func(st *Store, ctx context.Context) (bool, error) { return st.DeleteTenant(ctx, "t1") }},
		{"membership", func(st *Store, ctx context.Context) (bool, error) { return st.DeleteMembership(ctx, "bob", "t1") }},
		{"account", func(st *Store, ctx context.Context) (bool, error) { return st.DeleteUser(ctx, "bob") }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st, ctx := openPairings(t), context.Background()
			if err := st.CreateUser(ctx, User{ID: "bob", Username: "bob", Enabled: true}); err != nil {
				t.Fatal(err)
			}
			if err := st.SaveTenant(ctx, Tenant{ID: "t1", Name: "acme", Enabled: true, OwnerID: "bob"}); err != nil {
				t.Fatal(err)
			}
			if err := st.SaveMembership(ctx, Membership{UserID: "bob", TenantID: "t1", Type: "USER", Enabled: true}); err != nil {
				t.Fatal(err)
			}
			if err := st.CreateMobilePairing(ctx, MobilePairing{ID: "mp1", UserID: "bob", TenantID: "t1", Platform: "ios",
				Format: "phone", PublicKey: "k", State: MobileActive, CreatedAt: 1}, make([]byte, 32)); err != nil {
				t.Fatal(err)
			}
			for _, s := range []Session{
				{TokenHash: "device", UserID: "bob", TenantID: "t1", Method: "device", ExpiresAt: 1 << 40, PairingID: "mp1"},
				{TokenHash: "browser", UserID: "bob", TenantID: "t1", Method: "password", ExpiresAt: 1 << 40},
			} {
				if err := st.CreateSession(ctx, s); err != nil {
					t.Fatal(err)
				}
			}
			if gone, err := c.del(st, ctx); err != nil || !gone {
				t.Fatalf("delete: %v %v", gone, err)
			}
			if _, err := st.GetSession(ctx, "device"); !errors.Is(err, sql.ErrNoRows) {
				t.Fatalf("the device's session outlived the delete: %v", err)
			}
			if _, err := st.GetMobilePairing(ctx, "mp1"); err == nil {
				t.Fatal("the pairing outlived the delete")
			}
		})
	}
}
