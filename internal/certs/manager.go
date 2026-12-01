package certs

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/acme"
	"golang.org/x/crypto/acme/autocert"
)

// Manager holds what is currently served and answers each handshake.
//
// It is the piece that makes Archway's stop-and-restart dance unnecessary:
// tls.Config.GetCertificate is a callback, so replacing a certificate is
// swapping a slice behind a lock. The listener never moves, no connection is
// dropped, and there is no window during which the gateway answers nothing.
type Manager struct {
	mu        sync.RWMutex
	materials []*Material
	fallback  *Material
	// acme maps each name an authority may be asked for on this door to the
	// client of that authority. Empty: no authority here.
	acme map[string]*autocert.Manager
	// serialise makes the ORDER one-at-a-time across the gateways sharing a
	// database (issue.go). Nil on a single node.
	serialise Serialiser

	// issued remembers, per host, when the certificate this process last
	// served expires - the fast path that keeps the lock off every handshake.
	// Its own lock, because it is written from handshakes rather than from the
	// wiring the mutex above guards.
	issued issuedAt
}

// New builds an empty manager: it serves nothing until Set is called, and says
// so rather than presenting a certificate nobody configured.
func New() *Manager { return &Manager{} }

// Set replaces the served material in one gesture.
//
// fallback is what answers a handshake that names no host: a client reaching
// the gateway by IP address sends no SNI, and so does anything older than
// 2010. Without one, those clients get an error naming what IS served, which
// is more useful than a random certificate they will reject anyway.
func (m *Manager) Set(materials []*Material, fallback *Material) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.materials = materials
	m.fallback = fallback
}

// SetACME installs the authorities of this door: which client is asked for
// which name. Nil or empty removes them.
func (m *Manager) SetACME(byHost map[string]*autocert.Manager) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.acme = byHost
}

// acmeHosts is the closed list of this door, sorted, for an error to name.
func (m *Manager) acmeHosts() []string {
	out := make([]string, 0, len(m.acme))
	for h := range m.acme {
		out = append(out, h)
	}
	slices.Sort(out)
	return out
}

// Serves reports whether anything at all can answer a handshake. Switching TLS
// on with nothing to present would turn a working port into one that refuses
// every visitor.
func (m *Manager) Serves() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	// An authority counts only with names to ask for on THIS door: armed for
	// the application alone, it must not open the console's door on nothing.
	return len(m.materials) > 0 || m.fallback != nil || len(m.acme) > 0
}

// Live reports whether anything that can be presented is CURRENTLY VALID.
//
// It is a different question from Serves, and the difference decides one
// thing: whether plaintext may be redirected to https. An expired certificate
// still completes a handshake - the server does not check its own expiry - and
// every client then refuses it. Redirecting to that would close the last door
// an operator has on the same port. An armed authority counts as live: it
// fetches on demand, so what it has not fetched yet is not a fault.
func (m *Manager) Live(now time.Time) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if len(m.acme) > 0 {
		return true
	}
	for _, mat := range m.materials {
		if live(mat, now) {
			return true
		}
	}
	return false
}

// Answers reports whether a handshake for host would get a certificate made
// for it: one placed here carries it, or the authority may be asked for it.
// The fallback does not count - it answers, and the browser refuses it.
func (m *Manager) Answers(host string) bool {
	m.mu.RLock()
	materials, byHost := m.materials, m.acme
	m.mu.RUnlock()
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if host == "" {
		return false
	}
	if pick(materials, host, time.Now()) != nil {
		return true
	}
	return byHost[host] != nil
}

