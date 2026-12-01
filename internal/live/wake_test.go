package live

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	livewire "github.com/softwarity/livewire/go"
	"github.com/softwarity/meerkat/internal/store"
)

// screen is one console screen on the live channel: a socket opened with a
// perimeter, through ServeFor as the control plane opens it.
type screen struct {
	t    *testing.T
	conn *websocket.Conn
}

// channelOf serves the live channel, the perimeter of each socket named by its
// ?as= parameter.
func channelOf(t *testing.T, s *Server, perimeters map[string]Perimeter) func(as string) *screen {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.ServeFor(perimeters[r.URL.Query().Get("as")], w, r)
	}))
	t.Cleanup(srv.Close)
	return func(as string) *screen {
		conn, _, err := websocket.Dial(context.Background(), "ws"+strings.TrimPrefix(srv.URL, "http")+"/?as="+as, nil)
		if err != nil {
			t.Fatalf("dial as %s: %v", as, err)
		}
		t.Cleanup(func() { _ = conn.CloseNow() })
		return &screen{t: t, conn: conn}
	}
}

func (s *screen) subscribe(topic string, query any) {
	s.t.Helper()
	data, _ := json.Marshal(map[string]any{"id": "a", "topic": topic, "query": query})
	frame, _ := json.Marshal(livewire.Envelope{Event: livewire.SubscribeEvent, Data: data})
	if err := s.conn.Write(context.Background(), websocket.MessageText, frame); err != nil {
		s.t.Fatalf("subscribe: %v", err)
	}
}

// update is the next frame of the subscription, or a failed test: a screen
// that was not woken hears nothing.
func (s *screen) update() string {
	s.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, raw, err := s.conn.Read(ctx)
	if err != nil {
		s.t.Fatalf("no update reached this screen: %v", err)
	}
	var envelope struct {
		Data struct {
			Type string `json:"type"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		s.t.Fatalf("unreadable frame %q: %v", raw, err)
	}
	return envelope.Data.Type
}

// awaitWakes waits until the source holds this many wake channels: a read that
// stopped lets go of its own when its context ends, a moment after the socket.
func awaitWakes(t *testing.T, f *fanout, want int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if f.size() == want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("the source holds %d wake channels, want %d", f.size(), want)
}

// The finding this guards: root and a tenant administrator both have the
// console open, a route is saved, and only one of the two screens moved. Two
// perimeters are two reads of the journal, and N writes must reach both: 2N
// updates. Through the real channel - New, ServeFor, a socket - because the
// wake is chosen by the library, per read.
func TestEveryPerimeterHearsEveryWrite(t *testing.T) {
	changes := NewChanges()
	open := channelOf(t, New(changes, nil), map[string]Perimeter{
		"root":   {Named: []string{"route", "user"}},
		"tenant": {Named: []string{"user"}, Quiet: []string{"route"}},
	})
	root, tenant := open("root"), open("tenant")
	for _, s := range []*screen{root, tenant} {
		s.subscribe(ChangesTopic, map[string]any{})
		if got := s.update(); got != "snapshot" {
			t.Fatalf("first frame is a %q, want the snapshot", got)
		}
	}

	const writes = 3
	delivered := 0
	for i := range writes {
		changes.Record(store.AuditEvent{ID: store.NewEventID(), At: int64(i + 1), Target: "route", TargetID: "r" + strconv.Itoa(i), Action: "update"})
		for _, s := range []*screen{root, tenant} {
			if got := s.update(); got != "patch" {
				t.Fatalf("write %d reached a screen as a %q, want a patch", i+1, got)
			}
			delivered++
		}
	}
	if delivered != 2*writes {
		t.Fatalf("%d writes, %d updates, want %d", writes, delivered, 2*writes)
	}

	_ = root.conn.Close(websocket.StatusNormalClosure, "")
	awaitWakes(t, &changes.wakes, 1)
	_ = tenant.conn.Close(websocket.StatusNormalClosure, "")
	awaitWakes(t, &changes.wakes, 0)
}

// moving is the scheduled calls with a list that changes on demand, so a test
// sees every wake as an update; the wake path is the real one.
type moving struct {
	*Schedules
	version atomic.Int64
}

func (m *moving) Read(context.Context, any) (livewire.Window, error) {
	v := strconv.FormatInt(m.version.Load(), 10)
	total := 1
	return livewire.Window{Rows: []livewire.Row{{ID: "s1", UpdatedAt: v}}, Total: &total}, nil
}

// Same for the scheduler screen: one ticker for every filter, and each filter
// is a read of its own. N ticks, two filters: 2N updates, through the gate that
// keeps the topic to the application plane.
func TestEveryFilterHearsEveryTick(t *testing.T) {
	schedules := NewSchedules(nil)
	// The ticker is the test's: it ticks by hand, below.
	schedules.every = time.Hour
	source := &moving{Schedules: schedules}
	open := channelOf(t, New(NewChanges(), map[string]Topic{
		SchedulesTopic: {Source: source, May: func(p Perimeter) bool { return p.Schedules }},
	}), map[string]Perimeter{"app": {Schedules: true}})
	one, two := open("app"), open("app")
	one.subscribe(SchedulesTopic, map[string]any{"tenant": "t1"})
	two.subscribe(SchedulesTopic, map[string]any{"tenant": "t2"})
	for _, s := range []*screen{one, two} {
		if got := s.update(); got != "snapshot" {
			t.Fatalf("first frame is a %q, want the snapshot", got)
		}
	}

	const ticks = 3
	delivered := 0
	for i := range ticks {
		source.version.Add(1)
		schedules.wakes.signal()
		for _, s := range []*screen{one, two} {
			if got := s.update(); got != "patch" {
				t.Fatalf("tick %d reached a screen as a %q, want a patch", i+1, got)
			}
			delivered++
		}
	}
	if delivered != 2*ticks {
		t.Fatalf("%d ticks, %d updates, want %d", ticks, delivered, 2*ticks)
	}

	_ = one.conn.Close(websocket.StatusNormalClosure, "")
	_ = two.conn.Close(websocket.StatusNormalClosure, "")
	awaitWakes(t, &schedules.wakes, 0)
}

// A gated source with nothing per read is woken through its Wake, as before.
func TestTheGateKeepsAPlainSourcesWake(t *testing.T) {
	counter := NewCounter("guarded")
	g := gated{Source: counter, topic: "guarded", may: func(Perimeter) bool { return true }}
	if g.WakeContext(context.Background()) != counter.Wake() {
		t.Fatal("the gate handed a plain source's read another channel than its Wake")
	}
}
