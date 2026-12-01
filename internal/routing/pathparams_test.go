package routing

import "testing"

// A servlet container serves /api/admin;x/users as /api/admin/users: a rule
// has to match the path the way the container will read it, or one
// semicolon walks around a route written to shut /api/admin/**.
func TestPathParametersAreIgnoredWhenMatching(t *testing.T) {
	p, err := compilePathPattern("/api/admin/**")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/admin;x/users", "/api/admin;jsessionid=1", "/api;a=b/admin/users", "/api/admin/users;x"} {
		if !p.match(path) {
			t.Errorf("%q: /api/admin/** must match once ;parameters are removed", path)
		}
	}
	if p.match("/api/Admin;x/users") {
		t.Error("matching stays case-sensitive")
	}
	exact, _ := compilePathPattern("/orders/{id}/export")
	if !exact.match("/orders/1;v=2/export;x") {
		t.Error("an endpoint template matches without ;parameters")
	}
	c, _ := CompilePath("/orders/{id}")
	if got := c.Vars("/orders/42;x=1")["id"]; got != "42" {
		t.Errorf("Vars id = %q, want 42 (parameters removed)", got)
	}
	// A pattern that spells a ; itself is compared as written.
	lit, _ := compilePathPattern("/a;b/c")
	if !lit.match("/a;b/c") || lit.match("/a/c") {
		t.Error("a literal ; in a pattern is compared as written")
	}
}

func TestDotSegmentsAreFoundWithOrWithoutParameters(t *testing.T) {
	for path, want := range map[string]bool{
		"/api/public/..;/admin/users": true,
		"/api/./admin":                true,
		"/api/.;x/admin":              true,
		"/api/../admin":               true,
		"/..":                         true,
		"/api/admin/..":               true,
		"/api/admin;x/users":          false,
		"/api/...":                    false,
		"/api/.well-known/x":          false,
		"/api/a..b":                   false,
		"/":                           false,
		"":                            false,
	} {
		if got := HasDotSegment(path); got != want {
			t.Errorf("HasDotSegment(%q) = %v, want %v", path, got, want)
		}
	}
}
