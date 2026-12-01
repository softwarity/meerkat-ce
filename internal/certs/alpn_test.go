package certs

import (
	"slices"
	"testing"

	"golang.org/x/crypto/acme"
)

// A door is opened with the TLS configuration of its moment. The ACME protocol
// used to join the list only when an authority was already configured, so one
// configured after the door opened never had its TLS-ALPN-01 challenge
// answered. It is now always offered; GetCertificate is what decides.
func TestTheACMEProtocolIsAlwaysOffered(t *testing.T) {
	cfg := New().TLSConfig()
	for _, p := range []string{"h2", "http/1.1", acme.ALPNProto} {
		if !slices.Contains(cfg.NextProtos, p) {
			t.Errorf("NextProtos %v lacks %s", cfg.NextProtos, p)
		}
	}
	if cfg.NextProtos[0] != "h2" {
		t.Errorf("h2 must come first: %v", cfg.NextProtos)
	}
}
