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
	t, err := s.mobilePairingToken(ctx, hash)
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
	t, err := s.mobilePairingToken(ctx, hash)
	if err != nil {
		return t, err
	}
	if t.ExpiresAt < now {
		return MobilePairingToken{}, sql.ErrNoRows
	}
	return t, nil
}

// mobilePairingToken reads a token as it is kept, past its time or not, or
// sql.ErrNoRows.
func (s *Store) mobilePairingToken(ctx context.Context, hash string) (MobilePairingToken, error) {
	var t MobilePairingToken
	err := s.db.QueryRowContext(ctx,
		`SELECT hash, user_id, tenant_id, session_id, expires_at FROM mobile_pairing_tokens WHERE hash = ?`, hash).
		Scan(&t.Hash, &t.UserID, &t.TenantID, &t.SessionID, &t.ExpiresAt)
	return t, err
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
// wins: the update names the state it leaves. Nor one past MobileMaxFailures
// wrong codes: guesses sent in parallel all read the pairing pending, and the
// cancel that the fifth wrong one writes may come after a right one is read.
func (s *Store) ConfirmMobilePairing(ctx context.Context, id string, now int64) error {
	res, err := s.db.ExecContext(ctx, `UPDATE mobile_pairings SET state = ?, confirmed_at = ?, seen_at = ?, expires_at = 0
		WHERE id = ? AND state = ? AND expires_at >= ? AND failures < ?`,
		MobileActive, now, now, id, MobilePending, now, MobileMaxFailures)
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
//
// The sessions their apps opened go first, while the pairings still say which
// they are: a web view session left behind would slide on for as long as the
// app is used. The caches drop them within their window (session.Manager),
// as for any revocation made elsewhere.
func (s *Store) dropMobilePairings(ctx context.Context, what, where string, args ...any) error {
	err := dropMobilePairingsOn(ctx, s.db, what, where, args...)
	s.sessionsChanged()
	return err
}

// execer runs a statement: the database, or a transaction.
type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// dropMobilePairingsOn is dropMobilePairings on ex, the database or a
// transaction a delete runs in; that caller tells the caches once it
// committed (sessionsChanged).
func dropMobilePairingsOn(ctx context.Context, ex execer, what, where string, args ...any) error {
	if _, err := ex.ExecContext(ctx, `DELETE FROM sessions WHERE pairing_id <> '' AND pairing_id IN (SELECT id FROM mobile_pairings WHERE `+where+`)`, args...); err != nil {
		return fmt.Errorf("store: end the device sessions of %s: %w", what, err)
	}
	for _, table := range []string{"mobile_pairings", "mobile_pairing_tokens"} {
		if _, err := ex.ExecContext(ctx, `DELETE FROM `+table+` WHERE `+where, args...); err != nil {
			return fmt.Errorf("store: forget the devices of %s: %w", what, err)
		}
	}
	return nil
}

// ForgetDevices drops every device paired with an account, the sessions
// their apps opened, and the account's pending sign-in approvals: what a
// password reset closes, since a phone paired by whoever had the password
// would otherwise outlive it.
func (s *Store) ForgetDevices(ctx context.Context, userID string) error {
	if err := s.dropMobilePairings(ctx, "account "+userID, "user_id = ?", userID); err != nil {
		return err
	}
	return s.dropLoginApprovals(ctx, userID)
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

// SpendMobileRequest records that a device's signed request was received, and
// says whether it was the first time: a signed request is accepted once, on
// whichever node it lands. id names the request (the caller hashes the
// pairing, what was signed and the signature); until is when its signed time
// is refused anyway, and the row lives that long.
func (s *Store) SpendMobileRequest(ctx context.Context, id string, until int64) (bool, error) {
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO mobile_requests (id, expires) VALUES (?, ?) ON CONFLICT (id) DO NOTHING`, id, until)
	if err != nil {
		return false, fmt.Errorf("store: record a signed request of a device: %w", err)
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// PurgeMobileRequests drops the signed requests past their time: their signed
// time is refused now, so nobody can send them again (periodic upkeep).
func (s *Store) PurgeMobileRequests(ctx context.Context, now int64) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM mobile_requests WHERE expires < ?`, now)
	if err != nil {
		return 0, fmt.Errorf("store: purge the signed requests of the devices: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}
