package config

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/softwarity/meerkat/internal/mail"
	"github.com/softwarity/meerkat/internal/routing"
	"github.com/softwarity/meerkat/internal/store"
)

// everySection is a document with something in EVERY section a configuration
// has, and a setting of every shape JSON allows. The test below refuses a
// section left empty, so a section added to Document tomorrow is added here
// or the suite says so.
func everySection() *Document {
	return &Document{
		Version: Version,
		Settings: map[string]json.RawMessage{
			"an-object":  json.RawMessage(`{"mode":"gateway","names":["a.local","b.local"],"nested":{"on":true}}`),
			"a-list":     json.RawMessage(`[{"name":"territory","kind":"text"},{"name":"mode","kind":"choice","choices":["A","B"]}]`),
			"a-switch":   json.RawMessage(`true`),
			"a-switch-0": json.RawMessage(`false`),
			"a-text":     json.RawMessage(`"split"`),
			"a-number":   json.RawMessage(`42`),
			"plain-list": json.RawMessage(`["x","y"]`),
		},
		Roles:   []store.Role{{Name: "ROLE_USER"}, {Name: "ROLE_OPS", Parent: "ROLE_USER", Description: "ops"}},
		Tenants: []store.Tenant{{ID: "t-one", Name: "One", Enabled: true}},
		Groups:  []store.Group{{ID: "g-ops", TenantID: "t-one", Name: "Operators", Roles: []string{"ROLE_OPS"}}},
		Routes: []store.Route{{ID: "r-one", Name: "one", Enabled: true, Order: 10, Upstream: "http://one:8080",
			Predicates: []routing.Spec{{Type: "Path", Args: map[string]any{"pattern": "/one/**"}}},
			Access:     store.Access{Level: "roles", Roles: []string{"ROLE_USER"}},
			Identity:   &store.IdentityForward{Mechanism: "signed-jwt", TTL: "PT2M"}}},
		AuthProviders: []store.AuthProvider{{ID: "p-one", Name: "directory", Kind: "oidc", Enabled: true, Config: map[string]any{"issuer": "https://idp.example.org", "scopes": []any{"openid", "email"}}}},
		MailRelay:     &mail.Config{Host: "smtp.local", Port: 25, From: "gateway@example.org"},
		Themes:        []store.Theme{{ID: "th-one", Name: "one"}},
		OIDCClients:   []OIDCClient{{ID: "client-one", Confidential: true, Audience: "one"}},
		Specs:         map[string][]byte{"r-one": []byte(`{"openapi":"3.0.0"}`)},
		Files:         map[string][]store.RouteFile{"r-one": {{Name: "index.html", Data: []byte("<html></html>")}}},
	}
}

// Composing is how every configuration leaves the console for a git location,
// so what it drops without a word is lost by whoever reloads the files. The
// plainest composition there is - a document with itself, nothing picked -
// has to give the document back, whole: a section, or a setting of a shape
// nobody thought of, that does not survive it survives no push either.
func TestComposingADocumentWithItselfLosesNothing(t *testing.T) {
	doc := everySection()
	v := reflect.ValueOf(*doc)
	for i := 0; i < v.NumField(); i++ {
		if v.Field(i).IsZero() {
			t.Fatalf("everySection leaves %s empty: a section this test does not fill is a section nothing proves a composition keeps", v.Type().Field(i).Name)
		}
	}
	want, err := Tidy(doc)
	if err != nil {
		t.Fatal(err)
	}
	for name, recipe := range map[string]Recipe{
		"nothing picked": {},
		"every setting picked from the other side": {Picks: []Pick{
			{Path: "setting:an-object", From: "right"}, {Path: "setting:a-list", From: "right"},
			{Path: "setting:a-switch", From: "right"}, {Path: "setting:a-switch-0", From: "right"},
			{Path: "setting:a-text", From: "right"}, {Path: "setting:a-number", From: "right"},
			{Path: "setting:plain-list", From: "right"},
		}},
	} {
		out, report, err := Compose(doc, everySection(), recipe)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(report.Unresolved) != 0 {
			t.Errorf("%s: unresolved %v", name, report.Unresolved)
		}
		got, err := Tidy(out)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != string(want) {
			t.Errorf("%s: the composition is not the document.\n got: %s\nwant: %s", name, got, want)
		}
		if string(out.Specs["r-one"]) != string(doc.Specs["r-one"]) || len(out.Files["r-one"]) != 1 {
			t.Errorf("%s: the route's spec and files did not follow it", name)
		}
	}
}
