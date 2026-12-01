package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/softwarity/meerkat/internal/mfa"
)

// TOTPState is a user's second-factor enrolment (MFA-01). It is read and
// written only here, never through the User struct, so a TOTP secret never
// rides along the identity path (/api/me, admin listings).
type TOTPState struct {
	Enrolled bool   // a confirmed secret exists
	Secret   string // the confirmed base32 secret ("" when not enrolled)
	Pending  string // a secret mid-enrolment, awaiting its first valid code
	// PendingBy is the public id of the session that started Pending: only
	// that session may see the secret or confirm it.
	PendingBy string
	Scratch   []string // SHA-256 hashes of the remaining single-use backup codes
}

// GetUserTOTP loads a user's second-factor state.
func (s *Store) GetUserTOTP(ctx context.Context, userID string) (TOTPState, error) {
	var st TOTPState
	var scratch string
	err := s.db.QueryRowContext(ctx,
		`SELECT totp_secret, totp_pending, totp_pending_by, totp_scratch FROM users WHERE id = ?`, userID).
		Scan(&st.Secret, &st.Pending, &st.PendingBy, &scratch)
	if err != nil {
		return TOTPState{}, fmt.Errorf("store: get TOTP for user %q: %w", userID, err)
	}
	if scratch != "" {
		if err := json.Unmarshal([]byte(scratch), &st.Scratch); err != nil {
			return TOTPState{}, fmt.Errorf("store: user %q: bad scratch codes: %w", userID, err)
		}
	}
	if st.Secret, err = s.openTOTP(st.Secret); err != nil {
		return TOTPState{}, fmt.Errorf("store: user %q: TOTP secret: %w", userID, err)
	}
	if st.Pending, err = s.openTOTP(st.Pending); err != nil {
		return TOTPState{}, fmt.Errorf("store: user %q: pending TOTP secret: %w", userID, err)
	}
	st.Enrolled = st.Secret != ""
	return st, nil
}

// SetUserTOTPPending stores a secret mid-enrolment: the user has been shown the
// QR code but has not yet confirmed a valid TOTP. Overwrites any previous
// pending secret (starting enrolment over) but leaves an already-confirmed
// secret untouched until EnableUserTOTP commits. by is the public id of the
// session showing it (SessionID): the only one that may confirm it.
func (s *Store) SetUserTOTPPending(ctx context.Context, userID, pending, by string) error {
	pending, err := s.sealTOTP(pending)
	if err != nil {
		return fmt.Errorf("store: user %q: seal TOTP secret: %w", userID, err)
	}
	return s.execUser(ctx, userID,
		`UPDATE users SET totp_pending = ?, totp_pending_by = ?, updated_at = ? WHERE id = ?`,
		pending, by, time.Now().Unix(), userID)
}

// EnableUserTOTP commits an enrolment: the pending secret becomes the confirmed
// one and the freshly generated scratch-code hashes replace any old ones. Call
// it only after a code validated against `secret`.
func (s *Store) EnableUserTOTP(ctx context.Context, userID, secret string, scratchHashes []string) error {
	scratch, err := json.Marshal(scratchHashes)
	if err != nil {
		return fmt.Errorf("store: user %q: encode scratch codes: %w", userID, err)
	}
	if secret, err = s.sealTOTP(secret); err != nil {
		return fmt.Errorf("store: user %q: seal TOTP secret: %w", userID, err)
	}
	return s.execUser(ctx, userID,
		`UPDATE users SET totp_secret = ?, totp_pending = '', totp_pending_by = '', totp_scratch = ?, updated_at = ? WHERE id = ?`,
		secret, string(scratch), time.Now().Unix(), userID)
}

// DisableUserTOTP removes the second factor entirely (only allowed when MFA is
// not mandatory for the user - the handler enforces that).
func (s *Store) DisableUserTOTP(ctx context.Context, userID string) error {
	return s.execUser(ctx, userID,
		`UPDATE users SET totp_secret = '', totp_pending = '', totp_pending_by = '', totp_scratch = '[]', updated_at = ? WHERE id = ?`,
		time.Now().Unix(), userID)
}

