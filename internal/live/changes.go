package live

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"sync"

	livewire "github.com/softwarity/livewire/go"
	"github.com/softwarity/meerkat/internal/store"
)

// ChangesTopic is what every console screen subscribes to (CONSOLE-13).
const ChangesTopic = "changes"

// changesKept is how many writes the journal holds.
//
// A window, not a history: what a screen needs is "what happened since I last
// looked", and anything older than that is answered by reading the list again -
// which is what a screen falling off the end of this window does. Fifty is well
// past what a console produces between two frames; the library caps a window at
// 200 anyway.
const changesKept = 50

// Changes is what tells a screen that what it is showing has moved.
//
// WHAT IT CARRIES, AND WHY THAT AND NOT THE ROWS. One line per WRITE - the kind
// of object, which one, what was done to it and by whom - never the object
// itself. That is a security decision rather than a frugal one: livewire shares
// one read between every subscriber of the same key, so what is read is what a
// whole perimeter may see, never what one caller may. Publishing rows here
// would mean deciding who may see them somewhere other than where that is
// already decided - the endpoints - and the second copy of a rule is the one
// that drifts. So the socket says "route X was updated" and the screen asks the
// API it already asks, with the caller's own session behind it.
//
// ONE LINE PER WRITE AND NOT PER KIND, which is what makes a screen able to
// reload ONE row instead of its whole list. A line per kind holding the last
// write looks equivalent and is not: two routes saved inside one coalescing
// window, or four saved while a laptop was asleep, collapse into one id - and
// every id but the last is lost, silently, which is the worst shape a cache
// invalidation can take.
//
// WHERE IT COMES FROM. Every administrative mutation passes through one funnel
// (admin.audit): it names the actor, the kind and the instance, and it writes
// nothing at all for a save that changed nothing. So this needs no emission at
// the call sites, costs nothing while nobody writes, and stays complete when an
// endpoint is added next month. A write on ANOTHER node arrives by the change
// bus (store.TopicChanged) and is recorded here exactly the same way.
//
// WHAT IT IS NOT. Not a substitute for the revision on each row: a lost
// notification means a screen is late, and a late screen writing over somebody
// is still refused with a 409. The push makes the collision rare; the revision
// makes it harmless.
type Changes struct {
	mu sync.RWMutex
	// The newest write first. Bounded by changesKept.
	log []store.AuditEvent

	// A wake channel PER READ, and not one for all of them: each perimeter is
	// a read of its own (the key), and one shared channel woke one of them per
	// write - root and a tenant administrator watching, a route saved, one of
	// the two screens moved. A read's channel is forgotten when it stops, so
	// screens opened and closed leave nothing behind. See fanout.
	wakes fanout
}

// NewChanges returns an empty journal. Nothing to seed: a screen that has heard
// nothing yet is a screen showing what it just read.
func NewChanges() *Changes {
	return &Changes{}
}

// Record takes one administrative event and wakes whoever is watching.
//
// A write that names no instance - a reorder, a configuration import, "everyone
// must change their password" - is recorded as it stands, with an empty
// targetId. That is what tells a screen to read its whole list again instead of
// one row, and it is the honest answer: those writes moved rows nobody named.
func (c *Changes) Record(ev store.AuditEvent) {
	if ev.Target == "" {
		return
	}
	c.mu.Lock()
	c.log = append([]store.AuditEvent{ev}, c.log...)
	if len(c.log) > changesKept {
		c.log = c.log[:changesKept]
	}
	c.mu.Unlock()
	// Every perimeter's read, not one of them.
	c.wakes.signal()
}

// ReadQuery is the trust boundary, and the client's query has no say in it:
// what a reader may see is the perimeter the control plane put on the request
// that opened the socket (ServeFor), never anything the client wrote - a filter
// read from raw would be a filter a client could widen. The query IS that
// reader's view, and its key is what readers of one perimeter share.
func (c *Changes) ReadQuery(_ json.RawMessage, opening *http.Request) (any, error) {
	p, err := perimeterOf(opening)
	if err != nil {
		return nil, err
	}
	return c.view(p.Named, p.Quiet), nil
}

// Key is the perimeter: one read per perimeter, however many screens watch.
func (c *Changes) Key(query any) string { return query.(*changesView).Key(nil) }

// WakeContext is the channel of one perimeter's read, which livewire asks for
// once per read and ends with ctx: every write wakes every perimeter (see
// changesView.WakeContext for why not only the ones it concerns).
func (c *Changes) WakeContext(ctx context.Context) <-chan struct{} { return c.wakes.wakeFor(ctx) }

