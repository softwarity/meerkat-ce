package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// The sign-ins waiting for the paired phone (MOBILE-06): see login_approvals
// in store.go. One row per attempt; the account's latest is the only one
// pending.

// The states of a sign-in approval.
const (
	ApprovalPending  = "pending"
	ApprovalApproved = "approved"
	// ApprovalDenied is "Not me" on the phone.
	ApprovalDenied = "denied"
	// ApprovalWrong is a number that is not the one the page showed.
	ApprovalWrong    = "wrong"
	ApprovalExpired  = "expired"
	ApprovalReplaced = "replaced"
	// ApprovalWithdrawn is the browser that chose another way in.
	ApprovalWithdrawn = "withdrawn"
	// ApprovalUsed is an approval the browser's session spent.
	ApprovalUsed = "used"
)

// approvalKept is how long a closed request stays, for the pause's count and
// the phone's "already answered".
const approvalKept = 24 * 60 * 60

// LoginApproval is one sign-in waiting for, or answered on, the phone.
type LoginApproval struct {
	ID     string
	UserID string
	// SessionID is the public id of the browser's pending session: the only
	// one that may spend the approval.
	SessionID string
	// Number is the two digits the page shows.
	Number  string
	Browser string
	IP      string
	State   string
	// PairingID is the device that answered.
	PairingID  string
	CreatedAt  int64
	ExpiresAt  int64
	AnsweredAt int64
}

const loginApprovalColumns = `id, user_id, session_id, number, browser, ip, state, pairing_id, created_at, expires_at, answered_at`

func scanLoginApproval(row interface{ Scan(...any) error }) (LoginApproval, error) {
	var a LoginApproval
	err := row.Scan(&a.ID, &a.UserID, &a.SessionID, &a.Number, &a.Browser, &a.IP, &a.State, &a.PairingID,
		&a.CreatedAt, &a.ExpiresAt, &a.AnsweredAt)
	return a, err
}

// ErrApprovalNotPending is what an answer to a request that no longer waits
// for one gets: answered, replaced, withdrawn, or past its time.
var ErrApprovalNotPending = errors.New("store: the sign-in is no longer waiting for an answer")

// OpenLoginApproval keeps a new request, and closes the account's request
// still pending: replaced, or expired when it was past its time. It answers
// the ids it closed, so that the phones showing them can take them off.
//
// One transaction, under the account's lock: two sign-ins at once, on one
// node or two, would otherwise each close what they read and both insert,
// leaving two requests pending.
func (s *Store) OpenLoginApproval(ctx context.Context, a LoginApproval, now int64) ([]string, error) {
	var closed []string
	err := s.WithLock(ctx, lockShard("login-approval:", a.UserID), func(ctx context.Context) error {
		var err error
		closed, err = s.openLoginApproval(ctx, a, now)
		return err
	})
	return closed, err
}

func (s *Store) openLoginApproval(ctx context.Context, a LoginApproval, now int64) ([]string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("store: open a sign-in approval: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := tx.QueryContext(ctx, `SELECT id FROM login_approvals WHERE user_id = ? AND state = ?`,
		a.UserID, ApprovalPending)
	if err != nil {
		return nil, fmt.Errorf("store: the sign-ins of %q waiting for the phone: %w", a.UserID, err)
	}
	var closed []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return nil, err
		}
		closed = append(closed, id)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: the sign-ins of %q waiting for the phone: %w", a.UserID, err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE login_approvals SET state = ?, answered_at = ?
		WHERE user_id = ? AND state = ? AND expires_at < ?`, ApprovalExpired, now, a.UserID, ApprovalPending, now); err != nil {
		return nil, fmt.Errorf("store: expire a sign-in approval: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE login_approvals SET state = ?, answered_at = ?
		WHERE user_id = ? AND state = ?`, ApprovalReplaced, now, a.UserID, ApprovalPending); err != nil {
		return nil, fmt.Errorf("store: replace a sign-in approval: %w", err)
	}
	if a.State == "" {
		a.State = ApprovalPending
	}
	if a.CreatedAt == 0 {
		a.CreatedAt = now
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO login_approvals (`+loginApprovalColumns+`)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, a.ID, a.UserID, a.SessionID, a.Number, a.Browser, a.IP, a.State,
		a.PairingID, a.CreatedAt, a.ExpiresAt, a.AnsweredAt); err != nil {
		return nil, fmt.Errorf("store: keep a sign-in approval: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("store: open a sign-in approval: %w", err)
	}
	return closed, nil
}

