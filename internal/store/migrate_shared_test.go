package store

import (
	"os"
	"sync"
	"testing"

	"github.com/softwarity/meerkat/internal/store/dbtest"
	"github.com/softwarity/meerkat/internal/vault"
)

// Several replicas of one deployment start together, on one database. Before
// the migration lock, three of four failed on an empty database ("duplicate
// key value violates unique constraint pg_type_typname_nsp_index"): each
// created the same tables at once.
func TestGatewaysOpeningOneEmptyDatabaseTogetherAllStart(t *testing.T) {
	if os.Getenv(dbtest.Env) == "" {
		t.Skip("set " + dbtest.Env + " to run against a real PostgreSQL")
	}
	url := dbtest.URL(t)
	// One vault key for all of them, as a deployment mounts one: created
	// here so the nodes do not race to write the file itself.
	dir := t.TempDir()
	if _, err := vault.LoadOrCreateKey(dir, ""); err != nil {
		t.Fatalf("vault key: %v", err)
	}
	const nodes = 4
	var wg sync.WaitGroup
	errs := make([]error, nodes)
	stores := make([]*Store, nodes)
	for i := range nodes {
		wg.Go(func() { stores[i], errs[i] = OpenAt(dir, url) })
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("node %d did not start: %v", i, err)
			continue
		}
		t.Cleanup(func() { _ = stores[i].Close() })
	}
	if t.Failed() {
		return
	}
	n, err := stores[0].CountTenants(t.Context())
	if err != nil || n != 1 {
		t.Fatalf("tenants after four seeds = %d (%v), want the one default", n, err)
	}
	v, err := stores[0].db.schemaVersion()
	if err != nil || v != schemaVersion {
		t.Fatalf("schema version = %d (%v), want %d", v, err, schemaVersion)
	}
}

// The version is a row that is replaced: replaced in two statements, a reader
// in between saw no row - version zero, a new database - and skipped the
// ledger. 1517 reads out of 3000 did, before.
func TestTheSchemaVersionIsNeverReadAsZeroWhileItIsWritten(t *testing.T) {
	if os.Getenv(dbtest.Env) == "" {
		t.Skip("set " + dbtest.Env + " to run against a real PostgreSQL")
	}
	st, err := OpenAt(t.TempDir(), dbtest.URL(t))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		defer close(done)
		for range 200 {
			if err := st.db.setSchemaVersion(schemaVersion); err != nil {
				t.Errorf("set: %v", err)
				return
			}
		}
	})
	zero := 0
	for reading := true; reading; {
		select {
		case <-done:
			reading = false
		default:
			v, err := st.db.schemaVersion()
			if err != nil {
				t.Fatalf("read: %v", err)
			}
			if v == 0 {
				zero++
			}
		}
	}
	wg.Wait()
	if zero > 0 {
		t.Fatalf("the version read as zero %d times while it was being rewritten", zero)
	}
}
