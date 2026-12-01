package live

import (
	"context"
	"sync"

	livewire "github.com/softwarity/livewire/go"
)

// fanout wakes every read of a source whose readers do not all share one key.
//
// livewire runs one read per (topic, key), and each one waits on its wake
// channel. A send on a channel is received ONCE: a single channel shared by
// every read wakes one of them per change, and drains the next sends while it
// gathers its burst, so the other readers stay on what they had. Root and a
// tenant administrator both watching the changes journal, a route saved: one
// of the two screens moved. So each read is handed a channel of its own
// (livewire.WakerWithContext), a signal sends on all of them, and a channel is
// forgotten when the read that asked for it stops.
type fanout struct {
	mu    sync.Mutex
	wakes map[chan struct{}]struct{}

	once sync.Once
	// What Wake hands out: one channel for whoever asks without a context,
	// kept for the life of the source like the single channel it replaces.
	shared <-chan struct{}
}

// wakeFor is a channel for one read, forgotten when ctx ends.
func (f *fanout) wakeFor(ctx context.Context) <-chan struct{} {
	c := make(chan struct{}, 1)
	f.mu.Lock()
	if f.wakes == nil {
		f.wakes = map[chan struct{}]struct{}{}
	}
	f.wakes[c] = struct{}{}
	f.mu.Unlock()
	context.AfterFunc(ctx, func() {
		f.mu.Lock()
		delete(f.wakes, c)
		f.mu.Unlock()
	})
	return c
}

// wake is the channel for a caller that has no context to give. livewire
// asks WakeContext instead, so this is only the interface being complete.
func (f *fanout) wake() <-chan struct{} {
	f.once.Do(func() { f.shared = f.wakeFor(context.Background()) })
	return f.shared
}

// signal is a nudge, never a queue: a read that has not woken yet will read
// the state that includes this change anyway, so a full channel is left full.
func (f *fanout) signal() {
	f.mu.Lock()
	defer f.mu.Unlock()
	for c := range f.wakes {
		select {
		case c <- struct{}{}:
		default:
		}
	}
}

// size is how many channels are handed out: what a test reads to see a stopped
// read let go of its own.
func (f *fanout) size() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.wakes)
}

// The sources that are read under several keys, and the wrapper that carries
// one of them: a read that is not handed its own channel misses changes.
var (
	_ livewire.WakerWithContext = (*Changes)(nil)
	_ livewire.WakerWithContext = (*changesView)(nil)
	_ livewire.WakerWithContext = (*Schedules)(nil)
	_ livewire.WakerWithContext = gated{}
)
