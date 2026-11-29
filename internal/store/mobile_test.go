package store

import (
	"strings"
	"testing"
)

func TestSanitizeMobileConfigKeepsPagesOfUIRoutes(t *testing.T) {
	cfg := MobileConfig{
		Phone: MobileFormat{Enabled: true, Entries: []MobileEntry{
			{RouteID: " a ", Path: "/m/dashboard", Label: " Board ", Icon: "storefront"},
			{RouteID: "a", Path: "m/dashboard"}, // the same page again: dropped
			{RouteID: "a", Path: "m/alerts"},    // another page of the same route: kept
			{RouteID: "off"},                    // a UI route turned off: kept, greyed by the app
		}},
		Tablet: MobileFormat{Entries: []MobileEntry{{RouteID: "b"}}},
	}
	if err := SanitizeMobileConfig(&cfg, portalRoutes(), nil); err != nil {
		t.Fatal(err)
	}
	got := cfg.Phone.Entries
	if len(got) != 3 {
		t.Fatalf("want 3 phone entries, got %d: %+v", len(got), got)
	}
	if got[0].RouteID != "a" || got[0].Path != "m/dashboard" || got[0].Label != "Board" {
		t.Errorf("first entry not normalised: %+v", got[0])
	}
	if !strings.HasPrefix(got[0].Icon, "<svg") {
		t.Errorf("an icon name is stored as its drawing, got %q", got[0].Icon)
	}
	if len(cfg.Tablet.Entries) != 1 {
		t.Errorf("the tablet keeps its own list: %+v", cfg.Tablet.Entries)
	}
}

func TestSanitizeMobileConfigRefusals(t *testing.T) {
	for name, tc := range map[string]struct {
		entry MobileEntry
		want  string
	}{
		"no route":      {MobileEntry{}, "needs a UI route"},
		"unknown route": {MobileEntry{RouteID: "nope"}, `route "nope" does not exist`},
		"a service":     {MobileEntry{RouteID: "svc"}, "not a UI route"},
		"an address":    {MobileEntry{RouteID: "a", Path: "https://evil.example/x"}, "not an address"},
		"a way up":      {MobileEntry{RouteID: "a", Path: "m/../../admin"}, `".." would leave the route`},
		"a space":       {MobileEntry{RouteID: "a", Path: "m/my page"}, "no spaces"},
		"long label":    {MobileEntry{RouteID: "a", Label: strings.Repeat("x", 61)}, "60 is the most"},
	} {
		cfg := MobileConfig{Tablet: MobileFormat{Entries: []MobileEntry{tc.entry}}}
		err := SanitizeMobileConfig(&cfg, portalRoutes(), nil)
		if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "mobile tablet entry #1") {
			t.Errorf("%s: want an error naming the entry and %q, got %v", name, tc.want, err)
		}
	}
}

// An entry already saved survives its route going away: the save that adds
// something else must not be refused for a change made elsewhere.
func TestSanitizeMobileConfigKeepsWhatWasSaved(t *testing.T) {
	stored := MobileConfig{Phone: MobileFormat{Entries: []MobileEntry{{RouteID: "gone"}}}}
	cfg := MobileConfig{Phone: MobileFormat{Entries: []MobileEntry{{RouteID: "gone"}, {RouteID: "b"}}}}
	if err := SanitizeMobileConfig(&cfg, portalRoutes(), &stored); err != nil {
		t.Fatalf("a held entry must pass: %v", err)
	}
	cfg = MobileConfig{Phone: MobileFormat{Entries: []MobileEntry{{RouteID: "gone"}}}}
	if err := SanitizeMobileConfig(&cfg, portalRoutes(), nil); err == nil {
		t.Fatal("an entry ADDED for a missing route must be refused")
	}
}
