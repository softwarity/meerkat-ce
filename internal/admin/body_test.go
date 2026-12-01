package admin

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/softwarity/meerkat/internal/store"
)

// A body was read whole whatever its size - the internal plane's run report
// included, which a service reaches with no credential but a run identifier.
func TestABodyOverItsCeilingIsRefused(t *testing.T) {
	f := setupBare(t)
	ctx := context.Background()

	// A control-plane form: 413, and the sentence says the limit.
	big := `{"enabled":true,"x":"` + strings.Repeat("a", maxBody) + `"}`
	code, out := f.call(t, "PUT", "/api/settings/agent", big, f.rootC)
	if code != http.StatusRequestEntityTooLarge || !strings.Contains(out, "1 MiB") {
		t.Fatalf("an oversized form: %d %.200s, want 413 naming the limit", code, out)
	}
	// A route, read by its own decoder.
	code, out = f.call(t, "PUT", "/api/routes/r1", `{"name":"`+strings.Repeat("a", maxBody)+`"}`, f.rootC)
	if code != http.StatusRequestEntityTooLarge {
		t.Fatalf("an oversized route: %d %.200s, want 413", code, out)
	}
	// Under the ceiling, a malformed body is still a 400.
	if code, _ := f.call(t, "PUT", "/api/settings/agent", `{"enabled":`, f.rootC); code != http.StatusBadRequest {
		t.Fatalf("a malformed body: %d, want 400", code)
	}

	// The internal plane's run report, on a schedule that exists.
	if err := f.api.st.SaveRoute(ctx, store.Route{ID: "r1", Name: "api", Enabled: true, Upstream: "http://x:8080"}); err != nil {
		t.Fatal(err)
	}
	if err := f.api.st.CreateSchedule(ctx, store.Schedule{
		ID: "sch_1", Name: "poll", RouteID: "r1", Method: "POST", Path: "/", Every: "PT1H", Overlap: "skip",
	}); err != nil {
		t.Fatal(err)
	}
	srv := internalPlane(t, f)
	report := `{"run":"r","state":"running","detail":"` + strings.Repeat("a", maxReportBody) + `"}`
	code, out = on(t, srv, "PATCH", "/api/schedules/sch_1/run", report, "", nil)
	if code != http.StatusRequestEntityTooLarge || !strings.Contains(out, "64 KiB") {
		t.Fatalf("an oversized run report: %d %.200s, want 413 naming the limit", code, out)
	}
}

// The endpoints that carry files keep a ceiling of their own: a branding with
// its images is several megabytes and must still be read whole.
func TestTheBrandingCeilingFitsItsImages(t *testing.T) {
	f := setupBare(t)
	// Over the default ceiling, under the branding's own: read, then judged
	// by the image rules rather than refused for its size.
	body := `{"logo":"data:image/png;base64,` + strings.Repeat("A", 2*maxBody) + `"}`
	code, out := f.call(t, "PUT", "/api/branding", body, f.rootC)
	if code == http.StatusRequestEntityTooLarge || code == http.StatusBadRequest {
		t.Fatalf("a branding over the default ceiling was refused for its size: %d %.200s", code, out)
	}
}
