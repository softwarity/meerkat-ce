package devtunnel

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/softwarity/meerkat/internal/edition"
	"github.com/softwarity/meerkat/internal/events"
	"github.com/softwarity/meerkat/internal/store"
	"github.com/softwarity/meerkat/internal/store/dbtest"
)

// What is served reaches every open page, developer or not: an override
// changes what the application in front of a visitor IS.
func TestServingANameReachesEveryPage(t *testing.T) {
	hub := events.NewHub()
	anyone, err := hub.Subscribe(events.TopicAll)
	if err != nil {
		t.Fatal(err)
	}
	reg := NewRegistry(hub)

	since := time.Unix(1700000000, 0).UTC()
	reg.Set(Served{Name: "checkout", Who: "alice", Ports: []string{"8080"}, Since: since})

	var msg events.Message
	if err := json.Unmarshal(<-anyone.Events(), &msg); err != nil {
		t.Fatal(err)
	}
	if msg.Type != EventServed {
		t.Fatalf("type = %q", msg.Type)
	}
	// The attribution is the point of the Enterprise edition: "by Alice", not
	// "by somebody".
	if raw, _ := json.Marshal(msg.Data); !strings.Contains(string(raw), `"who":"alice"`) {
		t.Fatalf("the event does not name who is serving: %s", raw)
	}

	if list := reg.List(); len(list) != 1 || list[0].Name != "checkout" || list[0].Who != "alice" {
		t.Fatalf("registry = %+v", list)
	}

	reg.Drop("checkout")
	if err := json.Unmarshal(<-anyone.Events(), &msg); err != nil {
		t.Fatal(err)
	}
	if msg.Type != EventUnserved {
		t.Fatalf("type = %q", msg.Type)
	}
	if list := reg.List(); len(list) != 0 {
		t.Fatalf("a dropped name is still listed: %+v", list)
	}

	// Dropping what was never served says nothing: the agent sweeps its leases
	// at startup, and a sweep that announced every name it did not find would
	// be noise on every restart.
	reg.Drop("checkout")
	if len(anyone.Events()) != 0 {
		t.Fatal("dropping an unknown name published an event")
	}
}

// The list a page reads at load is ordered, so an unchanged state looks
// unchanged between two reads.
func TestTheServedListIsOrdered(t *testing.T) {
	reg := NewRegistry(events.NewHub())
	for _, n := range []string{"zeta", "alpha", "mid"} {
		reg.Set(Served{Name: n})
	}
	got := reg.List()
	if len(got) != 3 || got[0].Name != "alpha" || got[1].Name != "mid" || got[2].Name != "zeta" {
		t.Fatalf("list = %+v", got)
	}
}

// No agent linked in: the community image says which edition runs one and
// what to use instead, rather than failing silently or pretending.
func TestWithoutAnAgentTheTunnelExplainsItself(t *testing.T) {
	if Linked() {
		t.Skip("an agent is linked into this test binary")
	}
	err := Run(context.Background(), Deps{})
	if err == nil {
		t.Fatal("Run started something with no agent linked in")
	}
	if !edition.Enterprise && !strings.Contains(err.Error(), "Enterprise edition") {
		t.Fatalf("the community image does not name the edition: %v", err)
	}
	// And nothing is supervised: no goroutine, no port, no log line.
	Supervise(context.Background(), Deps{})
}

