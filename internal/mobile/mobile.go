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
	"github.com/softwarity/meerkat/internal/phone"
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
	// Test is what the phone test address needs from the deployment
	// (MOBILE-08).
	Test TestDeps
	// Phone approves sign-ins on phones (MOBILE-06, every edition): a
	// device of the app approves through it, and its requests are checked by
	// it.
	Phone *phone.Core
}

// TestDeps is the deployment's side of the phone test address (MOBILE-08).
type TestDeps struct {
	// Forbidden is the deployment's no (MEERKAT_MOBILE_TEST_ADDRESS=off): the
	// screen says so, and nothing opens.
	Forbidden bool
	// Cloudflared is the tunnel's binary, DefaultCloudflared when empty.
	Cloudflared string
	// Target is where the tunnel sends what it receives: this node's data
	// plane, on the loopback (http://127.0.0.1:8080).
	Target string
	// Node is this process, as the cluster names it: the state says which
	// node runs the tunnel.
	Node string
	// Signal tells the other nodes (store.TopicMobileTest); nil on one node.
	Signal func(ctx context.Context, arg string)
}

// DefaultCloudflared is where the Enterprise image carries the tunnel's binary.
const DefaultCloudflared = "/usr/local/bin/cloudflared"

// CloudflaredVar names another path for it, outside the image.
const CloudflaredVar = "MEERKAT_CLOUDFLARED"

// TestVar is the deployment's switch for the phone test address: off forbids
// it. The Helm chart sets it from mobile.testAddress.
const TestVar = "MEERKAT_MOBILE_TEST_ADDRESS"

// TestDurations are the lengths, in minutes, a phone test address may be
// opened for: never open-ended.
var TestDurations = []int{15, 30, 60, 120, 240}

// TestDefaultMinutes is the length the screen offers first.
const TestDefaultMinutes = 60

// TestStatus is the phone test address as the console's Mobile screen reads
// it (GET /api/mobile/test-address).
type TestStatus struct {
	// Allowed says it can be opened here; Why says why not when it cannot.
	Allowed        bool   `json:"allowed"`
	Why            string `json:"why"`
	Durations      []int  `json:"durations"`
	DefaultMinutes int    `json:"defaultMinutes"`
	Open           bool   `json:"open"`
	// The address, while it is open, and the times in RFC 3339.
	Address   string `json:"address,omitempty"`
	OpenedAt  string `json:"openedAt,omitempty"`
	ExpiresAt string `json:"expiresAt,omitempty"`
	OpenedBy  string `json:"openedBy,omitempty"`
}

// Refusal is an answer the control plane gives as it is: a status and a
// message that names what failed and what is allowed.
type Refusal struct {
	Status  int
	Message string
}

func (r *Refusal) Error() string { return r.Message }

// TestAddress is the phone test address (MOBILE-08): a temporary public
// address, through a Cloudflare quick tunnel, for trying the app on a gateway
// with no public name. Only the app's traffic passes through it, and the
// gateway's own addresses never change.
type TestAddress interface {
	// Status is what the screen shows.
	Status(ctx context.Context) TestStatus
	// Open starts the tunnel for minutes, one of TestDurations, opened by
	// whom. A *Refusal says why not.
	Open(ctx context.Context, minutes int, by store.User) (TestStatus, error)
	// Close ends it, by whom; nothing open is not a refusal.
	Close(ctx context.Context, by store.User) (TestStatus, error)
	// Filter lets only the app's traffic through on the test address, and
	// everything else as it was on the gateway's own.
	Filter(next http.Handler) http.Handler
	// Receive is another node's store.TopicMobileTest.
	Receive(arg string)
	// Run keeps the state alive and closes what is over, until ctx ends.
	Run(ctx context.Context)
	// Stop closes the address this node runs, as the gateway stops.
	Stop(ctx context.Context)
}

// Plane is the companion app on the data plane.
type Plane interface {
	MountData(mux Mux)
	// Test is the phone test address (MOBILE-08).
	Test() TestAddress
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

func (absent) Test() TestAddress { return noTest{} }

// noTest is the community image's phone test address: never open, and a
// filter that lets everything through untouched.
type noTest struct{}

func (noTest) Status(context.Context) TestStatus {
	return TestStatus{Why: "the phone test address is part of the Enterprise edition", Durations: TestDurations,
		DefaultMinutes: TestDefaultMinutes}
}

func (n noTest) Open(context.Context, int, store.User) (TestStatus, error) {
	return TestStatus{}, &Refusal{Status: http.StatusNotFound, Message: n.Status(context.Background()).Why}
}

func (n noTest) Close(ctx context.Context, _ store.User) (TestStatus, error) {
	return n.Status(ctx), nil
}

func (noTest) Filter(next http.Handler) http.Handler { return next }

func (noTest) Receive(string) {}

func (noTest) Run(context.Context) {}

func (noTest) Stop(context.Context) {}
