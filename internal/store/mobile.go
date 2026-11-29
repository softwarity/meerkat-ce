package store

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/softwarity/meerkat/internal/icons"
)

// SettingMobile is the mobile portal (MOBILE-03): what the companion app
// offers in its menu, on a phone and on a tablet. See MobileConfig.
const SettingMobile = "mobile"

// MobileConfig is what the companion app shows once a device is paired: a
// header with the application's name and a menu of entries. It is GLOBAL, like
// the web portal, and personalised per person by the same thing - the access
// of each entry's route.
//
// TWO FORMATS, TWO LISTS. A phone and a tablet do not offer the same screens:
// the integrator may point the tablet at a richer page of the same
// application, at another application altogether, or at nothing - the app
// says what it is when it pairs, and the gateway serves the matching list.
// A tablet with the tablet format off gets the phone's; a phone with the phone
// format off cannot pair.
//
// It is not the web portal's catalogue with a flag: an entry here names the
// PAGE to open (a route plus a path inside it), because a mobile screen is
// usually one page of an application, not its home.
type MobileConfig struct {
	Phone  MobileFormat `json:"phone"`
	Tablet MobileFormat `json:"tablet"`
	// Relay is the push relay's address (https, no path): where the gateway
	// hands the notifications it pushes to the paired phones. Empty: Softwarity's
	// relay (DefaultPushRelay); another one is for tests, or a relay of one's own.
	Relay string `json:"relay,omitempty"`
}

// DefaultPushRelay is Softwarity's push relay: what a gateway pushes through
// when its setting names none.
const DefaultPushRelay = "https://push.softwarity.io"

// RelayAddress is the push relay the gateway pushes through: the setting, or
// Softwarity's.
func (c MobileConfig) RelayAddress() string {
	if c.Relay != "" {
		return c.Relay
	}
	return DefaultPushRelay
}

// Offered says the gateway offers the app at all: a format is on.
func (c MobileConfig) Offered() bool { return c.Phone.Enabled || c.Tablet.Enabled }

// MobileFormat is one format's menu.
type MobileFormat struct {
	// Enabled offers this format. Off by default: an installation turns the
	// mobile app on by building at least one menu.
	Enabled bool `json:"enabled"`
	// Entries are the menu, in the order shown.
	Entries []MobileEntry `json:"entries,omitempty"`
}

// MobileEntry is one line of the app's menu: a page of a UI route.
type MobileEntry struct {
	// RouteID is the UI route whose access decides who sees the entry, and
	// whose address the page is under.
	RouteID string `json:"routeId"`
	// Path is where the page is inside the route, relative to it ("m/dashboard").
	// Empty opens the route's own address.
	Path string `json:"path,omitempty"`
	// Label is the name in the menu. Empty falls back to the route's name.
	Label string `json:"label,omitempty"`
	// Icon is an SVG string, as in the web portal (PortalEntry.Icon).
	Icon string `json:"icon,omitempty"`
	// Disabled keeps the entry in the list without serving it.
	Disabled bool `json:"disabled,omitempty"`
}

// Mobile reads the stored mobile portal, empty and off when there is none.
func (s *Store) Mobile(ctx context.Context) MobileConfig {
	var cfg MobileConfig
	_ = s.GetSetting(ctx, SettingMobile, &cfg)
	return cfg
}

// maxMobileEntries bounds a menu: a phone's menu is read at a glance, and a
// list this long is a configuration mistake rather than a menu.
const maxMobileEntries = 50

// maxMobileLabel bounds a label: the header shows it beside the burger.
const maxMobileLabel = 60

// SanitizeMobileConfig normalises and validates in place, against the routes
// that exist now, with the same rule as the web portal: an entry the stored
// configuration already holds passes even if its route was deleted or stopped
// being a UI route since (the app skips it, the console names it); only what a
// write ADDS must be a UI route. Refusals name what is allowed.
func SanitizeMobileConfig(cfg *MobileConfig, routes []Route, stored *MobileConfig) error {
	relay, err := cleanRelay(cfg.Relay)
	if err != nil {
		return err
	}
	cfg.Relay = relay
	known := map[string]Route{}
	for _, rt := range routes {
		known[rt.ID] = rt
	}
	for _, f := range []struct {
		name   string
		format *MobileFormat
		stored *MobileFormat
	}{
		{"phone", &cfg.Phone, storedFormat(stored, "phone")},
		{"tablet", &cfg.Tablet, storedFormat(stored, "tablet")},
	} {
		if err := sanitizeMobileFormat(f.name, f.format, f.stored, known); err != nil {
			return err
		}
	}
	return nil
}

