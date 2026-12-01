package store

import (
	"context"
	"fmt"
	"time"
)

// The brute-force counter, shared between the gateways (AUTH-11, SEC-10).
//
// It used to be a map on the handler, which had two holes and only one of them
// was about clusters:
//
//   - N gateways meant N counters, so a limit of five attempts was five per
//     node. An attacker spraying a load balancer got the limit multiplied by
//     the very thing that was supposed to make the service sturdier.
//   - a restart forgot everything. Whoever was being throttled was let back in
//     by a deployment, and nobody would ever connect the two.
//
// One row per failed attempt is a lot of rows for something that could be a
// number - and it is still the right shape, because the window SLIDES: a
// counter with a reset time answers "five in the last fifteen minutes" wrongly
// at every boundary, and the rows answer it exactly. They are also cheap where
// it matters: a row is written when a sign-in FAILS, which on a healthy
// installation is rare, and read once per attempt.

// RecordAttempt notes one failed attempt against key.
func (s *Store) RecordAttempt(ctx context.Context, key string) error {
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO login_attempts (key, at) VALUES (?, ?)`, key, time.Now().UnixMilli()); err != nil {
		return fmt.Errorf("store: record attempt: %w", err)
	}
	return nil
}

// CountAttempts is how many failures key has collected since a moment.
func (s *Store) CountAttempts(ctx context.Context, key string, since time.Time) (int, error) {
	var n int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM login_attempts WHERE key = ? AND at > ?`,
		key, since.UnixMilli()).Scan(&n); err != nil {
		return 0, fmt.Errorf("store: count attempts: %w", err)
	}
	return n, nil
}

// ClearAttempts forgives key: a sign-in succeeded.
func (s *Store) ClearAttempts(ctx context.Context, key string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM login_attempts WHERE key = ?`, key); err != nil {
		return fmt.Errorf("store: clear attempts: %w", err)
	}
	return nil
}

// PurgeAttemptsBefore drops what no window can still see. Called from the
// periodic upkeep, under the cluster lock like the rest of it.
func (s *Store) PurgeAttemptsBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM login_attempts WHERE at <= ?`, cutoff.UnixMilli())
	if err != nil {
		return 0, fmt.Errorf("store: purge attempts: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// CountAttemptKeys is how many DIFFERENT keys under prefix collected a failure
// since a moment - the addresses an account was tried from, when each one is
// recorded under prefix+address. A prefix compare and not LIKE: what follows
// the prefix is whatever an address looks like, and LIKE would read its own
// wildcards in it.
func (s *Store) CountAttemptKeys(ctx context.Context, prefix string, since time.Time) (int, error) {
	under, args := s.underPrefix(prefix)
	var n int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(DISTINCT key) FROM login_attempts WHERE `+under+` AND at > ?`,
		append(args, since.UnixMilli())...).Scan(&n); err != nil {
		return 0, fmt.Errorf("store: count attempt keys: %w", err)
	}
	return n, nil
}

// ClearAttemptsPrefix forgives every key under prefix at once: a sign-in that
// succeeds clears the account's addresses with its counter.
func (s *Store) ClearAttemptsPrefix(ctx context.Context, prefix string) error {
	under, args := s.underPrefix(prefix)
	if _, err := s.db.ExecContext(ctx,
		`DELETE FROM login_attempts WHERE `+under, args...); err != nil {
		return fmt.Errorf("store: clear attempts: %w", err)
	}
	return nil
}

// underPrefix is the condition "key starts with prefix", and its arguments.
//
// A RANGE, from the prefix to the first string past every string that starts
// with it: that is what an index on key can answer, where substr(key, ...) has
// to be computed on every row of the table - and the table is largest exactly
// when somebody is hammering the sign-in.
//
// Compared byte by byte, as the prefix test it replaces did. SQLite compares
// text that way already; PostgreSQL compares it in the database's collation,
// where '}' may well sort before '|' and the range would hold nothing - so
// there the comparison names the "C" collation, and an index of that
// collation answers it (postgresIndexesSQL).
//
// A prefix whose last byte cannot be incremented into valid text keeps the
// substr form, which is right on any database, just slower.
func (s *Store) underPrefix(prefix string) (string, []any) {
	upper, ok := prefixSuccessor(prefix)
	switch {
	case !ok:
		return `substr(key, 1, ?) = ?`, []any{len(prefix), prefix}
	case s.db.dialect == dialectPostgres:
		return `key COLLATE "C" >= ? AND key COLLATE "C" < ?`, []any{prefix, upper}
	default:
		return `key >= ? AND key < ?`, []any{prefix, upper}
	}
}

// prefixSuccessor is the smallest string greater than every string that
// starts with prefix: the prefix with its last byte incremented ("acctip|x|"
// gives "acctip|x}"). Only for a last byte that stays ASCII once incremented -
// past it the result would not be valid UTF-8, which PostgreSQL refuses.
func prefixSuccessor(prefix string) (string, bool) {
	if prefix == "" {
		return "", false
	}
	last := prefix[len(prefix)-1]
	if last >= 0x7f {
		return "", false
	}
	return prefix[:len(prefix)-1] + string(rune(last+1)), true
}
