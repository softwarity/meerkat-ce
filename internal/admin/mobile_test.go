package admin

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/softwarity/meerkat/internal/mobile"
	"github.com/softwarity/meerkat/internal/store"
)

func TestMobilePortalIsAbsentFromTheCommunityImage(t *testing.T) {
	was := mobile.Linked()
	mobile.SetLinked(false)
	t.Cleanup(func() { mobile.SetLinked(was) })
	f := setupBare(t)
	code, body := f.call(t, "GET", "/api/mobile/portal", "", f.rootC)
	if code != http.StatusNotFound || !strings.Contains(body, "Enterprise edition") {
		t.Fatalf("community image: want 404 naming the edition, got %d %s", code, body)
	}
}

func TestMobilePortalSavesTwoMenusAndRefusesWhatIsNotAPage(t *testing.T) {
	was := mobile.Linked()
	mobile.SetLinked(true)
	t.Cleanup(func() { mobile.SetLinked(was) })
	f := setupBare(t)
	if err := f.api.st.SaveRoute(t.Context(), store.Route{ID: "ui", Name: "stations", Enabled: true, IsUI: true}); err != nil {
		t.Fatal(err)
	}
	code, body := f.call(t, "GET", "/api/mobile/portal", "", f.rootC)
	if code != http.StatusOK || !strings.Contains(body, `"phone":{"enabled":false}`) {
		t.Fatalf("empty portal: %d %s", code, body)
	}
	put := `{"phone":{"enabled":true,"entries":[{"routeId":"ui","path":"/m/dashboard","label":"Board"}]},` +
		`"tablet":{"enabled":false,"entries":[{"routeId":"ui"}]}}`
	code, body = f.call(t, "PUT", "/api/mobile/portal", put, f.rootC)
	if code != http.StatusOK {
		t.Fatalf("save: %d %s", code, body)
	}
	var saved store.MobileConfig
	if err := json.Unmarshal([]byte(body), &saved); err != nil {
		t.Fatal(err)
	}
	if !saved.Phone.Enabled || saved.Phone.Entries[0].Path != "m/dashboard" || len(saved.Tablet.Entries) != 1 {
		t.Fatalf("saved as: %+v", saved)
	}
	code, body = f.call(t, "PUT", "/api/mobile/portal", `{"phone":{"entries":[{"routeId":"nope"}]}}`, f.rootC)
	if code != http.StatusUnprocessableEntity || !strings.Contains(body, `route \"nope\" does not exist`) {
		t.Fatalf("unknown route: want 422 naming it, got %d %s", code, body)
	}
	// A person who administers nothing does not reach the screen's API.
	if code, _ := f.call(t, "PUT", "/api/mobile/portal", put, f.plainC); code != http.StatusForbidden {
		t.Fatalf("a plain account wrote the mobile portal: %d", code)
	}
}
