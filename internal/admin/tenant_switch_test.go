package admin

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/softwarity/meerkat/internal/store"
)

// Switching a tenant on or off is root's and the app admins': a tenant's own
// administrator saves everything else about it, and leaves enabled alone.
func TestOnlyTheApplicationSwitchesATenantOff(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	if err := f.api.st.CreateUser(ctx, store.User{ID: "apa", Username: "apa", PasswordHash: "x", AppAdmin: true, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if err := f.api.st.SaveTenant(ctx, store.Tenant{ID: "t1", Name: "acme", Enabled: true, OwnerID: "bob",
		BusinessAccess: store.BusinessAccess{Inherited: true}}); err != nil {
		t.Fatal(err)
	}
	// The app admin reaches the tenant as one of its administrators.
	if err := f.api.st.SaveMembership(ctx, store.Membership{UserID: "apa", TenantID: "t1", Type: store.MemberAdmin, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	bobC := issue(t, f.api.sm, "bob")
	appC := issue(t, f.api.sm, "apa")
	body := func(name string, enabled bool) string {
		e := "false"
		if enabled {
			e = "true"
		}
		return `{"name":"` + name + `","enabled":` + e + `,"businessAccess":{"inherited":true}}`
	}

	code, out := f.call(t, "PUT", "/api/tenants/t1", body("acme", false), bobC)
	if code != http.StatusForbidden || !strings.Contains(out, "root or app admin") {
		t.Fatalf("the tenant's admin switched it off: %d %s", code, out)
	}
	if got, _ := f.api.st.GetTenant(ctx, "t1"); !got.Enabled {
		t.Fatal("the refused save switched the tenant off")
	}
	if code, out := f.call(t, "PUT", "/api/tenants/t1", body("acme corp", true), bobC); code != http.StatusOK {
		t.Fatalf("the tenant's admin renames it: %d %s", code, out)
	}
	if code, out := f.call(t, "PUT", "/api/tenants/t1", body("acme corp", false), appC); code != http.StatusOK {
		t.Fatalf("the app admin switches it off: %d %s", code, out)
	}
	if code, out := f.call(t, "PUT", "/api/tenants/t1", body("acme corp", true), f.rootC); code != http.StatusOK {
		t.Fatalf("root switches it back on: %d %s", code, out)
	}
}
