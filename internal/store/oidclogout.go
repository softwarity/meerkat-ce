package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"time"
)

// Back-channel logout (OpenID Connect Back-Channel Logout 1.0).
//
// An application that signs people in through the gateway keeps a session of
// its own, and the gateway ending its session does not end that one: the
// application goes on with what it was told until its tokens expire. So the
// gateway tells it. Two tables hold what that takes:
//
//   - oidc_sessions is WHO to tell: one line per session of the gateway and
//     client it reached, written when a client is handed tokens and when a
//     route bound to a client forwards the person;
//   - oidc_logouts is WHAT is left to say: one line per logout token to send,
//     queued in the store where the session ends, so that no path that ends a
//     session can forget it, and sent by one node of the cluster.
//
// Only a client with an address to be told at is ever queued for.

// Why a logout token is sent. It is written in the audit line, never in the
// token: an application is told that the session ended, not why.
const (
	// OIDCLogoutSignOut: the person signed out, or the session was revoked.
	OIDCLogoutSignOut = "sign-out"
	// OIDCLogoutAccount: the account was disabled, removed, or all its
	// sessions were ended at once (a password reset).
	OIDCLogoutAccount = "account"
	// OIDCLogoutRights: the person's roles or groups changed.
	OIDCLogoutRights = "rights"
	// OIDCLogoutTenant: the session moved to another tenant, or its tenant
	// was removed.
	OIDCLogoutTenant = "tenant"
)

// OIDCLogoutAttempts is how many times a logout token is sent before the
// gateway gives up: the first, and two more.
const OIDCLogoutAttempts = 3

// OIDCSession is one application a session of the gateway reached.
type OIDCSession struct {
	SessionHash string
	ClientID    string
	UserID      string
	TenantID    string
	// Issuer is the "iss" of the tokens the application was given: a logout
	// token must come from the same one.
	Issuer string
	// Tenant is the tenant's name, as the tokens said it. Read by the store.
	Tenant string
	// Sub is the subject the application was given: the account's id, unless
	// the route fixes another.
	Sub string
}

