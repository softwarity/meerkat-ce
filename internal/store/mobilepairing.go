package store

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
)

// The companion app's pairings (MOBILE-02): the tokens the profile's QR
// carries, and the devices paired with them. See the tables in store.go.

// Pairing states.
const (
	MobilePending   = "pending"
	MobileActive    = "active"
	MobileCancelled = "cancelled"
)

// MobileMaxFailures is how many wrong codes cancel a pending pairing.
const MobileMaxFailures = 5

// MobilePairingToken is what one QR stands for.
type MobilePairingToken struct {
	// Hash is the SHA-256 of the token, hex: the token itself is never kept.
	Hash      string
	UserID    string
	TenantID  string
	SessionID string
	ExpiresAt int64
}

// MobilePairing is one device of one account in one tenant.
type MobilePairing struct {
	ID       string `json:"id"`
	UserID   string `json:"-"`
	TenantID string `json:"tenantId,omitempty"`
	Platform string `json:"platform"`
	Format   string `json:"format"`
	Name     string `json:"name"`
	Model    string `json:"model,omitempty"`
	// PublicKey is the device key's public half, base64 of its SPKI DER.
	PublicKey  string `json:"-"`
	PushToken  string `json:"-"`
	PushEnv    string `json:"-"`
	AppVersion string `json:"appVersion,omitempty"`
	CodeHash   string `json:"-"`
	Failures   int    `json:"-"`
	State      string `json:"state"`
	CreatedAt  int64  `json:"createdAt"`
	// ExpiresAt bounds a PENDING pairing: the code must be typed before it.
	ExpiresAt   int64 `json:"-"`
	ConfirmedAt int64 `json:"confirmedAt,omitempty"`
	SeenAt      int64 `json:"seenAt,omitempty"`
	// Notifications says the device gave a push token.
	Notifications bool `json:"notifications"`
	// ApprovalKey is the approval key's public half (MOBILE-06), base64 of
	// its SPKI DER: "" while the person has not let this device approve
	// their sign-ins.
	ApprovalKey string `json:"-"`
	// Approves says the device approves the account's sign-ins.
	Approves bool `json:"approves"`
}

const mobilePairingColumns = `id, user_id, tenant_id, platform, format, name, model, public_key, push_token, push_env,
  app_version, code_hash, failures, state, created_at, expires_at, confirmed_at, seen_at, approval_key`

func scanMobilePairing(row interface{ Scan(...any) error }) (MobilePairing, error) {
	var p MobilePairing
	var failures int64
	err := row.Scan(&p.ID, &p.UserID, &p.TenantID, &p.Platform, &p.Format, &p.Name, &p.Model, &p.PublicKey,
		&p.PushToken, &p.PushEnv, &p.AppVersion, &p.CodeHash, &failures, &p.State, &p.CreatedAt, &p.ExpiresAt,
		&p.ConfirmedAt, &p.SeenAt, &p.ApprovalKey)
	p.Failures = int(failures)
	p.Notifications = p.PushToken != ""
	p.Approves = p.ApprovalKey != ""
	return p, err
}

