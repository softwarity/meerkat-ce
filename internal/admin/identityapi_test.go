package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/softwarity/meerkat/internal/gateway"
	"github.com/softwarity/meerkat/internal/store"
)

// TestTheIdentityAPIIsOffUntilSwitchedOn: an installation that said nothing
// lists nothing, whoever asks, and says where to turn it on.
func TestTheIdentityAPIIsOffUntilSwitchedOn(t *testing.T) {
	f := setupBare(t)
	srv := internalPlane(t, f)
	if err := f.api.st.SetIdentityAPI(context.Background(), store.IdentityAPISettings{
		Access: store.InternalAccess{Mode: store.InternalAccessNone}}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{InternalUsersPath, InternalTenantsPath} {
		if code, out := on(t, srv, "GET", path, "", "", nil); code != http.StatusForbidden ||
			!strings.Contains(out, "switched off") {
			t.Errorf("GET %s = %d %s, want 403 naming the switch", path, code, out)
		}
	}
}

// TestTheIdentityDoorFollowsItsOwnAccess: the setting decides who lists, an
// identity token opens that door and no other, and what is listed carries no
// privilege and no password state.
func TestTheIdentityDoorFollowsItsOwnAccess(t *testing.T) {
	f := setupBare(t)
	srv := internalPlane(t, f)
	ctx := context.Background()

	const path = "/api/settings/identity-api"
	code, out := f.call(t, "PUT", path, `{"enabled":true,"access":{"mode":"token","callers":["crm"]}}`, f.rootC)
	if code != http.StatusOK {
		t.Fatalf("PUT = %d %s", code, out)
	}
	var view identityAPIView
	if err := json.Unmarshal([]byte(out), &view); err != nil {
		t.Fatal(err)
	}
	if !view.Enabled || view.Access.Mode != store.InternalAccessToken || !view.Access.Editable ||
		view.Users != InternalUsersPath || view.Tenants != InternalTenantsPath {
		t.Errorf("view = %+v", view)
	}
	if code, _ := f.call(t, "PUT", path, `{"enabled":true,"access":{"mode":"none"}}`, f.plainC); code != http.StatusForbidden {
		t.Errorf("a plain account writes the setting: %d", code)
	}

	mint := func(name, scope string) string {
		t.Helper()
		code, out := f.call(t, "POST", "/api/admin-tokens", `{"name":"`+name+`","scope":"`+scope+`"}`, f.rootC)
		var tok struct{ Token string }
		if err := json.Unmarshal([]byte(out), &tok); err != nil || tok.Token == "" {
			t.Fatalf("mint %s: %d %s", name, code, out)
		}
		return tok.Token
	}
	crm, other, mail := mint("crm", store.ScopeIdentity), mint("other", store.ScopeIdentity), mint("mail", store.ScopeMail)

	if code, out := on(t, srv, "GET", InternalUsersPath, "", "", nil); code != http.StatusUnauthorized {
		t.Errorf("no token: %d %s", code, out)
	}
	if code, out := on(t, srv, "GET", InternalUsersPath, "", other, nil); code != http.StatusForbidden {
		t.Errorf("an identity token the list does not name: %d %s", code, out)
	}
	if code, out := on(t, srv, "GET", InternalTenantsPath, "", mail, nil); code != http.StatusForbidden {
		t.Errorf("a mail token lists the tenants: %d %s", code, out)
	}

	users, err := f.api.st.ListUsers(ctx)
	if err != nil || len(users) < 2 {
		t.Fatalf("the fixture's accounts: %d %v", len(users), err)
	}
	var member, root store.User
	for _, u := range users {
		if u.Root {
			root = u
		} else {
			member = u
		}
	}
	tenant := store.Tenant{ID: "t-acme", Name: "Acme", Enabled: true, CreatedBy: root.ID, OwnerID: root.ID}
	if err := f.api.st.SaveTenant(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	if err := f.api.st.SaveMembership(ctx, store.Membership{UserID: member.ID, TenantID: tenant.ID, Type: "USER", Enabled: true}); err != nil {
		t.Fatal(err)
	}

	code, out = on(t, srv, "GET", InternalUsersPath, "", crm, nil)
	var all []map[string]any
	if err := json.Unmarshal([]byte(out), &all); code != http.StatusOK || err != nil || len(all) != len(users) {
		t.Fatalf("users = %d %s (%v), want %d accounts", code, out, err, len(users))
	}
	for _, k := range []string{"root", "appAdmin", "infraAdmin", "mustChangePassword", "hasPassword", "mfaRequired"} {
		if _, there := all[0][k]; there {
			t.Errorf("an account is listed with %q", k)
		}
	}

	code, out = on(t, srv, "GET", InternalUsersPath+"?tenant="+tenant.ID, "", crm, nil)
	var members []internalUser
	if err := json.Unmarshal([]byte(out), &members); code != http.StatusOK || err != nil || len(members) != 1 ||
		members[0].ID != member.ID || members[0].Member == nil || members[0].Member.Type != "USER" {
		t.Fatalf("members = %d %s (%v)", code, out, err)
	}
	if code, out := on(t, srv, "GET", InternalUsersPath+"?tenant=nope", "", crm, nil); code != http.StatusNotFound ||
		!strings.Contains(out, InternalTenantsPath) {
		t.Errorf("an unknown tenant: %d %s", code, out)
	}

	code, out = on(t, srv, "GET", InternalTenantsPath, "", crm, nil)
	var tenants []internalTenant
	if err := json.Unmarshal([]byte(out), &tenants); code != http.StatusOK || err != nil {
		t.Fatalf("tenants = %d %s (%v)", code, out, err)
	}
	found := false
	for _, x := range tenants {
		found = found || (x.ID == tenant.ID && x.Name == "Acme" && x.Enabled)
	}
	if !found {
		t.Errorf("the tenant is not listed: %s", out)
	}
	// The credential of a service opens nothing an operator uses.
	if code, _ := bearerPost(t, f, crm, "/api/users", `{}`); code != http.StatusForbidden {
		t.Errorf("an identity token reaches the control plane: %d", code)
	}
}

// TestADeveloperTriesTheInternalPlaneAsThemselves: a Try it out handed over
// by the developer docs is admitted under the developer's name, whatever the
// mode and the list say of services; the port itself still asks for its
// credential; and the API's own switch still decides whether it answers.
func TestADeveloperTriesTheInternalPlaneAsThemselves(t *testing.T) {
	f := setupBare(t)
	mux := http.NewServeMux()
	f.api.RegisterInternal(mux)
	try := func() (int, string) {
		t.Helper()
		req := httptest.NewRequest("GET", InternalUsersPath, nil)
		req = req.WithContext(gateway.WithDeveloper(req.Context(), "dev"))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
	set := func(enabled bool) {
		t.Helper()
		if err := f.api.st.SetIdentityAPI(context.Background(), store.IdentityAPISettings{Enabled: enabled,
			Access: store.InternalAccess{Mode: store.InternalAccessToken, Callers: []string{"crm"}}}); err != nil {
			t.Fatal(err)
		}
	}
	set(false)
	if code, out := try(); code != http.StatusForbidden || !strings.Contains(out, "switched off") {
		t.Errorf("switched off: %d %s", code, out)
	}
	set(true)
	if code, out := try(); code != http.StatusOK {
		t.Errorf("a developer, no token, token mode: %d %s", code, out)
	}
	srv := internalPlane(t, f)
	if code, out := on(t, srv, "GET", InternalUsersPath, "", "", nil); code != http.StatusUnauthorized {
		t.Errorf("the port itself, no token: %d %s", code, out)
	}
}
