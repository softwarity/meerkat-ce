package admin

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/softwarity/meerkat/internal/store"
)

// A tenant admin reads the application entries their tenant falls back to,
// and the listing said who uses each one: every schedule falling back to it,
// another tenant's included - its name is that tenant's business.
func TestTheVaultListingKeepsOtherTenantsSchedulesOut(t *testing.T) {
	f := setupBare(t)
	ctx := context.Background()
	if code, out := f.call(t, "PUT", "/api/vault/app/svc-key", `{"kind":"secret","value":"k"}`, f.rootC); code != http.StatusOK {
		t.Fatalf("put: %d %s", code, out)
	}
	for _, tn := range []store.Tenant{
		{ID: "t1", Name: "acme", Enabled: true, OwnerID: "bob", BusinessAccess: store.BusinessAccess{Inherited: true}},
		{ID: "t2", Name: "globex", Enabled: true, OwnerID: "root", BusinessAccess: store.BusinessAccess{Inherited: true}},
	} {
		if err := f.api.st.SaveTenant(ctx, tn); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.api.st.SaveRoute(ctx, store.Route{ID: "r1", Name: "api", Enabled: true, Upstream: "http://x:8080"}); err != nil {
		t.Fatal(err)
	}
	for _, sc := range []store.Schedule{
		{ID: "sch_1", Name: "acme-poll", TenantID: "t1"},
		{ID: "sch_2", Name: "globex-secret-plan", TenantID: "t2"},
	} {
		sc.RouteID, sc.Method, sc.Path, sc.Every, sc.Overlap = "r1", "POST", "/", "PT1H", "skip"
		sc.Headers = map[string]string{"X-Key": "${svc-key}"}
		if err := f.api.st.CreateSchedule(ctx, sc); err != nil {
			t.Fatal(err)
		}
	}

	bobC := issue(t, f.api.sm, "bob")
	code, out := f.call(t, "GET", "/api/vault", "", bobC)
	if code != http.StatusOK {
		t.Fatalf("list as acme's owner: %d %s", code, out)
	}
	if strings.Contains(out, "globex-secret-plan") {
		t.Fatalf("acme's owner reads another tenant's schedule name: %s", out)
	}
	if !strings.Contains(out, "schedule: acme-poll") {
		t.Fatalf("acme's owner does not see their own schedule: %s", out)
	}
	// Root sees both.
	if _, out := f.call(t, "GET", "/api/vault", "", f.rootC); !strings.Contains(out, "globex-secret-plan") || !strings.Contains(out, "acme-poll") {
		t.Fatalf("root does not see every user of the entry: %s", out)
	}
}
