package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/softwarity/meerkat/internal/mcp"
	"github.com/softwarity/meerkat/internal/store"
)

// Custom fields, as far as an agent reaches them.
//
// Three levels, and the level is what decides who writes and the name a
// service reads:
//
//   - the application's (Infra > Model): definitions for every account and
//     every tenant, written by an infra admin; the values by root or an app
//     admin. They travel under their own name, when a route picks them.
//   - a tenant's own: defined and filled by its administrators, always sent,
//     as tenant:<name> in a JWT and Tenant-<name> in a header.
//   - a tenant's member fields: defined by its administrators, filled per
//     member (save_member), always sent as member:<name> / Member-<name>.
//
// The tools say those names in their answers, because "where does the
// service find it" is the question behind every one of these calls.

// fieldValuesSchema is the argument every value-writing tool takes.
func fieldValuesSchema(what string) map[string]any {
	return map[string]any{
		"type":                 "object",
		"additionalProperties": map[string]any{"type": "string"},
		"description": what + " By field name, MERGED into what is held: a name left out keeps its value, " +
			"an empty string clears it. Every value is a string: a number as typed, a date YYYY-MM-DD, " +
			"a yes/no \"true\" or \"false\", several values (multiple choice, list) as one line " +
			"separated by commas.",
	}
}

// fieldDefsSchema is a list of definitions, which REPLACES the one held.
func fieldDefsSchema(what string) map[string]any {
	return map[string]any{
		"type": "array",
		"items": object(map[string]any{
			"name":  str("The key, letters, digits, - and _, starting with a letter. It is the name the service reads."),
			"label": str("What the form shows. Empty falls back to the name."),
			"kind": map[string]any{"type": "string", "enum": store.UserFieldKinds,
				"description": "text, number, date (YYYY-MM-DD), choice (one of choices), multichoice (several of choices), list (several typed freely), bool."},
			"choices": map[string]any{"type": "array", "items": map[string]any{"type": "string"},
				"description": "The list, for choice and multichoice. No comma in a choice."},
		}, "name", "kind"),
		"description": what + " REPLACES the list held: send the whole list, an empty one removes them all " +
			"(and the values with them, which stop travelling).",
	}
}

// mergeValues applies an agent's values onto the held ones: a name given
// empty is removed, a name left out is kept.
func mergeValues(held, given map[string]string) map[string]string {
	out := maps.Clone(held)
	if out == nil {
		out = map[string]string{}
	}
	for k, v := range given {
		if strings.TrimSpace(v) == "" {
			delete(out, k)
			continue
		}
		out[k] = v
	}
	return out
}

// knownFields refuses a value for a name no definition claims: the save would
// drop it in silence, and an agent would believe it set something.
func knownFields(defs []store.UserField, given map[string]string, what string) error {
	for name := range given {
		if !slices.ContainsFunc(defs, func(f store.UserField) bool { return f.Name == name }) {
			names := make([]string, 0, len(defs))
			for _, f := range defs {
				names = append(names, f.Name)
			}
			list := strings.Join(names, ", ")
			if list == "" {
				list = "none defined"
			}
			return fmt.Errorf("no field is called %q - nothing was saved; %s: %s", name, what, list)
		}
	}
	return nil
}

func (a *API) fieldTools() []mcp.Tool {
	return []mcp.Tool{
		{
			Name: "get_field_model", Allow: a.administersSomething, Title: "Read the application's custom fields", ReadOnly: true,
			Description: "The custom fields the APPLICATION defines (Infra > Model): those every account carries " +
				"(accountFields) and those every tenant carries (tenantFields). Their values are set on the account " +
				"(save_user) and on the tenant (save_tenant_fields), and they reach a service under their own name, " +
				"only when a route picks them. A tenant's OWN fields and its MEMBER fields are not here: " +
				"list_tenants carries them.",
			Schema: noArgs(),
			Call:   a.toolGetFieldModel,
		},
		{
			Name: "save_field_model", Allow: administersRouting, Title: "Change the application's custom fields",
			Description: "Replace the definitions of the application's account fields or tenant fields (Infra > Model). " +
				"A field added is ticked at once on every route that already declares what it forwards about the " +
				"caller; a field removed leaves every route, and its values stop travelling - the answer names the " +
				"routes it rewrote. Tenant fields are Enterprise. A name may not start with tenant- or member-, " +
				"and an account field and a tenant field may not share a name.",
			Schema: object(map[string]any{
				"which":  map[string]any{"type": "string", "enum": []string{"account", "tenant"}, "description": "account: every account's fields. tenant: every tenant's."},
				"fields": fieldDefsSchema("The definitions."),
			}, "which", "fields"),
			Call: a.toolSaveFieldModel,
		},
		{
			Name: "save_tenant_fields", Allow: a.administersATenant, Title: "Set a tenant's fields",
			Description: "Everything a tenant says through custom fields, in one call. Its own fields " +
				"(ownFields, ownValues) are its word about itself and reach every service as tenant:<name> in a JWT " +
				"and Tenant-<name> in a header. Its member fields (memberFields) are defined here and filled per " +
				"member with save_member; they reach a service as member:<name> and Member-<name>. Both are " +
				"Enterprise and need several tenants, and they count together toward 20. The application's tenant " +
				"fields (fields, defined by get_field_model) are filled by root or an app admin only: a tenant " +
				"does not grant itself what services trust.",
			Schema: object(map[string]any{
				"tenant":       str("The tenant, by name or id."),
				"ownFields":    fieldDefsSchema("The tenant's own field definitions."),
				"ownValues":    fieldValuesSchema("The values of the tenant's own fields."),
				"memberFields": fieldDefsSchema("The definitions of the fields each member of this tenant carries."),
				"fields":       fieldValuesSchema("The values of the application's tenant fields."),
			}),
			Call: a.toolSaveTenantFields,
		},
	}
}

