package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	netmail "net/mail"
	"sort"
	"strings"
	"time"

	"github.com/softwarity/meerkat/internal/mail"
	"github.com/softwarity/meerkat/internal/vault"
)

// Outbound e-mail + self-registration (NOTIF-01, AUTH-12): the SMTP config is a
// gateway-wide setting; self-registration is a policy PER PROVIDER (local
// only today - external providers will carry their own knob).

// GetSMTP reads the SMTP config; an unset key means "not configured" (zero
// value), which mail.Send refuses explicitly. Vault references (${name}) are
// expanded here, so the stored setting keeps the reference and the password
// never sits in the settings table.
//
// The two halves resolve in THEIR OWN scope, matching who owns them. The relay
// (host, credentials AND the sender address, which providers tie to the
// authenticated account) is infrastructure; only the display name is the
// application's. Resolving the relay's password against the app scope would let
// an app admin decide what the relay authenticates with.
func (s *Store) GetSMTP(ctx context.Context) mail.Config {
	cfg := s.RawSMTP(ctx)
	cfg.Host, cfg.Username, cfg.Password = s.expandRelay(ctx, cfg.Host, cfg.Username, cfg.Password)
	if values, err := s.VaultValues(ctx, vault.ScopeInfra); err == nil {
		cfg.From, _ = vault.Expand(cfg.From, func(n string) (string, bool) { v, ok := values[n]; return v, ok })
	}
	if values, err := s.VaultValues(ctx, vault.ScopeApp); err == nil {
		cfg.FromName, _ = vault.Expand(cfg.FromName, func(n string) (string, bool) { v, ok := values[n]; return v, ok })
	}
	// The display name in front of the address IS the application's name.
	// It used to be typed a second time, in its own box, next to a subject
	// line that already read "Reset your <application> password" - two names
	// for one identity, free to disagree, and they did.
	var brand Branding
	if err := s.GetSetting(ctx, SettingBranding, &brand); err == nil && brand.AppName != "" {
		cfg.FromName = brand.AppName
	}
	return cfg
}

// RawSMTP reads the relay AS STORED, references unexpanded. It is what the
// admin screen must be served: a form showing the resolved value would send
// that value back on the next save and quietly replace the reference with the
// secret itself - the screen would eat the very thing it is meant to display.
func (s *Store) RawSMTP(ctx context.Context) mail.Config {
	var cfg mail.Config
	_ = s.GetSetting(ctx, SettingSMTP, &cfg)
	return cfg
}

// ExpandRelay resolves the INFRA-scope references of a mail relay's transport
// fields. Exported so a relay can be TESTED before being saved: the form may
// carry "${smtp-password}", which has to become the real secret to connect.
func (s *Store) ExpandRelay(ctx context.Context, host, username, password string) (string, string, string) {
	return s.expandRelay(ctx, host, username, password)
}

// ExpandInfra resolves the INFRA-scope references of one value (the relay's
// sender address, tested before being saved like the rest of the transport).
func (s *Store) ExpandInfra(ctx context.Context, value string) string {
	values, err := s.VaultValues(ctx, vault.ScopeInfra)
	if err != nil {
		return value
	}
	out, _ := vault.Expand(value, func(n string) (string, bool) { v, ok := values[n]; return v, ok })
	return out
}

func (s *Store) expandRelay(ctx context.Context, host, username, password string) (string, string, string) {
	values, err := s.VaultValues(ctx, vault.ScopeInfra)
	if err != nil {
		return host, username, password
	}
	lookup := func(name string) (string, bool) {
		v, ok := values[name]
		return v, ok
	}
	host, _ = vault.Expand(host, lookup)
	username, _ = vault.Expand(username, lookup)
	password, _ = vault.Expand(password, lookup)
	return host, username, password
}

// RegistrationPolicy says who may create their own account (AUTH-12).
// Everything ships CLOSED: opening self-registration is an explicit admin act.
type RegistrationPolicy struct {
	// Enabled is the MASTER switch: off, no first arrival creates an account
	// anywhere, whatever an authority says on its own. Which authorities may
	// create one is each authority's own AutoCreate, the local sign-up form
	// included - the question was always the same one, asked per door.
	Enabled bool `json:"enabled"`
	// ConfirmHours is how long a mailed confirmation link lives - the one
	// that finishes a sign-up and the one that confirms a new address
	// (AUTH-22). One of ConfirmChoices: each has its own sentence in every
	// language, since "48 hours" is not "24 hours" with another number in all
	// of them. 0 reads as the default.
	ConfirmHours int `json:"confirmHours,omitempty"`
}

