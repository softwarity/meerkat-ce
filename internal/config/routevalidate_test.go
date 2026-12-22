package config

import (
	"context"
	"strings"
	"testing"

	"github.com/softwarity/meerkat/internal/routing"
	"github.com/softwarity/meerkat/internal/store"
)

// A route the engine would not run used to be written by an import, which
// then failed at the reload that followed, the document half applied. It is
// now refused before anything is written, with the engine's own words - the
// check the console's save makes.
func TestAnImportedRouteThatWouldNotCompileIsRefused(t *testing.T) {
	ctx := context.Background()
	s := openTemp(t)
	route := func(id, upstream string) store.Route {
		return store.Route{
			ID: id, Name: id, Order: 1, Enabled: true, Upstream: upstream,
			Predicates: []routing.Spec{{Type: "path", Args: map[string]any{"patterns": []any{"/" + id + "/**"}}}},
		}
	}
	bad := &Document{Routes: []store.Route{route("good", "http://svc:8080"), route("bad", "svc-without-scheme")}}
	if _, err := Preview(ctx, s, bad, false); err == nil || !strings.Contains(err.Error(), `route "bad"`) {
		t.Fatalf("preview: %v, want the bad route named", err)
	}
	if _, err := Apply(ctx, s, bad, false); err == nil || !strings.Contains(err.Error(), "scheme and host required") {
		t.Fatalf("apply: %v, want the engine's reason", err)
	}
	if got, _ := s.ListRoutes(ctx); len(got) != 0 {
		t.Fatalf("a refused document wrote %d routes", len(got))
	}

	// A reference the vault cannot resolve yet is left to the reload: the
	// import reserves the entry for somebody to fill.
	ref := &Document{Routes: []store.Route{route("good", "http://svc:8080"), route("later", "${api-host}")}}
	if _, err := Apply(ctx, s, ref, false); err != nil {
		t.Fatalf("a route with a reference to come: %v", err)
	}
	if got, _ := s.ListRoutes(ctx); len(got) != 2 {
		t.Fatalf("%d routes written, want 2", len(got))
	}
}
