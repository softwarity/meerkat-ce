package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/softwarity/meerkat/internal/routing"
	"github.com/softwarity/meerkat/internal/store"
)

// A route a configuration brought over names an identity field this gateway
// does not define. The console pauses it the way it pauses any route: it sends
// back the route it read with the switch turned off. That is never refused,
// and neither is any other change that leaves the field as it was - only
// ADDING an unknown field is.
func TestARouteNamingAnUnknownFieldCanStillBePausedAndEdited(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	if err := f.api.st.SaveRoute(ctx, store.Route{
		ID: "legacy", Name: "legacy", Enabled: true, Upstream: "http://legacy.ns.svc:8080",
		Predicates: []routing.Spec{{Type: "path", Args: map[string]any{"patterns": []any{"/legacy/**"}}}},
		Identity: &store.IdentityForward{Mechanism: "headers", Attributes: []store.IdentityAttr{
			{Field: "username"}, {Field: "employeeNumber"},
		}},
	}); err != nil {
		t.Fatal(err)
	}
	read := func() map[string]any {
		t.Helper()
		code, out := f.call(t, "GET", "/api/routes", "", f.rootC)
		var routes []map[string]any
		if err := json.Unmarshal([]byte(out), &routes); err != nil || code != http.StatusOK {
			t.Fatalf("the list: %d %s", code, out)
		}
		for _, r := range routes {
			if r["id"] == "legacy" {
				return r
			}
		}
		t.Fatalf("the route is not in the list: %s", out)
		return nil
	}
	put := func(r map[string]any) (int, string) {
		t.Helper()
		body, _ := json.Marshal(r)
		return f.call(t, "PUT", "/api/routes/legacy", string(body), f.rootC)
	}

	// Paused, exactly as the table's switch does it.
	r := read()
	r["enabled"] = false
	if code, out := put(r); code != http.StatusOK {
		t.Fatalf("pausing: %d %s", code, out)
	}
	if got, _ := f.api.st.GetRoute(ctx, "legacy"); got.Enabled {
		t.Fatal("the route is still enabled")
	}
	// Started again, and renamed: the field it already carried is kept.
	r = read()
	r["enabled"] = true
	r["name"] = "legacy-renamed"
	if code, out := put(r); code != http.StatusOK {
		t.Fatalf("an edit that leaves the field alone: %d %s", code, out)
	}
	// Adding another unknown field is still a typo to catch.
	r = read()
	id := r["identity"].(map[string]any)
	id["attributes"] = append(id["attributes"].([]any), map[string]any{"field": "shoeSize"})
	if code, out := put(r); code != http.StatusUnprocessableEntity || !strings.Contains(out, "shoeSize") {
		t.Fatalf("a new unknown field: %d %s", code, out)
	}
}

// Pausing is refused by nothing the route already is: even a route whose
// stored form no longer validates is stopped by sending it back switched off.
func TestPausingSkipsWhatTheRouteAlreadyIs(t *testing.T) {
	prev := store.Route{ID: "a", Name: "a", Enabled: true, Rev: 3, Upstream: "http://a:1"}
	next := prev
	next.Enabled = false
	if !onlyPauses(prev, next) {
		t.Fatal("the same route switched off is a pause")
	}
	next.Upstream = "http://b:1"
	if onlyPauses(prev, next) {
		t.Fatal("a pause that also moves the upstream is an edit")
	}
	next = prev
	if onlyPauses(prev, next) {
		t.Fatal("a route left enabled is not a pause")
	}
}
