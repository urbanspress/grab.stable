// These tests verify report creation and numbering. Removing them loses regression coverage for existing reports.
package runreport

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNumbering(t *testing.T) {
	dir := t.TempDir()
	for _, want := range []string{"001", "002"} {
		path, err := Generate(dir, strings.NewReader("# Example\n## Findings\nBuild passed."))
		if err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(path)
		if err != nil || !strings.HasPrefix(string(raw), "%PDF-") || filepath.Base(path) != "VIBE-RUN-SUMMARY-"+want+".pdf" {
			t.Fatalf("%s: %v", path, err)
		}
	}
	if _, err := Generate(dir, strings.NewReader(" ")); err == nil {
		t.Fatal("empty input accepted")
	}
}
