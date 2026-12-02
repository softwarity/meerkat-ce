package store

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"time"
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

// MobilePairingToken is what one single-use address stands for: a QR's
// token, bound to an account and a tenant, or (prefixed apart by the caller)
// the address that opens a paired device's web view session or downloads its
// shortcut, bound to that pairing as well.
type MobilePairingToken struct {
	// Hash is the SHA-256 of the token, hex: the token itself is never kept.
	Hash     string
	UserID   string
	TenantID string
	// PairingID is the pairing an opening or a shortcut address is for, ""
	// for a QR's token: the pairing does not exist yet when it is drawn.
	PairingID string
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
	// GroupID is the group the web session that confirmed the pairing acted
	// in, or the one the person chose since on the device (/select-group):
	// in a SINGLE tenant the device acts in it (DeviceGroup). "" when that
	// session acted in none.
	GroupID string `json:"-"`
	// TestHost is the phone test address (MOBILE-08) the device was paired
	// through, its host name: "" for the gateway's own address. TestAddress
	// is the same, as the address the app was given.
	TestHost    string `json:"-"`
	TestAddress string `json:"testAddress,omitempty"`
	// TestClosed is when that test address closed, unix seconds, 0 while it
	// is open; TestClosedAt is the same in RFC 3339. The pairing stays, marked:
	// the address it knows the gateway by leads nowhere any more.
	TestClosed   int64  `json:"-"`
	TestClosedAt string `json:"testClosedAt,omitempty"`
	// RelayAnswers says the app answers a sign-in through the push relay
	// too (PROTOCOL.md, "The answer, through the relay"): it said so with its
	// push token.
	RelayAnswers bool `json:"-"`
	// Kind is what the pairing is for: MobileKindApp or MobileKindApproval.
	Kind string `json:"kind"`
}

// What a pairing is for (mobile_pairings.kind, v116).
const (
	// MobileKindApp is the companion app in a tenant (EE).
	MobileKindApp = "app"
	// MobileKindApproval is a device of the account that only approves its
	// sign-ins, paired through the relay (CE).
	MobileKindApproval = "approval"
)

const mobilePairingColumns = `id, user_id, tenant_id, platform, format, name, model, public_key, push_token, push_env,
  app_version, code_hash, failures, state, created_at, expires_at, confirmed_at, seen_at, approval_key, group_id,
  test_host, test_closed_at, relay_answers, kind`

func scanMobilePairing(row interface{ Scan(...any) error }) (MobilePairing, error) {
	var p MobilePairing
	var failures, relay int64
	err := row.Scan(&p.ID, &p.UserID, &p.TenantID, &p.Platform, &p.Format, &p.Name, &p.Model, &p.PublicKey,
		&p.PushToken, &p.PushEnv, &p.AppVersion, &p.CodeHash, &failures, &p.State, &p.CreatedAt, &p.ExpiresAt,
		&p.ConfirmedAt, &p.SeenAt, &p.ApprovalKey, &p.GroupID, &p.TestHost, &p.TestClosed, &relay, &p.Kind)
	p.Failures = int(failures)
	p.RelayAnswers = relay == 1
	p.Notifications = p.PushToken != ""
	p.Approves = p.ApprovalKey != ""
	if p.TestHost != "" {
		p.TestAddress = "https://" + p.TestHost
	}
	if p.TestClosed > 0 {
		p.TestClosedAt = time.Unix(p.TestClosed, 0).UTC().Format(time.RFC3339)
	}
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
		`INSERT INTO mobile_pairing_tokens (hash, user_id, tenant_id, pairing_id, expires_at) VALUES (?, ?, ?, ?, ?)`,
		t.Hash, t.UserID, t.TenantID, t.PairingID, t.ExpiresAt)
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
		`SELECT hash, user_id, tenant_id, pairing_id, expires_at FROM mobile_pairing_tokens WHERE hash = ?`, hash).
		Scan(&t.Hash, &t.UserID, &t.TenantID, &t.PairingID, &t.ExpiresAt)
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
	if p.Kind == "" {
		p.Kind = MobileKindApp
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO mobile_pairings (`+mobilePairingColumns+`, notification_key)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ID, p.UserID, p.TenantID, p.Platform, p.Format, p.Name, p.Model, p.PublicKey, p.PushToken, p.PushEnv,
		p.AppVersion, p.CodeHash, p.Failures, p.State, p.CreatedAt, p.ExpiresAt, p.ConfirmedAt, p.SeenAt, p.ApprovalKey,
		p.GroupID, p.TestHost, p.TestClosed, boolInt(p.RelayAnswers), p.Kind, sealed)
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