// ConsumeScratch checks a backup code against the stored hashes and, on a
// match, burns it (single use - MFA-01). Reports whether the code was valid.
//
// The burn is a compare-and-swap: the list is written back only if it is still
// the one that was read. Read-then-write let two requests carrying the same
// code both find it and both succeed - a single-use code spent twice. When the
// list moved meanwhile (another code burnt), it is read again.
func (s *Store) ConsumeScratch(ctx context.Context, userID, code string) (bool, error) {
	want := mfa.HashScratch(code)
	for range 5 {
		var raw string
		if err := s.db.QueryRowContext(ctx,
			`SELECT totp_scratch FROM users WHERE id = ?`, userID).Scan(&raw); err != nil {
			return false, fmt.Errorf("store: get TOTP for user %q: %w", userID, err)
		}
		var hashes []string
		if raw != "" {
			if err := json.Unmarshal([]byte(raw), &hashes); err != nil {
				return false, fmt.Errorf("store: user %q: bad scratch codes: %w", userID, err)
			}
		}
		remaining := make([]string, 0, len(hashes))
		matched := false
		for _, h := range hashes {
			if !matched && h == want {
				matched = true
				continue
			}
			remaining = append(remaining, h)
		}
		if !matched {
			return false, nil
		}
		scratch, err := json.Marshal(remaining)
		if err != nil {
			return false, fmt.Errorf("store: user %q: encode scratch codes: %w", userID, err)
		}
		res, err := s.db.ExecContext(ctx,
			`UPDATE users SET totp_scratch = ?, updated_at = ? WHERE id = ? AND totp_scratch = ?`,
			string(scratch), time.Now().Unix(), userID, raw)
		if err != nil {
			return false, fmt.Errorf("store: update TOTP for user %q: %w", userID, err)
		}
		if n, _ := res.RowsAffected(); n == 1 {
			return true, nil
		}
	}
	return false, fmt.Errorf("store: user %q: the backup codes kept changing while one was being used; try again", userID)
}