// ConfirmChoices are the lifetimes a confirmation link may be given, in hours.
var ConfirmChoices = []int{24, 48, 168}

// DefaultConfirmHours is a day: long enough for a mail read the next morning.
const DefaultConfirmHours = 24

// SanitizeRegistration refuses a lifetime that has no sentence to say it.
func SanitizeRegistration(p *RegistrationPolicy) error {
	if p.ConfirmHours == 0 {
		return nil
	}
	for _, h := range ConfirmChoices {
		if p.ConfirmHours == h {
			return nil
		}
	}
	return fmt.Errorf("confirmHours %d: expected one of %v", p.ConfirmHours, ConfirmChoices)
}

// GetRegistrationPolicy reads the policy; a missing key means all closed.
func (s *Store) GetRegistrationPolicy(ctx context.Context) RegistrationPolicy {
	var p RegistrationPolicy
	_ = s.GetSetting(ctx, SettingRegistration, &p)
	if SanitizeRegistration(&p) != nil || p.ConfirmHours == 0 {
		p.ConfirmHours = DefaultConfirmHours
	}
	return p
}

// Who may still sign in with a local password is no longer a setting of its
// own (AUTH-24): the accounts held here are an AUTHORITY in the list, and
// closing that door is disabling it - see ProviderLocal and LocalSignInEnabled.

// RateLimitPolicy throttles the unauthenticated credential endpoints
// (SEC-10, AUTH-11): failed sign-ins per IP+account and per account, wrong
// TOTP codes per account. Zero attempts disables a limiter (debug); missing
// fields take the defaults.
type RateLimitPolicy struct {
	// LoginAttempts: FAILED sign-ins tolerated per IP+username within
	// LoginWindow before /login answers 429. A success clears the counter.
	LoginAttempts int    `json:"loginAttempts"`
	LoginWindow   string `json:"loginWindow"` // ISO-8601 duration
	// TotpAttempts: wrong TOTP codes tolerated per account within the login
	// window before the challenge answers 429.
	TotpAttempts int `json:"totpAttempts"`
	// ResetAttempts: password-reset requests tolerated per IP within the login
	// window (AUTH-21). Its own counter: it used to share the registration's,
	// fixed at five, so a busy sign-up page throttled resets and the other way
	// round. 0 is not "off" - a form that mails a link always has a limit - and
	// reads as the default.
	ResetAttempts int `json:"resetAttempts,omitempty"`
	// AccountAttempts: FAILED sign-ins tolerated on one ACCOUNT, from any
	// address, within LoginWindow - past it the sign-in page asks for the
	// picture code as well, and the account's owner is told by mail. Never a
	// lockout: the right password and the right code still come in.
	//
	// The per-address counter above cannot see an attacker who spreads
	// guesses over many addresses (a botnet, a rotating proxy pool): each
	// address stays under its own budget forever. This one counts what they
	// all have in common, the name they are trying.
	//
	// Not omitempty, and 0 really is "off": a policy saved before the field
	// existed has no key at all, and GetRateLimitPolicy gives it the default.
	AccountAttempts int `json:"accountAttempts"`
}

// DefaultResetAttempts is the reset requests allowed per address and window
// when nobody chose.
const DefaultResetAttempts = 5

// DefaultAccountAttempts is the failures one account takes, from anywhere,
// before its sign-in asks for the picture code.
const DefaultAccountAttempts = 5

// GetRateLimitPolicy reads the policy, filling defaults for missing pieces.
func (s *Store) GetRateLimitPolicy(ctx context.Context) RateLimitPolicy {
	p := RateLimitPolicy{LoginAttempts: 10, LoginWindow: "PT15M", TotpAttempts: 5,
		ResetAttempts: DefaultResetAttempts, AccountAttempts: DefaultAccountAttempts}
	// Decoded OVER the default for the account counter: a policy stored
	// before it existed carries no key for it, and must get the protection
	// rather than a zero that reads as "off".
	stored := RateLimitPolicy{AccountAttempts: DefaultAccountAttempts}
	if err := s.GetSetting(ctx, SettingRateLimit, &stored); err == nil {
		p = stored
		if p.LoginWindow == "" {
			p.LoginWindow = "PT15M"
		}
		if p.ResetAttempts <= 0 {
			p.ResetAttempts = DefaultResetAttempts
		}
	}
	return p
}