// Empty address, no tunnel: the outright off switch, for a cluster that wants
// the gateway without the tunnel. Distinct from the usual case, where a port
// IS named and the tunnel decides for itself whether it can do the job.
func TestAnEmptyAddressTurnsTheTunnelOff(t *testing.T) {
	st, err := store.OpenAt(t.TempDir(), dbtest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	// Returns at once rather than looping: the address is a startup decision,
	// so there is nothing to wait for. A timeout here would mean it started
	// supervising something that can never run.
	done := make(chan struct{})
	go func() { defer close(done); Supervise(context.Background(), Deps{Store: st}) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Supervise is watching a tunnel that has no port to open")
	}
}

// The control path, with a stub agent: the tunnel runs when it reports itself
// available, and stays shut - without announcing anything - when it does not.
// The refusal is the case a workstation lives in, so it is the one worth
// pinning: no port, no goroutine, and no "listening" line in front of it.
func TestTheTunnelIsAskedBeforeItIsAnnounced(t *testing.T) {
	saved, savedPoll := hooks, pollEvery
	pollEvery = 50 * time.Millisecond
	t.Cleanup(func() { hooks, pollEvery = saved, savedPoll })

	st, err := store.OpenAt(t.TempDir(), dbtest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	// Its own switch, which ships off: the tunnel runs only when developer
	// mode AND this say so.
	if err := st.SetSetting(context.Background(), store.SettingPlug, store.PlugSetting{Enabled: true}); err != nil {
		t.Fatal(err)
	}

	var ran atomic.Bool
	refuse := errors.New("no orchestrator here: " + ErrNoResources.Error())
	var available atomic.Pointer[error]
	available.Store(&refuse)
	Register(Hooks{
		Available: func() error { return *available.Load() },
		Run: func(ctx context.Context, _ Deps) error {
			ran.Store(true)
			<-ctx.Done()
			return nil
		},
	})

	ctx, stop := context.WithCancel(context.Background())
	supervised := make(chan struct{})
	go func() {
		defer close(supervised)
		Supervise(ctx, Deps{Store: st, Registry: NewRegistry(events.NewHub()), Addr: ":0"})
	}()
	// Registered LAST so it runs FIRST - cleanups are LIFO. Cancelling the
	// context only ASKS the supervisor to stop; it is still in its loop reading
	// pollEvery and hooks for a moment afterwards, and the cleanup above puts
	// those back. Waiting for the goroutine to be gone is what makes the two
	// ordered rather than racing, which the detector catches on a loaded runner
	// and nowhere else.
	t.Cleanup(func() {
		stop()
		<-supervised
	})

	time.Sleep(3 * pollEvery)
	if ran.Load() {
		t.Fatal("the tunnel ran although it reported itself unavailable")
	}

	// It becomes available. The supervisor picks it up on a later tick, but
	// not the very next one: each refusal doubles the wait, which is the point
	// of the backoff - a machine that has been refusing for hours is not
	// probed every ten seconds forever.
	var ok error
	available.Store(&ok)
	deadline := time.Now().Add(100 * pollEvery)
	for time.Now().Before(deadline) && !ran.Load() {
		time.Sleep(200 * time.Millisecond)
	}
	if !ran.Load() {
		t.Fatal("the tunnel never started once it could")
	}
}

// The tunnel's own switch ships off, and off it keeps the port closed however
// available the orchestrator is - with the reason on the status the console
// shows, so a switch that is off is not mistaken for a broken tunnel.
func TestTheTunnelWaitsForItsOwnSwitch(t *testing.T) {
	saved, savedPoll := hooks, pollEvery
	pollEvery = 20 * time.Millisecond
	t.Cleanup(func() { hooks, pollEvery = saved, savedPoll })

	st, err := store.OpenAt(t.TempDir(), dbtest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	var ran atomic.Bool
	Register(Hooks{
		Available: func() error { return nil },
		Run: func(ctx context.Context, _ Deps) error {
			ran.Store(true)
			<-ctx.Done()
			return nil
		},
	})
	ctx, stop := context.WithCancel(context.Background())
	supervised := make(chan struct{})
	go func() {
		defer close(supervised)
		Supervise(ctx, Deps{Store: st, Registry: NewRegistry(events.NewHub()), Addr: ":22222"})
	}()
	t.Cleanup(func() {
		stop()
		<-supervised
	})

	time.Sleep(5 * pollEvery)
	if ran.Load() {
		t.Fatal("the tunnel ran with its own switch off")
	}
	if s := CurrentStatus(); s.State != StateOff || !strings.Contains(s.Why, "Infra, Plug") {
		t.Errorf("the status does not say which switch is off: %+v", s)
	}

	// On, and woken: no waiting for the next tick.
	if err := st.SetSetting(ctx, store.SettingPlug, store.PlugSetting{Enabled: true}); err != nil {
		t.Fatal(err)
	}
	Wake()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && !ran.Load() {
		time.Sleep(10 * time.Millisecond)
	}
	if !ran.Load() {
		t.Fatal("the tunnel did not start once switched on")
	}
	if s := CurrentStatus(); s.State != StateRunning || s.Port != "22222" {
		t.Errorf("status %+v, want running on 22222", s)
	}
}

// A plugged name has to be SAID on every node, not just the one holding the
// tunnel. The traffic already crosses - plug's signpost is a service on the
// overlay - so a developer reaching another gateway got a colleague's
// work-in-progress with nothing on the page saying so, which is the one thing
// the strip exists to prevent.
func TestANameIsSaidOnEveryNode(t *testing.T) {
	hub := events.NewHub()
	r := NewRegistry(hub)
	at := time.Now()
	r.now = func() time.Time { return at }

	// What node B says it serves reaches node A's pages.
	r.Report("node-b", []Served{{Name: "checkout", Who: "alice"}}, at)
	got := r.List()
	if len(got) != 1 || got[0].Name != "checkout" || got[0].Who != "alice" {
		t.Fatalf("a remote name did not reach this node: %+v", got)
	}

	// Its own and the others', merged and sorted.
	r.Set(Served{Name: "billing", Who: "bob"})
	names := []string{}
	for _, s := range r.List() {
		names = append(names, s.Name)
	}
	if len(names) != 2 || names[0] != "billing" || names[1] != "checkout" {
		t.Fatalf("the two nodes were not merged: %v", names)
	}

	// A node that stops talking stops being believed - and its own answer is
	// untouched, which is what keeps one gateway and five on the same path.
	at = at.Add(DefaultStaleAfter + time.Second)
	got = r.List()
	if len(got) != 1 || got[0].Name != "billing" {
		t.Fatalf("a silent node kept its names: %+v", got)
	}
	r.Forget()
	if len(r.remote) != 0 {
		t.Errorf("the silent node kept its place in the map: %v", r.remote)
	}
}

// Every change travels at once. Waiting for the timer would leave a name on
// four intervals' worth of screens after it went back to the cluster.
func TestTheClusterHearsEveryChangeAtOnce(t *testing.T) {
	r := NewRegistry(events.NewHub())
	var told [][]Served
	r.Relay(func(names []Served) { told = append(told, names) })

	r.Set(Served{Name: "checkout"})
	r.Drop("checkout")
	r.Drop("checkout") // already gone: nothing to say

	if len(told) != 2 {
		t.Fatalf("told the cluster %d times, want one per real change", len(told))
	}
	if len(told[0]) != 1 || told[0][0].Name != "checkout" {
		t.Errorf("the first message did not carry the name: %+v", told[0])
	}
	if len(told[1]) != 0 {
		t.Errorf("the emptied list was not sent as empty: %+v", told[1])
	}
}

// The address the commands carry: what the operator recorded wins, since
// what sits in front of the runtime is theirs to know; with nothing recorded
// and no runtime to ask, the defaults.
func TestTheRecordedPlugAddressWins(t *testing.T) {
	host, port, seen := Address(context.Background(), store.PlugSetting{Host: "dev.example.com", Port: 30222})
	if host != "dev.example.com" || port != 30222 {
		t.Fatalf("recorded: %s:%d (runtime said %+v)", host, port, seen)
	}
	host, port, _ = Address(context.Background(), store.PlugSetting{})
	if host != store.DefaultPlugHost || port != store.DefaultPlugPort {
		t.Fatalf("nothing recorded, no runtime: %s:%d", host, port)
	}
}

// The gateway's target check hears when the served names change, and only
// then: another node repeating its list every few seconds is not news.
func TestTheServedNamesTellWhenTheyChange(t *testing.T) {
	reg := NewRegistry(events.NewHub())
	var told atomic.Int32
	reg.OnChange(func() { told.Add(1) })
	reg.Set(Served{Name: "checkout", Who: "ada"})
	if told.Load() != 1 {
		t.Fatalf("serving a name told %d times", told.Load())
	}
	reg.Drop("checkout")
	reg.Drop("checkout") // already gone: nothing to say
	if told.Load() != 2 {
		t.Fatalf("dropping a name told %d times", told.Load())
	}
	now := time.Now()
	reg.Report("node-b", []Served{{Name: "orders", Who: "bob"}}, now)
	reg.Report("node-b", []Served{{Name: "orders", Who: "bob"}}, now.Add(5*time.Second))
	if told.Load() != 3 {
		t.Fatalf("a repeated report was told: %d", told.Load())
	}
	reg.Report("node-b", nil, now.Add(10*time.Second))
	if told.Load() != 4 {
		t.Fatalf("a node that stopped serving was not told: %d", told.Load())
	}
}
