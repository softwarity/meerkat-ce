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

// The routes the dialog offers to move to https are moved in ONE call: each is
// saved as the route editor would save it, and one that is refused is named
// with its reason without stopping the others.
func TestSeveralRoutesMoveToHTTPSInOneCall(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	for _, id := range []string{"one", "two"} {
		if err := f.api.st.SaveRoute(ctx, store.Route{
			ID: id, Name: id, Enabled: true, Upstream: "http://" + id + ".ns.svc:8080",
			Predicates: []routing.Spec{{Type: "path", Args: map[string]any{"patterns": []any{"/" + id + "/**"}}}},
		}); err != nil {
			t.Fatal(err)
		}
	}
	body := `{"switches":[` +
		`{"routeId":"one","to":"https://one.ns.svc:8443"},` +
		`{"routeId":"two","to":"http://two.ns.svc:8080"},` +
		`{"routeId":"gone","to":"https://gone.ns.svc:8443"}]}`
	if code, out := f.call(t, "POST", "/api/trusted-authorities/https-switch", body, f.plainC); code != http.StatusForbidden {
		t.Fatalf("a plain account: %d %s", code, out)
	}
	code, out := f.call(t, "POST", "/api/trusted-authorities/https-switch", body, f.rootC)
	var got struct {
		Switched []string          `json:"switched"`
		Failed   map[string]string `json:"failed"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil || code != http.StatusOK {
		t.Fatalf("the switch: %d %s", code, out)
	}
	if len(got.Switched) != 1 || got.Switched[0] != "one" {
		t.Fatalf("only the https target of an existing route should be applied: %s", out)
	}
	if !strings.Contains(got.Failed["two"], "https") || !strings.Contains(got.Failed["gone"], "not found") {
		t.Fatalf("each refusal should carry its reason: %s", out)
	}
	if r, _ := f.api.st.GetRoute(ctx, "one"); r.Upstream != "https://one.ns.svc:8443" {
		t.Fatalf("the route was not moved: %q", r.Upstream)
	}
	if r, _ := f.api.st.GetRoute(ctx, "two"); r.Upstream != "http://two.ns.svc:8080" {
		t.Fatalf("a refused switch changed the route: %q", r.Upstream)
	}
}
