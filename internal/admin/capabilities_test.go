package admin

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/softwarity/meerkat/internal/store"
)

// A capability is handed out by somebody who holds it, and never by its own
// holder to themselves: an app admin does not mint infra admins, and does not
// widen nor narrow their own perimeter. Root is unchanged.
func TestCapabilitiesAreGrantedByTheirHolders(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	for _, u := range []store.User{
		{ID: "apa", Username: "apa", PasswordHash: "x", AppAdmin: true, Enabled: true},
		{ID: "apdev", Username: "apdev", PasswordHash: "x", AppAdmin: true, Dev: true, Enabled: true},
		{ID: "infra", Username: "infra", PasswordHash: "x", InfraAdmin: true, Enabled: true},
	} {
		if err := f.api.st.CreateUser(ctx, u); err != nil {
			t.Fatal(err)
		}
	}
	apC := issue(t, f.api.sm, "apa")
	apDevC := issue(t, f.api.sm, "apdev")

	forbidden := func(what, method, path, body string, c *http.Cookie, want string) {
		t.Helper()
		code, out := f.call(t, method, path, body, c)
		if code != http.StatusForbidden || !strings.Contains(out, want) {
			t.Errorf("%s: %d %s, want 403 saying %q", what, code, out, want)
		}
	}
	allowed := func(what, method, path, body string, c *http.Cookie, wantCode int) {
		t.Helper()
		if code, out := f.call(t, method, path, body, c); code != wantCode {
			t.Errorf("%s: %d %s, want %d", what, code, out, wantCode)
		}
	}

	// Their own capabilities, both ways, whatever they hold.
	forbidden("an app admin drops their own appAdmin", "PUT", "/api/users/apa",
		`{"username":"apa","enabled":true}`, apC, "your own capabilities")
	forbidden("an app admin gives themselves dev", "PUT", "/api/users/apa",
		`{"username":"apa","enabled":true,"appAdmin":true,"dev":true}`, apC, "your own capabilities")
	forbidden("an app admin with dev drops their own dev", "PUT", "/api/users/apdev",
		`{"username":"apdev","enabled":true,"appAdmin":true}`, apDevC, "your own capabilities")
	// Somebody else's, only the ones they hold.
	forbidden("an app admin grants infraAdmin", "PUT", "/api/users/bob",
		`{"username":"bob","enabled":true,"infraAdmin":true}`, apC, "infraAdmin requires holding it")
	forbidden("an app admin revokes infraAdmin", "PUT", "/api/users/infra",
		`{"username":"infra","enabled":true}`, apC, "you may grant or revoke: appAdmin")
	forbidden("an app admin grants dev", "PUT", "/api/users/bob",
		`{"username":"bob","enabled":true,"dev":true}`, apC, "dev requires holding it")
	forbidden("an app admin creates a tenant creator", "POST", "/api/users",
		`{"username":"tc","tenantCreator":true}`, apC, "tenantCreator requires holding it")
	if _, err := f.api.st.GetUserByUsername(ctx, "tc"); err == nil {
		t.Error("the refused account was created all the same")
	}

	allowed("an app admin grants appAdmin", "PUT", "/api/users/bob",
		`{"username":"bob","enabled":true,"appAdmin":true}`, apC, http.StatusOK)
	allowed("an app admin with dev grants dev", "PUT", "/api/users/bob",
		`{"username":"bob","enabled":true,"appAdmin":true,"dev":true}`, apDevC, http.StatusOK)
	allowed("an app admin with dev revokes dev and appAdmin", "PUT", "/api/users/bob",
		`{"username":"bob","enabled":true}`, apDevC, http.StatusOK)
	allowed("an app admin creates an app admin", "POST", "/api/users",
		`{"username":"ap2","appAdmin":true}`, apC, http.StatusCreated)
	// An edit that leaves capabilities alone is untouched by the rule, the
	// actor's own included.
	allowed("an app admin edits their own name", "PUT", "/api/users/apa",
		`{"username":"apa","fullname":"A. P. Admin","enabled":true,"appAdmin":true}`, apC, http.StatusOK)
	allowed("an app admin edits the infra admin's name", "PUT", "/api/users/infra",
		`{"username":"infra","fullname":"Infra","enabled":true,"infraAdmin":true}`, apC, http.StatusOK)

	// Root, unchanged.
	allowed("root grants everything", "PUT", "/api/users/bob",
		`{"username":"bob","enabled":true,"infraAdmin":true,"appAdmin":true,"dev":true,"tenantCreator":true}`,
		f.rootC, http.StatusOK)
	allowed("root changes their own", "PUT", "/api/users/root",
		`{"username":"root","enabled":true,"root":true,"dev":true}`, f.rootC, http.StatusOK)

	got, err := f.api.st.GetUserByID(ctx, "infra")
	if err != nil {
		t.Fatal(err)
	}
	if !got.InfraAdmin {
		t.Fatal("the infra admin lost the capability to an app admin")
	}
}
