package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"

	"github.com/softwarity/meerkat/internal/tracing"
	"github.com/softwarity/meerkat/internal/vault"
)

// A thin wrapper over database/sql that rebinds the placeholders on the way
// through.
//
// It exists so the queries in this package stay written ONE way. Without it,
// supporting a second database meant editing every call site - and a hundred
// and sixty-nine mechanical edits is a hundred and sixty-nine chances to get
// one wrong, on a change no test would notice until that query ran.
//
// Nothing else is added: no query builder, no logging, no retry. It is a
// translation and a pass-through, and it should stay that - with one exception
// that belongs here for the same reason: it is the ONE place every query goes
// through, so it is where a query becomes a step of the gateway's own work in
// a trace (tracing.Step). That costs an atomic load unless the installation
// asked for the gateway's detail and the request is being recorded.

type database struct {
	*sql.DB
	dialect string
	// paused refuses every write while the gateway is paused (pause.go).
	paused atomic.Bool
}

func (d *database) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	if d.paused.Load() {
		return nil, ErrPaused
	}
	ctx, end := d.step(ctx, query)
	res, err := d.DB.ExecContext(ctx, rebind(d.dialect, query), args...)
	end(err)
	return res, err
}

// QueryContext measures up to the first row being ready: iterating the rest is
// the caller's loop, and a step that stayed open for it would time the caller.
func (d *database) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	ctx, end := d.step(ctx, query)
	rows, err := d.DB.QueryContext(ctx, rebind(d.dialect, query), args...)
	end(err)
	return rows, err
}

func (d *database) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	ctx, end := d.step(ctx, query)
	row := d.DB.QueryRowContext(ctx, rebind(d.dialect, query), args...)
	end(row.Err())
	return row
}

// A WRITE that answers rows - INSERT, UPDATE or DELETE ... RETURNING - is
// still a write, and the pause refuses it like any other. Through the plain
// Query doors it would not be: they only read, so they do not look.

// queryWrite is QueryContext for a write that returns rows.
func (d *database) queryWrite(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	if d.paused.Load() {
		return nil, ErrPaused
	}
	return d.QueryContext(ctx, query, args...)
}

// queryRowWrite is QueryRowContext for a write that returns one row. Its Scan
// answers ErrPaused while the gateway is paused, and nothing is written.
func (d *database) queryRowWrite(ctx context.Context, query string, args ...any) rowScanner {
	if d.paused.Load() {
		return refusedRow{ErrPaused}
	}
	return d.QueryRowContext(ctx, query, args...)
}

// refusedRow is a row that was never asked for.
type refusedRow struct{ err error }

func (r refusedRow) Scan(...any) error { return r.err }