// Wake completes livewire.Source; the registry asks WakeContext instead.
func (c *Changes) Wake() <-chan struct{} { return c.wakes.wake() }

// Read is the journal as the query's perimeter sees it.
func (c *Changes) Read(ctx context.Context, query any) (livewire.Window, error) {
	return query.(*changesView).Read(ctx, nil)
}

// For is one reader's view of the journal, and the partition is the trail's own
// (store.AuditTargets, admin.auditScope):
//
//   - named: the kinds whose writes are DESCRIBED - which object, what was done
//     to it, by whom - which is only ever the kinds the audit screen would show
//     this reader anyway,
//   - quiet: the kinds they administer but whose rows belong to an organisation,
//     so all they are told is that something of that kind moved,
//   - anything else: absent.
func (c *Changes) For(named, quiet []string) livewire.Source { return c.view(named, quiet) }

func (c *Changes) view(named, quiet []string) *changesView {
	v := &changesView{
		changes: c,
		named:   append([]string(nil), named...),
		quiet:   append([]string(nil), quiet...),
	}
	sort.Strings(v.named)
	sort.Strings(v.quiet)
	return v
}

// changesView is one perimeter's view, and the query of its readers: several
// readers of the same perimeter share one read, which is what Key is for.
type changesView struct {
	changes *Changes
	named   []string
	quiet   []string
}

// ReadQuery: a view is already one perimeter's, nothing a client writes moves it.
func (v *changesView) ReadQuery(_ json.RawMessage) (any, error) { return struct{}{}, nil }

// Key: one read per perimeter, however many screens are watching.
func (v *changesView) Key(_ any) string {
	return ChangesTopic + "|" + strings.Join(v.named, ",") + "|" + strings.Join(v.quiet, ",")
}

// WakeContext fires when anything was recorded, on a channel of this read's
// own. Coarser than it could be - a write to a kind this view does not publish
// still wakes its read - and deliberately so: the read that follows walks
// fifty entries, and a channel per kind would be nineteen channels to fan one
// write out to.
func (v *changesView) WakeContext(ctx context.Context) <-chan struct{} {
	return v.changes.wakes.wakeFor(ctx)
}

// Wake completes livewire.Source; the registry asks WakeContext instead.
func (v *changesView) Wake() <-chan struct{} { return v.changes.wakes.wake() }

// Read is the journal as it stands, newest first, filtered to this perimeter.
func (v *changesView) Read(_ context.Context, _ any) (livewire.Window, error) {
	v.changes.mu.RLock()
	defer v.changes.mu.RUnlock()
	rows := make([]livewire.Row, 0, len(v.changes.log))
	for _, ev := range v.changes.log {
		described, shows := v.shows(ev.Target)
		if !shows {
			continue
		}
		// The id IS the version, and that is not a shortcut: an event never
		// changes once recorded, so a line already on a screen is never sent
		// again - what crosses the socket on a write is one line. The id sorts
		// by time (store.NewEventID), so a client compares its own position
		// with a string comparison and needs no clock of its own.
		data := map[string]any{"kind": ev.Target, "at": ev.At}
		if described {
			data["action"] = ev.Action
			data["targetId"] = ev.TargetID
			data["targetName"] = ev.TargetName
			data["actor"] = ev.ActorName
			data["actorToken"] = ev.ActorToken
		}
		rows = append(rows, livewire.Row{ID: ev.ID, UpdatedAt: ev.ID, Data: data})
	}
	total := len(rows)
	return livewire.Window{Rows: rows, Total: &total}, nil
}

// shows answers whether this view publishes a kind, and whether it may name
// what happened.
//
// The kind that stands for all of them is published to EVERYONE, and quietly
// unless the reader administers it. That is not a hole in the partition, it is
// what the partition is for: importing or restoring a configuration replays the
// installation, so every screen is showing something that may no longer be
// true - including the screens of somebody who has no business reading which
// configuration was imported. What they are told is "read your list again",
// which names nothing.
func (v *changesView) shows(kind string) (described, shows bool) {
	if contains(v.named, kind) {
		return true, true
	}
	if contains(v.quiet, kind) {
		return false, true
	}
	return false, kind == store.AuditTargetAll
}

func contains(kinds []string, kind string) bool {
	for _, k := range kinds {
		if k == kind {
			return true
		}
	}
	return false
}
