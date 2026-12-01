package admin

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// A tenant born with a window of its own skipped both checks an update makes:
// the Enterprise feature, and the time zone (an unknown one fails open at
// sign-in). The community image refuses a second tenant before that, so the
// test is the Enterprise one.
func TestATenantIsBornUnderTheHoursRules(t *testing.T) {
	f := setupEE(t)
	window := func(tz string) string {
		return `{"name":"acme","businessAccess":{"inherited":false,"timezone":"` + tz +
			`","days":[{"day":1,"from":"08:00","to":"18:00"}]}}`
	}
	code, out := f.call(t, "POST", "/api/tenants", window("Mars/Olympus"), f.rootC)
	if code != http.StatusUnprocessableEntity || !strings.Contains(out, "time zone") {
		t.Fatalf("an unknown time zone: %d %s, want 422", code, out)
	}
	code, out = f.call(t, "POST", "/api/tenants", window("Europe/Paris"), f.rootC)
	if code != http.StatusCreated {
		t.Fatalf("a known time zone: %d %s", code, out)
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(out), &created); err != nil || created.ID == "" {
		t.Fatalf("created: %v %s", err, out)
	}
	// And an update to an unknown zone, which used to be stored as given.
	if code, out := f.call(t, "PUT", "/api/tenants/"+created.ID, window("Mars/Olympus"), f.rootC); code != http.StatusUnprocessableEntity {
		t.Fatalf("an update to an unknown time zone: %d %s, want 422", code, out)
	}
}
