package mail

import (
	"context"
	"net"
	"sync"
	"testing"
	"time"
)

// silentRelay accepts connections and never says a word: the relay that held
// the daily digest, called with a context that has no deadline, for as long as
// the operating system kept the socket.
func silentRelay(t *testing.T) (host string, port int) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var conns []net.Conn
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			conns = append(conns, c)
			mu.Unlock()
		}
	}()
	t.Cleanup(func() {
		_ = ln.Close()
		mu.Lock()
		defer mu.Unlock()
		for _, c := range conns {
			_ = c.Close()
		}
	})
	a := ln.Addr().(*net.TCPAddr)
	return a.IP.String(), a.Port
}

func TestASilentRelayDoesNotHoldTheCaller(t *testing.T) {
	was := sendTimeout
	sendTimeout = 300 * time.Millisecond
	t.Cleanup(func() { sendTimeout = was })

	host, port := silentRelay(t)
	for _, security := range []string{"none", "starttls", "tls"} {
		cfg := Config{Host: host, Port: port, Security: security, From: "a@example.com"}
		done := make(chan error, 1)
		go func() {
			done <- Send(context.Background(), cfg, Message{To: []string{"b@example.com"}, Subject: "s", Text: "t"})
		}()
		select {
		case err := <-done:
			if err == nil {
				t.Fatalf("%s: a relay that never answered accepted the message", security)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: Send was still waiting on a silent relay after 5 s", security)
		}
	}

	// And the implicit-TLS dial gives up when the caller does.
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	sendTimeout = time.Hour
	start := time.Now()
	err := Send(ctx, Config{Host: host, Port: port, Security: "tls", From: "a@example.com"},
		Message{To: []string{"b@example.com"}, Subject: "s", Text: "t"})
	if err == nil || time.Since(start) > 5*time.Second {
		t.Fatalf("the TLS dial ignored the caller's deadline: %v after %v", err, time.Since(start))
	}
}
