package mobile

import (
	"testing"

	"github.com/softwarity/meerkat/internal/store"
)

func TestATabletWithNoMenuOfItsOwnGetsThePhones(t *testing.T) {
	phone := store.MobileFormat{Enabled: true, Entries: []store.MobileEntry{{RouteID: "p"}}}
	tablet := store.MobileFormat{Enabled: true, Entries: []store.MobileEntry{{RouteID: "t"}}}
	for _, c := range []struct {
		cfg    store.MobileConfig
		format string
		want   string
		served string
	}{
		{store.MobileConfig{Phone: phone, Tablet: tablet}, "tablet", "t", "tablet"},
		{store.MobileConfig{Phone: phone, Tablet: tablet}, "phone", "p", "phone"},
		{store.MobileConfig{Phone: phone}, "tablet", "p", "phone"},
		{store.MobileConfig{Phone: phone, Tablet: tablet}, "", "p", "phone"},
	} {
		m, served := MenuFor(c.cfg, c.format)
		if m.Entries[0].RouteID != c.want || served != c.served {
			t.Errorf("%q: want %s's menu as %s, got %s's as %s", c.format, c.want, c.served, m.Entries[0].RouteID, served)
		}
	}
}

func TestJoinPath(t *testing.T) {
	for _, c := range [][3]string{
		{"/stations/", "m/dashboard", "/stations/m/dashboard"},
		{"/stations", "/m", "/stations/m"},
		{"/stations", "", "/stations"},
		{"/", "m", "/m"},
	} {
		if got := JoinPath(c[0], c[1]); got != c[2] {
			t.Errorf("%q + %q: want %q, got %q", c[0], c[1], c[2], got)
		}
	}
}