// ClaimTOTPStep records that a code of time step was just accepted for the
// account, and reports false when a code of that step or a later one already
// was: the same code, or an older one, typed again. One conditional UPDATE,
// so two requests carrying the same code cannot both claim it.
func (s *Store) ClaimTOTPStep(ctx context.Context, userID string, step int64) (bool, error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE users SET totp_last_step = ? WHERE id = ? AND totp_last_step < ?`,
		step, userID, step)
	if err != nil {
		return false, fmt.Errorf("store: record the TOTP step of user %q: %w", userID, err)
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// execUser runs an UPDATE that must hit exactly one user row.
func (s *Store) execUser(ctx context.Context, userID, query string, args ...any) error {
	res, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("store: update TOTP for user %q: %w", userID, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("store: update TOTP for user %q: %w", userID, sql.ErrNoRows)
	}
	return nil
}

// MFARequiredForUser reports whether the user must have a second factor
// (MFA-04). The policy is resolvable BEFORE tenant selection - which the login
// flow needs (AUTH-05 runs MFA first) - so it walks only user -> global: the
// per-user override ("true"/"false") wins, otherwise the gateway-wide setting.
// There is deliberately no tenant level: the tenant is unknown at the MFA step.
func (s *Store) MFARequiredForUser(ctx context.Context, userID string) (bool, error) {
	u, err := s.GetUserByID(ctx, userID)
	if err != nil {
		return false, err
	}
	switch u.MFARequired {
	case "true":
		return true, nil
	case "false":
		return false, nil
	}
	return s.globalMFARequired(ctx)
}

// globalMFARequired reads the gateway-wide policy. Only a key never written
// means "not required" (an older database, a gateway nobody configured). Any
// other failure - the database not answering, a value that does not read -
// is returned: answering "not required" there let a password alone through
// on a gateway that demands a second factor.
func (s *Store) globalMFARequired(ctx context.Context) (bool, error) {
	var required bool
	if err := s.GetSetting(ctx, SettingMFARequired, &required); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, fmt.Errorf("store: the gateway-wide MFA policy could not be read: %w", err)
	}
	return required, nil
}

// ---- trusted browsers (MFA-03) ----

// TrustedBrowser is a browser the user marked as trusted after an MFA success:
// while it is unexpired the login skips the TOTP challenge. Only the token hash
// is persisted; this shape (no hash) is what the profile lists.
type TrustedBrowser struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	CreatedAt int64  `json:"createdAt"`
	ExpiresAt int64  `json:"expiresAt"`
}

// TrustedBrowserPolicy is the gateway-wide trusted-browser setting: whether
// users may skip the TOTP challenge on a remembered browser, and for how long
// (ISO-8601, e.g. "P7D"). Resolved globally because the MFA step runs before
// tenant selection (AUTH-05) - a per-tenant override would need a re-challenge.
type TrustedBrowserPolicy struct {
	Allowed bool   `json:"allowed"`
	TTL     string `json:"ttl"`
}

// GetTrustedBrowserPolicy reads the policy, defaulting to disabled with a 7-day
// TTL if unset (an older database never surprises with trust it never granted).
func (s *Store) GetTrustedBrowserPolicy(ctx context.Context) (TrustedBrowserPolicy, error) {
	var p TrustedBrowserPolicy
	if err := s.GetSetting(ctx, SettingTrustedBrowser, &p); err != nil {
		return TrustedBrowserPolicy{TTL: "P7D"}, nil
	}
	if p.TTL == "" {
		p.TTL = "P7D"
	}
	return p, nil
}

// AddTrustedBrowser records a trusted browser by its token hash and expiry.
func (s *Store) AddTrustedBrowser(ctx context.Context, id, userID, tokenHash, label string, expiresAt int64) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO trusted_browsers (id, user_id, token_hash, label, created_at, expires_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		id, userID, tokenHash, label, time.Now().Unix(), expiresAt)
	if err != nil {
		return fmt.Errorf("store: add trusted browser for %q: %w", userID, err)
	}
	return nil
}

// IsBrowserTrusted reports whether the token hash names a live trusted browser
// for the user (present and unexpired at now).
func (s *Store) IsBrowserTrusted(ctx context.Context, userID, tokenHash string, now int64) (bool, error) {
	var expires int64
	switch err := s.db.QueryRowContext(ctx,
		`SELECT expires_at FROM trusted_browsers WHERE user_id = ? AND token_hash = ?`,
		userID, tokenHash).Scan(&expires); err {
	case nil:
		return now < expires, nil
	case sql.ErrNoRows:
		return false, nil
	default:
		return false, fmt.Errorf("store: check trusted browser: %w", err)
	}
}

// TrustedBrowserIDByHash maps a live trust-token hash to its row id - the
// profile badges "this browser" through it.
func (s *Store) TrustedBrowserIDByHash(ctx context.Context, userID, tokenHash string, now int64) (string, error) {
	var id string
	err := s.db.QueryRowContext(ctx,
		`SELECT id FROM trusted_browsers WHERE user_id = ? AND token_hash = ? AND expires_at > ?`,
		userID, tokenHash, now).Scan(&id)
	if err != nil {
		return "", fmt.Errorf("store: trusted browser lookup for %q: %w", userID, err)
	}
	return id, nil
}

// ListTrustedBrowsers returns the user's trusted browsers, newest first.
func (s *Store) ListTrustedBrowsers(ctx context.Context, userID string) ([]TrustedBrowser, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, label, created_at, expires_at FROM trusted_browsers
		 WHERE user_id = ? ORDER BY created_at DESC`, userID)
	if err != nil {
		return nil, fmt.Errorf("store: list trusted browsers for %q: %w", userID, err)
	}
	defer func() { _ = rows.Close() }()
	var out []TrustedBrowser
	for rows.Next() {
		var b TrustedBrowser
		if err := rows.Scan(&b.ID, &b.Label, &b.CreatedAt, &b.ExpiresAt); err != nil {
			return nil, fmt.Errorf("store: scan trusted browser: %w", err)
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// RevokeTrustedBrowser deletes one of the user's trusted browsers (scoped by
// user so nobody revokes another's), reporting whether it existed.
func (s *Store) RevokeTrustedBrowser(ctx context.Context, userID, id string) (bool, error) {
	res, err := s.db.ExecContext(ctx,
		`DELETE FROM trusted_browsers WHERE id = ? AND user_id = ?`, id, userID)
	if err != nil {
		return false, fmt.Errorf("store: revoke trusted browser %q: %w", id, err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// RevokeAllTrustedBrowsers clears every trusted browser for a user - used when
// the second factor is replaced or removed, so old trust never skips a new one.
func (s *Store) RevokeAllTrustedBrowsers(ctx context.Context, userID string) error {
	if _, err := s.db.ExecContext(ctx,
		`DELETE FROM trusted_browsers WHERE user_id = ?`, userID); err != nil {
		return fmt.Errorf("store: revoke trusted browsers for %q: %w", userID, err)
	}
	return nil
}

// PurgeExpiredTrustedBrowsers removes lapsed trusts (periodic upkeep).
func (s *Store) PurgeExpiredTrustedBrowsers(ctx context.Context, now int64) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM trusted_browsers WHERE expires_at <= ?`, now)
	if err != nil {
		return 0, fmt.Errorf("store: purge trusted browsers: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// TOTP secrets at rest (SEC-06).
//
// A TOTP secret is a password that never changes: whoever reads it computes
// every code the account will ever accept, and the account's owner has no
// way to know. So it is sealed with the vault's key, like a vault secret,
// and a copied database - a snapshot, a backup, a dump - holds codes nobody
// can compute. The marker tells a sealed value from one written before.

// sealedTOTP prefixes a sealed secret.
const sealedTOTP = "sealed:"

func (s *Store) sealTOTP(secret string) (string, error) {
	if secret == "" || strings.HasPrefix(secret, sealedTOTP) {
		return secret, nil
	}
	blob, err := s.vaultCipher.Seal(secret)
	if err != nil {
		return "", err
	}
	return sealedTOTP + blob, nil
}

func (s *Store) openTOTP(stored string) (string, error) {
	blob, sealed := strings.CutPrefix(stored, sealedTOTP)
	if !sealed {
		return stored, nil
	}
	return s.vaultCipher.Open(blob)
}

// sealStoredTOTP seals every secret still stored in clear: those written
// before secrets were sealed. Run at every start, once the key is known; a
// row is only rewritten if it still holds the value read, so two nodes
// starting together do not seal one secret twice.
func (s *Store) sealStoredTOTP(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, totp_secret, totp_pending FROM users
		 WHERE (totp_secret != '' AND totp_secret NOT LIKE 'sealed:%')
		    OR (totp_pending != '' AND totp_pending NOT LIKE 'sealed:%')`)
	if err != nil {
		return fmt.Errorf("store: find TOTP secrets in clear: %w", err)
	}
	type inClear struct{ id, secret, pending string }
	var found []inClear
	for rows.Next() {
		var c inClear
		if err := rows.Scan(&c.id, &c.secret, &c.pending); err != nil {
			_ = rows.Close()
			return err
		}
		found = append(found, c)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("store: find TOTP secrets in clear: %w", err)
	}
	_ = rows.Close()
	for _, c := range found {
		secret, err := s.sealTOTP(c.secret)
		if err != nil {
			return err
		}
		pending, err := s.sealTOTP(c.pending)
		if err != nil {
			return err
		}
		if _, err := s.db.ExecContext(ctx,
			`UPDATE users SET totp_secret = ?, totp_pending = ? WHERE id = ? AND totp_secret = ? AND totp_pending = ?`,
			secret, pending, c.id, c.secret, c.pending); err != nil {
			return fmt.Errorf("store: seal TOTP secret of user %q: %w", c.id, err)
		}
	}
	return nil
}
