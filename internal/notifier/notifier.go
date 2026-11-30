// Package notifier is the community side of the notifications (NOTIF-05):
// the shape the Enterprise implementation (ee/notify) fills in, and the one
// that does nothing when this binary carries none.
//
// Same arrangement as the OpenID provider (internal/oidcprovider): the trunk
// mounts what it is handed and knows nothing of what a notification is. In
// the community image every method below answers "nothing here", the paths
// fall through to the routes, and the user button shows no badge.
package notifier

import (
	"context"
	"net/http"

	"github.com/softwarity/meerkat/internal/auth"
	"github.com/softwarity/meerkat/internal/events"
	"github.com/softwarity/meerkat/internal/gateway"
	"github.com/softwarity/meerkat/internal/session"
	"github.com/softwarity/meerkat/internal/store"
)

// The data plane's paths. Under /meerkat/ like every page the gateway serves
// itself, so no route can be shadowed by them.
const (
	PagePath   = auth.NotificationsPagePath
	PathPrefix = PagePath + "/"
	ListPath   = PagePath + ".json"
	CountsPath = PathPrefix + "counts"
	WorkerPath = auth.NotificationsWorkerPath
	// WorkerScope serves nothing: the worker controls no page.
	WorkerScope = auth.NotificationsWorkerScope
)

// InternalPath is where the services publish, on the internal plane.
const InternalPath = "/api/notifications"

// Sender is who wrote a request on the internal plane, as far as the access
// mode could tell: the identity in its mode's own form, how it was known, and
// the address it came from.
type Sender struct {
	Identity string
	Via      string
	Addr     string
}

// Name is how the sender is shown and matched: its identity, or its address
// when nothing said who it was.
func (s Sender) Name() string {
	if s.Identity != "" {
		return s.Identity
	}
	return s.Addr
}

// Endpoint is one handler of the internal plane. The trunk mounts it behind
// the access the operator chose for the notifications, and hands it the
// sender that access recognised.
type Endpoint struct {
	Pattern string
	Handle  func(w http.ResponseWriter, r *http.Request, from Sender)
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
	Router   *gateway.Router
	// Hub is the data plane's live channel.
	Hub *events.Hub
	// Pages draws a page in the frame the sign-in pages wear.
	Pages *auth.Handler
	// Signal tells the other nodes (store.TopicNotification). This node is
	// told by its own Receive, called by the implementation directly.
	Signal func(ctx context.Context, arg string)
	// Plane is the data plane's handler: a sender's service is called
	// through its route when a reader acknowledges (the scheduler's way in).
	Plane http.Handler
	// Audit writes an event to the trail and the console's live channel: a
	// publication on the internal plane, a replacement, a withdrawal, an
	// acknowledgement, a notification's mail outcome.
	Audit func(ctx context.Context, ev store.AuditEvent)
}

// Badge is what the user button and the portal bar show.
type Badge struct {
	// Total is every unread notification the reader may still act on.
	Total int `json:"total"`
	// Page is where the reader reads them: the portal's notifications page
	// when they may open it, the built-in one otherwise.
	Page string `json:"page"`
	// InBar says the portal bar carries the notifications entry for them.
	InBar bool `json:"inBar,omitempty"`
}

// Published is what a publication answers: the notification's id - the one
// its sender gave, always: the gateway never makes one up - how many people it was given to, and whether that id was already published
// (then nothing was created and nobody was told again). Sent to every
// tenant, the id names the whole send: Tenants are the tenants that received
// a copy, Skipped those that did not and why, Recipients their sum and
// Existing true when every copy was already there.
//
// State says the notification answered is not live: "withdrawn" or
// "replaced" - an id published again after its sender ended it, or an id a
// replacement or a withdrawal named before it arrived. Replaced is the id a
// publication carrying "replaces" ended.
type Published struct {
	ID         string `json:"id,omitempty"`
	Recipients int    `json:"recipients"`
	// Devices is how many paired phones the mobile channel pushes it to: 0
	// on the web channel alone.
	Devices  int             `json:"devices"`
	Existing bool            `json:"existing,omitempty"`
	State    string          `json:"state,omitempty"`
	Replaced []string        `json:"replaced,omitempty"`
	Tenants  []PublishedCopy `json:"tenants,omitempty"`
	Skipped  []SkippedTenant `json:"skipped,omitempty"`
}

