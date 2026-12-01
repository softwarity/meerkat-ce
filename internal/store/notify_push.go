package store

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/softwarity/meerkat/internal/textclip"
)

// rowsPerStatement bounds the rows one statement names or writes: a
// notification to thousands of readers takes a few round trips, not one per
// reader, and no statement nears a database's limit on parameters.
const rowsPerStatement = 200

// The notifications' push queue (MOBILE-04): one row per device a
// notification goes to, beside the recipient rows, so what is still to push
// survives the node that took the publication - the mails' arrangement
// (notify_mail.go). A node claims a batch of due rows (a compare and set on
// each row: two nodes never push the same one), hands them to the push relay
// in one call, and writes each outcome back on its row.

// The states of one device's push.
const (
	PushPending   = "pending"
	PushSending   = "sending"
	PushAccepted  = "accepted"
	PushGone      = "gone"
	PushFailed    = "failed"
	PushCancelled = "cancelled"
)

// PushStates are the states a device's push is counted in.
var PushStates = []string{PushPending, PushSending, PushAccepted, PushGone, PushFailed, PushCancelled}

// The kinds of push.
const (
	// PushShow shows the notification on the device.
	PushShow = "show"
	// PushWithdraw is a silent push that takes it off the device's screen.
	PushWithdraw = "withdraw"
)

// PushTarget is one device a notification is pushed to.
type PushTarget struct {
	PairingID string
	UserID    string
}

// QueuedPush is one device's push, claimed by a node to be sent.
type QueuedPush struct {
	NotificationID string
	PairingID      string
	UserID         string
	Kind           string
	// Attempts is how many were made before this one.
	Attempts int
	// Deadline is the last instant a temporary refusal is tried again.
	Deadline int64
}

