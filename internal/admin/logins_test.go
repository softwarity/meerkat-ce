package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/softwarity/meerkat/internal/store"
)

// A tenant's administrators read the sign-ins that entered THEIR tenant; the
// account's whole history, every tenant and none, is root's and the app
// admin's.
func TestMemberLoginsAreTheTenantsOwn(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	if err := f.api.st.CreateUser(ctx, store.User{ID: "carol", Username: "carol", PasswordHash: "x", Enabled: true}); err != nil {
		t.Fatal(err)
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
	for _, e := range []store.LoginEvent{
		{ID: "e1", Method: "password", At: 1},
		{ID: "e2", Method: "password", At: 2, TenantID: "t1"},
		{ID: "e3", Method: store.LoginMethodTenant, At: 3, TenantID: "t2"},
	} {
		if err := f.api.st.AddLoginEvent(ctx, e, "carol"); err != nil {
			t.Fatal(err)
		}
	}
	read := func(path string, c *http.Cookie) []loginView {
		t.Helper()
		code, out := f.call(t, "GET", path, "", c)
		if code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, code, out)
		}
		var got []loginView
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	bobC := issue(t, f.api.sm, "bob")
	if got := read("/api/tenants/t1/members/carol/logins", bobC); len(got) != 1 || got[0].ID != "e2" {
		t.Errorf("tenant t1 reads %+v, want e2 only", got)
	}
	if got := read("/api/tenants/t2/members/carol/logins", bobC); len(got) != 1 || got[0].ID != "e3" || got[0].TenantName != "tenant-t2" {
		t.Errorf("tenant t2 reads %+v, want e3 only, named", got)
	}
	if got := read("/api/users/carol/logins", f.rootC); len(got) != 3 || got[0].ID != "e3" || got[2].TenantID != "" {
		t.Errorf("the whole history reads %+v, want all three, newest first", got)
	}
}
