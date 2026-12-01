package store

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// The change bus, database side (STORE-03).
//
// The problem it answers: a node that takes a write reloads what it caches -
// its routes, its certificates - and the other nodes do not, because nothing
// told them. They keep serving the previous plan until someone restarts them,
// which is the worst kind of bug: intermittent, dependent on which node the
// load balancer picked, and invisible on the node the operator is looking at.
//
// Two halves, deliberately:
//
//   - a TABLE (change_marks) holding one version per topic. This is the truth,
//     and it is what a node compares against. It works on both databases.
//   - a NOTIFY carrying the topic, which is only a HINT that the table moved.
//     PostgreSQL only, and lossy by nature: nobody is listening during a
//     restart, and a listening connection can die quietly. Losing one costs
//     latency, never correctness, because the table is still there.
//
// The embedded database has neither and needs neither: one process owns that
// file, so there is nobody to tell.

// The topics a node re-reads. Closed on purpose: a topic is something a node
// KEEPS IN MEMORY and would otherwise serve stale.
// Anything read from the database on every request needs no bus.
const (
	// TopicRouting is the compiled route plan: routes, their deposited specs,
	// the vault values their references expand to, the application locales.
	TopicRouting = "routing"
	// TopicCertificates is the material the HTTPS listeners hold open.
	TopicCertificates = "certificates"
	// TopicTelemetry is the exporters a node runs towards a collector
	// (OBS-04, OBS-06): the spans and the pushed counters.
	TopicTelemetry = "telemetry"
	// TopicLicense is the license a node honours: pasted on one node, it takes
	// the evaluation notice off the pages of all of them.
	TopicLicense = "license"
)

