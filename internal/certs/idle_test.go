package certs

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"testing"
)

// Every door the gateway opens closes a kept-alive connection gone quiet: a
// client opening connections and saying nothing used to hold a descriptor
// each, for ever.
func TestEveryDoorHasAnIdleTimeout(t *testing.T) {
	if s := NewServer(nil); s.IdleTimeout != IdleTimeout || s.ReadHeaderTimeout == 0 {
		t.Fatalf("NewServer: idle %v, header %v", s.IdleTimeout, s.ReadHeaderTimeout)
	}
	if s := NewServer(nil); s.ReadTimeout != 0 {
		t.Fatalf("NewServer must not bound the body read (a decision, not a default): %v", s.ReadTimeout)
	}

	p := NewPlain("test", "127.0.0.1:0", http.NotFoundHandler())
	t.Cleanup(func() { _ = p.Shutdown(context.Background()) })
	if err := p.Open(false); err != nil {
		t.Fatal(err)
	}
	p.mu.Lock()
	idle := p.srv.IdleTimeout
	p.mu.Unlock()
	if idle != IdleTimeout {
		t.Errorf("plain door: IdleTimeout %v, want %v", idle, IdleTimeout)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	l := NewListener("test", addr, http.NotFoundHandler(), &tls.Config{})
	t.Cleanup(func() { _ = l.Stop(context.Background()) })
	if err := l.Start(); err != nil {
		t.Fatal(err)
	}
	l.mu.Lock()
	idle = l.srv.IdleTimeout
	l.mu.Unlock()
	if idle != IdleTimeout {
		t.Errorf("TLS door: IdleTimeout %v, want %v", idle, IdleTimeout)
	}
}
