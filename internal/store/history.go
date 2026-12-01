package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// LoginEvent is one COMPLETED sign-in (password, password+code, or passkey):
// the profile's sign-in history lists them. browser_hash identifies the
// browser that signed in (the hash of its durable MEERKAT_BROWSER token) so
// the history can badge "this browser"; country is best-effort, captured from
// a fronting CDN/LB geo header when one exists (the gateway is offline-first
// and never calls a GeoIP service itself).
//
// TenantID is the tenant the session entered: written on the sign-in once it
// is resolved, and on a line of its own (method LoginMethodTenant) each time
// the person switches. A tenant's administrators read only its lines.
type LoginEvent struct {
	ID     string `json:"id"`
	Method string `json:"method"` // password | totp | passkey | tenant ...
	Label  string `json:"label"`  // "Chrome - macOS"
	IP     string `json:"ip"`
	// Peer is the proxy the address above was believed from, when it is not
	// the address itself: "203.0.113.5 via 10.42.0.15".
	Peer        string `json:"peer,omitempty"`
	Country     string `json:"country"` // ISO 3166-1 alpha-2, "" when unknown
	BrowserHash string `json:"-"`
	At          int64  `json:"at"`
	TenantID    string `json:"tenantId,omitempty"`
}

// LoginMethodTenant is the method of a line that records a tenant switch
// rather than a sign-in.
const LoginMethodTenant = "tenant"

// loginHistoryKeep bounds the history per user: adding an event prunes beyond
// this depth, so the table never grows with login traffic.
const loginHistoryKeep = 50

// AddLoginEvent records a completed sign-in and prunes the user's history to
// the retention depth.
func (s *Store) AddLoginEvent(ctx context.Context, e LoginEvent, userID string) error {
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO login_events (id, user_id, method, label, ip, peer, country, browser_hash, at, tenant_id)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		e.ID, userID, e.Method, e.Label, e.IP, e.Peer, e.Country, e.BrowserHash, e.At, e.TenantID); err != nil {
		return fmt.Errorf("store: add login event for %q: %w", userID, err)
	}
	if _, err := s.db.ExecContext(ctx,
		`DELETE FROM login_events WHERE user_id = ? AND id NOT IN (
		   SELECT id FROM login_events WHERE user_id = ? ORDER BY at DESC, id DESC LIMIT ?)`,
		userID, userID, loginHistoryKeep); err != nil {
		return fmt.Errorf("store: prune login events for %q: %w", userID, err)
	}
	return nil
}

// StampLoginTenant writes tenantID on the user's latest sign-in when it names
// no tenant yet: the tenant is resolved after the sign-in was recorded (the
// chooser, or a step answered first). It answers whether that latest line now
// carries the tenant - false when there is none, or when it already names
// another, and the caller records a line of its own.
func (s *Store) StampLoginTenant(ctx context.Context, userID, tenantID string) (bool, error) {
	var id, current string
	err := s.db.QueryRowContext(ctx,
		`SELECT id, tenant_id FROM login_events WHERE user_id = ? ORDER BY at DESC, id DESC LIMIT 1`,
		userID).Scan(&id, &current)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, fmt.Errorf("store: latest login event of %q: %w", userID, err)
	}
	switch current {
	case tenantID:
		return true, nil
	case "":
		if _, err := s.db.ExecContext(ctx,
			`UPDATE login_events SET tenant_id = ? WHERE id = ? AND tenant_id = ''`, tenantID, id); err != nil {
			return false, fmt.Errorf("store: stamp tenant on login event of %q: %w", userID, err)
		}
		return true, nil
	default:
		return false, nil
	}
}

// ListLoginEvents returns the user's whole sign-in history, newest first,
// every tenant and none.
func (s *Store) ListLoginEvents(ctx context.Context, userID string) ([]LoginEvent, error) {
	return s.listLoginEvents(ctx, `WHERE user_id = ?`, userID)
}

// ListTenantLoginEvents returns the user's history in one tenant only: the
// sign-ins that entered it and the switches into it. A line that names no
// tenant, or another, is not this tenant's administrators' to read.
func (s *Store) ListTenantLoginEvents(ctx context.Context, userID, tenantID string) ([]LoginEvent, error) {
	return s.listLoginEvents(ctx, `WHERE user_id = ? AND tenant_id = ?`, userID, tenantID)
}

func (s *Store) listLoginEvents(ctx context.Context, where string, args ...any) ([]LoginEvent, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, method, label, ip, peer, country, browser_hash, at, tenant_id FROM login_events `+
			where+` ORDER BY at DESC, id DESC`, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list login events for %q: %w", args[0], err)
	}
	defer func() { _ = rows.Close() }()
	var out []LoginEvent
	for rows.Next() {
		var e LoginEvent
		if err := rows.Scan(&e.ID, &e.Method, &e.Label, &e.IP, &e.Peer, &e.Country, &e.BrowserHash, &e.At, &e.TenantID); err != nil {
			return nil, fmt.Errorf("store: scan login event: %w", err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
