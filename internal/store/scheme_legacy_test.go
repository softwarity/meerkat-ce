package store

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestTheSchemeFormBefore131StillReads: an export in a git repository, a saved
// configuration and a restore point carry select, button and a "none"
// mechanism. Each reads as what it did: a page that was driven stays driven
// (and now offers the switch), a page left alone keeps the look its chrome
// wore.
func TestTheSchemeFormBefore131StillReads(t *testing.T) {
	for _, c := range []struct {
		in   string
		want SchemeConfig
	}{
		{`{"select":false,"mechanism":"none","button":"dark"}`, SchemeConfig{Chrome: "dark"}},
		{`{"select":false,"mechanism":"none"}`, SchemeConfig{}},
		{`{"select":true}`, SchemeConfig{Driven: true}},
		{`{"select":false,"mechanism":"class","light":"lt","dark":"dk"}`, SchemeConfig{Driven: true, Mechanism: "class", Light: "lt", Dark: "dk"}},
		{`{"select":false,"storageOverride":true,"storage":"theme"}`, SchemeConfig{Driven: true, StorageOverride: true, Storage: "theme"}},
		{`{"select":false,"button":"light"}`, SchemeConfig{Chrome: "light"}},
		{`{"select":false}`, SchemeConfig{}},
		// The new form is read as it stands.
		{`{"driven":true,"mechanism":"attribute","attribute":"data-theme"}`, SchemeConfig{Driven: true, Mechanism: "attribute", Attribute: "data-theme"}},
		{`{"chrome":"dark"}`, SchemeConfig{Chrome: "dark"}},
	} {
		var got SchemeConfig
		if err := json.Unmarshal([]byte(c.in), &got); err != nil {
			t.Fatalf("%s: %v", c.in, err)
		}
		if got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.in, got, c.want)
		}
		out, _ := json.Marshal(got)
		if s := string(out); strings.Contains(s, `"select"`) || strings.Contains(s, `"button"`) {
			t.Errorf("%s: the old form was written back: %s", c.in, s)
		}
	}
	var got SchemeConfig
	if err := json.Unmarshal([]byte(`{"drivn":true}`), &got); err == nil {
		t.Error("a misspelt field was accepted")
	}
}
