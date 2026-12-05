package gateway

import (
	"strings"
	"testing"

	"github.com/softwarity/meerkat/internal/store"
)

// A UI route with a role mapping tells its page the application's names, the
// ones its token carries for the same person: the front end tests ROLE_ADMIN
// like the API behind it. Every mechanism, and only the mapped roles.
func TestAPageReadsTheApplicationsRoleNames(t *testing.T) {
	held := []string{"flight-doc-ROLE_ADMIN", "flight-doc-ROLE_USER", "billing-viewer"}
	mapped := store.Route{API: &store.RouteAPI{RoleMap: map[string]string{
		"ROLE_ADMIN": "flight-doc-ROLE_ADMIN", "ROLE_USER": "flight-doc-ROLE_USER", "ROLE_AUDIT": "auditor"}}}
	page := []byte(`<html><head></head><body class="mat-typography">x</body></html>`)

	cases := []struct {
		name  string
		route store.Route
		cfg   store.RolesConfig
		want  string
	}{
		{"class", mapped, store.RolesConfig{Mechanism: "class"}, `<body class="mat-typography ROLE_ADMIN ROLE_USER">`},
		{"attribute", mapped, store.RolesConfig{Mechanism: "attribute"}, `data-roles="ROLE_ADMIN ROLE_USER"`},
		{"meta", mapped, store.RolesConfig{Mechanism: "meta"}, `<meta name="meerkat-roles" content="ROLE_ADMIN ROLE_USER">`},
		// Without a mapping, the catalogue's names, as before.
		{"unmapped", store.Route{}, store.RolesConfig{Mechanism: "class"},
			`<body class="mat-typography flight-doc-ROLE_ADMIN flight-doc-ROLE_USER billing-viewer">`},
	}
	for _, c := range cases {
		body, metas := stampRoles(page, nil, c.cfg, pageRoles(c.route, held))
		if len(metas) > 0 {
			body = insertAfterHead(body, metas)
		}
		if !strings.Contains(string(body), c.want) {
			t.Errorf("%s: %s, want %s", c.name, body, c.want)
		}
	}
}

// What a page carries is what Identity declares, under Identity's names: one
// vocabulary for the page and the server. Roles and capabilities stay off it,
// and a name a page cannot carry falls back to the field's own.
func TestAPageCarriesWhatIdentityDeclares(t *testing.T) {
	r := store.Route{Identity: &store.IdentityForward{Attributes: []store.IdentityAttr{
		{Field: "username", As: "preferred_username"},
		{Field: "email", As: "https://example.com/email"},
		{Field: "roles"},
		{Field: "capabilities"},
		{Field: "costCenter"},
	}}}
	var got []string
	for _, f := range PageFields(r) {
		got = append(got, f.Field+"="+f.Name)
	}
	if strings.Join(got, ",") != "username=preferred_username,email=email,costCenter=costCenter" {
		t.Fatalf("page fields: %v", got)
	}
	if PageFields(store.Route{}) != nil {
		t.Fatal("a route declaring nothing puts nothing on its pages")
	}
}
