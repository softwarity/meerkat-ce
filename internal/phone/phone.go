// Package phone approves sign-ins on a paired phone (MOBILE-06), in every
// edition: security is not sold. A phone pairs with the ACCOUNT through
// Softwarity's push relay, never reaching the gateway: the pairing, the
// requests to approve and the answers all travel sealed end to end, so a
// gateway with no public name, inside a company network or on a laptop,
// offers it as long as it can reach the relay and the phone has Internet
// (PROTOCOL.md of the mobile app, sections 9 and 11).
//
// The companion app's own pairing, menus and notifications are the
// Enterprise edition's (ee/mobile); a device paired there approves through
// this package as well.
package phone

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"sync"
	"time"

	"github.com/softwarity/meerkat/internal/auth"
	"github.com/softwarity/meerkat/internal/events"
	"github.com/softwarity/meerkat/internal/session"
	"github.com/softwarity/meerkat/internal/store"
)

// Prefix is the protocol's path, which signed requests carry even when they
// come through the relay.
const Prefix = "/meerkat/mobile/v1"

// ProfilePage is the profile's page for the phones that approve sign-ins.
const ProfilePage = "/profile/phone"

const (
	// tokenTTL is a QR's: long enough to take the phone out, short enough
	// that a code seen over a shoulder is worth nothing.
	tokenTTL = 2 * time.Minute
	// codeTTL is how long the person has to type the code the app shows.
	codeTTL = 5 * time.Minute
	// clockSkew is how far a device's clock may be from the gateway's, for
	// what comes at once (a direct call, an answer through the relay).
	clockSkew = 5 * time.Minute
	// inboxAge is how late an inbox message may be: the relay keeps it seven
	// days, the gateway reads it every few minutes.
	inboxAge = 8 * 24 * time.Hour
)

// Deps is what the package needs from the gateway.
type Deps struct {
	Store    *store.Store
	Sessions *session.Manager
	// Hub is the data plane's live channel: the sign-in page waiting, and
	// the profile page told a phone scanned. AdminHub is the control
	// plane's, for a console sign-in waiting.
	Hub      *events.Hub
	AdminHub *events.Hub
	Pages    *auth.Handler
	Audit    func(ctx context.Context, ev store.AuditEvent)
}

// Core approves sign-ins on phones.
type Core struct {
	st       *store.Store
	sm       *session.Manager
	hub      *events.Hub
	adminHub *events.Hub
	pages    *auth.Handler
	audit    func(ctx context.Context, ev store.AuditEvent)
	now      func() time.Time
	// relayURL is the push relay, and client the one that calls it.
	relayURL string
	client   *http.Client
	// qrs are the QRs shown on this node and waited on, by box.
	qrMu sync.Mutex
	qrs  map[string]*pendingQR
	// lastInbox is when this node last read the inbox.
	inboxMu   sync.Mutex
	lastInbox time.Time
}

// New builds the core and makes it the sign-in's approver.
func New(d Deps) *Core {
	c := &Core{st: d.Store, sm: d.Sessions, hub: d.Hub, adminHub: d.AdminHub, pages: d.Pages, audit: d.Audit,
		now: time.Now, relayURL: store.PushRelay, client: &http.Client{Timeout: relayCallTimeout},
		qrs: map[string]*pendingQR{}}
	if d.Store != nil {
		auth.RegisterPhoneApprover(approver{c})
		auth.RegisterPhoneProfile(c.offered)
	}
	return c
}

// offered says the profile offers its page: the administrator allowed it.
func (c *Core) offered(ctx context.Context) bool { return c.st.PhoneApprovalEnabled(ctx) }

// Mux is what the data plane mounts on.
type Mux interface {
	HandleFunc(pattern string, handler func(http.ResponseWriter, *http.Request))
}

// Mount serves the profile's page and what it calls.
func (c *Core) Mount(mux Mux) {
	mux.HandleFunc("GET "+ProfilePage, c.profilePage)
	mux.HandleFunc("POST "+ProfilePage+"/qr", c.newQR)
	mux.HandleFunc("GET "+ProfilePage+"/devices", c.devices)
	mux.HandleFunc("POST "+ProfilePage+"/devices/{id}/confirm", c.confirm)
	mux.HandleFunc("DELETE "+ProfilePage+"/devices/{id}", c.remove)
}

// ---- small helpers ----

func refuse(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"error": msg})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// RandomToken is n random bytes, base64url.
func RandomToken(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// HashOf is the hex SHA-256 of s.
func HashOf(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// CodeHash ties a code to its pairing: the same six digits hash differently
// for two pairings.
func CodeHash(id, code string) string { return HashOf(id + ":" + code) }

// SixDigits is a pairing's code.
func SixDigits() string {
	n, _ := rand.Int(rand.Reader, big.NewInt(1_000_000))
	return fmt.Sprintf("%06d", n.Int64())
}

// twoDigits is the number a sign-in page shows, 10 to 99.
func twoDigits() string {
	n, _ := rand.Int(rand.Reader, big.NewInt(90))
	return fmt.Sprintf("%02d", n.Int64()+10)
}

// Event is what the live channel says of a device.
const Event = "mobile-pairing"

// DeviceEvent is a device's change, for the pages showing it.
type DeviceEvent struct {
	ID       string `json:"id"`
	State    string `json:"state"`
	Name     string `json:"name,omitempty"`
	Model    string `json:"model,omitempty"`
	Platform string `json:"platform,omitempty"`
	Format   string `json:"format,omitempty"`
}

// PairTopic is a pairing's own topic, for a wait on it.
func PairTopic(id string) string { return "mobile-pair:" + id }

// Tell publishes a device's change to its account's pages.
func (c *Core) Tell(userID string, ev DeviceEvent) {
	if c.hub == nil {
		return
	}
	c.hub.Publish(events.UserTopic(userID), events.Message{Type: Event, Data: ev})
	c.hub.Publish(PairTopic(ev.ID), events.Message{Type: Event, Data: ev})
}

// Record writes a device's step in the audit trail.
func (c *Core) Record(ctx context.Context, action, userID, tenantID string, pr store.MobilePairing, detail string) {
	if c.audit == nil {
		return
	}
	c.audit(ctx, store.AuditEvent{At: c.now().Unix(), ActorID: userID, TenantID: tenantID, Action: action,
		Target: "mobile", TargetID: pr.ID, TargetName: pr.Name, Detail: detail})
}
