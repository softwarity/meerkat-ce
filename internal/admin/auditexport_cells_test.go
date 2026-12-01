package admin

import (
	"context"
	"encoding/csv"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/softwarity/meerkat/internal/store"
)

// A cell that starts with = + - @ (or a tab or a carriage return) is a
// formula to a spreadsheet, and the trail is full of text somebody else
// typed: a route's name, a person's full name.
func TestCSVCellsAreNeverFormulas(t *testing.T) {
	for in, want := range map[string]string{
		`=HYPERLINK("http://x","y")`: `'=HYPERLINK("http://x","y")`,
		"+1":                         "'+1",
		"-2+3":                       "'-2+3",
		"@SUM(A1)":                   "'@SUM(A1)",
		"\t=1":                       "'\t=1",
		"\r=1":                       "'\r=1",
		"route.update":               "route.update",
		"":                           "",
	} {
		if got := csvCell(in); got != want {
			t.Errorf("csvCell(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTheAuditExportNeutralisesFormulasAndChecksItsKind(t *testing.T) {
	f := setupEE(t)
	ctx := context.Background()
	if err := f.api.st.AddAuditEvent(ctx, store.AuditEvent{
		ID: store.NewEventID(), At: time.Now().Unix(), ActorID: "root", ActorName: "root",
		Action: "route.update", Target: "route", TargetID: "r1", TargetName: `=HYPERLINK("http://evil","x")`,
	}); err != nil {
		t.Fatal(err)
	}
	res := f.get(t, "/api/audit/export", f.rootC)
	body := readAll(t, res)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("export: %d %s", res.StatusCode, body)
	}
	rows, err := csv.NewReader(strings.NewReader(body)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, row := range rows {
		for _, cell := range row {
			if strings.HasPrefix(cell, "=") {
				t.Fatalf("a cell is a formula: %q", cell)
			}
			found = found || cell == `'=HYPERLINK("http://evil","x")`
		}
	}
	if !found {
		t.Fatalf("the name is not in the file, quoted:\n%s", body)
	}

	// A kind the trail does not have is refused as the screen refuses it.
	res = f.get(t, "/api/audit/export?kind=bogus", f.rootC)
	out := readAll(t, res)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusBadRequest || !strings.Contains(out, "expected") {
		t.Fatalf("kind=bogus: %d %s", res.StatusCode, out)
	}
}
