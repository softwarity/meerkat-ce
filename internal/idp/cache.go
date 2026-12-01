package idp

import (
	"crypto/sha256"
	"encoding/json"
	"sync"

	"github.com/softwarity/meerkat/internal/store"
)

// Cached is New, keeping the driver of each provider while its resolved
// configuration stays the same.
//
// A driver keeps what it learned from its authority - an OpenID provider's
// discovery document and signing keys, each with its own refresh window - and
// a driver built afresh for every request kept nothing: each sign-in fetched
// both again, which made every sign-in as slow as the authority's two
// slowest answers and handed it a request count to throttle.
//
// The key is a fingerprint of the provider AS RESOLVED (vault references
// expanded): any change - a field edited, a secret rotated in the vault, the
// provider turned off and on - is another fingerprint, and a fresh driver.
func Cached(p store.AuthProvider) (Driver, error) {
	fp, ok := fingerprint(p)
	if !ok {
		return New(p)
	}
	driverCache.mu.Lock()
	if e, hit := driverCache.byID[p.ID]; hit && e.fp == fp {
		driverCache.mu.Unlock()
		return e.d, nil
	}
	driverCache.mu.Unlock()
	d, err := New(p)
	if err != nil {
		return nil, err
	}
	driverCache.mu.Lock()
	defer driverCache.mu.Unlock()
	driverCache.byID[p.ID] = cachedDriver{fp: fp, d: d}
	return d, nil
}

type cachedDriver struct {
	fp [sha256.Size]byte
	d  Driver
}

// driverCache holds one driver per provider id: the latest configuration
// replaces the one before, so it never holds more than there are providers.
var driverCache = struct {
	mu   sync.Mutex
	byID map[string]cachedDriver
}{byID: map[string]cachedDriver{}}

func fingerprint(p store.AuthProvider) ([sha256.Size]byte, bool) {
	raw, err := json.Marshal(p)
	if err != nil {
		return [sha256.Size]byte{}, false
	}
	return sha256.Sum256(raw), true
}