// likeContains is the LIKE pattern for "contains s", with LIKE's own wildcards
// in s taken as themselves: a search for "a_b" or "50%" finds those characters
// rather than any one, or any run. The query writes `LIKE ? ESCAPE '\'`, the
// escape both databases read the same way.
func likeContains(s string) string {
	return "%" + likeEscaper.Replace(s) + "%"
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// scanStrings reads a one-column result into a list, closes it, and says
// whether the whole of it was read: an iteration that stopped on an error is
// an error, never a shorter list.
func scanStrings(rows *sql.Rows) ([]string, error) {
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// step names a query the way OpenTelemetry names a database call - the
// operation and the table, "SELECT users" - with the statement itself as an
// attribute. The statement carries placeholders, never the values, so it says
// what was asked without saying about whom.
func (d *database) step(ctx context.Context, query string) (context.Context, func(error, ...tracing.Attr)) {
	if !tracing.Detail() {
		return ctx, func(error, ...tracing.Attr) {}
	}
	stmt := strings.TrimSpace(query)
	if len(stmt) > 512 {
		stmt = stmt[:512]
	}
	return tracing.Step(ctx, querySummary(stmt),
		tracing.String("db.system.name", dbSystem(d.dialect)),
		tracing.String("db.query.text", stmt))
}

// dbSystem is the dialect in OpenTelemetry's vocabulary.
func dbSystem(dialect string) string {
	if dialect == dialectPostgres {
		return "postgresql"
	}
	return "sqlite"
}

// querySummary is the operation and the table a statement reads or writes:
// SELECT users, INSERT INTO audit_events -> INSERT audit_events. The first word
// is the operation; the table is the word after FROM, INTO or UPDATE.
func querySummary(stmt string) string {
	words := strings.Fields(stmt)
	if len(words) == 0 {
		return "query"
	}
	op := strings.ToUpper(words[0])
	for i, w := range words {
		switch strings.ToUpper(w) {
		case "FROM", "INTO":
			if i+1 < len(words) {
				return op + " " + strings.Trim(words[i+1], "(`\"")
			}
		case "UPDATE":
			if i == 0 && len(words) > 1 {
				return op + " " + strings.Trim(words[1], "(`\"")
			}
		}
	}
	return op
}

func (d *database) Exec(query string, args ...any) (sql.Result, error) {
	if d.paused.Load() {
		return nil, ErrPaused
	}
	return d.DB.Exec(rebind(d.dialect, query), args...)
}

func (d *database) Query(query string, args ...any) (*sql.Rows, error) {
	return d.DB.Query(rebind(d.dialect, query), args...)
}

func (d *database) QueryRow(query string, args ...any) *sql.Row {
	return d.DB.QueryRow(rebind(d.dialect, query), args...)
}

// The same translation on a RESERVED connection. Advisory locks are held by a
// session, so locks.go has to run its queries on one connection rather than on
// the pool - and a query that leaves this package's `?` spelling behind is
// exactly what the guard in dialect_test.go refuses.
func (d *database) execOn(ctx context.Context, c *sql.Conn, query string, args ...any) (sql.Result, error) {
	return c.ExecContext(ctx, rebind(d.dialect, query), args...)
}

func (d *database) queryRowOn(ctx context.Context, c *sql.Conn, query string, args ...any) *sql.Row {
	return c.QueryRowContext(ctx, rebind(d.dialect, query), args...)
}

func (d *database) BeginTx(ctx context.Context, opts *sql.TxOptions) (*transaction, error) {
	if d.paused.Load() {
		return nil, ErrPaused
	}
	t, err := d.DB.BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
	return &transaction{Tx: t, dialect: d.dialect, paused: &d.paused}, nil
}

// transaction is the same translation, inside a transaction.
type transaction struct {
	*sql.Tx
	dialect string
	// paused is the database's: a transaction begun just before the pause is
	// refused at its next write, and its rollback leaves nothing behind.
	paused *atomic.Bool
	// cipher is the master key's, set while a step of the ledger runs: a step
	// may have to seal what an older build stored in clear (v83).
	cipher *vault.Cipher
}

// hasColumn says whether a table has a column, read inside the transaction a
// migration step runs in - the same introspection as columnsOf, per dialect.
func (t *transaction) hasColumn(ctx context.Context, table, column string) (bool, error) {
	query := `SELECT COUNT(*) FROM pragma_table_info(?) WHERE name = ?`
	if t.dialect == dialectPostgres {
		query = `SELECT COUNT(*) FROM information_schema.columns
		         WHERE table_schema = current_schema() AND table_name = ? AND column_name = ?`
	}
	var n int
	if err := t.QueryRowContext(ctx, query, table, column).Scan(&n); err != nil {
		return false, fmt.Errorf("store: columns of %s: %w", table, err)
	}
	return n > 0, nil
}

func (t *transaction) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	if t.paused != nil && t.paused.Load() {
		return nil, ErrPaused
	}
	return t.Tx.ExecContext(ctx, rebind(t.dialect, query), args...)
}

func (t *transaction) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return t.Tx.QueryContext(ctx, rebind(t.dialect, query), args...)
}

func (t *transaction) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return t.Tx.QueryRowContext(ctx, rebind(t.dialect, query), args...)
}

// Reading a database ABOUT itself: the schema version it is at, and the
// columns it holds. Every database answers these, and every one answers them
// differently - SQLite through pragmas, PostgreSQL through information_schema.
//
// This is the whole reason a dialect exists as a concept here. The queries
// that carry the product are portable already (three column types, no vendor
// functions, placeholders aside); it is the questions ABOUT the schema that
// are not.

// Ping asks the database whether it is still answering.
//
// For the READINESS probe and nothing else. A gateway whose store is gone can
// still hold a connection open and still route from the table it compiled at
// startup - so it looks alive from the outside while it can no longer resolve
// a session, read a setting or reload a route. That is the state an
// orchestrator has to be told about, and the only way to find out is to ask.
func (s *Store) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }

// schemaVersion reports the version this database was last migrated to. Zero
// on a database that has never been migrated.
func (d *database) schemaVersion() (int, error) {
	var v int
	switch d.dialect {
	case dialectPostgres:
		// A table rather than a pragma, created on the way in: PostgreSQL has
		// nowhere to hang a number of ours otherwise.
		if _, err := d.DB.Exec(`CREATE TABLE IF NOT EXISTS schema_version (version INTEGER NOT NULL)`); err != nil {
			return 0, fmt.Errorf("store: read schema version: %w", err)
		}
		err := d.DB.QueryRow(`SELECT version FROM schema_version`).Scan(&v)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, nil
		}
		if err != nil {
			return 0, fmt.Errorf("store: read schema version: %w", err)
		}
	default:
		if err := d.DB.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
			return 0, fmt.Errorf("store: read schema version: %w", err)
		}
	}
	return v, nil
}

// setSchemaVersion records the version reached, in a transaction of its own.
func (d *database) setSchemaVersion(v int) error {
	ctx := context.Background()
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: set schema version: %w", err)
	}
	if err := tx.setSchemaVersion(ctx, v); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: set schema version: %w", err)
	}
	return nil
}

