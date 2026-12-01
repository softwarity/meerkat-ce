package admin

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/softwarity/meerkat/internal/store"
)

// The directory groups a rule editor offers: every name to root and the app
// admins, the names reported for the tenant's own members to its
// administrators - another tenant's people are not theirs to learn about.
func TestATenantAdminSeesItsMembersReportedGroupsOnly(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	if code, body := f.call(t, "PUT", "/api/auth-providers/acme", oidcBody("${acme-secret}"), f.rootC); code != http.StatusOK {
		t.Fatalf("put: %d %s", code, body)
	}
	for _, id := range []string{"carol", "dave"} {
		if err := f.api.st.CreateUser(ctx, store.User{ID: id, Username: id, PasswordHash: "x", Enabled: true}); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"t1", "t2"} {
		if err := f.api.st.SaveTenant(ctx, store.Tenant{ID: id, Name: "tenant-" + id, Enabled: true, OwnerID: "bob",
			BusinessAccess: store.BusinessAccess{Inherited: true}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.api.st.SaveMembership(ctx, store.Membership{UserID: "carol", TenantID: "t1", Type: store.MemberUser, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if err := f.api.st.SaveMembership(ctx, store.Membership{UserID: "dave", TenantID: "t2", Type: store.MemberUser, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if err := f.api.st.LinkIdentity(ctx, "acme", "sub-carol", "carol", []string{"cn=sales"}); err != nil {
		t.Fatal(err)
	}
	if err := f.api.st.LinkIdentity(ctx, "acme", "sub-dave", "dave", []string{"cn=board"}); err != nil {
		t.Fatal(err)
	}
	read := func(c *http.Cookie) string {
		t.Helper()
		code, out := f.call(t, "GET", "/api/tenants/t1/group-rules/reported", "", c)
		if code != http.StatusOK {
			t.Fatalf("reported: %d %s", code, out)
		}
		var names []string
		if err := json.Unmarshal([]byte(out), &names); err != nil {
			t.Fatal(err)
		}
		return strings.Join(names, ",")
	}
	if got := read(issue(t, f.api.sm, "bob")); got != "cn=sales" {
		t.Errorf("t1's administrator reads %q, want its member's group only", got)
	}
	if got := read(f.rootC); got != "cn=board,cn=sales" {
		t.Errorf("root reads %q, want every group", got)
	}
}
