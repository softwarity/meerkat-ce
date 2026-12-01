package idp

import (
	"testing"

	"github.com/softwarity/meerkat/internal/store"
)

// A driver keeps the discovery document and the signing keys it fetched; one
// built afresh per request kept nothing, and every sign-in fetched both again.
// The same configuration gets the same driver, any change a new one.
func TestADriverIsKeptWhileItsConfigurationStays(t *testing.T) {
	p := store.AuthProvider{ID: "cache-p1", Kind: store.ProviderOIDC, Name: "Acme SSO", Enabled: true,
		Config: map[string]any{"issuer": "https://sso.example", "clientId": "gw", "clientSecret": "one"}}
	first, err := Cached(p)
	if err != nil {
		t.Fatal(err)
	}
	again, err := Cached(p)
	if err != nil {
		t.Fatal(err)
	}
	if first != again {
		t.Fatal("the same configuration built a new driver, and lost what the last one fetched")
	}
	// A secret rotated in the vault resolves to another value: a new driver.
	p.Config = map[string]any{"issuer": "https://sso.example", "clientId": "gw", "clientSecret": "two"}
	rotated, err := Cached(p)
	if err != nil {
		t.Fatal(err)
	}
	if rotated == first {
		t.Fatal("a changed configuration kept the old driver")
	}
	if o := rotated.(*oidcProvider); o.cfg.ClientSecret != "two" {
		t.Fatalf("the new driver carries %q", o.cfg.ClientSecret)
	}
}
