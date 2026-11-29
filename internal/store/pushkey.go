package store

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
)

// SettingPushInstanceKey holds the gateway's instance key for the push relay
// (MOBILE-04): an ed25519 key that signs every call to the relay. Its public
// half IS the installation's identity there - nothing is registered, nothing
// is typed - so it is made once and shared by every node: two nodes with two
// keys would be two instances, each with half the throttle.
//
// A SECRET, on the same terms as SettingSimulationKey: never returned by an
// API, never logged, sealed under the master key. Only the public half
// leaves.
const SettingPushInstanceKey = "push_instance_key"

// pushInstanceKeyLock is the name the nodes agree on while one of them makes
// the key: without it two gateways starting together would make two.
const pushInstanceKeyLock = "push-instance-key"

// EnsurePushInstanceKey returns the instance key, making it the first time
// it is asked for.
func (s *Store) EnsurePushInstanceKey(ctx context.Context) (ed25519.PrivateKey, error) {
	if key, err := s.pushInstanceKey(ctx); err == nil {
		return key, nil
	} else if !errors.Is(err, ErrNoRows) {
		return nil, err
	}
	var key ed25519.PrivateKey
	err := s.WithLock(ctx, pushInstanceKeyLock, func(ctx context.Context) error {
		// Read again under the lock: whoever held it before us has just
		// written one, and taking theirs is the point of waiting.
		if existing, err := s.pushInstanceKey(ctx); err == nil {
			key = existing
			return nil
		} else if !errors.Is(err, ErrNoRows) {
			return err
		}
		seed := make([]byte, ed25519.SeedSize)
		if _, err := rand.Read(seed); err != nil {
			return fmt.Errorf("store: push instance key: %w", err)
		}
		if err := s.setSealed(ctx, SettingPushInstanceKey, base64.StdEncoding.EncodeToString(seed)); err != nil {
			return fmt.Errorf("store: push instance key: %w", err)
		}
		key = ed25519.NewKeyFromSeed(seed)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return key, nil
}

func (s *Store) pushInstanceKey(ctx context.Context) (ed25519.PrivateKey, error) {
	encoded, err := s.getSealed(ctx, SettingPushInstanceKey)
	if err != nil {
		return nil, err
	}
	seed, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(seed) != ed25519.SeedSize {
		// Unreadable is the same as absent: a new key is a new instance at
		// the relay, which asks nothing of anybody.
		return nil, ErrNoRows
	}
	return ed25519.NewKeyFromSeed(seed), nil
}
