// What this file does: Verifies VIBE-RUN-SUMMARY-NNN.pdf numbering, named report output, and the permanent three-part summary standard.
// What happens if deleted: Regression coverage for report numbering and standard summary sections is lost.
package runreport

import (
	"bytes"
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

func TestGenerateNamed(t *testing.T) {
	dir := t.TempDir()
	path, err := GenerateNamed(dir, "GITHUB-COSMETIC-AUDIT.pdf", strings.NewReader("# Audit\n## Summary\nScore: 100/100."))
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(path) != "GITHUB-COSMETIC-AUDIT.pdf" {
		t.Fatalf("unexpected filename: %s", path)
	}
	raw, err := os.ReadFile(path)
	if err != nil || !strings.HasPrefix(string(raw), "%PDF-") {
		t.Fatalf("invalid PDF at %s: %v", path, err)
	}
}

func TestStructuredStandardSummaryAndValidation(t *testing.T) {
	dir := t.TempDir()
	spec := RunSummarySpec{
		Title: "Milestone 3A Run Summary",
		TechnicalChanges: []string{
			"Added internal/sandbox/inspect.go for read-only 4-layer stack inspection.",
			"Added internal/sandbox/dryrun.go for isolated os.MkdirTemp dry-run verification and SHA-256 restore.",
		},
		VerificationGates: []string{
			"CGO_ENABLED=0 go build ./... PASS",
			"CGO_ENABLED=0 go test -count=1 ./internal/sandbox PASS",
		},
		PlainEnglishHeadline: "Milestone 3A upgrades GRAB into a self-diagnosing, rollback-protected site architect.",
		WhatChanged: []string{
			"Your site checks changes in a private sandbox before touching live files.",
			"Screenshots automatically extract accessible Light and Dark color palettes.",
		},
		RealWorldUserExample: "A shop owner uploads a brand screenshot, previews accessible storefront colors, and safely adds a new route with 1-click rollback protection.",
		EcosystemImpactIntro: "All neighboring Urbanspress layers remain 100% compatible.",
		EcosystemLayers: []EcosystemLayerImpact{
			{Layer: "GRAB", Impact: "Provides sandboxed verification and MCP tools.", UpgradeRequired: true, VersionNote: "v1.3.0"},
			{Layer: "GrabLab CMS", Impact: "Benefits from schema and route diagnostics.", UpgradeRequired: false},
			{Layer: "GrexBuilder", Impact: "Receives WCAG AA/AAA verified tokens.css.", UpgradeRequired: false},
			{Layer: "Grex AI", Impact: "Calls grab_inspect_stack, grab_dry_run_verify, and grab_extract_palette via grab mcp.", UpgradeRequired: false},
			{Layer: "DataGrab", Impact: "Migration checks enforce TEXT and int64 rules.", UpgradeRequired: false},
		},
	}

	path, err := GenerateSummary(dir, spec)
	if err != nil {
		t.Fatalf("GenerateSummary failed: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil || !strings.HasPrefix(string(raw), "%PDF-") {
		t.Fatalf("expected valid PDF at %s: %v", path, err)
	}

	// Strict CLI enforcement rejects summaries missing mandatory sections.
	var out, errBuf bytes.Buffer
	if code := Command([]string{"--dir", dir, "--strict-standard"}, strings.NewReader("# Minimal\n## Findings\nOK"), &out, &errBuf); code != 1 {
		t.Fatalf("expected strict-standard exit 1 on incomplete summary, got %d", code)
	}

	md, err := BuildSummaryMarkdown(spec)
	if err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errBuf.Reset()
	if code := Command([]string{"--dir", dir, "--strict-standard"}, strings.NewReader(md), &out, &errBuf); code != 0 {
		t.Fatalf("expected strict-standard exit 0 on complete summary, got %d (%s)", code, errBuf.String())
	}
}
