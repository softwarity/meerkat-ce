package gateway

import (
	"context"
	"sync"
	"testing"
)

// Two reloads at once (a write on this node and a bus signal from another)
// raced on the fields a reload writes outside the routes lock: run with -race,
// this test failed before Reload was serialised.
func TestConcurrentReloadsAreSerialised(t *testing.T) {
	rt, _, _ := maintainable(t)
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- rt.Reload(context.Background())
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("Reload: %v", err)
		}
	}
	if !rt.Ready() {
		t.Fatal("the router is not ready after its reloads")
	}
}
