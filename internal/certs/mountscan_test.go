package certs

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// The look into a mount stops at its deadline: a mount on a volume that
// answers slowly must not hold the console's request for as long as it takes.
func TestTheMountScanStopsAtItsDeadline(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	visited := 0
	scanVisit = func() { visited++ }
	t.Cleanup(func() { scanVisit = nil })
	scanPKI(ctx, root)
	if visited != 0 {
		t.Errorf("a scan past its deadline still read %d files", visited)
	}
}

// And at the file cap, the WALK stops, not only the reading: the rest of a
// large mount used to be listed directory by directory for nothing.
func TestTheMountScanStopsWalkingAtTheCap(t *testing.T) {
	root := t.TempDir()
	for d := 0; d < 3; d++ {
		dir := filepath.Join(root, fmt.Sprintf("d%d", d))
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < scanFiles; i++ {
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%03d", i)), []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	entered := 0
	scanEnter = func() { entered++ }
	t.Cleanup(func() { scanEnter = nil })
	scanPKI(context.Background(), root)
	if entered > scanFiles+2 {
		t.Errorf("the walk went on through %d entries after the cap of %d files", entered, scanFiles)
	}
}
