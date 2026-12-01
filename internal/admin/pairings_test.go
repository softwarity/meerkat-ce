package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/softwarity/meerkat/internal/mobile"
	"github.com/softwarity/meerkat/internal/store"
)

// An account's paired phones, as administrators see them: every tenant for
// root and the app admins, one tenant's for that tenant's administrators.
// Removing one ends the sessions its app opened; the community image does not
// carry the app at all.
func TestAdministratorsListAndRemovePairedPhones(t *testing.T) {
	was := mobile.Linked()
	mobile.SetLinked(true)
	t.Cleanup(func() { mobile.SetLinked(was) })
	f := setupBare(t)
	ctx := context.Background()
	now := time.Now().Unix()
	for _, u := range []store.User{
		{ID: "apa", Username: "apa", PasswordHash: "x", AppAdmin: true, Enabled: true},
		{ID: "carol", Username: "carol", PasswordHash: "x", Enabled: true},
	} {
		if err := f.api.st.CreateUser(ctx, u); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"t1", "t2"} {
		if err := f.api.st.SaveTenant(ctx, store.Tenant{ID: id, Name: "tenant-" + id, Enabled: true, OwnerID: "bob",
			BusinessAccess: store.BusinessAccess{Inherited: true}}); err != nil {
			t.Fatal(err)
		}
		if err := f.api.st.SaveMembership(ctx, store.Membership{UserID: "carol", TenantID: id, Type: store.MemberUser, Enabled: true}); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []store.MobilePairing{
		{ID: "p1", UserID: "carol", TenantID: "t1", Platform: "ios", Format: "phone", Name: "Carol's phone", State: store.MobileActive, CreatedAt: now, SeenAt: now},
		{ID: "p2", UserID: "carol", TenantID: "t2", Platform: "android", Format: "tablet", Name: "Tablet", State: store.MobileActive, CreatedAt: now - 1},
	} {
		if err := f.api.st.CreateMobilePairing(ctx, p, []byte("0123456789abcdef0123456789abcdef")); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.api.st.CreateSession(ctx, store.Session{TokenHash: "s-p1", UserID: "carol", TenantID: "t1", Plane: "data",
		ExpiresAt: now + 3600, PairingID: "p1"}); err != nil {
		t.Fatal(err)
	}
	appC := issue(t, f.api.sm, "apa")
	bobC := issue(t, f.api.sm, "bob")
	list := func(path string, c *http.Cookie) []string {
		t.Helper()
		code, out := f.call(t, "GET", path, "", c)
		if code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, code, out)
		}
		var got []store.MobilePairing
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Fatal(err)
		}
		ids := []string{}
		for _, p := range got {
			ids = append(ids, p.ID)
		}
		return ids
	}

	if got := list("/api/users/carol/pairings", appC); strings.Join(got, ",") != "p1,p2" {
		t.Errorf("the app admin sees %v, want both", got)
	}
	if got := list("/api/tenants/t2/members/carol/pairings", bobC); strings.Join(got, ",") != "p2" {
		t.Errorf("tenant t2 sees %v, want its own only", got)
	}
	if code, _ := f.call(t, "GET", "/api/users/carol/pairings", "", bobC); code != http.StatusForbidden {
		t.Errorf("a tenant admin read every tenant's phones: %d", code)
	}

	// Another tenant's phone is not this tenant's to remove.
	if code, out := f.call(t, "DELETE", "/api/tenants/t2/members/carol/pairings/p1", "", bobC); code != http.StatusNotFound {
		t.Fatalf("tenant t2 removed t1's phone: %d %s", code, out)
	}
	if code, out := f.call(t, "DELETE", "/api/tenants/t1/members/carol/pairings/p1", "", bobC); code != http.StatusNoContent {
		t.Fatalf("tenant t1 removes its phone: %d %s", code, out)
	}
	if _, err := f.api.st.GetMobilePairing(ctx, "p1"); err == nil {
		t.Fatal("the removed pairing is still there")
	}
	if _, err := f.api.st.GetSession(ctx, "s-p1"); err == nil {
		t.Fatal("the removed phone's session outlived it")
	}
	if code, out := f.call(t, "DELETE", "/api/users/carol/pairings/p2", "", appC); code != http.StatusNoContent {
		t.Fatalf("the app admin removes a phone: %d %s", code, out)
	}
	if got := list("/api/users/carol/pairings", f.rootC); len(got) != 0 {
		t.Fatalf("left after removal: %v", got)
	}

	// The community image: absent.
	mobile.SetLinked(false)
	if code, out := f.call(t, "GET", "/api/users/carol/pairings", "", f.rootC); code != http.StatusNotFound || !strings.Contains(out, "Enterprise") {
		t.Fatalf("community image: %d %s", code, out)
	}
}
