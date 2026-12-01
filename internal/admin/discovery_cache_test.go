package admin

import (
	"net/http"
	"strings"
	"testing"
)

// Without the OpenID provider the discovery document was "public, max-age=300"
// while its JWKS address comes from the Host and X-Forwarded-Proto the
// request carried: a shared cache in between served one caller's headers to
// every other one.
func TestTheDiscoveryDocumentIsNotForASharedCache(t *testing.T) {
	f := setupBare(t)
	srv := internalPlane(t, f)
	req, err := http.NewRequest("GET", srv.URL+DiscoveryPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("discovery: %d", res.StatusCode)
	}
	cc := res.Header.Get("Cache-Control")
	if strings.Contains(cc, "public") || (!strings.Contains(cc, "private") && !strings.Contains(cc, "no-store")) {
		t.Fatalf("Cache-Control %q: a shared cache may keep a document built from the request's headers", cc)
	}
}
