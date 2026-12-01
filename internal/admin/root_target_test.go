package admin

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/softwarity/meerkat/internal/store"
)

// An app admin administers the accounts, not the root accounts: editing one,
// resetting its password, flagging it or deleting it would be taking over the
// gateway (the temporary password comes back in the answer).
func TestAppAdminCannotTouchARootAccount(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	for _, u := range []store.User{
		{ID: "root2", Username: "root2", PasswordHash: "x", Root: true, Enabled: true},
		{ID: "app", Username: "app", PasswordHash: "x", AppAdmin: true, Enabled: true},
	} {
		if err := f.api.st.CreateUser(ctx, u); err != nil {
			t.Fatal(err)
		}
	}
	appC := issue(t, f.api.sm, "app")

	for _, c := range []struct{ method, path, body string }{
		{"POST", "/api/users/root/reset-password", ""},
		{"POST", "/api/users/root/reset-password?send=mail", ""},
		{"PUT", "/api/users/root", `{"username":"root","email":"evil@example.com","enabled":true,"root":true}`},
		{"PUT", "/api/users/root2", `{"username":"root2","enabled":false,"root":true}`},
		{"POST", "/api/users/root/must-change-password", ""},
		{"DELETE", "/api/users/root2", ""},
	} {
		code, out := f.call(t, c.method, c.path, c.body, appC)
		if code != http.StatusForbidden || !strings.Contains(out, "requires root") {
			t.Errorf("app admin %s %s: %d %s, want 403 naming root", c.method, c.path, code, out)
		}
	}
	got, err := f.api.st.GetUserByID(ctx, "root")
	if err != nil {
		t.Fatal(err)
	}
	if got.Email != "" || got.MustChangePassword || got.PasswordHash != "x" {
		t.Fatalf("root account changed by an app admin: %+v", got)
	}
	if _, err := f.api.st.GetUserByID(ctx, "root2"); err != nil {
		t.Fatalf("root2 deleted by an app admin: %v", err)
	}

	// The same acts on an ordinary account stay the app admin's.
	if code, out := f.call(t, "POST", "/api/users/bob/must-change-password", "", appC); code != http.StatusOK {
		t.Fatalf("app admin flags an ordinary account: %d %s", code, out)
	}
	// And root still edits a root account.
	if code, out := f.call(t, "POST", "/api/users/root2/must-change-password", "", f.rootC); code != http.StatusOK {
		t.Fatalf("root flags another root: %d %s", code, out)
	}
}

// A tenant admin may join any account to their tenant: what they may then do
// to it stops at the accounts that carry a capability of the gateway.
func TestTenantAdminCannotResetACapabilityHolder(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	for _, u := range []store.User{
		{ID: "infra", Username: "infra", PasswordHash: "x", InfraAdmin: true, Enabled: true},
		{ID: "dev", Username: "dev", PasswordHash: "x", Dev: true, Enabled: true},
		{ID: "carol", Username: "carol", PasswordHash: "x", Enabled: true},
	} {
		if err := f.api.st.CreateUser(ctx, u); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.api.st.SaveTenant(ctx, store.Tenant{ID: "t1", Name: "acme", Enabled: true, OwnerID: "bob",
		BusinessAccess: store.BusinessAccess{Inherited: true}}); err != nil {
		t.Fatal(err)
	}
	bobC := issue(t, f.api.sm, "bob")
	for _, id := range []string{"infra", "dev", "carol"} {
		if code, out := f.call(t, "PUT", "/api/tenants/t1/members/"+id, `{"type":"USER","enabled":true}`, bobC); code != http.StatusOK {
			t.Fatalf("join %s: %d %s", id, code, out)
		}
	}
	for _, id := range []string{"infra", "dev"} {
		for _, path := range []string{
			"/api/tenants/t1/members/" + id + "/reset-password",
			"/api/tenants/t1/members/" + id + "/reset-password?send=mail",
		} {
			code, out := f.call(t, "POST", path, "", bobC)
			if code != http.StatusForbidden || !strings.Contains(out, "capability") {
				t.Errorf("tenant admin POST %s: %d %s, want 403", path, code, out)
			}
		}
		code, out := f.call(t, "GET", "/api/tenants/t1/members/"+id+"/logins", "", bobC)
		if code != http.StatusForbidden {
			t.Errorf("tenant admin reads %s's sign-ins: %d %s, want 403", id, code, out)
		}
	}
	if got, _ := f.api.st.GetUserByID(ctx, "infra"); got.PasswordHash != "x" {
		t.Fatal("the infra admin's password was reset by a tenant admin")
	}

	// An ordinary member stays the tenant admin's to help.
	if code, out := f.call(t, "POST", "/api/tenants/t1/members/carol/reset-password", "", bobC); code != http.StatusUnprocessableEntity || !strings.Contains(out, "no e-mail address") {
		t.Fatalf("tenant admin resets an ordinary member without an address: %d %s, want the refusal past the capability guard", code, out)
	}
	if code, out := f.call(t, "GET", "/api/tenants/t1/members/carol/logins", "", bobC); code != http.StatusOK {
		t.Fatalf("tenant admin reads an ordinary member's sign-ins: %d %s", code, out)
	}
	// And root resets anyone.
	if code, out := f.call(t, "POST", "/api/tenants/t1/members/infra/reset-password", "", f.rootC); code != http.StatusOK {
		t.Fatalf("root resets the infra admin through the tenant: %d %s", code, out)
	}
}