func storedFormat(stored *MobileConfig, name string) *MobileFormat {
	if stored == nil {
		return nil
	}
	if name == "phone" {
		return &stored.Phone
	}
	return &stored.Tablet
}

func sanitizeMobileFormat(name string, f *MobileFormat, stored *MobileFormat, known map[string]Route) error {
	if len(f.Entries) > maxMobileEntries {
		return fmt.Errorf("mobile %s menu: %d entries, and a menu holds %d at most", name, len(f.Entries), maxMobileEntries)
	}
	held := map[string]bool{}
	if stored != nil {
		for _, e := range stored.Entries {
			held[e.RouteID] = true
		}
	}
	seen := map[string]bool{}
	entries := f.Entries[:0]
	for i := range f.Entries {
		e := f.Entries[i]
		at := fmt.Sprintf("mobile %s entry #%d", name, i+1)
		e.RouteID = strings.TrimSpace(e.RouteID)
		if e.RouteID == "" {
			return fmt.Errorf("%s: an entry needs a UI route", at)
		}
		rt, ok := known[e.RouteID]
		switch {
		case held[e.RouteID] && (!ok || !rt.IsUI):
			// Kept: see SanitizeMobileConfig.
		case !ok:
			return fmt.Errorf("%s: route %q does not exist", at, e.RouteID)
		case !rt.IsUI:
			return fmt.Errorf("%s: route %q (%s) is not a UI route - turn UI on in the route, or pick another", at, e.RouteID, rt.Name)
		}
		path, err := cleanMobilePath(e.Path)
		if err != nil {
			return fmt.Errorf("%s: %w", at, err)
		}
		e.Path = path
		e.Label = strings.TrimSpace(e.Label)
		if len([]rune(e.Label)) > maxMobileLabel {
			return fmt.Errorf("%s: the label is %d characters, and %d is the most", at, len([]rune(e.Label)), maxMobileLabel)
		}
		// The same page twice is one choice offered twice: the first wins.
		key := e.RouteID + "\x00" + e.Path
		if seen[key] {
			continue
		}
		seen[key] = true
		e.Icon = icons.Resolve(e.Icon)
		entries = append(entries, e)
	}
	f.Entries = entries
	return nil
}

// cleanMobilePath keeps a path INSIDE its route: relative, without a scheme,
// a host or a way up. A leading slash is dropped rather than refused, since
// "/m/dashboard" plainly means the route's m/dashboard.
func cleanMobilePath(p string) (string, error) {
	p = strings.TrimSpace(p)
	p = strings.TrimLeft(p, "/")
	if p == "" {
		return "", nil
	}
	switch {
	case len(p) > 512:
		return "", fmt.Errorf("the path is %d characters, and 512 is the most", len(p))
	case strings.Contains(p, "://") || strings.HasPrefix(p, "\\"):
		return "", fmt.Errorf("path %q: give a path inside the route (like m/dashboard), not an address", p)
	case strings.ContainsAny(p, " \t\r\n"):
		return "", fmt.Errorf("path %q: no spaces; encode them as %%20", p)
	}
	for _, seg := range strings.Split(strings.SplitN(strings.SplitN(p, "?", 2)[0], "#", 2)[0], "/") {
		if seg == ".." {
			return "", fmt.Errorf("path %q: \"..\" would leave the route; give a path inside it", p)
		}
	}
	return p, nil
}

// cleanRelay checks the push relay's address: https, a host, nothing after
// it - the relay answers at its root, and every call is signed over its path.
func cleanRelay(raw string) (string, error) {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	if raw == "" {
		return "", nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return "", fmt.Errorf("push relay %q: an https address, like https://push.example.com", raw)
	}
	if u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("push relay %q: the address alone (https://%s), without a path or a query", raw, u.Host)
	}
	return "https://" + u.Host, nil
}
