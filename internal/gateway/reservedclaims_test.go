package gateway

import (
	"strings"
	"testing"
	"time"

	"github.com/softwarity/meerkat/internal/store"
)

// An identity attribute renamed "exp" or "sub" used to overwrite the claim the
// gateway wrote: a token living for ever, or naming somebody else. Refused at
// validation, and written last anyway for a route saved before the rule.
func TestReservedClaimsCannotBeOverwritten(t *testing.T) {
	route := func(field, as string) store.Route {
		r := pathRoute("r", "r", 1, "/**", "http://up")
		r.Identity = &store.IdentityForward{Mechanism: "jwt", Attributes: []store.IdentityAttr{{Field: field, As: as}}}
		return r
	}
	for _, as := range []string{"iss", "sub", "aud", "exp", "iat", "nbf", "jti"} {
		err := Validate(route("username", as))
		if err == nil || !strings.Contains(err.Error(), "written by the gateway") {
			t.Errorf("an attribute named %q: %v, want a refusal", as, err)
		}
	}
	if err := Validate(route("username", "preferred_username")); err != nil {
		t.Errorf("an ordinary claim name was refused: %v", err)
	}
	// headers carry no claims: "sub" is a header name like any other there.
	h := route("username", "sub")
	h.Identity.Mechanism = "headers"
	if err := Validate(h); err != nil {
		t.Errorf("a header named sub was refused: %v", err)
	}

	d := identityData{UserID: "u1", Username: "alice"}
	cfg := store.IdentityForward{Mechanism: "jwt", Attributes: []store.IdentityAttr{
		{Field: "username", As: "sub"}, {Field: "username", As: "exp"},
	}}
	claims := identityClaims(cfg, "orders", "https://gw", d)
	if claims["sub"] != "u1" {
		t.Errorf("sub = %v, want the account id", claims["sub"])
	}
	if exp, ok := claims["exp"].(int64); !ok || exp > time.Now().Add(time.Hour).Unix() {
		t.Errorf("exp = %v, want the gateway's own", claims["exp"])
	}
	if claims["iss"] != "https://gw" || claims["aud"] != "orders" {
		t.Errorf("iss %v aud %v", claims["iss"], claims["aud"])
	}
}