// QueuePushes asks for one notification's pushes of one kind to the devices
// named, due at once, a temporary refusal tried again until deadline. A
// device that already has this push is left as it is.
func (s *Store) QueuePushes(ctx context.Context, id, kind string, targets []PushTarget, now, deadline int64) error {
	if len(targets) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: queue the pushes of %q: %w", id, err)
	}
	defer func() { _ = tx.Rollback() }()
	for batch := range slices.Chunk(targets, rowsPerStatement) {
		args := make([]any, 0, 8*len(batch))
		for _, t := range batch {
			args = append(args, id, t.PairingID, kind, t.UserID, PushPending, now, deadline, now)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO notification_pushes (notification_id, pairing_id, kind,
			user_id, state, next_at, deadline, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`+
			strings.Repeat(`, (?, ?, ?, ?, ?, ?, ?, ?)`, len(batch)-1)+`
			ON CONFLICT (notification_id, pairing_id, kind) DO NOTHING`, args...); err != nil {
			return fmt.Errorf("store: queue the pushes of %q, %d from the device %q: %w", id, len(batch), batch[0].PairingID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: queue the pushes of %q: %w", id, err)
	}
	return nil
}

// ClaimPushes takes up to limit pushes due by now for node, until now+lease.
// A row another node claimed first is left to it.
func (s *Store) ClaimPushes(ctx context.Context, node string, now, lease int64, limit int) ([]QueuedPush, error) {
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`SELECT notification_id, pairing_id, user_id, kind, attempts,
		deadline FROM notification_pushes WHERE state = ? AND next_at <= ?
		ORDER BY next_at, notification_id, pairing_id LIMIT %d`, limit), PushPending, now)
	if err != nil {
		return nil, fmt.Errorf("store: claim notification pushes: %w", err)
	}
	var due []QueuedPush
	for rows.Next() {
		var p QueuedPush
		if err := rows.Scan(&p.NotificationID, &p.PairingID, &p.UserID, &p.Kind, &p.Attempts, &p.Deadline); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("store: claim notification pushes: %w", err)
		}
		due = append(due, p)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: claim notification pushes: %w", err)
	}
	out := due[:0]
	for _, p := range due {
		res, err := s.db.ExecContext(ctx, `UPDATE notification_pushes SET state = ?, claimed_by = ?, claimed_until = ?
			WHERE notification_id = ? AND pairing_id = ? AND kind = ? AND state = ?`,
			PushSending, node, now+lease, p.NotificationID, p.PairingID, p.Kind, PushPending)
		if err != nil {
			return nil, fmt.Errorf("store: claim notification pushes: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 1 {
			out = append(out, p)
		}
	}
	return out, nil
}

// SettlePush writes the outcome of one attempt on the row node claimed:
// PushPending again with nextAt for a temporary refusal, or a final state.
// code is the relay's word for it, when it gave one.
func (s *Store) SettlePush(ctx context.Context, node string, p QueuedPush, state, code string, nextAt int64) error {
	code = textclip.Clip(code, 200)
	if _, err := s.db.ExecContext(ctx, `UPDATE notification_pushes SET state = ?, attempts = ?, next_at = ?, code = ?,
		claimed_by = '', claimed_until = 0
		WHERE notification_id = ? AND pairing_id = ? AND kind = ? AND state = ? AND claimed_by = ?`,
		state, p.Attempts+1, nextAt, code, p.NotificationID, p.PairingID, p.Kind, PushSending, node); err != nil {
		return fmt.Errorf("store: settle the push of %q to the device %q: %w", p.NotificationID, p.PairingID, err)
	}
	return nil
}

// RecoverLostPushes puts back to send the pushes a node claimed and never
// answered for - it stopped while sending. Unlike a mail, a push sent twice
// shows once: the device keeps one notification per id.
func (s *Store) RecoverLostPushes(ctx context.Context, now int64) (int64, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE notification_pushes SET state = ?, next_at = ?, claimed_by = '',
		claimed_until = 0 WHERE state = ? AND claimed_until < ?`, PushPending, now, PushSending, now)
	if err != nil {
		return 0, fmt.Errorf("store: recover the notification pushes: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// WithdrawPushes takes one ended notification off the devices: what it has
// still to push is cancelled, and a silent withdrawal is queued for every
// device it was pushed to (or is being pushed to right now). It answers how
// many withdrawals it queued.
func (s *Store) WithdrawPushes(ctx context.Context, id string, now, deadline int64) (int, error) {
	if _, err := s.db.ExecContext(ctx, `UPDATE notification_pushes SET state = ? WHERE notification_id = ?
		AND kind = ? AND state = ?`, PushCancelled, id, PushShow, PushPending); err != nil {
		return 0, fmt.Errorf("store: cancel the pushes of %q: %w", id, err)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT pairing_id, user_id FROM notification_pushes
		WHERE notification_id = ? AND kind = ? AND state IN (?, ?)`, id, PushShow, PushAccepted, PushSending)
	if err != nil {
		return 0, fmt.Errorf("store: the pushes of %q: %w", id, err)
	}
	var targets []PushTarget
	for rows.Next() {
		var t PushTarget
		if err := rows.Scan(&t.PairingID, &t.UserID); err != nil {
			_ = rows.Close()
			return 0, fmt.Errorf("store: the pushes of %q: %w", id, err)
		}
		targets = append(targets, t)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("store: the pushes of %q: %w", id, err)
	}
	return len(targets), s.QueuePushes(ctx, id, PushWithdraw, targets, now, deadline)
}

// PushCounts counts the pushes that show each of ids, by state: what a
// sender reads next to its reads and mails.
func (s *Store) PushCounts(ctx context.Context, ids []string) (map[string]map[string]int, error) {
	out := map[string]map[string]int{}
	if len(ids) == 0 {
		return out, nil
	}
	args := []any{PushShow}
	for _, id := range ids {
		args = append(args, id)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT notification_id, state, COUNT(*) FROM notification_pushes
		WHERE kind = ? AND notification_id IN (?`+strings.Repeat(", ?", len(ids)-1)+`)
		GROUP BY notification_id, state`, args...)
	if err != nil {
		return nil, fmt.Errorf("store: count the notification pushes: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id, state string
		var n int
		if err := rows.Scan(&id, &state, &n); err != nil {
			return nil, err
		}
		if out[id] == nil {
			out[id] = map[string]int{}
		}
		out[id][state] = n
	}
	return out, rows.Err()
}

// PushFailureCodes counts the relay's codes of one notification's failed
// pushes, "" for a relay that never answered.
func (s *Store) PushFailureCodes(ctx context.Context, id string) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT code, COUNT(*) FROM notification_pushes
		WHERE notification_id = ? AND kind = ? AND state = ? GROUP BY code`, id, PushShow, PushFailed)
	if err != nil {
		return nil, fmt.Errorf("store: the failed pushes of %q: %w", id, err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]int{}
	for rows.Next() {
		var code string
		var n int
		if err := rows.Scan(&code, &n); err != nil {
			return nil, err
		}
		out[code] = n
	}
	return out, rows.Err()
}

// PushDone marks one notification's pushes reported once nothing is left to
// show, and says whether this call did: the node that settles the last one
// writes the outcome, once, whichever node that is.
func (s *Store) PushDone(ctx context.Context, id string, now int64) (bool, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE notifications SET push_reported_at = ?
		WHERE id = ? AND push_reported_at = 0 AND EXISTS (SELECT 1 FROM notification_pushes
		WHERE notification_id = ? AND kind = ?) AND NOT EXISTS (SELECT 1 FROM notification_pushes
		WHERE notification_id = ? AND kind = ? AND state IN (?, ?))`,
		now, id, id, PushShow, id, PushShow, PushPending, PushSending)
	if err != nil {
		return false, fmt.Errorf("store: report the pushes of %q: %w", id, err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// PushPairings are the devices of a tenant a push can reach: active, with a
// push token, belonging to one of userIDs, by account then oldest first. A
// pairing is always made in a tenant: a session in none pairs nothing.
func (s *Store) PushPairings(ctx context.Context, tenantID string, userIDs []string) ([]MobilePairing, error) {
	users := slices.Clone(userIDs)
	slices.Sort(users)
	users = slices.Compact(users)
	var out []MobilePairing
	for batch := range slices.Chunk(users, rowsPerStatement) {
		args := make([]any, 0, len(batch)+2)
		args = append(args, MobileActive, tenantID)
		for _, u := range batch {
			args = append(args, u)
		}
		got, err := s.pushPairings(ctx, tenantID, placeholders(len(batch)), args)
		if err != nil {
			return nil, err
		}
		out = append(out, got...)
	}
	return out, nil
}

func (s *Store) pushPairings(ctx context.Context, tenantID, in string, args []any) ([]MobilePairing, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+mobilePairingColumns+` FROM mobile_pairings
		WHERE state = ? AND push_token <> '' AND tenant_id = ? AND user_id IN (`+in+`) ORDER BY user_id, created_at`,
		args...)
	if err != nil {
		return nil, fmt.Errorf("store: the devices of the tenant %q: %w", tenantID, err)
	}
	defer func() { _ = rows.Close() }()
	var out []MobilePairing
	for rows.Next() {
		p, err := scanMobilePairing(rows)
		if err != nil {
			return nil, fmt.Errorf("store: the devices of the tenant %q: %w", tenantID, err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: the devices of the tenant %q: %w", tenantID, err)
	}
	return out, nil
}

// UserPushPairings are one account's devices a push can reach, in every
// tenant: what a test push goes to.
func (s *Store) UserPushPairings(ctx context.Context, userID string) ([]MobilePairing, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+mobilePairingColumns+` FROM mobile_pairings
		WHERE user_id = ? AND state = ? AND push_token <> '' ORDER BY created_at`, userID, MobileActive)
	if err != nil {
		return nil, fmt.Errorf("store: the devices of %q: %w", userID, err)
	}
	defer func() { _ = rows.Close() }()
	var out []MobilePairing
	for rows.Next() {
		p, err := scanMobilePairing(rows)
		if err != nil {
			return nil, fmt.Errorf("store: the devices of %q: %w", userID, err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// DropPushToken forgets a device's push token the relay said is dead, if it
// is still the one the push went to: the app gives a fresh one at its next
// start, and a token renewed meanwhile is kept. The device shows as
// "notifications inactive" until then.
func (s *Store) DropPushToken(ctx context.Context, pairingID, token string) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE mobile_pairings SET push_token = '' WHERE id = ? AND push_token = ?`,
		pairingID, token); err != nil {
		return fmt.Errorf("store: forget the push token of the device %q: %w", pairingID, err)
	}
	return nil
}