// CreateMobilePairingToken keeps a new token, and sweeps the tokens and the
// pending pairings past their time on the way: both live minutes, and a
// sweep here is the only one they need.
func (s *Store) CreateMobilePairingToken(ctx context.Context, t MobilePairingToken, now int64) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM mobile_pairing_tokens WHERE expires_at < ?`, now); err != nil {
		return fmt.Errorf("store: sweep pairing tokens: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM mobile_pairings WHERE state <> ? AND expires_at > 0 AND expires_at < ?`,
		MobileActive, now); err != nil {
		return fmt.Errorf("store: sweep pending pairings: %w", err)
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO mobile_pairing_tokens (hash, user_id, tenant_id, session_id, expires_at) VALUES (?, ?, ?, ?, ?)`,
		t.Hash, t.UserID, t.TenantID, t.SessionID, t.ExpiresAt)
	if err != nil {
		return fmt.Errorf("store: create pairing token: %w", err)
	}
	return nil
}

// TakeMobilePairingToken spends a token: it answers it once, and never one
// past its time. sql.ErrNoRows when there is none to spend.
func (s *Store) TakeMobilePairingToken(ctx context.Context, hash string, now int64) (MobilePairingToken, error) {
	var t MobilePairingToken
	err := s.db.QueryRowContext(ctx,
		`SELECT hash, user_id, tenant_id, session_id, expires_at FROM mobile_pairing_tokens WHERE hash = ?`, hash).
		Scan(&t.Hash, &t.UserID, &t.TenantID, &t.SessionID, &t.ExpiresAt)
	if err != nil {
		return t, err
	}
	// The DELETE decides who spent it: of two nodes reading it at once, one
	// deletes the row and the other deletes nothing.
	res, err := s.db.ExecContext(ctx, `DELETE FROM mobile_pairing_tokens WHERE hash = ?`, hash)
	if err != nil {
		return t, fmt.Errorf("store: spend pairing token: %w", err)
	}
	if n, _ := res.RowsAffected(); n != 1 || t.ExpiresAt < now {
		return MobilePairingToken{}, sql.ErrNoRows
	}
	return t, nil
}

// ReadMobilePairingToken answers a token without spending it, until its time:
// the shortcut's profile may be downloaded again for the few minutes its
// address lives. sql.ErrNoRows when there is none, or it is past its time.
func (s *Store) ReadMobilePairingToken(ctx context.Context, hash string, now int64) (MobilePairingToken, error) {
	var t MobilePairingToken
	err := s.db.QueryRowContext(ctx,
		`SELECT hash, user_id, tenant_id, session_id, expires_at FROM mobile_pairing_tokens WHERE hash = ?`, hash).
		Scan(&t.Hash, &t.UserID, &t.TenantID, &t.SessionID, &t.ExpiresAt)
	if err != nil {
		return t, err
	}
	if t.ExpiresAt < now {
		return MobilePairingToken{}, sql.ErrNoRows
	}
	return t, nil
}

// CreateMobilePairing keeps a pending pairing and its notification key, sealed.
func (s *Store) CreateMobilePairing(ctx context.Context, p MobilePairing, notificationKey []byte) error {
	sealed, err := s.vaultCipher.Seal(base64.StdEncoding.EncodeToString(notificationKey))
	if err != nil {
		return fmt.Errorf("store: seal notification key: %w", err)
	}
	if p.State == "" {
		p.State = MobilePending
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO mobile_pairings (`+mobilePairingColumns+`, notification_key)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ID, p.UserID, p.TenantID, p.Platform, p.Format, p.Name, p.Model, p.PublicKey, p.PushToken, p.PushEnv,
		p.AppVersion, p.CodeHash, p.Failures, p.State, p.CreatedAt, p.ExpiresAt, p.ConfirmedAt, p.SeenAt, p.ApprovalKey, sealed)
	if err != nil {
		return fmt.Errorf("store: create pairing: %w", err)
	}
	return nil
}

// GetMobilePairing reads one pairing, or sql.ErrNoRows.
func (s *Store) GetMobilePairing(ctx context.Context, id string) (MobilePairing, error) {
	return scanMobilePairing(s.db.QueryRowContext(ctx, `SELECT `+mobilePairingColumns+` FROM mobile_pairings WHERE id = ?`, id))
}

// MobileNotificationKey opens a pairing's notification key.
func (s *Store) MobileNotificationKey(ctx context.Context, id string) ([]byte, error) {
	var sealed string
	if err := s.db.QueryRowContext(ctx, `SELECT notification_key FROM mobile_pairings WHERE id = ?`, id).Scan(&sealed); err != nil {
		return nil, err
	}
	plain, err := s.vaultCipher.Open(sealed)
	if err != nil {
		return nil, fmt.Errorf("store: pairing %s: notification key: %w", id, err)
	}
	return base64.StdEncoding.DecodeString(plain)
}

// ListMobilePairings is an account's devices, newest first. Pending ones
// past their time are left out.
func (s *Store) ListMobilePairings(ctx context.Context, userID string, now int64) ([]MobilePairing, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+mobilePairingColumns+` FROM mobile_pairings
		WHERE user_id = ? AND (state = ? OR (state = ? AND expires_at >= ?)) ORDER BY created_at DESC`,
		userID, MobileActive, MobilePending, now)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []MobilePairing{}
	for rows.Next() {
		p, err := scanMobilePairing(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// ErrMobileNotPending is what a confirmation of a pairing that is not
// waiting for one gets: already active, cancelled, or past its time.
var ErrMobileNotPending = errors.New("store: the pairing is not waiting for its code")

// ConfirmMobilePairing turns a pending pairing active. Only one confirmation
// wins: the update names the state it leaves.
func (s *Store) ConfirmMobilePairing(ctx context.Context, id string, now int64) error {
	res, err := s.db.ExecContext(ctx, `UPDATE mobile_pairings SET state = ?, confirmed_at = ?, seen_at = ?, expires_at = 0
		WHERE id = ? AND state = ? AND expires_at >= ?`, MobileActive, now, now, id, MobilePending, now)
	if err != nil {
		return fmt.Errorf("store: confirm pairing: %w", err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ErrMobileNotPending
	}
	return nil
}

// FailMobilePairingCode counts one wrong code, and cancels the pairing at
// the MobileMaxFailures-th. It answers how many remain (0: cancelled).
func (s *Store) FailMobilePairingCode(ctx context.Context, id string) (int, error) {
	if _, err := s.db.ExecContext(ctx, `UPDATE mobile_pairings SET failures = failures + 1 WHERE id = ? AND state = ?`,
		id, MobilePending); err != nil {
		return 0, fmt.Errorf("store: count a wrong code: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE mobile_pairings SET state = ? WHERE id = ? AND state = ? AND failures >= ?`,
		MobileCancelled, id, MobilePending, MobileMaxFailures); err != nil {
		return 0, fmt.Errorf("store: cancel a pairing: %w", err)
	}
	p, err := s.GetMobilePairing(ctx, id)
	if err != nil {
		return 0, err
	}
	if p.State != MobilePending {
		return 0, nil
	}
	return MobileMaxFailures - p.Failures, nil
}

