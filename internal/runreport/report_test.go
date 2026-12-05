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

func TestCompatibilityBadgesAndSanitization(t *testing.T) {
	// Verify UTF-8 punctuation normalization eliminates mojibake sources.
	dirty := "Title — Sub–title → Result • Bullet ‘quote’ “double” …"
	got := sanitizePDFText(dirty)
	want := "Title - Sub-title -> Result * Bullet 'quote' \"double\" ..."
	if got != want {
		t.Fatalf("sanitizePDFText mismatch:\n got: %q\nwant: %q", got, want)
	}
	if mojibake := sanitizePDFText("Before â€” After â†’ Next â€¢ Item"); mojibake != "Before - After -> Next * Item" {
		t.Fatalf("mojibake cleanup failed: %q", mojibake)
	}

	// Verify badge extraction for all three tiers + alias.
	cases := []struct {
		input      string
		wantPrefix string
		wantLabel  string
		wantRGB    [3]int
		wantRest   string
	}{
		{
			input:      "GrabLab CMS [COMPATIBLE]: Zero changes required.",
			wantPrefix: "GrabLab CMS",
			wantLabel:  "COMPATIBLE",
			wantRGB:    [3]int{21, 128, 61},
			wantRest:   "Zero changes required.",
		},
		{
			input:      "GrexBuilder [SLIGHTLY COMPATIBLE] (v1.2.0): Backwards compatible, minor upgrade optional.",
			wantPrefix: "GrexBuilder",
			wantLabel:  "SLIGHTLY COMPATIBLE",
			wantRGB:    [3]int{180, 83, 9},
			wantRest:   "(v1.2.0): Backwards compatible, minor upgrade optional.",
		},
		{
			input:      "Grex AI [UPGRADE RECOMMENDED]: Benefits from new MCP tools.",
			wantPrefix: "Grex AI",
			wantLabel:  "UPGRADE RECOMMENDED",
			wantRGB:    [3]int{180, 83, 9},
			wantRest:   "Benefits from new MCP tools.",
		},
		{
			input:      "GRAB [UPGRADE REQUIRED] (v1.3.0): Required for pill badge rendering.",
			wantPrefix: "GRAB",
			wantLabel:  "UPGRADE REQUIRED",
			wantRGB:    [3]int{185, 28, 28},
			wantRest:   "(v1.3.0): Required for pill badge rendering.",
		},
	}
	for _, tc := range cases {
		prefix, badge, rest, ok := extractCompatibilityBadge(tc.input)
		if !ok {
			t.Fatalf("expected badge match for %q", tc.input)
		}
		if prefix != tc.wantPrefix || badge.Label != tc.wantLabel || [3]int{badge.R, badge.G, badge.B} != tc.wantRGB || rest != tc.wantRest {
			t.Fatalf("badge parse mismatch for %q: got (%q, %+v, %q)", tc.input, prefix, badge, rest)
		}
	}

	// Verify BuildSummaryMarkdown and PDF generation with all three badge tiers.
	dir := t.TempDir()
	spec := RunSummarySpec{
		Title: "Badge & Sanitization Verification — GRAB → PDF",
		TechnicalChanges: []string{
			"Added rounded pill badges in internal/runreport/report.go.",
		},
		VerificationGates: []string{
			"CGO_ENABLED=0 go test -count=1 ./internal/runreport PASS",
		},
		PlainEnglishHeadline: "Run summaries now render color-coded compatibility pills with zero mojibake.",
		WhatChanged: []string{
			"Green, amber, and red badges highlight upgrade requirements at a glance.",
		},
		RealWorldUserExample: "A project owner opens VIBE-RUN-SUMMARY-008.pdf and sees immediately which layers are ready.",
		EcosystemLayers: []EcosystemLayerImpact{
			{Layer: "GRAB", Status: StatusUpgradeRequired, VersionNote: "v1.3.0", Impact: "Provides pill badge renderer."},
			{Layer: "GrabLab CMS", Status: StatusCompatible, Impact: "Works with zero changes."},
			{Layer: "GrexBuilder", Status: StatusSlightlyCompatible, VersionNote: "v1.1.0", Impact: "Optional minor upgrade."},
		},
	}
	md, err := BuildSummaryMarkdown(spec)
	if err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{"[UPGRADE REQUIRED]", "[COMPATIBLE]", "[SLIGHTLY COMPATIBLE]"} {
		if !strings.Contains(md, token) {
			t.Fatalf("expected markdown to contain %s, got:\n%s", token, md)
		}
	}
	pdfPath, err := GenerateSummary(dir, spec)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(pdfPath)
	if err != nil || !strings.HasPrefix(string(raw), "%PDF-") {
		t.Fatalf("expected valid PDF at %s: %v", pdfPath, err)
	}
}
