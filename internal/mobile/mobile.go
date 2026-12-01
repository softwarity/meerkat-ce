// Package mobile is the community side of the companion app (MOBILE-01 to
// MOBILE-05): the shape the Enterprise implementation (ee/mobile) fills in,
// and the one that does nothing when this binary carries none. The community
// image has no mobile code at all: nothing is mounted on the data plane, the
// profile offers no Mobile app page, and the control plane answers 404.
//
// Same arrangement as the notifications (internal/notifier).
package mobile

import (
	"context"
	"crypto/tls"
	"net/http"
	"strings"

	"github.com/softwarity/meerkat/internal/auth"
	"github.com/softwarity/meerkat/internal/events"
	"github.com/softwarity/meerkat/internal/notifier"
	"github.com/softwarity/meerkat/internal/session"
	"github.com/softwarity/meerkat/internal/store"
)

// The data plane's paths. The protocol's endpoints are versioned: an app
// installed today keeps talking to a gateway upgraded tomorrow.
const (
	// Prefix is the protocol's (meerkat-mobile/shared/PROTOCOL.md).
	Prefix = "/meerkat/mobile/v1"
	// PairPage is what the profile's QR opens in the phone's browser: it
	// hands the token to the app, or says where to get it.
	PairPage = "/meerkat/mobile/pair"
	// LaunchPage is where a Home Screen shortcut leads on iOS: it opens the
	// app on its pairing.
	LaunchPage = "/meerkat/mobile/launch"
	// ShortcutPage is what Safari opens to install a shortcut on iOS: the
	// steps, and the profile's download.
	ShortcutPage = "/meerkat/mobile/shortcut"
	// ProfilePage is the profile's Mobile app page.
	ProfilePage = "/profile/mobile"
)

// MenuFor is the menu a device of a format is served, and the format it is
// the menu of: a tablet with no menu of its own gets the phone's. The app's
// portal and what a notification may open on the phone both read it.
func MenuFor(cfg store.MobileConfig, format string) (store.MobileFormat, string) {
	if format == "tablet" && cfg.Tablet.Enabled {
		return cfg.Tablet, "tablet"
	}
	return cfg.Phone, "phone"
}

// JoinPath puts a menu entry's page under its route's address: "/stations/"
// and "m/dashboard" make "/stations/m/dashboard".
func JoinPath(base, page string) string {
	page = strings.TrimLeft(page, "/")
	if page == "" {
		return base
	}
	return strings.TrimRight(base, "/") + "/" + page
}

// Mux is what the handlers are mounted on.
type Mux interface {
	Handle(pattern string, handler http.Handler)
	HandleFunc(pattern string, handler func(http.ResponseWriter, *http.Request))
}

// Deps is what an implementation is built with.
type Deps struct {
	Store    *store.Store
	Sessions *session.Manager
	// Hub is the data plane's live channel: the profile page learns there
	// that the app scanned, and a waiting app that the code was typed - on
	// whichever node holds it, the hub relays.
	Hub *events.Hub
	// Pages draws a page in the frame the sign-in pages wear.
	Pages *auth.Handler
	// Audit writes an event to the trail and the console's live channel.
	Audit func(ctx context.Context, ev store.AuditEvent)
	// AdminHub is the control plane's live channel: a console sign-in
	// waiting for the phone listens there (MOBILE-06).
	AdminHub *events.Hub
	// Plane is the data plane's handler: the app's notifications screen is
	// the reader's API, called in process with the pairing as the session.
	Plane http.Handler
	// Push sends sealed messages to paired devices at once (the
	// notifications' relay).
	Push func(ctx context.Context, pushes []notifier.DevicePush) []notifier.PushTestResult
	// Certificate is the certificate, with its key, the data plane serves
	// host with, nil when it holds none for it: the shortcut's profile is
	// signed with the one of the gateway's public name.
	Certificate func(host string) *tls.Certificate
}

// Plane is the companion app on the data plane.
type Plane interface {
	MountData(mux Mux)
}

// Factory builds the implementation.
type Factory func(Deps) Plane

var (
	factory Factory
	linked  bool
)

// Register is called by the Enterprise implementation, at init.
func Register(f Factory) {
	factory = f
	linked = true
}

// Linked says this image carries the mobile app.
func Linked() bool { return linked }

// SetLinked is for tests, which exercise both answers in one binary.
func SetLinked(on bool) { linked = on }

// New builds the implementation, or the one that does nothing.
func New(d Deps) Plane {
	if factory == nil {
		return absent{}
	}
	return factory(d)
}

type absent struct{}

func (absent) MountData(Mux) {}