func (a *API) toolGetFieldModel(ctx context.Context, _ json.RawMessage) (any, error) {
	return map[string]any{
		"accountFields": a.fieldDefs(ctx, store.SettingUserFields),
		"tenantFields":  a.fieldDefs(ctx, store.SettingTenantFields),
		"travel":        "Under their own name, in a JWT or a header, when a route picks them.",
	}, nil
}

func (a *API) toolSaveFieldModel(ctx context.Context, args json.RawMessage) (any, error) {
	var in struct {
		Which  string            `json:"which"`
		Fields []store.UserField `json:"fields"`
	}
	if err := decode(args, &in); err != nil {
		return nil, err
	}
	setting := map[string]string{"account": store.SettingUserFields, "tenant": store.SettingTenantFields}[in.Which]
	if setting == "" {
		return nil, fmt.Errorf("which is account or tenant, not %q", in.Which)
	}
	fields, routes, _, err := a.saveFieldModel(ctx, mcpActor(ctx), setting, in.Fields)
	if err != nil {
		return nil, err
	}
	return map[string]any{"saved": true, "which": in.Which, "fields": fields, "routes": routes}, nil
}

func (a *API) toolSaveTenantFields(ctx context.Context, args json.RawMessage) (any, error) {
	var in struct {
		Tenant       string            `json:"tenant"`
		OwnFields    []store.UserField `json:"ownFields"`
		OwnValues    map[string]string `json:"ownValues"`
		MemberFields []store.UserField `json:"memberFields"`
		Fields       map[string]string `json:"fields"`
	}
	if err := decode(args, &in); err != nil {
		return nil, err
	}
	existing, err := a.tenantByName(ctx, in.Tenant)
	if err != nil {
		return nil, err
	}
	actor := mcpActor(ctx)
	t := existing
	// Left out (nil) keeps what is held; an empty list, decoded non-nil,
	// removes them all (checkedOwnFields).
	t.OwnFields, t.MemberFields, t.OwnValues = in.OwnFields, in.MemberFields, nil
	if in.Fields != nil {
		if err := knownFields(a.fieldDefs(ctx, store.SettingTenantFields), in.Fields, "the application's tenant fields"); err != nil {
			return nil, err
		}
	}
	if in.OwnValues != nil {
		defs := in.OwnFields
		if defs == nil {
			defs = existing.OwnFields
		}
		if err := knownFields(defs, in.OwnValues, existing.Name+"'s own fields"); err != nil {
			return nil, err
		}
		t.OwnValues = mergeValues(existing.OwnValues, in.OwnValues)
	}
	if in.Fields != nil {
		t.Fields = mergeValues(existing.Fields, in.Fields)
	}
	if t.Fields, err = a.checkedTenantFields(ctx, t.Fields); err != nil {
		return nil, err
	}
	prior, _ := a.checkedTenantFields(ctx, existing.Fields)
	if err := tenantFieldsWrite(actor, prior, t.Fields); err != nil {
		return nil, err
	}
	if _, err := a.checkedOwnFields(ctx, &t, &existing); err != nil {
		return nil, err
	}
	if err := a.st.SaveTenant(ctx, t); err != nil {
		return nil, err
	}
	saved, err := a.st.GetTenant(ctx, t.ID)
	if err != nil {
		return nil, err
	}
	a.auditUpdate(ctx, actor, "tenant.update", "tenant", saved.ID, saved.Name, saved.ID, existing, saved)
	return map[string]any{"saved": true, "tenant": saved.Name, "fields": tenantFieldsView(saved)}, nil
}

// tenantFieldsView is what list_tenants and save_tenant_fields say about a
// tenant's fields, with the exact name a service reads each one under.
func tenantFieldsView(t store.Tenant) map[string]any {
	out := map[string]any{}
	if len(t.Fields) > 0 {
		out["application"] = t.Fields
	}
	if len(t.OwnFields) > 0 {
		out["own"] = map[string]any{
			"fields": t.OwnFields, "values": t.OwnValues,
			"sentAs": sentAs(t.OwnFields, store.TenantOwnClaim, store.TenantOwnHeader),
		}
	}
	if len(t.MemberFields) > 0 {
		out["member"] = map[string]any{
			"fields": t.MemberFields,
			"sentAs": sentAs(t.MemberFields, store.MemberClaim, store.MemberHeader),
		}
	}
	return out
}

// sentAs names, per field, the claim and the header a service reads: every
// route that forwards the identity sends them, under these names.
func sentAs(defs []store.UserField, claim, header string) map[string]string {
	out := make(map[string]string, len(defs))
	for _, f := range defs {
		out[f.Name] = claim + f.Name + " in a JWT, " + header + f.Name + " in a header"
	}
	return out
}