// ConfirmMobilePairing turns a pending pairing active, and records the group
// the confirming web session acts in (groupID, "" for none). Only one
// confirmation wins: the update names the state it leaves. Nor one past
// MobileMaxFailures wrong codes: guesses sent in parallel all read the
// pairing pending, and the cancel that the fifth wrong one writes may come
// after a right one is read.
func (s *Store) ConfirmMobilePairing(ctx context.Context, id, groupID string, now int64) error {
	res, err := s.db.ExecContext(ctx, `UPDATE mobile_pairings SET state = ?, confirmed_at = ?, seen_at = ?, expires_at = 0, group_id = ?
		WHERE id = ? AND state = ? AND expires_at >= ? AND failures < ?`,
		MobileActive, now, now, groupID, id, MobilePending, now, MobileMaxFailures)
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

// RemoveMobilePairing forgets one device as an administrator removes it: the
// sessions its app opened end with it, in the same transaction, and the
// caches drop them (sessionsChanged) - the same order as dropMobilePairings,
// for one pairing. Its keys and push token go with the row.
func (s *Store) RemoveMobilePairing(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: remove pairing: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE pairing_id = ?`, id); err != nil {
		return fmt.Errorf("store: end the device sessions of pairing %s: %w", id, err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM mobile_pairings WHERE id = ?`, id); err != nil {
		return fmt.Errorf("store: remove pairing %s: %w", id, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: remove pairing %s: %w", id, err)
	}
	s.sessionsChanged()
	return nil
}

// SetMobilePushToken records the device's fresh push token, and whether its
// app answers a sign-in through the push relay too.
func (s *Store) SetMobilePushToken(ctx context.Context, id, token, env string, relay bool) error {
	_, err := s.db.ExecContext(ctx, `UPDATE mobile_pairings SET push_token = ?, push_env = ?, relay_answers = ? WHERE id = ?`,
		token, env, boolInt(relay), id)
	if err != nil {
		return fmt.Errorf("store: set push token: %w", err)
	}
	return nil
}

// SetMobilePairingGroup records the group a device acts in from now on: the
// one the person chose on it, on the group chooser its session landed on.
func (s *Store) SetMobilePairingGroup(ctx context.Context, id, groupID string) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE mobile_pairings SET group_id = ? WHERE id = ? AND state = ?`,
		groupID, id, MobileActive); err != nil {
		return fmt.Errorf("store: set the group of the device %q: %w", id, err)
	}
	return nil
}

// DeviceGroup is the group a paired device acts in, in the tenant it was
// paired in: none ("") when the tenant is not SINGLE, as for any session
// there. In a SINGLE tenant, recorded (the pairing's group) while the account
// is still a member of it, otherwise its lone group; choose says it holds
// several and none is the device's any more: its session then lands on the
// group chooser, as a sign-in does.
func (s *Store) DeviceGroup(ctx context.Context, userID, tenantID, recorded string) (groupID string, choose bool) {
	if tenantID == "" || s.EffectiveGroupMode(ctx, tenantID) != GroupModeSingle {
		return "", false
	}
	ids, err := s.MemberGroupIDs(ctx, tenantID, userID)
	if err != nil || len(ids) == 0 {
		return "", false
	}
	if recorded != "" && slices.Contains(ids, recorded) {
		return recorded, false
	}
	if len(ids) == 1 {
		return ids[0], false
	}
	return "", true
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

// UsersWithApprovalPairings are the accounts that have at least one device
// approving their sign-ins (an active pairing holding an approval key),
// whether the approval is currently on or not.
func (s *Store) UsersWithApprovalPairings(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT user_id FROM mobile_pairings
		WHERE state = ? AND approval_key <> '' ORDER BY user_id`, MobileActive)
	if err != nil {
		return nil, fmt.Errorf("store: the accounts whose devices approve their sign-ins: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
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

// CloseMobileTestHost marks the pairings made through a phone test address
// (MOBILE-08) once it closed: kept and listed, with when it closed. It says
// how many it marked; a pairing already marked keeps its first date.
func (s *Store) CloseMobileTestHost(ctx context.Context, host string, at int64) (int64, error) {
	if host == "" {
		return 0, nil
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE mobile_pairings SET test_closed_at = ? WHERE test_host = ? AND test_closed_at = 0`, at, host)
	if err != nil {
		return 0, fmt.Errorf("store: mark the pairings of the test address %s: %w", host, err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// boolInt is a flag as the pairing columns keep it, 0 or 1.
func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}