// PurgeLoginApprovals sweeps the requests made more than a day before now:
// the pause counts the latest answers only, and the phone's "already
// answered" is long past (periodic upkeep).
func (s *Store) PurgeLoginApprovals(ctx context.Context, now int64) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM login_approvals WHERE created_at < ?`, now-approvalKept)
	if err != nil {
		return 0, fmt.Errorf("store: sweep the sign-in approvals: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// GetLoginApproval reads one request, or sql.ErrNoRows.
func (s *Store) GetLoginApproval(ctx context.Context, id string) (LoginApproval, error) {
	return scanLoginApproval(s.db.QueryRowContext(ctx,
		`SELECT `+loginApprovalColumns+` FROM login_approvals WHERE id = ?`, id))
}

// PendingLoginApproval is the account's request waiting for an answer, or
// sql.ErrNoRows when none is, or the one there is is past its time.
func (s *Store) PendingLoginApproval(ctx context.Context, userID string, now int64) (LoginApproval, error) {
	return scanLoginApproval(s.db.QueryRowContext(ctx, `SELECT `+loginApprovalColumns+` FROM login_approvals
		WHERE user_id = ? AND state = ? AND expires_at >= ? ORDER BY created_at DESC LIMIT 1`,
		userID, ApprovalPending, now))
}

// AnswerLoginApproval closes a pending request with the phone's answer:
// approved, denied or wrong. Only one answer wins - the update names the
// state it leaves - and none is taken past the request's time.
func (s *Store) AnswerLoginApproval(ctx context.Context, id, state, pairingID string, now int64) error {
	switch state {
	case ApprovalApproved, ApprovalDenied, ApprovalWrong:
	default:
		return fmt.Errorf("store: answer %q: allowed are approved, denied, wrong", state)
	}
	res, err := s.db.ExecContext(ctx, `UPDATE login_approvals SET state = ?, pairing_id = ?, answered_at = ?
		WHERE id = ? AND state = ? AND expires_at >= ?`, state, pairingID, now, id, ApprovalPending, now)
	if err != nil {
		return fmt.Errorf("store: answer a sign-in approval: %w", err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ErrApprovalNotPending
	}
	return nil
}

// CloseLoginApproval closes a pending request without an answer from the
// phone: expired (only once past its time), or withdrawn by its own browser.
// It says whether it closed it: false when it was not pending any more.
func (s *Store) CloseLoginApproval(ctx context.Context, id, sessionID, state string, now int64) (bool, error) {
	var res sql.Result
	var err error
	switch state {
	case ApprovalExpired:
		res, err = s.db.ExecContext(ctx, `UPDATE login_approvals SET state = ?, answered_at = ?
			WHERE id = ? AND session_id = ? AND state = ? AND expires_at < ?`, state, now, id, sessionID, ApprovalPending, now)
	case ApprovalWithdrawn:
		res, err = s.db.ExecContext(ctx, `UPDATE login_approvals SET state = ?, answered_at = ?
			WHERE id = ? AND session_id = ? AND state = ?`, state, now, id, sessionID, ApprovalPending)
	default:
		return false, fmt.Errorf("store: close %q: allowed are expired, withdrawn", state)
	}
	if err != nil {
		return false, fmt.Errorf("store: close a sign-in approval: %w", err)
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// SpendLoginApproval uses an approved request, once, for the session it was
// made for. It says whether there was one to spend.
func (s *Store) SpendLoginApproval(ctx context.Context, id, sessionID string, now int64) (bool, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE login_approvals SET state = ?
		WHERE id = ? AND session_id = ? AND state = ? AND answered_at >= ?`,
		ApprovalUsed, id, sessionID, ApprovalApproved, now-approvalSpendWithin)
	if err != nil {
		return false, fmt.Errorf("store: spend a sign-in approval: %w", err)
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// approvalSpendWithin is how long an approval waits for its browser: the
// page goes on at once, so this only bounds an approval nobody came to use.
const approvalSpendWithin = 5 * 60

// LoginApprovalStrikes counts the refusals in a row of an account's latest
// answers - "Not me" and wrong numbers, until an approval - up to most, and
// when the latest of them was given.
func (s *Store) LoginApprovalStrikes(ctx context.Context, userID string, most int) (int, int64, error) {
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`SELECT state, answered_at FROM login_approvals
		WHERE user_id = ? AND state IN (?, ?, ?, ?) ORDER BY answered_at DESC LIMIT %d`, most),
		userID, ApprovalApproved, ApprovalUsed, ApprovalDenied, ApprovalWrong)
	if err != nil {
		return 0, 0, fmt.Errorf("store: the refused sign-in approvals of %q: %w", userID, err)
	}
	defer func() { _ = rows.Close() }()
	n, last := 0, int64(0)
	for rows.Next() {
		var state string
		var at int64
		if err := rows.Scan(&state, &at); err != nil {
			return 0, 0, err
		}
		if state == ApprovalApproved || state == ApprovalUsed {
			break
		}
		if n == 0 {
			last = at
		}
		n++
	}
	return n, last, rows.Err()
}

// dropLoginApprovals forgets an account's requests, with its devices.
func (s *Store) dropLoginApprovals(ctx context.Context, userID string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM login_approvals WHERE user_id = ?`, userID); err != nil {
		return fmt.Errorf("store: forget the sign-in approvals of %q: %w", userID, err)
	}
	return nil
}
