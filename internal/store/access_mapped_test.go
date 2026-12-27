package store

import (
	"context"
	"slices"
	"testing"

	"github.com/softwarity/meerkat/internal/routing"
)

// TestAccessMapped: the level asks for one of the roles the route's role
// mapping names, and reads them from the mapping, never from the rule.
func TestAccessMapped(t *testing.T) {
	rule := Access{Level: AccessMapped, MappedRoles: []string{"ops", "sales"}}
	none := Access{Level: AccessMapped}

	ops := Caller{Authenticated: true, TenantID: "acme", Roles: []string{"ops"}}
	other := Caller{Authenticated: true, TenantID: "acme", Roles: []string{"support"}}
	noTenant := Caller{Authenticated: true}
	alice := Caller{Authenticated: true, Username: "alice"}

	cases := []struct {
		name string
		a    Access
		c    Caller
		want bool
	}{
		{"holds a mapped role", rule, ops, true},
		{"holds another role", rule, other, false},
		{"no active tenant, so no role", rule, noTenant, false},
		{"anonymous", rule, Caller{}, false},
		{"nothing mapped, nobody passes", none, ops, false},
		{"a named user passes all the same", Access{Level: AccessMapped, Users: []string{"alice"}}, alice, true},
	}
	for _, c := range cases {
		if got := c.a.Grants(c.c); got != c.want {
			t.Errorf("%s: Grants = %v, want %v", c.name, got, c.want)
		}
	}
	if rule.Empty() || none.Empty() {
		t.Error("a mapped rule poses a condition, mapped roles or not")
	}

	// The mapping is the list: a role named beside it is dropped on save.
	a := Access{Level: AccessMapped, Roles: []string{"ops"}}
	if err := SanitizeAccess(&a); err != nil || a.Roles != nil {
		t.Errorf("sanitize: roles %v err %v, want no roles", a.Roles, err)
	}
	// A whole route's rule only.
	if NoCapabilities(Access{Level: AccessMapped}) == nil {
		t.Error("the mapped level should be refused below the route")
	}
}

// TestMappedRolesFollowTheMapping: what the level asks is read with the route,
// so changing the mapping changes the rule with nothing else to save.
func TestMappedRolesFollowTheMapping(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	r := Route{
		ID: "orders", Name: "orders", Enabled: true,
		Predicates: []routing.Spec{{Type: "path", Args: map[string]any{"patterns": []any{"/orders/**"}}}},
		Upstream:   "http://orders.apps.svc:8080",
		Access:     Access{Level: AccessMapped},
		API:        &RouteAPI{RoleMap: map[string]string{"ROLE_ADMIN": "ops", "ROLE_BOSS": "ops", "ROLE_USER": "sales"}},
	}
	if err := s.SaveRoute(ctx, r); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetRoute(ctx, "orders")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"ops", "sales"}; !slices.Equal(got.Access.MappedRoles, want) {
		t.Fatalf("mapped roles %v, want %v", got.Access.MappedRoles, want)
	}
	got.API.RoleMap = map[string]string{"ROLE_USER": "sales"}
	if err := s.SaveRoute(ctx, got); err != nil {
		t.Fatal(err)
	}
	routes, err := s.ListRoutes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"sales"}; len(routes) != 1 || !slices.Equal(routes[0].Access.MappedRoles, want) {
		t.Fatalf("after the mapping moved: %+v, want %v", routes, want)
	}
}
