package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/softwarity/meerkat/internal/store"
)

// A collector's credential is a header whose name says nothing - Authorization,
// DD-API-KEY - and the trail stored it in clear on every telemetry save.
func TestAuditHidesHeaderValues(t *testing.T) {
	before := store.TelemetryConfig{Endpoint: "https://c", Headers: map[string]string{
		"Authorization": "Bearer OLDSECRET", "DD-API-KEY": "k1", "X-Ref": "${otlp-token}"}}
	after := store.TelemetryConfig{Endpoint: "https://c", Headers: map[string]string{
		"Authorization": "Bearer NEWSECRET", "DD-API-KEY": "k2", "X-Ref": "${otlp-token2}"}}
	changes := diffFields(before, after)
	blob, _ := json.Marshal(changes)
	for _, secret := range []string{"OLDSECRET", "NEWSECRET", "k1", "k2"} {
		if strings.Contains(string(blob), secret) {
			t.Fatalf("a header value reached the trail (%s): %s", secret, blob)
		}
	}
	// The change is still recorded, the names visible, a reference shown.
	if len(changes) != 1 || changes[0].Field != "headers" ||
		!strings.Contains(string(blob), "Authorization") || !strings.Contains(string(blob), "${otlp-token2}") {
		t.Fatalf("want one headers change naming the headers: %s", blob)
	}

	// End to end, through the telemetry endpoint.
	f := setup(t)
	ctx := context.Background()
	body := `{"enabled":false,"endpoint":"https://collector.example.com","headers":{"Authorization":"Bearer S3CRET"}}`
	if code, out := f.call(t, "PUT", "/api/settings/telemetry", body, f.rootC); code != http.StatusOK {
		t.Fatalf("save telemetry: %d %s", code, out)
	}
	events, err := f.api.st.ListAuditEvents(ctx, store.AuditFilter{})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, ev := range events {
		b, _ := json.Marshal(ev)
		if strings.Contains(string(b), "S3CRET") {
			t.Fatalf("the trail holds the collector's credential: %s", b)
		}
		found = found || ev.Action == "telemetry.configure"
	}
	if !found {
		t.Fatal("the telemetry save was not audited")
	}
}

// The settings screen carries the telemetry block read-only. A tab opened
// before the export changed sends the old block back, and the audit recorded
// that as a telemetry change made by whoever saved the general settings.
func TestSettingsSaveDoesNotAuditAStaleTelemetryBlock(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	code, out := f.call(t, "GET", "/api/settings", "", f.rootC)
	if code != http.StatusOK {
		t.Fatalf("read settings: %d %s", code, out)
	}
	var stale map[string]any
	if err := json.Unmarshal([]byte(out), &stale); err != nil {
		t.Fatal(err)
	}
	// Meanwhile, the export is pointed elsewhere on its own screen.
	if err := f.api.st.SetSetting(ctx, store.SettingTelemetry, store.TelemetryConfig{
		Endpoint: "https://now.example.com", Sample: 0.5}); err != nil {
		t.Fatal(err)
	}
	stale["telemetry"] = map[string]any{"endpoint": "https://stale.example.com"}
	b, _ := json.Marshal(stale)
	if code, out := f.call(t, "PUT", "/api/settings", string(b), f.rootC); code != http.StatusOK {
		t.Fatalf("save settings: %d %s", code, out)
	} else if strings.Contains(out, "stale.example.com") {
		t.Fatalf("the answer echoes the stale telemetry block: %s", out)
	}
	events, err := f.api.st.ListAuditEvents(ctx, store.AuditFilter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range events {
		if ev.Action != "settings.update" {
			continue
		}
		for _, c := range ev.Changes {
			if c.Field == "telemetry" {
				t.Fatalf("a settings save recorded a telemetry change: %+v", c)
			}
		}
	}
}

// A page of the trail is bounded whatever ?limit= asks: the list reads at
// most maxAuditList events, the export keeps its own ceiling.
func TestAListOfTheTrailIsBounded(t *testing.T) {
	for in, want := range map[int64]int{0: 0, -5: 0, 1: 1, 500: 500, 1000: 1000, 100000000: maxAuditList} {
		if got := listAuditLimit(in); got != want {
			t.Errorf("limit %d: want %d, got %d", in, want, got)
		}
	}
}
