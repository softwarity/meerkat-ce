package config

import (
	"context"
	"strings"
	"testing"

	"github.com/softwarity/meerkat/internal/edition"
	"github.com/softwarity/meerkat/internal/store"
)

// The fields an installation defines, on accounts and on tenants, travel with
// a configuration: exported, written as the files a git location holds, read
// back and applied on another gateway, they are there.
func TestTheFieldModelTravelsThroughTheFiles(t *testing.T) {
	ctx := context.Background()
	src := openTemp(t)
	users := []store.UserField{{Name: "employeeNumber", Kind: "text", Label: "Employee number"}}
	tenants := []store.UserField{{Name: "territory", Kind: "text", Label: "Territory"},
		{Name: "flightMode", Kind: "choice", Choices: []string{"FPL", "MANUAL"}}}
	if err := src.SetSetting(ctx, store.SettingUserFields, users); err != nil {
		t.Fatal(err)
	}
	if err := src.SetSetting(ctx, store.SettingTenantFields, tenants); err != nil {
		t.Fatal(err)
	}
	doc, _, err := Export(ctx, src)
	if err != nil {
		t.Fatal(err)
	}
	yaml, assets, err := Split(doc)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"employeeNumber", "territory", "flightMode"} {
		if !strings.Contains(string(yaml), name) {
			t.Errorf("the exported file does not carry %s:\n%s", name, yaml)
		}
	}
	files := map[string][]byte{"meerkat.yaml": yaml}
	for name, body := range assets {
		files[name] = body
	}
	back, err := Assemble(files)
	if err != nil {
		t.Fatal(err)
	}
	dst := openTemp(t)
	if _, err := Apply(ctx, dst, back, true); err != nil {
		t.Fatal(err)
	}
	var gotUsers, gotTenants []store.UserField
	_ = dst.GetSetting(ctx, store.SettingUserFields, &gotUsers)
	_ = dst.GetSetting(ctx, store.SettingTenantFields, &gotTenants)
	if len(gotUsers) != 1 || gotUsers[0].Name != "employeeNumber" {
		t.Errorf("account fields after the import = %+v", gotUsers)
	}
	// Tenant fields are an Enterprise capability: the community image leaves
	// them out of what it imports, and says so in the plan.
	if edition.Require("tenant fields") != nil {
		if len(gotTenants) != 0 {
			t.Errorf("the community image imported tenant fields: %+v", gotTenants)
		}
		return
	}
	if len(gotTenants) != 2 || gotTenants[1].Name != "flightMode" || len(gotTenants[1].Choices) != 2 {
		t.Errorf("tenant fields after the import = %+v", gotTenants)
	}
}