// The signals, which are the other kind of message on the same channel.
//
// A TOPIC says "something moved, read the table". A SIGNAL carries the thing
// itself - a token hash, a user id - and has NO table behind it. That is a
// deliberate weakening, and it is only allowed where losing a message costs
// exactly what is already accepted: the cache signals drop an entry from a five-second
// memory cache, so a lost one means the other node notices five seconds later,
// which is what happens on a single gateway anyway.
//
// What travels is the token HASH, never the token. It is the form already
// stored in the sessions table, so anyone who can read the notification could
// read the row.
const (
	// TopicSession drops one session from the caches, by token hash: the
	// tenant or the login step it carries has just changed on another node.
	TopicSession = "session"
	// TopicSessionUser drops every session of one user, by user id: a password
	// reset revoked them all. It drops the user's API tokens with them, since
	// the same writes (disabled, deleted, another validity window) end both.
	TopicSessionUser = "session-user"
	// TopicIdentity makes every identity a gateway remembers stale (the
	// router's identitycache.go): an account, an organisation, a membership,
	// a group or a role was written on another node. No argument - the epoch
	// it bumps is all-or-nothing on purpose.
	TopicIdentity = "identity"
	// TopicAPIToken drops one API token from the caches, by token ID - the id,
	// because the writes that change a token (revoke, toggle, renew, perimeter)
	// know which token they touched, not the hash a caller presents. "*"
	// drops them all: the gateway-wide token policy just changed.
	TopicAPIToken = "api-token"
	// TopicSchedules says the schedule list moved (SCHED-01): one was written,
	// paused, or brought forward. What it buys is latency and nothing else -
	// the table is what the next pass reads, so a lost notification costs one
	// tick and never a run.
	TopicSchedules = "schedules"
	// TopicEvent carries a live-channel message to the pages the OTHER nodes
	// hold open (internal/events). The argument is the hub topic, a space, and
	// the encoded message.
	TopicEvent = "event"
	// TopicNotification says that a notification arrived, was withdrawn or
	// changed state (NOTIF-05), so every node pushes it to the recipients
	// whose pages it holds. The argument is the kind ("new", "withdrawn",
	// "replaced", "ack", "group"), a
	// space and the notification's id: ONE message whatever the audience,
	// where an event per recipient would put five thousand on the bus for an
	// organisation of five thousand. The rows are the truth; each node reads
	// who to tell from them.
	TopicNotification = "notification"
	// TopicServed carries the names a node's developer tunnel is answering
	// for (DEV-11), so a page says "served from a developer's machine"
	// whichever gateway the load balancer handed it. The TRAFFIC already
	// crosses nodes on its own - plug plants a cluster-wide signpost that
	// relays to the task holding the session - so what was node-local was
	// only the telling, which is the worse half to lose: the developer's
	// code arrives either way, and on the wrong node nothing says so.
	//
	// The argument is one node's WHOLE list, encoded as JSON, the way the
	// metrics fleet reports totals: a receiver replaces that node's set, and
	// a node it stops hearing from expires. That is what makes a node that
	// starts late correct within one interval, with nothing to reconcile.
	TopicServed = "served"
	// TopicUpdates says the update check moved (CONSOLE-16), for the consoles
	// the OTHER nodes hold. No argument: the setting is the truth.
	TopicUpdates = "updates"
	// TopicPlugSessions carries the plug runs a node's agent holds a part of
	// (DEV-13), the same way: one node's whole list, as JSON, replaced on
	// receipt and expired by silence.
	TopicPlugSessions = "plug-sessions"
	// TopicPlugClose asks every node to end a run, or what a key holds: the
	// kind ("session" or "key"), the id or fingerprint, and the reason the
	// developer reads, separated by single spaces.
	TopicPlugClose = "plug-close"
	// TopicChanged carries ONE administrative write to the consoles the other
	// nodes hold open (CONSOLE-13): the kind of object, the instance, and who
	// did it, so a screen anywhere reloads what it is showing. The argument is
	// the event encoded as JSON, without its field-level diff and with its names
	// clipped - the trail keeps the diff, and a theme's palette alone would pass
	// what a notification carries.
	//
	// A signal and not a topic, and the distinction is the one at the top of
	// this file: there is no table behind it to re-read, because what a screen
	// does next is call the API it already calls. Losing one leaves a screen
	// late until its next reason to read, never wrong - a late screen writing
	// over somebody is refused by the row's revision.
	TopicChanged = "changed"
	// TopicPresence says that the sessions moved on another node - somebody
	// signed in, out, chose an organisation, or the upkeep removed expired
	// ones - so the consoles that node does not hold re-read who is signed in
	// (CONSOLE-07). No argument: what a screen does next is call
	// GET /api/sessions, and a lost one leaves it late until the next move.
	TopicPresence = "presence"
	// TopicIssue says that an ACME request moved on another node - asked,
	// issued, refused (SSL-05) - so the TLS screens that node does not hold
	// read the pool again. No argument.
	TopicIssue = "issue"
	// TopicDoorTraffic carries which of the console's doors a node saw
	// called, and by whom (SSL-15): one node's whole list as JSON, repeated
	// while its traffic lasts, so the others pool it and let it expire.
	TopicDoorTraffic = "door-traffic"
	// TopicInstances carries a node's word about itself - host, version,
	// start, readiness - every few seconds (internal/instances): what the
	// Infrastructure screen draws and the license counts.
	TopicInstances = "instances"
	// TopicPause pauses or resumes every node (store/pause.go): "on" or "off".
	// A signal, never a row - a pause outlives no restart, by design.
	TopicPause = "pause"
	// TopicMetrics carries a node's own request counters to the others, so the
	// console's curves are the CLUSTER's and not whichever node the load
	// balancer happened to hand the screen (OBS-01). The argument is one
	// encoded message; see internal/metrics for the format, and for why what
	// travels is running totals rather than intervals.
	TopicMetrics = "metrics"
	// TopicLogLevel carries the gateway's log level to the other nodes
	// (OBS-03): the level, a space, and when it goes back (Unix seconds, 0
	// for never). Nothing is stored behind it - a level turned up by hand is
	// a moment, and a restart comes back at the manifest's - so a lost one
	// leaves a node at the level it had, which its own deadline still ends.
	TopicLogLevel = "log-level"
	// TopicMobileTest says the phone test address (MOBILE-08) moved: "moved"
	// when it opened, "close <address>" when it closed, for the node running
	// its tunnel to end it and for every node to forget the host it let
	// through. The setting is the truth; a lost one leaves a node a few
	// seconds late, until it reads the setting again.
	TopicMobileTest = "mobile-test"
)

// MaxSignalBytes is what a notification may carry. PostgreSQL refuses a
// payload over 8000 bytes, and refusing it here - with a name for what was too
// big - beats an error from the driver on a path nobody is watching.
const MaxSignalBytes = 7000