// DeleteMobilePairing forgets a device: its key, its notification key and
// its push token go with the row.
func (s *Store) DeleteMobilePairing(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM mobile_pairings WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete pairing: %w", err)
	}
	return nil
}

// SetMobilePushToken records the device's fresh push token.
func (s *Store) SetMobilePushToken(ctx context.Context, id, token, env string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE mobile_pairings SET push_token = ?, push_env = ? WHERE id = ?`, token, env, id)
	if err != nil {
		return fmt.Errorf("store: set push token: %w", err)
	}
	return nil
}

// TouchMobilePairing notes the device was seen.
func (s *Store) TouchMobilePairing(ctx context.Context, id string, now int64) {
	_, _ = s.db.ExecContext(ctx, `UPDATE mobile_pairings SET seen_at = ? WHERE id = ?`, now, id)
}

// dropMobilePairings forgets the devices a change of rights leaves without a
// reason to exist (spec 4.6): an account disabled or deleted, a member removed
// from a tenant, a tenant deleted. Its pairings and its pending codes go; the
// app finds out at its next signed call (410) and offers to scan again. A
// failure here is reported, never silent: a device that should be gone and is
// not would keep receiving notifications.
func (s *Store) dropMobilePairings(ctx context.Context, what, where string, args ...any) error {
	for _, table := range []string{"mobile_pairings", "mobile_pairing_tokens"} {
		if _, err := s.db.ExecContext(ctx, `DELETE FROM `+table+` WHERE `+where, args...); err != nil {
			return fmt.Errorf("store: forget the devices of %s: %w", what, err)
		}
	}
	return nil
}

// SetMobileApprovalKey records the key a device approves sign-ins with
// (MOBILE-06), or forgets it with "": the person turned the approval off on
// the device. Only an active pairing takes one.
func (s *Store) SetMobileApprovalKey(ctx context.Context, id, key string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE mobile_pairings SET approval_key = ? WHERE id = ? AND state = ?`,
		key, id, MobileActive)
	if err != nil {
		return fmt.Errorf("store: set the approval key of the device %q: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return sql.ErrNoRows
	}
	return nil
}

// ApprovalPairings are the devices that approve an account's sign-ins: its
// active pairings, in every tenant, that hold an approval key. Newest first.
func (s *Store) ApprovalPairings(ctx context.Context, userID string) ([]MobilePairing, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+mobilePairingColumns+` FROM mobile_pairings
		WHERE user_id = ? AND state = ? AND approval_key <> '' ORDER BY created_at DESC`, userID, MobileActive)
	if err != nil {
		return nil, fmt.Errorf("store: the devices that approve the sign-ins of %q: %w", userID, err)
	}
	defer func() { _ = rows.Close() }()
	var out []MobilePairing
	for rows.Next() {
		p, err := scanMobilePairing(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
