package store

import (
	"testing"

	"github.com/softwarity/meerkat/internal/store/dbtest"
)

// A restricted tenant is closed by default: its people open the routes that
// name it, and no other, whatever they hold.
func TestARestrictedTenantOpensOnlyWhatNamesIt(t *testing.T) {
	wall := Caller{Authenticated: true, Username: "wall", TenantID: "control", Restricted: true,
		Roles: []string{"viewer"}, Capabilities: []string{CapRoot}}
	free := wall
	free.Restricted = false

	for name, tc := range map[string]struct {
		rule         Access
		shut, admits bool
	}{
		"names the tenant":                 {Access{Level: AccessTenants, Tenants: []string{"control"}}, false, true},
		"names it, and asks a role held":   {Access{Level: AccessTenants, Tenants: []string{"control"}, Roles: []string{"viewer"}}, false, true},
		"names it, and asks a role lacked": {Access{Level: AccessTenants, Tenants: []string{"control"}, Roles: []string{"editor"}}, false, false},
		"names another tenant":             {Access{Level: AccessTenants, Tenants: []string{"acme"}}, true, false},
		"any signed-in account":            {Access{Level: AccessAuth}, true, false},
		"any tenant":                       {Access{Level: AccessTenant}, true, false},
		"a role, in any tenant":            {Access{Roles: []string{"viewer"}}, true, false},
		"a capability, root included":      {Access{Level: AccessCapable, Capabilities: []string{CapInfraAdmin}}, true, false},
		"names the person":                 {Access{Level: AccessDeny, Users: []string{"wall"}}, false, true},
		"poses no condition":               {Access{}, false, true},
	} {
		if got := tc.rule.Shut(wall); got != tc.shut {
			t.Errorf("%s: shut = %v, want %v", name, got, tc.shut)
		}
		if got := tc.rule.Admits(wall); got != tc.admits {
			t.Errorf("%s: admits = %v, want %v", name, got, tc.admits)
		}
		// The same person under a tenant that is not restricted is judged by
		// the rule alone, as before.
		if tc.rule.Shut(free) {
			t.Errorf("%s: shut to a tenant that is not restricted", name)
		}
		if got, want := tc.rule.Admits(free), tc.rule.Grants(free); got != want {
			t.Errorf("%s: unrestricted admits = %v, grants = %v", name, got, want)
		}
	}
}

// The setting is the tenant's, and it survives a save and a read.
func TestRestrictedIsStoredOnTheTenant(t *testing.T) {
	st, err := OpenAt(t.TempDir(), dbtest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := t.Context()
	if st.TenantRestricted(ctx, "") || st.TenantRestricted(ctx, "nowhere") {
		t.Fatal("no tenant, or an unknown one, is not restricted")
	}
	if err := st.SaveTenant(ctx, Tenant{ID: "control", Name: "control", Enabled: true, Restricted: true}); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetTenant(ctx, "control")
	if err != nil || !got.Restricted || !st.TenantRestricted(ctx, "control") {
		t.Fatalf("restricted not read back: %+v %v", got, err)
	}
	got.Restricted = false
	if err := st.SaveTenant(ctx, got); err != nil {
		t.Fatal(err)
	}
	if st.TenantRestricted(ctx, "control") {
		t.Fatal("lifted, and still restricted")
	}
}
