package admin

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/softwarity/meerkat/internal/edition"
)

// TestAnAgentReachesEveryCustomField: the application's model, a tenant's own
// and member fields, and the values at each level - all through dedicated
// tools, each refusing a name no definition claims rather than dropping it in
// silence, and each read saying the name a service finds it under.
func TestAnAgentReachesEveryCustomField(t *testing.T) {
	a, ctx := grantAPI(t)
	if _, err := a.toolSaveMember(ctx, json.RawMessage(`{"tenant":"Acme","username":"jo"}`)); err != nil {
		t.Fatal(err)
	}

	// The application's account fields, then a value on an account.
	if _, err := a.toolSaveFieldModel(ctx, json.RawMessage(`{"which":"account","fields":[{"name":"costCenter","kind":"choice","choices":["A1","B2"]}]}`)); err != nil {
		t.Fatalf("save_field_model: %v", err)
	}
	out, err := a.toolGetFieldModel(ctx, nil)
	if err != nil || !strings.Contains(mustJSON(t, out), "costCenter") {
		t.Fatalf("get_field_model: %v %s", err, mustJSON(t, out))
	}
	if _, err := a.toolSaveUser(ctx, json.RawMessage(`{"username":"jo","fields":{"nope":"x"}}`)); err == nil || !strings.Contains(err.Error(), "costCenter") {
		t.Fatalf("an unknown account field was not refused with the list: %v", err)
	}
	if _, err := a.toolSaveUser(ctx, json.RawMessage(`{"username":"jo","fields":{"costCenter":"Z9"}}`)); err == nil {
		t.Fatal("a value off the choice list was accepted")
	}
	if _, err := a.toolSaveUser(ctx, json.RawMessage(`{"username":"jo","fields":{"costCenter":"B2"}}`)); err != nil {
		t.Fatalf("save_user fields: %v", err)
	}
	users, _ := a.toolListUsers(ctx, nil)
	if !strings.Contains(mustJSON(t, users), `"costCenter":"B2"`) {
		t.Errorf("list_users does not carry the value: %s", mustJSON(t, users))
	}
	// Saving something else keeps it: the values merge.
	if _, err := a.toolSaveUser(ctx, json.RawMessage(`{"username":"jo","fullname":"Jo"}`)); err != nil {
		t.Fatal(err)
	}
	if u, _ := a.st.GetUserByUsername(ctx, "jo"); u.Fields["costCenter"] != "B2" {
		t.Errorf("a save without fields lost the value: %v", u.Fields)
	}

	// A tenant's own and member fields are the Enterprise's.
	defs := `{"tenant":"Acme","ownFields":[{"name":"region","kind":"text"}],"ownValues":{"region":"EU"},` +
		`"memberFields":[{"name":"operator","kind":"choice","choices":["ABC","XYZ"]}]}`
	_, err = a.toolSaveTenantFields(ctx, json.RawMessage(defs))
	if !edition.Enterprise {
		if err == nil {
			t.Fatal("the community image let a tenant define its own fields")
		}
		return
	}
	if err != nil {
		t.Fatalf("save_tenant_fields: %v", err)
	}
	tenants, _ := a.toolListTenants(ctx, nil)
	for _, want := range []string{`"region":"EU"`, "tenant:region in a JWT, Tenant-region in a header", "member:operator in a JWT, Member-operator in a header"} {
		if !strings.Contains(mustJSON(t, tenants), want) {
			t.Errorf("list_tenants lacks %s: %s", want, mustJSON(t, tenants))
		}
	}
	// A member without a value is said to miss it.
	members, _ := a.toolListMembers(ctx, json.RawMessage(`{"tenant":"Acme"}`))
	if !strings.Contains(mustJSON(t, members), `"missing":["operator"]`) {
		t.Errorf("list_members does not say what is missing: %s", mustJSON(t, members))
	}
	if _, err := a.toolSaveMember(ctx, json.RawMessage(`{"tenant":"Acme","username":"jo","fields":{"region":"EU"}}`)); err == nil || !strings.Contains(err.Error(), "operator") {
		t.Fatalf("a tenant field given as a member field was not refused with the list: %v", err)
	}
	if _, err := a.toolSaveMember(ctx, json.RawMessage(`{"tenant":"Acme","username":"jo","fields":{"operator":"QQQ"}}`)); err == nil {
		t.Fatal("a member value off the list was accepted")
	}
	if _, err := a.toolSaveMember(ctx, json.RawMessage(`{"tenant":"Acme","username":"jo","fields":{"operator":"XYZ"}}`)); err != nil {
		t.Fatalf("save_member fields: %v", err)
	}
	members, _ = a.toolListMembers(ctx, json.RawMessage(`{"tenant":"Acme"}`))
	if s := mustJSON(t, members); !strings.Contains(s, `"operator":"XYZ"`) || strings.Contains(s, "missing") {
		t.Errorf("list_members does not carry the member's value: %s", s)
	}
	// Groups changed later keep the value.
	if _, err := a.toolSaveMember(ctx, json.RawMessage(`{"tenant":"Acme","username":"jo","groups":[]}`)); err != nil {
		t.Fatal(err)
	}
	if m, _ := a.st.GetMembership(ctx, "u1", "t1"); m.Fields["operator"] != "XYZ" {
		t.Errorf("a save without fields lost the member's value: %v", m.Fields)
	}
	// An empty string clears one.
	if _, err := a.toolSaveMember(ctx, json.RawMessage(`{"tenant":"Acme","username":"jo","fields":{"operator":""}}`)); err != nil {
		t.Fatal(err)
	}
	if m, _ := a.st.GetMembership(ctx, "u1", "t1"); m.Fields["operator"] != "" {
		t.Errorf("an empty value did not clear it: %v", m.Fields)
	}
	// Left out, the definitions stay; an empty list removes them.
	if _, err := a.toolSaveTenantFields(ctx, json.RawMessage(`{"tenant":"Acme","ownValues":{"region":"US"}}`)); err != nil {
		t.Fatal(err)
	}
	if got, _ := a.st.GetTenant(ctx, "t1"); len(got.MemberFields) != 1 || got.OwnValues["region"] != "US" {
		t.Errorf("a save of the values touched the definitions: %+v", got)
	}
	if _, err := a.toolSaveTenantFields(ctx, json.RawMessage(`{"tenant":"Acme","memberFields":[]}`)); err != nil {
		t.Fatal(err)
	}
	if got, _ := a.st.GetTenant(ctx, "t1"); len(got.MemberFields) != 0 || len(got.OwnFields) != 1 {
		t.Errorf("an empty list did not remove the member fields alone: %+v", got)
	}
}
