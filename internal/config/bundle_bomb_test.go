package config

import (
	"archive/zip"
	"bytes"
	"fmt"
	"strings"
	"testing"
)

func zipOf(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// A package arrives compressed, and a few kilobytes of ZIP can claim
// gigabytes: the files were read up to 10 MiB EACH, as many as it held.
func TestAPackageIsBoundedOnceInflated(t *testing.T) {
	// One file over the ceiling: refused, not cut to a different file.
	big := zipOf(t, map[string][]byte{"assets/big.bin": bytes.Repeat([]byte{0}, maxAsset+1)})
	if _, err := UnmarshalBundle(big); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Fatalf("a file over the ceiling: %v, want a refusal", err)
	}
	// Many files, each under the ceiling, together over the total.
	many := map[string][]byte{}
	chunk := bytes.Repeat([]byte{0}, maxAsset)
	for i := 0; int64(i)*maxAsset <= maxBundleBytes; i++ {
		many[fmt.Sprintf("assets/f%d.bin", i)] = chunk
	}
	if _, err := UnmarshalBundle(zipOf(t, many)); err == nil || !strings.Contains(err.Error(), "inflates past") {
		t.Fatalf("a package over the total: %v, want a refusal", err)
	}
	// Too many entries, however small.
	entries := map[string][]byte{}
	for i := 0; i <= maxBundleEntries; i++ {
		entries[fmt.Sprintf("e/%d", i)] = nil
	}
	if _, err := UnmarshalBundle(zipOf(t, entries)); err == nil || !strings.Contains(err.Error(), "at most") {
		t.Fatalf("a package with too many files: %v, want a refusal", err)
	}
	// A file AT the ceiling is still read (and then judged as what it is).
	at := zipOf(t, map[string][]byte{"assets/at.bin": bytes.Repeat([]byte{0}, maxAsset)})
	if _, err := UnmarshalBundle(at); err != nil && strings.Contains(err.Error(), "larger than") {
		t.Fatalf("a file at the ceiling was refused for its size: %v", err)
	}
}
