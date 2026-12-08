package gateway

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/softwarity/meerkat/internal/admin/apidocs"
)

// TestEveryInternalAPIOfTheDeveloperDocsHasOperations: each API the page
// offers is cut out of the internal plane's specification by its tags, and a
// tag renamed there must not leave an empty page here.
func TestEveryInternalAPIOfTheDeveloperDocsHasOperations(t *testing.T) {
	seen := map[string]string{}
	for _, a := range internalAPIs {
		body, err := apidocs.Part(apidocs.InternalSpec, a.Name, a.Lead, "test", a.Tags,
			apidocs.Server{URL: "http://gateway:7070"})
		if err != nil {
			t.Fatalf("%s: %v", a.ID, err)
		}
		var doc struct {
			Info    struct{ Title string }
			Servers []apidocs.Server
			Paths   map[string]map[string]struct{ Tags []string }
		}
		if err := json.Unmarshal(body, &doc); err != nil {
			t.Fatalf("%s: %v", a.ID, err)
		}
		if len(doc.Paths) == 0 {
			t.Errorf("%s: no operation carries the tags %v in the internal plane's specification", a.ID, a.Tags)
		}
		if doc.Info.Title != a.Name || len(doc.Servers) != 1 {
			t.Errorf("%s: title %q, servers %v", a.ID, doc.Info.Title, doc.Servers)
		}
		for path, ops := range doc.Paths {
			if other, taken := seen[path]; taken {
				t.Errorf("%s is offered by both %s and %s", path, other, a.ID)
			}
			seen[path] = a.ID
			for method, op := range ops {
				if len(op.Tags) == 0 || op.Tags[0] != a.Tags[0] {
					t.Errorf("%s: %s %s carries the tags %v", a.ID, method, path, op.Tags)
				}
			}
		}
	}
	for _, want := range []string{"/api/schedules", "/api/notifications", "/api/mail", "/api/users", "/api/tenants"} {
		if seen[want] == "" {
			t.Errorf("%s is in no API of the developer docs", want)
		}
	}
}

// TestTheDeveloperDocsTryOnlyWhatTheyDocument: the page hands a Try it out to
// the internal plane, and only for the operations of the API it shows - the
// plane's keys and its OpenID endpoints are not reached through it.
func TestTheDeveloperDocsTryOnlyWhatTheyDocument(t *testing.T) {
	for _, c := range []struct {
		id, method, path string
		want             bool
	}{
		{"scheduler", "GET", "/api/schedules", true},
		{"scheduler", "POST", "/api/schedules/abc/pause", true},
		{"scheduler", "GET", "/api/schedules/", false},
		{"scheduler", "GET", "/api/users", false},
		{"identity", "GET", "/api/users", true},
		{"identity", "GET", "/api/tenants", true},
		{"identity", "POST", "/api/users", false},
		{"identity", "GET", "/.well-known/jwks.json", false},
		{"identity", "GET", "/.well-known/openid-configuration", false},
		{"unknown", "GET", "/api/users", false},
	} {
		if got := offersInternal(c.id, c.method, c.path); got != c.want {
			t.Errorf("%s: %s %s offered = %v, want %v", c.id, c.method, c.path, got, c.want)
		}
	}
}

// TestTheDeveloperDocsAskForNoCredential: the page is the developer's
// shortcut, so what it is served says nothing of tokens.
func TestTheDeveloperDocsAskForNoCredential(t *testing.T) {
	body, err := apidocs.Part(apidocs.InternalSpec, "x", "", "test", []string{"Identity"})
	if err == nil {
		body, err = withoutCredentials(body)
	}
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), `"security`) {
		t.Errorf("the served specification still speaks of credentials")
	}
}