// ---- one-shot e-mail tokens (confirmation now, password reset later) ----

// PutEmailToken stores a one-shot token by HASH for a user and purpose.
func (s *Store) PutEmailToken(ctx context.Context, tokenHash, userID, purpose string, expiresAt int64) error {
	return s.PutEmailTokenWith(ctx, tokenHash, userID, purpose, "", expiresAt)
}

// PutEmailTokenWith stores a token carrying a payload - the new address of a
// change waiting for its confirmation (AUTH-22).
func (s *Store) PutEmailTokenWith(ctx context.Context, tokenHash, userID, purpose, payload string, expiresAt int64) error {
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO email_tokens (token_hash, user_id, purpose, expires_at, payload) VALUES (?, ?, ?, ?, ?)`,
		tokenHash, userID, purpose, expiresAt, payload); err != nil {
		return fmt.Errorf("store: put email token for %q: %w", userID, err)
	}
	return nil
}

// PeekEmailToken checks a token WITHOUT consuming it - the reset link's GET
// must survive the mail scanners that prefetch URLs; only the POST consumes.
func (s *Store) PeekEmailToken(ctx context.Context, tokenHash, purpose string, now int64) (string, error) {
	var userID string
	var expires int64
	err := s.db.QueryRowContext(ctx,
		`SELECT user_id, expires_at FROM email_tokens WHERE token_hash = ? AND purpose = ?`,
		tokenHash, purpose).Scan(&userID, &expires)
	if err != nil {
		return "", fmt.Errorf("store: email token lookup: %w", err)
	}
	if now >= expires {
		return "", fmt.Errorf("store: email token expired")
	}
	return userID, nil
}

// TakeEmailToken consumes a live token (one shot), returning its user.
func (s *Store) TakeEmailToken(ctx context.Context, tokenHash, purpose string, now int64) (string, error) {
	var userID string
	var expires int64
	err := s.db.QueryRowContext(ctx,
		`SELECT user_id, expires_at FROM email_tokens WHERE token_hash = ? AND purpose = ?`,
		tokenHash, purpose).Scan(&userID, &expires)
	if err != nil {
		return "", fmt.Errorf("store: email token lookup: %w", err)
	}
	if _, err := s.db.ExecContext(ctx,
		`DELETE FROM email_tokens WHERE token_hash = ?`, tokenHash); err != nil {
		return "", fmt.Errorf("store: burn email token: %w", err)
	}
	if now >= expires {
		return "", fmt.Errorf("store: email token expired")
	}
	return userID, nil
}

// MFAEmailOTPEnabled reports whether the second-factor-by-mail fallback is
// switched on (MFA-02). A setting nobody saved and one that cannot be read look
// the same to the login flow - both mean "off", the safe answer.
func (s *Store) MFAEmailOTPEnabled(ctx context.Context) bool {
	var on bool
	_ = s.GetSetting(ctx, SettingMFAEmailOTP, &on)
	return on
}

// PhoneApprovalEnabled reports whether a sign-in may be approved on the
// paired phone (MOBILE-06). Unsaved and unreadable both mean off.
func (s *Store) PhoneApprovalEnabled(ctx context.Context) bool {
	var on bool
	_ = s.GetSetting(ctx, SettingMFAPhoneApproval, &on)
	return on
}

// EmailSigninEnabled reports whether signing in with a mailed code is open
// (AUTH-16). Unsaved and unreadable look the same to the login flow - both
// mean off, which is the safe answer for a door that replaces a password.
func (s *Store) EmailSigninEnabled(ctx context.Context) bool {
	var on bool
	_ = s.GetSetting(ctx, SettingEmailSignin, &on)
	return on
}

// ClearEmailTokens drops every live token of a purpose for one user - called
// before a fresh MFA code is mailed, so a pile of old codes cannot accumulate
// and only the latest one works.
func (s *Store) ClearEmailTokens(ctx context.Context, userID, purpose string) error {
	if _, err := s.db.ExecContext(ctx,
		`DELETE FROM email_tokens WHERE user_id = ? AND purpose = ?`, userID, purpose); err != nil {
		return fmt.Errorf("store: clear %s tokens for %q: %w", purpose, userID, err)
	}
	return nil
}

// MarkEmailVerified flips the user's address to verified.
func (s *Store) MarkEmailVerified(ctx context.Context, userID string) error {
	return s.execUser(ctx, userID,
		`UPDATE users SET email_verified = ?, updated_at = ? WHERE id = ?`, true,
		time.Now().Unix(), userID)
}

// UserIDByEmail resolves an e-mail to its account, sql.ErrNoRows when free.
func (s *Store) UserIDByEmail(ctx context.Context, email string) (string, error) {
	var id string
	err := s.db.QueryRowContext(ctx,
		`SELECT id FROM users WHERE LOWER(email) = LOWER(?)`, email).Scan(&id)
	if err != nil {
		if err == sql.ErrNoRows {
			return "", err
		}
		return "", fmt.Errorf("store: user by email: %w", err)
	}
	return id, nil
}

// UserIDByAnyEmail resolves an address to the account that holds it, as its
// own address or as one of its other addresses (AUTH-26); sql.ErrNoRows when
// nobody does. It is what RECOGNISES a person an authority vouches for, and
// what says an address is taken. Mail is another matter: a reset or a sign-in
// link goes to the account's own address, found by UserIDByEmail.
func (s *Store) UserIDByAnyEmail(ctx context.Context, email string) (string, error) {
	if id, err := s.UserIDByEmail(ctx, email); err == nil || err != sql.ErrNoRows {
		return id, err
	}
	var id string
	err := s.db.QueryRowContext(ctx,
		`SELECT user_id FROM user_emails WHERE email = ?`, normalEmail(email)).Scan(&id)
	if err != nil {
		if err == sql.ErrNoRows {
			return "", err
		}
		return "", fmt.Errorf("store: user by other email: %w", err)
	}
	return id, nil
}

func normalEmail(email string) string { return strings.ToLower(strings.TrimSpace(email)) }

// OtherEmail is one of the other addresses of an account, and whether the
// person proved it is theirs.
type OtherEmail struct {
	Email     string `json:"email"`
	Confirmed bool   `json:"confirmed"`
}

// MaxOtherEmails bounds the other addresses of one account: each is a name
// the account answers to at an authority, and nobody has more than a handful.
const MaxOtherEmails = 5

// ErrTooManyEmails is returned when an account already holds MaxOtherEmails.
var ErrTooManyEmails = fmt.Errorf("an account holds at most %d other addresses", MaxOtherEmails)

// EmailHolder says who an address designates and on what footing: the
// account's own address, one of its others the person confirmed, or one
// nobody has proved yet. sql.ErrNoRows when nobody holds it.
func (s *Store) EmailHolder(ctx context.Context, email string) (userID string, own, confirmed bool, err error) {
	if id, err := s.UserIDByEmail(ctx, email); err == nil {
		return id, true, false, nil
	} else if err != sql.ErrNoRows {
		return "", false, false, err
	}
	err = s.db.QueryRowContext(ctx,
		`SELECT user_id, confirmed FROM user_emails WHERE email = ?`, normalEmail(email)).Scan(&userID, &confirmed)
	if err != nil {
		if err == sql.ErrNoRows {
			return "", false, false, err
		}
		return "", false, false, fmt.Errorf("store: holder of an address: %w", err)
	}
	return userID, false, confirmed, nil
}

// UserEmailRows lists the other addresses of an account with their state,
// sorted.
func (s *Store) UserEmailRows(ctx context.Context, userID string) ([]OtherEmail, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT email, confirmed FROM user_emails WHERE user_id = ? ORDER BY email`, userID)
	if err != nil {
		return nil, fmt.Errorf("store: other emails of %q: %w", userID, err)
	}
	defer func() { _ = rows.Close() }()
	out := []OtherEmail{}
	for rows.Next() {
		var e OtherEmail
		if err := rows.Scan(&e.Email, &e.Confirmed); err != nil {
			return nil, fmt.Errorf("store: other emails of %q: %w", userID, err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// ConfirmUserEmail records that the person proved an address is theirs: the
// address becomes one of the account's others if it was not, and is marked
// confirmed either way. Refused when it is the account's own address, when
// another account holds it, or when the account is full.
func (s *Store) ConfirmUserEmail(ctx context.Context, userID, email string) error {
	email = normalEmail(email)
	if a, err := netmail.ParseAddress(email); err != nil || a.Address != email {
		return fmt.Errorf("%q is not an e-mail address", email)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: confirm an address: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var holder string
	err = tx.QueryRowContext(ctx, `SELECT id FROM users WHERE LOWER(email) = ?`, email).Scan(&holder)
	if err == nil {
		if holder == userID {
			return fmt.Errorf("%q is already this account's own address", email)
		}
		return fmt.Errorf("%q: %w", email, ErrEmailTaken)
	}
	if err != sql.ErrNoRows {
		return fmt.Errorf("store: confirm an address: %w", err)
	}
	err = tx.QueryRowContext(ctx, `SELECT user_id FROM user_emails WHERE email = ?`, email).Scan(&holder)
	switch {
	case err == nil && holder != userID:
		return fmt.Errorf("%q: %w", email, ErrEmailTaken)
	case err == nil:
		if _, err := tx.ExecContext(ctx, `UPDATE user_emails SET confirmed = ? WHERE email = ?`, true, email); err != nil {
			return fmt.Errorf("store: confirm an address: %w", err)
		}
	case err == sql.ErrNoRows:
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM user_emails WHERE user_id = ?`, userID).Scan(&n); err != nil {
			return fmt.Errorf("store: confirm an address: %w", err)
		}
		if n >= MaxOtherEmails {
			return ErrTooManyEmails
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO user_emails (email, user_id, created_at, confirmed) VALUES (?, ?, ?, ?)`,
			email, userID, time.Now().Unix(), true); err != nil {
			return fmt.Errorf("store: confirm an address: %w", err)
		}
	default:
		return fmt.Errorf("store: confirm an address: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM user_email_asks WHERE user_id = ? AND email = ?`, userID, email); err != nil {
		return fmt.Errorf("store: confirm an address: %w", err)
	}
	return tx.Commit()
}

// AskUserEmail notes that the person asked to add an address they have not
// proved yet. It holds nothing: the address stays free until somebody proves
// it. Asking twice is asking once.
func (s *Store) AskUserEmail(ctx context.Context, userID, email string) error {
	email = normalEmail(email)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: ask for an address: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var n int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM user_email_asks WHERE user_id = ? AND email = ?`, userID, email).Scan(&n); err != nil {
		return fmt.Errorf("store: ask for an address: %w", err)
	}
	if n == 0 {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO user_email_asks (user_id, email, created_at) VALUES (?, ?, ?)`, userID, email, time.Now().Unix()); err != nil {
			return fmt.Errorf("store: ask for an address: %w", err)
		}
	}
	return tx.Commit()
}

// UserEmailAsks lists the addresses the person asked to add and has not
// proved yet, sorted.
func (s *Store) UserEmailAsks(ctx context.Context, userID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT email FROM user_email_asks WHERE user_id = ? ORDER BY email`, userID)
	if err != nil {
		return nil, fmt.Errorf("store: addresses asked by %q: %w", userID, err)
	}
	defer func() { _ = rows.Close() }()
	out := []string{}
	for rows.Next() {
		var e string
		if err := rows.Scan(&e); err != nil {
			return nil, fmt.Errorf("store: addresses asked by %q: %w", userID, err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// DropUserEmailAsk forgets an addition asked for; false when none was
// waiting. The confirmation already mailed then finds nothing to confirm.
func (s *Store) DropUserEmailAsk(ctx context.Context, userID, email string) (bool, error) {
	res, err := s.db.ExecContext(ctx,
		`DELETE FROM user_email_asks WHERE user_id = ? AND email = ?`, userID, normalEmail(email))
	if err != nil {
		return false, fmt.Errorf("store: forget an address asked for: %w", err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// MarkUserEmailConfirmed records the proof of an address the account already
// holds as one of its others; nothing happens when it does not hold it.
func (s *Store) MarkUserEmailConfirmed(ctx context.Context, userID, email string) error {
	if _, err := s.db.ExecContext(ctx,
		`UPDATE user_emails SET confirmed = ? WHERE user_id = ? AND email = ?`, true, userID, normalEmail(email)); err != nil {
		return fmt.Errorf("store: confirm an address: %w", err)
	}
	return nil
}

// RemoveUserEmail takes one of its other addresses off an account; false when
// the account did not hold it.
func (s *Store) RemoveUserEmail(ctx context.Context, userID, email string) (bool, error) {
	res, err := s.db.ExecContext(ctx,
		`DELETE FROM user_emails WHERE user_id = ? AND email = ?`, userID, normalEmail(email))
	if err != nil {
		return false, fmt.Errorf("store: remove an address: %w", err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// UserOtherEmails lists the other addresses of an account, sorted.
func (s *Store) UserOtherEmails(ctx context.Context, userID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT email FROM user_emails WHERE user_id = ? ORDER BY email`, userID)
	if err != nil {
		return nil, fmt.Errorf("store: other emails of %q: %w", userID, err)
	}
	out, err := scanStrings(rows)
	if err != nil {
		return nil, fmt.Errorf("store: other emails of %q: %w", userID, err)
	}
	return out, nil
}

// ErrEmailTaken is returned by SetUserOtherEmails when an address belongs to
// another account; the message names the address.
var ErrEmailTaken = errors.New("address already held by another account")

// SetUserOtherEmails replaces the other addresses of an account, in one
// transaction: what an administrator does. An address added this way is not
// confirmed; one that stays keeps its state. An address is refused when it is not an address, when it is
// the account's own, or when another account holds it - as its own address or
// as one of its others: an address recognises ONE person.
func (s *Store) SetUserOtherEmails(ctx context.Context, userID string, emails []string) ([]string, error) {
	var own string
	if err := s.db.QueryRowContext(ctx, `SELECT email FROM users WHERE id = ?`, userID).Scan(&own); err != nil {
		return nil, fmt.Errorf("store: other emails of %q: %w", userID, err)
	}
	seen := map[string]bool{}
	clean := []string{}
	for _, e := range emails {
		e = normalEmail(e)
		if e == "" || seen[e] {
			continue
		}
		if a, err := netmail.ParseAddress(e); err != nil || a.Address != e {
			return nil, fmt.Errorf("%q is not an e-mail address", e)
		}
		if e == normalEmail(own) {
			return nil, fmt.Errorf("%q is already this account's own address", e)
		}
		seen[e] = true
		clean = append(clean, e)
	}
	sort.Strings(clean)
	if len(clean) > MaxOtherEmails {
		return nil, ErrTooManyEmails
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("store: set other emails: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, e := range clean {
		var holder string
		err := tx.QueryRowContext(ctx,
			`SELECT id FROM users WHERE LOWER(email) = ? AND id <> ?`, e, userID).Scan(&holder)
		if err == sql.ErrNoRows {
			err = tx.QueryRowContext(ctx,
				`SELECT user_id FROM user_emails WHERE email = ? AND user_id <> ?`, e, userID).Scan(&holder)
		}
		if err == nil {
			return nil, fmt.Errorf("%q: %w", e, ErrEmailTaken)
		}
		if err != sql.ErrNoRows {
			return nil, fmt.Errorf("store: set other emails: %w", err)
		}
	}
	// What stays keeps its row, and with it whether the person confirmed it:
	// the list is written whole, and an administrator adding a second
	// address must not undo the proof of the first.
	held := map[string]bool{}
	rows, err := tx.QueryContext(ctx, `SELECT email FROM user_emails WHERE user_id = ?`, userID)
	if err != nil {
		return nil, fmt.Errorf("store: set other emails: %w", err)
	}
	before, err := scanStrings(rows)
	if err != nil {
		return nil, fmt.Errorf("store: set other emails: %w", err)
	}
	for _, e := range before {
		held[e] = true
		if !seen[e] {
			if _, err := tx.ExecContext(ctx, `DELETE FROM user_emails WHERE user_id = ? AND email = ?`, userID, e); err != nil {
				return nil, fmt.Errorf("store: set other emails: %w", err)
			}
		}
	}
	now := time.Now().Unix()
	for _, e := range clean {
		if held[e] {
			continue
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO user_emails (email, user_id, created_at, confirmed) VALUES (?, ?, ?, ?)`, e, userID, now, false); err != nil {
			return nil, fmt.Errorf("store: set other emails: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return clean, nil
}

// ListNotifiableAdmins lists who receives account-management notifications:
// the enabled root and app-admin users that carry an e-mail address (the
// application's identity is app-admin scope - RBAC-05).
func (s *Store) ListNotifiableAdmins(ctx context.Context) ([]User, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+userCols+` FROM users
		 WHERE enabled = ? AND email != '' AND (root = ? OR app_admin = ?)
		 ORDER BY username`, true, true, true)
	if err != nil {
		return nil, fmt.Errorf("store: list notifiable admins: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan admin: %w", err)
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// ListDigestRecipients is who the daily operator digest reaches: enabled
// accounts with an address that administer something the digest is about - root,
// app admins (the accounts section) and infra admins (the vault section). Wider
// than ListNotifiableAdmins, which is the app-identity audience alone.
func (s *Store) ListDigestRecipients(ctx context.Context) ([]User, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+userCols+` FROM users
		 WHERE enabled = ? AND email != '' AND (root = ? OR app_admin = ? OR infra_admin = ?)
		 ORDER BY username`, true, true, true, true)
	if err != nil {
		return nil, fmt.Errorf("store: list digest recipients: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan recipient: %w", err)
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// PurgeExpiredEmailTokens removes lapsed tokens (periodic upkeep).
func (s *Store) PurgeExpiredEmailTokens(ctx context.Context, now int64) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM email_tokens WHERE expires_at <= ?`, now)
	if err != nil {
		return 0, fmt.Errorf("store: purge email tokens: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// PurgeUnconfirmedSelfRegistrations drops self-registered accounts that never
// confirmed their address before the cutoff (abandoned sign-ups).
func (s *Store) PurgeUnconfirmedSelfRegistrations(ctx context.Context, cutoff int64) (int64, error) {
	res, err := s.db.ExecContext(ctx,
		`DELETE FROM users WHERE self_registered = ? AND email_verified = ? AND created_at < ?`, true, false, cutoff)
	if err != nil {
		return 0, fmt.Errorf("store: purge unconfirmed sign-ups: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// SetUserEmail records the address a user gave for THEMSELVES, and marks it
// unverified: it is a claim until something is delivered to it. The caller
// validates the syntax and checks that no other account holds it - this only
// writes.
func (s *Store) SetUserEmail(ctx context.Context, userID, email string) error {
	if err := s.execUser(ctx, userID,
		`UPDATE users SET email = ?, email_verified = ?, updated_at = ? WHERE id = ?`,
		strings.TrimSpace(email), false, time.Now().Unix(), userID); err != nil {
		return err
	}
	// One of the account's other addresses that becomes its own is no longer
	// an OTHER one (AUTH-26).
	if _, err := s.db.ExecContext(ctx,
		`DELETE FROM user_emails WHERE user_id = ? AND email = ?`, userID, normalEmail(email)); err != nil {
		return fmt.Errorf("store: set user email: %w", err)
	}
	if _, err := s.db.ExecContext(ctx,
		`DELETE FROM user_email_asks WHERE user_id = ? AND email = ?`, userID, normalEmail(email)); err != nil {
		return fmt.Errorf("store: set user email: %w", err)
	}
	return nil
}

// PeekEmailTokenPayload reads a live token and its payload WITHOUT consuming
// it: a step that is looked at on every page of a flow and spent once at its
// end.
func (s *Store) PeekEmailTokenPayload(ctx context.Context, tokenHash, purpose string, now int64) (string, string, error) {
	var userID, payload string
	var expires int64
	err := s.db.QueryRowContext(ctx,
		`SELECT user_id, payload, expires_at FROM email_tokens WHERE token_hash = ? AND purpose = ?`,
		tokenHash, purpose).Scan(&userID, &payload, &expires)
	if err != nil {
		return "", "", fmt.Errorf("store: email token: %w", err)
	}
	if expires <= now {
		return "", "", fmt.Errorf("store: email token: expired")
	}
	return userID, payload, nil
}

// TakeEmailTokenPayload consumes a token and returns its account and payload.
// Spent even when expired, like TakeEmailToken: a link is used once, or not.
func (s *Store) TakeEmailTokenPayload(ctx context.Context, tokenHash, purpose string, now int64) (string, string, error) {
	var userID, payload string
	var expires int64
	err := s.db.QueryRowContext(ctx,
		`SELECT user_id, payload, expires_at FROM email_tokens WHERE token_hash = ? AND purpose = ?`,
		tokenHash, purpose).Scan(&userID, &payload, &expires)
	if err != nil {
		return "", "", fmt.Errorf("store: email token: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM email_tokens WHERE token_hash = ?`, tokenHash); err != nil {
		return "", "", fmt.Errorf("store: email token: %w", err)
	}
	if expires < now {
		return "", "", fmt.Errorf("store: email token: expired")
	}
	return userID, payload, nil
}
