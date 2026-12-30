package meerkat

import (
	"os"
	"path/filepath"
	"testing"

	"go.yaml.in/yaml/v4"
)

// The token a workflow's jobs get is read-only unless a job says why it needs
// more. The repositories' default is write, so a workflow with no permissions
// block of its own hands every job that runs dependency code (npm ci, go test)
// a token that can push to the repository and publish its packages. A job
// that needs more declares it in its own block, which replaces the workflow's.
func TestEveryWorkflowNarrowsItsToken(t *testing.T) {
	files, err := filepath.Glob(".github/workflows/*.yml")
	if err != nil || len(files) == 0 {
		t.Fatalf("no workflow found: %v", err)
	}
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var doc map[string]any
		if err := yaml.Unmarshal(raw, &doc); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		perms, ok := doc["permissions"]
		if !ok {
			t.Errorf("%s has no permissions block of its own: start it with \"permissions: contents: read\"", file)
			continue
		}
		if s, isWord := perms.(string); isWord && s == "write-all" {
			t.Errorf("%s gives every job write-all: name what each job writes instead", file)
		}
	}
}