// setSchemaVersion records the version reached, inside the transaction.
//
// Inside one, always: on PostgreSQL the number is a row that is replaced, and
// a replacement done as two statements leaves a moment with no row at all -
// which reads as version zero, a NEW database, to whoever looks then. And a
// ledger step records its version in its own transaction, so a crash between
// the step and the record cannot make the next start run the step again.
//
// SQLite's pragma is transactional too: the number lives in the file header,
// which is written with the rest of the transaction.
func (t *transaction) setSchemaVersion(ctx context.Context, v int) error {
	switch t.dialect {
	case dialectPostgres:
		if _, err := t.ExecContext(ctx, `DELETE FROM schema_version`); err != nil {
			return fmt.Errorf("store: set schema version: %w", err)
		}
		// Through the wrapper, with the placeholder every query in this
		// package is written with - the rule holds inside the dialect too.
		if _, err := t.ExecContext(ctx, `INSERT INTO schema_version (version) VALUES (?)`, v); err != nil {
			return fmt.Errorf("store: set schema version: %w", err)
		}
	default:
		// Interpolated, and it has to be: a pragma takes no parameters. The
		// value is a constant of this build, never anything a caller supplies.
		if _, err := t.ExecContext(ctx, fmt.Sprintf(`PRAGMA user_version = %d`, v)); err != nil {
			return fmt.Errorf("store: set schema version: %w", err)
		}
	}
	return nil
}

// tableNames lists the tables this database holds.
func (d *database) tableNames() ([]string, error) {
	query := `SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'`
	if d.dialect == dialectPostgres {
		query = `SELECT table_name FROM information_schema.tables
		         WHERE table_schema = current_schema() AND table_type = 'BASE TABLE'`
	}
	rows, err := d.DB.Query(query)
	if err != nil {
		return nil, fmt.Errorf("store: list tables: %w", err)
	}
	out, err := scanStrings(rows)
	if err != nil {
		return nil, fmt.Errorf("store: list tables: %w", err)
	}
	return out, nil
}

// columnsOf describes one table's columns, in the shape ALTER TABLE ADD COLUMN
// needs to rebuild a missing one.
func (d *database) columnsOf(table string) ([]column, error) {
	query := `SELECT name, type, "notnull", dflt_value FROM pragma_table_info(?)`
	if d.dialect == dialectPostgres {
		query = `SELECT column_name, data_type, is_nullable = 'NO', column_default
		         FROM information_schema.columns
		         WHERE table_schema = current_schema() AND table_name = ?
		         ORDER BY ordinal_position`
	}
	rows, err := d.Query(query, table)
	if err != nil {
		return nil, fmt.Errorf("store: columns of %s: %w", table, err)
	}
	defer func() { _ = rows.Close() }()
	var out []column
	for rows.Next() {
		var c column
		if err := rows.Scan(&c.name, &c.dataType, &c.notNull, &c.dflt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// openPostgres opens the external database and applies the same schema.
//
// The same schema, literally: every column type in it is spelled the same on
// both sides, which is what the boolean pass bought. What differs is answered
// by the dialect - placeholders, the schema version, introspection - and
// nothing else had to be written twice.
func openPostgres(dataDir, url string, check MigrationCheck) (*Store, error) {
	if dialExternal == nil {
		return nil, ErrExternalDatabase
	}
	raw, err := dialExternal(url)
	if err != nil {
		return nil, fmt.Errorf("store: open database: %w", err)
	}
	if err := raw.Ping(); err != nil {
		_ = raw.Close()
		return nil, fmt.Errorf("store: the database named by MEERKAT_DATABASE_URL does not answer: %w", err)
	}
	s := &Store{db: &database{DB: raw, dialect: dialectPostgres}, dataDir: dataDir, location: postgresLocation(url)}
	// The vault key stays a FILE beside the gateway even here, and that is
	// deliberate: it seals what is in the database, so keeping it in the
	// database would seal the door with the key in the lock.
	if err := s.loadCipher(dataDir); err != nil {
		_ = raw.Close()
		return nil, err
	}
	if err := s.prepareShared(check); err != nil {
		_ = raw.Close()
		return nil, err
	}
	return s, nil
}

// migrationLock names the advisory lock every gateway takes before touching
// the schema of a shared database.
const migrationLock = "schema-migration"

// prepareShared migrates, seeds and seals a database that other gateways may
// be opening at the same moment - several replicas of one deployment start
// together, and that is the normal case, not a race to hope away.
//
// Without the lock, two nodes on an empty database both create the same types
// and one fails; on an older one, a node can read the version while another is
// rewriting it, take the database for a new one and skip the ledger. With it,
// the first node does the work and the others wait, then find the version it
// recorded and have nothing left to do. The lock lives on a connection of its
// own, held for the whole of it; the work itself goes through the pool.
//
// The embedded database needs none of this: one file, one process.
func (s *Store) prepareShared(check MigrationCheck) error {
	ctx := context.Background()
	_, release, err := s.lockSession(ctx, migrationLock, `SELECT pg_advisory_lock(?)`, false)
	if err != nil {
		return fmt.Errorf("store: wait for the other gateways to finish migrating: %w", err)
	}
	defer release()
	if err := s.migrate(check); err != nil {
		return err
	}
	return s.sealAtRest()
}