// PublishedCopy is one tenant that received a notification sent to every
// tenant: under the send's one id.
type PublishedCopy struct {
	Tenant     string `json:"tenant"`
	Name       string `json:"name"`
	Recipients int    `json:"recipients"`
	Devices    int    `json:"devices"`
	Existing   bool   `json:"existing,omitempty"`
	State      string `json:"state,omitempty"`
}

// SkippedTenant is a tenant a notification sent to every tenant left out.
type SkippedTenant struct {
	Tenant string `json:"tenant"`
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// Refusal is a publication refused: the status it answers with, what is
// wrong, and the field of the message it concerns when it concerns one
// ("title", "detail", "actions.0", "actions.0.label"...).
type Refusal struct {
	Status  int
	Field   string
	Message string
}

func (r *Refusal) Error() string { return r.Message }

// Target is one route a link of a notification may lead to, as a sender
// names it: the service its upstream is, and the path that service starts at.
type Target struct {
	Route   string `json:"route"`
	Name    string `json:"name"`
	UI      bool   `json:"ui"`
	Service string `json:"service"`
	// Base is the path the upstream starts at, "" for its root: a path given
	// with this service is as the service sees it, so it starts there.
	Base string `json:"base,omitempty"`
	// Public is the public address Base leads to: what a reader opens.
	Public string `json:"public,omitempty"`
	// Problem says why an action leading to it would be refused,
	// DetailProblem the same for a detail (which only UI routes serve, so
	// fewer routes compete for the name). Empty when it would be accepted.
	Problem       string `json:"problem,omitempty"`
	DetailProblem string `json:"detailProblem,omitempty"`
}

// Notifier is what the Enterprise implementation provides.
type Notifier interface {
	// Internal are the internal plane's handlers.
	Internal() []Endpoint
	// MountData mounts the page and its API on the data plane.
	MountData(mux Mux)
	// Receive acts on a signal from another node.
	Receive(arg string)
	// Start runs what works in the background until ctx ends: the mail
	// queue, and the accounts whose rights moved.
	Start(ctx context.Context)
	// RightsMoved says an account joined or left a tenant, or was granted a
	// role there: the notifications it now comes within are given to it, in
	// the background. It returns at once.
	RightsMoved(tenantID, userID string)
	// Badge is the counts for one session, ok false when the feature is off
	// for its organisation.
	Badge(ctx context.Context, sess store.Session) (b Badge, ok bool)
	// Purge deletes what expired.
	Purge(ctx context.Context, now int64) (int64, error)
	// Withdraw takes one back whoever sent it, for the console.
	Withdraw(ctx context.Context, id string) error
	// Publish is the internal plane's publication, for the console: raw is
	// the same message, checked and published the same way. tenant, when
	// set, is the only tenant it may go to (the message may name it or not).
	// A refusal is a *Refusal.
	Publish(ctx context.Context, raw []byte, from Sender, tenant string) (Published, error)
	// Targets are the enabled routes a link may lead to, named as a sender
	// names them.
	Targets(ctx context.Context) ([]Target, error)
	// MobileOff says why a notification cannot go to the paired phones now,
	// "" when it can: what the console's builder reads before offering it.
	MobileOff(ctx context.Context) string
	// TestPush pushes a test notification to one account's own paired
	// devices, at once, and answers what the relay said of each. A refusal
	// is a *Refusal.
	TestPush(ctx context.Context, user store.User) (PushTest, error)
	// PushNow seals and sends messages to paired devices at once, outside
	// the queue, and answers what the relay said of each, in order: what a
	// message worth minutes only takes (a sign-in to approve, MOBILE-06).
	PushNow(ctx context.Context, pushes []DevicePush) []PushTestResult
}

// Device is a paired phone reading its notifications through the app's own
// screen (MOBILE-04): the app's signed calls are served by the reader's API
// with the pairing's account and tenant as the session, and this in the
// context. Format is the pairing's, whose menu decides what Open may lead to.
type Device struct {
	PairingID string
	Format    string
}

type deviceKey struct{}

// WithDevice marks ctx as a paired phone's call.
func WithDevice(ctx context.Context, d Device) context.Context {
	return context.WithValue(ctx, deviceKey{}, d)
}

// DeviceOf reads it back.
func DeviceOf(ctx context.Context) (Device, bool) {
	d, ok := ctx.Value(deviceKey{}).(Device)
	return d, ok
}

// DevicePush is one message to one paired device, sent by PushNow.
type DevicePush struct {
	Pairing store.MobilePairing
	// ID is the message's: the device keeps one of each, and a later
	// withdrawal names it.
	ID        string
	ExpiresAt int64
	// Silent is a push the device acts on without showing it.
	Silent bool
	// Plain is what the device opens, sealed by PushNow under its
	// notification key (PROTOCOL.md, section 5).
	Plain []byte
	// Placeholder is the catalogue key of the neutral line the relay, Apple
	// and Google see in place of the content, in the reader's language.
	Placeholder string
	// Lang is the reader's language.
	Lang string
}

// PushTest is what a test push answers: the devices it went to, what the
// relay said of each, and the gateway's name at the relay.
type PushTest struct {
	Devices int              `json:"devices"`
	Results []PushTestResult `json:"results"`
	// Instance is the gateway's id at the relay: the first 16 hex digits of
	// the SHA-256 of its instance key's public half.
	Instance string `json:"instance"`
}

// PushTestResult is one device's outcome: accepted, gone (the device forgot
// the app, its notifications are now off), rejected or retry, with the
// relay's code when it gave one.
type PushTestResult struct {
	Device   string `json:"device"`
	Name     string `json:"name"`
	Platform string `json:"platform"`
	Status   string `json:"status"`
	Code     string `json:"code,omitempty"`
}

// Factory builds a notifier over its dependencies.
type Factory func(Deps) Notifier

var factory Factory

// Register is called by the Enterprise implementation, at init.
func Register(f Factory) {
	if factory != nil {
		panic("notifier: a notifier is already registered")
	}
	factory = f
}

// Linked says whether this binary carries the notifications.
func Linked() bool { return factory != nil }

// New builds the notifier, or the one that does nothing.
func New(d Deps) Notifier {
	if factory == nil {
		return absent{}
	}
	return factory(d)
}

type absent struct{}

func (absent) Internal() []Endpoint       { return nil }
func (absent) MountData(Mux)              {}
func (absent) Receive(string)             {}
func (absent) Start(context.Context)      {}
func (absent) RightsMoved(string, string) {}
func (absent) Badge(context.Context, store.Session) (Badge, bool) {
	return Badge{}, false
}
func (absent) Purge(context.Context, int64) (int64, error) { return 0, nil }
func (absent) Withdraw(context.Context, string) error      { return store.ErrNotificationNotFound }
func (absent) Publish(context.Context, []byte, Sender, string) (Published, error) {
	return Published{}, &Refusal{Status: http.StatusNotFound,
		Message: "notifications are part of the Enterprise edition, and this is the Community edition"}
}
func (absent) Targets(context.Context) ([]Target, error) { return nil, nil }
func (absent) MobileOff(context.Context) string {
	return "notifications are part of the Enterprise edition, and this is the Community edition"
}
func (absent) PushNow(_ context.Context, pushes []DevicePush) []PushTestResult {
	out := make([]PushTestResult, len(pushes))
	for i, p := range pushes {
		out[i] = PushTestResult{Device: p.Pairing.ID, Name: p.Pairing.Name, Platform: p.Pairing.Platform,
			Status: "rejected", Code: "the notifications are not part of this image"}
	}
	return out
}
func (absent) TestPush(context.Context, store.User) (PushTest, error) {
	return PushTest{}, &Refusal{Status: http.StatusNotFound,
		Message: "the mobile app is part of the Enterprise edition, and this is the Community edition"}
}