// Serving is the certificate, with its key, a handshake for host is served
// with, and that is valid now: one placed here made for host, or the one an
// authority issued for it, read from its cache. nil when there is none.
// Nothing is ever ordered here, and the fallback does not count: it is not
// made for host. Something outside a handshake signs as that name with it
// (a configuration profile, MOBILE-03), in memory.
func (m *Manager) Serving(host string) *tls.Certificate {
	m.mu.RLock()
	materials, byHost := m.materials, m.acme
	m.mu.RUnlock()
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if host == "" {
		return nil
	}
	now := time.Now()
	if mat := pick(materials, host, now); mat != nil && live(mat, now) {
		return mat.TLS()
	}
	am := byHost[host]
	if am == nil || am.Cache == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// What autocert keeps for a name: its key, then the chain, in PEM.
	raw, err := am.Cache.Get(ctx, host)
	if err != nil {
		return nil
	}
	pair, err := tls.X509KeyPair(raw, raw)
	if err != nil {
		return nil
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil || leaf.VerifyHostname(host) != nil || now.Before(leaf.NotBefore) || !now.Before(leaf.NotAfter) {
		return nil
	}
	pair.Leaf = leaf
	return &pair
}

// GetCertificate is the TLS callback. The order it tries things in is the
// whole design, so it is worth reading top to bottom.
func (m *Manager) GetCertificate(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
	m.mu.RLock()
	materials, fallback, byHost := m.materials, m.fallback, m.acme
	serialise := m.serialise
	hosts := m.acmeHosts()
	m.mu.RUnlock()

	name := strings.ToLower(strings.TrimSuffix(hello.ServerName, "."))

	// FIRST, before anything else: a TLS-ALPN-01 challenge. The authority
	// connects asking for the very domain we already hold a certificate for,
	// and expects the challenge certificate rather than the real one. Answering
	// with the real one here is how a renewal silently stops working weeks
	// before the expiry nobody is watching. The name says which authority is
	// asking.
	if slices.Contains(hello.SupportedProtos, acme.ALPNProto) {
		if am := byHost[name]; am != nil {
			return am.GetCertificate(hello)
		}
	}

	if name != "" {
		if c := pick(materials, name, time.Now()); c != nil {
			return c.TLS(), nil
		}
		if am := byHost[name]; am != nil {
			// The one path that can ORDER a certificate, and therefore the
			// one that other gateways must not walk at the same time.
			return m.issue(hello, am, serialise, name)
		}
	}
	if fallback != nil {
		return fallback.TLS(), nil
	}
	// An error that names what failed and lists what is allowed - a handshake
	// failure is otherwise the most opaque event in an operator's day.
	return nil, fmt.Errorf("no certificate for %s: %s", named(name), served(materials, hosts))
}

// pick chooses among the certificates that can answer for name. A currently
// valid one always beats an expired one, and among valid ones the one that
// lasts longest wins: during the overlap of a renewal both are present, and
// serving the older one would be a countdown to an outage.
func pick(materials []*Material, name string, now time.Time) *Material {
	var best *Material
	for _, m := range materials {
		if m.Leaf().VerifyHostname(name) != nil {
			continue
		}
		if best == nil {
			best = m
			continue
		}
		bestLive := live(best, now)
		mLive := live(m, now)
		switch {
		case mLive && !bestLive:
			best = m
		case mLive == bestLive && m.Info.NotAfter > best.Info.NotAfter:
			best = m
		}
	}
	return best
}

func live(m *Material, now time.Time) bool {
	t := now.Unix()
	return m.Info.NotBefore <= t && t < m.Info.NotAfter
}

func named(name string) string {
	if name == "" {
		return "a client that sent no server name (it reached the gateway by IP address, or is very old)"
	}
	return fmt.Sprintf("%q", name)
}

func served(materials []*Material, acmeHosts []string) string {
	var all []string
	for _, m := range materials {
		all = append(all, m.Names()...)
	}
	slices.Sort(all)
	all = slices.Compact(all)
	switch {
	case len(all) == 0 && len(acmeHosts) == 0:
		return "no certificate is installed"
	case len(all) == 0:
		return "the only names an authority may be asked for are " + strings.Join(acmeHosts, ", ")
	case len(acmeHosts) == 0:
		return "the installed certificates serve " + strings.Join(all, ", ")
	}
	return "the installed certificates serve " + strings.Join(all, ", ") +
		", and an authority may be asked for " + strings.Join(acmeHosts, ", ")
}

// TLSConfig is the configuration a listener runs on.
//
// NextProtos carries h2 explicitly: HTTP/2 over TLS is what every browser
// prefers, it costs nothing here, and leaving the field to chance is how a
// gateway ends up serving HTTP/1.1 to everyone without anyone noticing. The
// ACME protocol is ALWAYS on the list, because the challenge arrives on this
// same listener: a door is opened with the configuration of its moment, and
// an authority configured after it opened could never see its TLS-ALPN-01
// challenge answered. Offering it costs nothing - GetCertificate answers a
// challenge only for a host an authority is configured for, and no browser
// asks for that protocol.
func (m *Manager) TLSConfig() *tls.Config {
	return &tls.Config{
		GetCertificate: m.GetCertificate,
		MinVersion:     tls.VersionTLS12,
		NextProtos:     []string{"h2", "http/1.1", acme.ALPNProto},
	}
}

// Covers reports whether a certificate carrying these names answers for host.
//
// It works from the NAMES a row already stores rather than re-parsing the
// certificate, so a screen can answer "is this host covered" for twenty rows
// without twenty DER decodings. The rule is the one x509 applies: an exact
// match, or a wildcard that stands for exactly one label - *.example.com
// covers app.example.com and not example.com, nor a.b.example.com.
func Covers(names []string, host string) bool {
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if host == "" {
		return false
	}
	for _, n := range names {
		n = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(n), "."))
		if n == host {
			return true
		}
		suffix, ok := strings.CutPrefix(n, "*.")
		if !ok {
			continue
		}
		rest, found := strings.CutSuffix(host, "."+suffix)
		if found && rest != "" && !strings.Contains(rest, ".") {
			return true
		}
	}
	return false
}
