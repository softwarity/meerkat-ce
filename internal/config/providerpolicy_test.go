package config

import "testing"

// A file exported before an authority's second-factor policy became an
// exemption still imports: mfaRequired "no" reads as exempt, "" and "yes"
// as not exempt, and a file that carries both is read by the new field.
func TestAnOlderAuthorityPolicyStillImports(t *testing.T) {
	d, err := Unmarshal([]byte(`version: 1
authProviders:
  - {id: spared, kind: oidc, name: Spared, mfaRequired: "no"}
  - {id: asked, kind: oidc, name: Asked, mfaRequired: "yes"}
  - {id: inherit, kind: oidc, name: Inherit, mfaRequired: ""}
  - {id: both, kind: oidc, name: Both, mfaRequired: "no", mfaExempt: false}
  - {id: fresh, kind: oidc, name: Fresh, mfaExempt: true}
`))
	if err != nil {
		t.Fatalf("an older file is refused: %v", err)
	}
	want := map[string]bool{"spared": true, "asked": false, "inherit": false, "both": false, "fresh": true}
	for _, p := range d.AuthProviders {
		if p.MFAExempt != want[p.ID] {
			t.Errorf("%s: exempt %v, want %v", p.ID, p.MFAExempt, want[p.ID])
		}
	}
	if len(d.AuthProviders) != len(want) {
		t.Fatalf("read %d authorities, want %d", len(d.AuthProviders), len(want))
	}
}