// NoteOIDCSession records that a session reached a client. Written again, it
// only brings the line up to date: the tenant a session is under may change.
func (s *Store) NoteOIDCSession(ctx context.Context, o OIDCSession) error {
	if o.SessionHash == "" || o.ClientID == "" {
		return nil
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO oidc_sessions (session_hash, client_id, user_id, tenant_id, tenant, issuer, sub, seen_at)
		 VALUES (?, ?, ?, ?, COALESCE((SELECT name FROM tenants WHERE id = ?), ''), ?, ?, ?)
		 ON CONFLICT (session_hash, client_id) DO UPDATE SET
		   user_id = excluded.user_id, tenant_id = excluded.tenant_id, tenant = excluded.tenant,
		   issuer = excluded.issuer, sub = excluded.sub, seen_at = excluded.seen_at`,
		o.SessionHash, o.ClientID, o.UserID, o.TenantID, o.TenantID, o.Issuer, o.Sub, time.Now().Unix())
	if err != nil {
		return fmt.Errorf("store: note the session of oidc client %q: %w", o.ClientID, err)
	}
	return nil
}

// OIDCSessionsOf lists the clients a session reached, by client id.
func (s *Store) OIDCSessionsOf(ctx context.Context, sessionHash string) ([]OIDCSession, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT session_hash, client_id, user_id, tenant_id, tenant, issuer, sub FROM oidc_sessions
		 WHERE session_hash = ? ORDER BY client_id`, sessionHash)
	if err != nil {
		return nil, fmt.Errorf("store: the oidc clients of a session: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []OIDCSession{}
	for rows.Next() {
		var o OIDCSession
		if err := rows.Scan(&o.SessionHash, &o.ClientID, &o.UserID, &o.TenantID, &o.Tenant, &o.Issuer, &o.Sub); err != nil {
			return nil, fmt.Errorf("store: the oidc clients of a session: %w", err)
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// OnOIDCLogoutQueued registers what is told that a logout token is waiting, so
// it leaves now rather than at the next upkeep. Called on the path of whoever
// ended the session: it must not block.
func (s *Store) OnOIDCLogoutQueued(f func()) { s.oidcLogoutQueued.Store(&f) }

// queueOIDCLogouts queues a logout token for every client the sessions
// selected by where (over oidc_sessions) reached and that has an address to be
// told at. keep leaves the lines in place: the session goes on, under other
// rights or another tenant, and the application may be told again.
//
// It answers nothing. Ending a session is what the caller is doing, and it
// must not fail because an application could not be queued for: the failure
// is logged, and the application's tokens run out on their own.
func (s *Store) queueOIDCLogouts(ctx context.Context, reason string, keep bool, where string, args ...any) {
	// The caller's context may be a request about to end: what is queued
	// here outlives it.
	ctx = context.WithoutCancel(ctx)
	rows, err := s.db.QueryContext(ctx,
		`SELECT session_hash, client_id, user_id, tenant_id, tenant, issuer, sub FROM oidc_sessions
		 WHERE client_id IN (SELECT id FROM oidc_clients WHERE backchannel_logout_uri <> '') AND `+where, args...)
	if err != nil {
		slog.Warn("OIDC logout not queued", "reason", reason, "err", err)
		return
	}
	var found []OIDCSession
	for rows.Next() {
		var o OIDCSession
		if err := rows.Scan(&o.SessionHash, &o.ClientID, &o.UserID, &o.TenantID, &o.Tenant, &o.Issuer, &o.Sub); err != nil {
			_ = rows.Close()
			slog.Warn("OIDC logout not queued", "reason", reason, "err", err)
			return
		}
		found = append(found, o)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		slog.Warn("OIDC logout not queued", "reason", reason, "err", err)
		return
	}
	if !keep {
		if _, err := s.db.ExecContext(ctx, `DELETE FROM oidc_sessions WHERE `+where, args...); err != nil {
			slog.Warn("OIDC sessions not forgotten", "reason", reason, "err", err)
		}
	}
	if len(found) == 0 {
		return
	}
	now := time.Now().Unix()
	queued := 0
	for _, o := range found {
		sid := SessionID(o.SessionHash)
		// One token says it: a change that touches three groups of the same
		// person is one thing to tell the application.
		var waiting int
		if err := s.db.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM oidc_logouts WHERE client_id = ? AND sid = ? AND attempts = 0`,
			o.ClientID, sid).Scan(&waiting); err == nil && waiting > 0 {
			continue
		}
		id, err := randomHex(12)
		if err != nil {
			slog.Warn("OIDC logout not queued", "client", o.ClientID, "err", err)
			continue
		}
		if _, err := s.db.ExecContext(ctx,
			`INSERT INTO oidc_logouts (id, client_id, user_id, tenant_id, tenant, issuer, sub, sid, reason, attempts, next_at, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?)`,
			id, o.ClientID, o.UserID, o.TenantID, o.Tenant, o.Issuer, o.Sub, sid, reason, now, now); err != nil {
			slog.Warn("OIDC logout not queued", "client", o.ClientID, "err", err)
			continue
		}
		queued++
	}
	if queued == 0 {
		return
	}
	if f := s.oidcLogoutQueued.Load(); f != nil {
		(*f)()
	}
}

// QueueOIDCLogoutsForAll queues a logout token for every session an
// application was told about: the catalogue of roles changed, and what a role
// grants is no longer what the tokens said.
func (s *Store) QueueOIDCLogoutsForAll(ctx context.Context) {
	s.queueOIDCLogouts(ctx, OIDCLogoutRights, true, `1 = 1`)
}

// QueueOIDCLogoutsForUser queues a logout token for every session of an
// account, which goes on: what the account may do changed.
func (s *Store) QueueOIDCLogoutsForUser(ctx context.Context, userID string) {
	s.queueOIDCLogouts(ctx, OIDCLogoutRights, true, `user_id = ?`, userID)
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// OIDCLogout is one logout token waiting to be sent.
type OIDCLogout struct {
	ID       string
	ClientID string
	UserID   string
	TenantID string
	Tenant   string
	Issuer   string
	Sub      string
	// Sid names the session to the application: what its ID token carried.
	Sid       string
	Reason    string
	Attempts  int
	CreatedAt int64
}

// DueOIDCLogouts returns the logout tokens whose time has come, oldest first.
func (s *Store) DueOIDCLogouts(ctx context.Context, now int64, limit int) ([]OIDCLogout, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, client_id, user_id, tenant_id, tenant, issuer, sub, sid, reason, attempts, created_at FROM oidc_logouts
		 WHERE next_at <= ? ORDER BY created_at, id LIMIT ?`, now, limit)
	if err != nil {
		return nil, fmt.Errorf("store: the oidc logouts due: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []OIDCLogout{}
	for rows.Next() {
		var l OIDCLogout
		if err := rows.Scan(&l.ID, &l.ClientID, &l.UserID, &l.TenantID, &l.Tenant, &l.Issuer, &l.Sub, &l.Sid, &l.Reason,
			&l.Attempts, &l.CreatedAt); err != nil {
			return nil, fmt.Errorf("store: the oidc logouts due: %w", err)
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// SettleOIDCLogout closes an attempt. Sent, or given up on, the line goes;
// otherwise it waits until nextAt for the next one.
func (s *Store) SettleOIDCLogout(ctx context.Context, id string, done bool, nextAt int64) error {
	var err error
	if done {
		_, err = s.db.ExecContext(ctx, `DELETE FROM oidc_logouts WHERE id = ?`, id)
	} else {
		_, err = s.db.ExecContext(ctx,
			`UPDATE oidc_logouts SET attempts = attempts + 1, next_at = ? WHERE id = ?`, nextAt, id)
	}
	if err != nil {
		return fmt.Errorf("store: settle oidc logout %q: %w", id, err)
	}
	return nil
}

// purgeOIDCSessions forgets the applications of sessions that no longer exist
// (an expiry tells nobody: the application's refresh token stopped working
// with the session), and the logout tokens nobody sent for a day.
func (s *Store) purgeOIDCSessions(ctx context.Context, now int64) (int64, error) {
	var total int64
	for _, q := range []struct {
		query string
		args  []any
	}{
		{`DELETE FROM oidc_sessions WHERE session_hash NOT IN (SELECT token_hash FROM sessions)`, nil},
		{`DELETE FROM oidc_logouts WHERE created_at < ?`, []any{now - 24*3600}},
	} {
		res, err := s.db.ExecContext(ctx, q.query, q.args...)
		if err != nil {
			return total, fmt.Errorf("store: purge oidc sessions: %w", err)
		}
		n, _ := res.RowsAffected()
		total += n
	}
	return total, nil
}

// HastenOIDCLogout makes a waiting logout token due now.
func (s *Store) HastenOIDCLogout(ctx context.Context, id string) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE oidc_logouts SET next_at = 0 WHERE id = ?`, id); err != nil {
		return fmt.Errorf("store: hasten oidc logout %q: %w", id, err)
	}
	return nil
}

// SetOIDCDocumentReadAt backdates the reading of a connected client's
// document, so the periodic reading takes it at its next turn.
func (s *Store) SetOIDCDocumentReadAt(ctx context.Context, id string, at int64) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE oidc_clients SET document_read_at = ? WHERE id = ?`, at, id); err != nil {
		return fmt.Errorf("store: date the document of oidc client %q: %w", id, err)
	}
	return nil
}
