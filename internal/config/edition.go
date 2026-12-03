package config

import (
	"encoding/json"
	"fmt"

	"github.com/softwarity/meerkat/internal/edition"
	"github.com/softwarity/meerkat/internal/store"
)

// What a configuration may NOT carry onto the community image.
//
// The screens and their endpoints refuse an Enterprise value on that image,
// one by one; an import writes many objects at once and went round all of
// them - the console's own YAML editor could set working hours, a layout, a
// hidden mark or a directory. So before anything is written, the Enterprise
// parts are taken out of the document, and the plan says which: a
// configuration exported from an Enterprise gateway still imports into a
// community one, without bringing what that image does not run.
//
// Taken out rather than refused, because the rest of such a document is
// exactly what somebody moving to the community image wants to keep.

// notOnCommunity strips the document in place and names what it took.
func notOnCommunity(doc *Document) []string {
	if edition.Enterprise {
		return nil
	}
	var out []string
	if _, ok := doc.Settings[store.SettingBusinessAccess]; ok {
		delete(doc.Settings, store.SettingBusinessAccess)
		out = append(out, "working hours (Enterprise)")
	}
	if raw, ok := doc.Settings[store.SettingPageLayout]; ok {
		var l store.PageLayout
		if json.Unmarshal(raw, &l) != nil || l.Name != store.DefaultPageLayout().Name {
			delete(doc.Settings, store.SettingPageLayout)
			out = append(out, "page layout (Enterprise)")
		}
	}
	if note := unsetFields(doc, store.SettingBranding, "hideMark"); note {
		out = append(out, "hiding the Meerkat mark (Enterprise)")
	}
	if note := unsetFields(doc, store.SettingTelemetry, "enabled", "logsPush", "audit", "auditConsole"); note {
		out = append(out, "OpenTelemetry export (Enterprise)")
	}
	if dropField(doc, store.SettingTLS, "acme") {
		out = append(out, "ACME authorities and orders (Enterprise)")
	}
	hours := false
	for i := range doc.Tenants {
		if !doc.Tenants[i].BusinessAccess.Inherited {
			doc.Tenants[i].BusinessAccess = store.BusinessAccess{Inherited: true}
			hours = true
		}
	}
	if hours {
		out = append(out, "tenants' working hours (Enterprise)")
	}
	// The organisations' own fields (MODEL-03): the definitions and every
	// value, together - a value without its definition would be dropped on
	// the next save anyway, and a definition the image cannot fill is a form
	// nobody sees.
	tenantFields := false
	if _, ok := doc.Settings[store.SettingTenantFields]; ok {
		delete(doc.Settings, store.SettingTenantFields)
		tenantFields = true
	}
	for i := range doc.Tenants {
		if len(doc.Tenants[i].Fields) > 0 {
			doc.Tenants[i].Fields = nil
			tenantFields = true
		}
		// And those a tenant defined for itself, the same way.
		if len(doc.Tenants[i].OwnFields) > 0 || len(doc.Tenants[i].OwnValues) > 0 || len(doc.Tenants[i].MemberFields) > 0 {
			doc.Tenants[i].OwnFields, doc.Tenants[i].OwnValues, doc.Tenants[i].MemberFields = nil, nil, nil
			tenantFields = true
		}
	}
	if tenantFields {
		out = append(out, "tenants' fields (Enterprise)")
	}
	kept := doc.AuthProviders[:0]
	for _, p := range doc.AuthProviders {
		if p.Kind == store.ProviderLDAP || p.Kind == store.ProviderSAML {
			out = append(out, fmt.Sprintf("authority %q: %s is Enterprise", p.Name, p.Kind))
			continue
		}
		kept = append(kept, p)
	}
	doc.AuthProviders = kept
	// The OIDC clients go as a section: the provider they are clients of is
	// not in this image (SAUTH-05). Taken out whole, so the clients a database
	// brought over are neither rewritten nor pruned - the screen lets them be
	// deleted by hand. The routes bound to them keep their mechanism, as a
	// route saved here does: carried, not served.
	if n := len(doc.OIDCClients); n > 0 {
		out = append(out, fmt.Sprintf("%d OIDC client(s): the OIDC provider is Enterprise", n))
	}
	doc.OIDCClients = nil
	return out
}

// unsetFields turns boolean fields of one setting off, and says whether any
// was on. The rest of the setting is left as written.
func unsetFields(doc *Document, key string, fields ...string) bool {
	raw, ok := doc.Settings[key]
	if !ok {
		return false
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return false
	}
	changed := false
	for _, f := range fields {
		if on, _ := m[f].(bool); on {
			m[f] = false
			changed = true
		}
	}
	if !changed {
		return false
	}
	if b, err := json.Marshal(m); err == nil {
		doc.Settings[key] = b
	}
	return true
}

// dropField removes one field of a setting - an object the image does not run
// as a whole, like the ACME part of the TLS setting, where the redirect and HSTS
// beside it stay - and says whether it carried anything. An empty object
// goes too, without a word: there was nothing to leave out.
func dropField(doc *Document, key, field string) bool {
	raw, ok := doc.Settings[key]
	if !ok {
		return false
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return false
	}
	v, ok := m[field]
	if !ok {
		return false
	}
	delete(m, field)
	if b, err := json.Marshal(m); err == nil {
		doc.Settings[key] = b
	}
	var inner map[string]json.RawMessage
	if json.Unmarshal(v, &inner) == nil {
		for _, x := range inner {
			if s := string(x); s != "null" && s != "false" && s != `""` && s != "[]" && s != "{}" && s != "0" {
				return true
			}
		}
		return false
	}
	return string(v) != "null"
}