// changeChannel is the PostgreSQL channel every node listens on. One channel
// for every topic: the payload says which, and a node with nothing registered
// for it does nothing. Channels are per-database, not per-schema.
const changeChannel = "meerkat_changes"

// ErrNotClustered says there is nothing to listen to: the embedded database is
// owned by one process, so a change is already visible to everyone who can see
// it. Callers treat it as "stop, quietly", not as a failure.
var ErrNotClustered = errors.New("store: the embedded database has one process, and nothing to tell it")

// Clustered reports whether other nodes can be reading this database.
func (s *Store) Clustered() bool { return s.db.dialect == dialectPostgres }

// MarkChanged bumps a topic's version and returns it.
//
// Called after the write it describes, in the same request: the version that
// comes back is what the caller has already applied locally, which is how its
// own announcement does not make it reload a second time.
func (s *Store) MarkChanged(ctx context.Context, topic string) (int64, error) {
	var v int64
	err := s.db.queryRowWrite(ctx,
		`INSERT INTO change_marks (topic, version, at) VALUES (?, 1, ?)
		 ON CONFLICT (topic) DO UPDATE SET version = change_marks.version + 1, at = excluded.at
		 RETURNING version`, topic, time.Now().Unix()).Scan(&v)
	if err != nil {
		return 0, fmt.Errorf("store: mark %q changed: %w", topic, err)
	}
	return v, nil
}

// ChangeMarks reads every topic's current version.
//
// A topic that has never changed is absent rather than zero, which is the same
// thing to a reader comparing against what it last acted on.
func (s *Store) ChangeMarks(ctx context.Context) (map[string]int64, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT topic, version FROM change_marks`)
	if err != nil {
		return nil, fmt.Errorf("store: read change marks: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]int64{}
	for rows.Next() {
		var topic string
		var v int64
		if err := rows.Scan(&topic, &v); err != nil {
			return nil, err
		}
		out[topic] = v
	}
	return out, rows.Err()
}

// Signal sends a message carrying its own argument. See the signal constants
// above for when that is allowed instead of a topic.
func (s *Store) Signal(ctx context.Context, topic, arg string) error {
	if len(topic)+len(arg) > MaxSignalBytes {
		return fmt.Errorf("store: signal %q is %d bytes, over the %d a notification carries",
			topic, len(topic)+len(arg), MaxSignalBytes)
	}
	return s.Announce(ctx, topic+" "+arg)
}

// Announce tells the other nodes to look at a topic. Best effort by design:
// see the note at the top of this file.
func (s *Store) Announce(ctx context.Context, topic string) error {
	if !s.Clustered() {
		return nil
	}
	// pg_notify rather than the NOTIFY statement: the payload of a statement
	// cannot be a placeholder, and building it by concatenation is how a topic
	// name would one day carry a quote.
	if _, err := s.db.ExecContext(ctx, `SELECT pg_notify(?, ?)`, changeChannel, topic); err != nil {
		return fmt.Errorf("store: announce %q: %w", topic, err)
	}
	return nil
}

// Listen blocks, calling on for every announcement until ctx ends or the
// connection breaks - and returning the error either way, because a listener
// that dies silently is exactly the failure this whole file is about.
//
// on is called ONCE with an empty topic as soon as the connection is
// registered, and that call is not a formality: it is the moment from which
// nothing can be missed, so it is where the caller looks at what moved while
// it was not listening. Catching up BEFORE registering would leave a window -
// the width of one round trip - in which an announcement lands on nobody and
// waits for the slow timer.
//
// It holds one connection for its whole life. That is what LISTEN is: the
// notifications arrive on the session that registered, so it cannot be
// returned to the pool between two of them.
func (s *Store) Listen(ctx context.Context, on func(topic string)) error {
	if !s.Clustered() {
		return ErrNotClustered
	}
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("store: listen: %w", err)
	}
	defer func() { _ = conn.Close() }()
	// Waiting for a notification is the one thing that needs the driver's own
	// type, so it is the Enterprise half that does it - see external.go.
	if listenExternal == nil {
		return ErrNotClustered
	}
	return listenExternal(ctx, conn, changeChannel, on)
}
