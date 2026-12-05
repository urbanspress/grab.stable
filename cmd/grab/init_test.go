package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"grab/internal/audit"
)

func TestRunInit_NativeScaffoldAndFlags(t *testing.T) {
	// Build the native grab CLI binary so `grab doctor --strict` also verifies live `grab check`.
	binName := "grab"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	grabBin := filepath.Join(t.TempDir(), binName)
	buildOut, buildErr := exec.Command("go", "build", "-o", grabBin, ".").CombinedOutput()
	if buildErr != nil {
		t.Fatalf("failed building native grab binary: %v\n%s", buildErr, string(buildOut))
	}

	ws := filepath.Join(t.TempDir(), "native-app")
	var out, errBuf bytes.Buffer
	code := run([]string{
		"lets", "create",
		"--dir", ws,
		"--profile", "cms-stack",
		"--name", "NativeApp",
		"--non-interactive",
		"--with-vibe-reports",
	}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("grab lets create failed (code=%d): stdout=%s stderr=%s", code, out.String(), errBuf.String())
	}
	if !strings.Contains(out.String(), "Scaffolded GRAB workspace") {
		t.Fatalf("unexpected stdout: %s", out.String())
	}

	for _, rel := range []string{
		"src/app.grab",
		"cmd/server/main.go",
		"go.mod",
		"views/index.grab.html",
		"views/home.grab.html",
		"public/grex/grex.js",
		"grabman.json",
		"grabman.lock",
		"AGENTS.md",
		"specifications/VIBE-RUN-SUMMARY-001.pdf",
	} {
		if _, err := os.Stat(filepath.Join(ws, filepath.FromSlash(rel))); err != nil {
			t.Fatalf("expected generated file %s: %v", rel, err)
		}
	}

	// Verify native `grab doctor --strict --grab-bin <grabBin>` passes 100% healthy.
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"doctor", "--dir", ws, "--strict", "--grab-bin", grabBin, "--json"}, &out, &errBuf); code != 0 {
		t.Fatalf("grab doctor --strict failed (code=%d): stdout=%s stderr=%s", code, out.String(), errBuf.String())
	}

	// Verify native `grab solve --verify` passes.
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"solve", "--dir", ws, "--verify", "--json"}, &out, &errBuf); code != 0 || !strings.Contains(out.String(), `"verified": true`) {
		t.Fatalf("grab solve --verify failed (code=%d): stdout=%s stderr=%s", code, out.String(), errBuf.String())
	}
}

func TestRunInit_RejectsConflictingWebAndTerminal(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := run([]string{"lets", "create", "--web", "--terminal"}, &out, &errBuf)
	if code != 2 {
		t.Fatalf("expected exit code 2 when combining --web and --terminal, got %d", code)
	}
}

func TestRunInit_TerminalFallbackWizard(t *testing.T) {
	ws := filepath.Join(t.TempDir(), "term-app")
	auditPath := filepath.Join(t.TempDir(), ".grab", "system-audit.json")
	fresh := &audit.SystemAudit{
		SchemaVersion:    "1.0.0",
		AuditedAtUTC:     time.Now().UTC().Format(time.RFC3339),
		OS:               runtime.GOOS,
		Arch:             runtime.GOARCH,
		ReadinessPercent: 100,
		Tools: []audit.ToolStatus{
			{ID: "go", Name: "Go Compiler", Detected: true, Version: "1.27.4", Detail: "go1.27.4"},
			{ID: "postgres", Name: "PostgreSQL / psql", Detected: true, Version: "18.1", Detail: "psql 18.1"},
			{ID: "grisp", Name: "Grisp / GRAB Runtime", Detected: true, Version: "1.1.0", Detail: "GRAB 1.1.0"},
			{ID: "proxy", Name: "Nginx / Caddy Reverse Proxy", Detected: true, Version: "2.8.4", Detail: "Caddy 2.8.4"},
			{ID: "git", Name: "Git Version Control", Detected: true, Version: "2.47.0", Detail: "git 2.47.0"},
		},
	}
	if err := audit.SaveSystemAudit(auditPath, fresh); err != nil {
		t.Fatal(err)
	}

	input := strings.Join([]string{
		"y",        // Use cached audit?
		"TermShop", // Project name
		ws,         // Target directory
		"1",        // Web server: Grisp + Nginx
		"2",        // Database engine: SQLite
		"1",        // Payments: None
		"1",        // Fulfillment: None
		"1",        // Email: None
		"n",        // GrabLab CMS?
		"n",        // GrexBuilder?
		"n",        // Grex AI?
		"n",        // DataGrab?
		"n",        // VPS Panel?
		"y",        // Vibe PDF Run Reports?
		"2",        // Schema Suggestion: E-Commerce
		"y",        // Seed Starter Data?
		"y",        // Approve & Finish?
		"",
	}, "\n")

	var out, errBuf bytes.Buffer
	code := runInitContext(context.Background(), []string{"--terminal", "--audit-file", auditPath}, strings.NewReader(input), &out, &errBuf, nil)
	if code != 0 {
		t.Fatalf("terminal wizard failed (code=%d): stdout=%s stderr=%s", code, out.String(), errBuf.String())
	}
	if !strings.Contains(out.String(), "Cached audit:") || !strings.Contains(out.String(), "100% Ready") {
		t.Fatalf("expected cached audit and 100%% Ready output:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "100% Ready Score") {
		t.Fatalf("expected 100%% Ready Score in terminal output:\n%s", out.String())
	}
	if _, err := os.Stat(filepath.Join(ws, "migrations", "01_sample_data.sql")); err != nil {
		t.Fatalf("expected starter data migration: %v", err)
	}
	if _, err := os.Stat(filepath.Join(ws, "specifications", "VIBE-RUN-SUMMARY-001.pdf")); err != nil {
		t.Fatalf("expected VIBE-RUN-SUMMARY-001.pdf: %v", err)
	}

	// Verify `grab audit --json` reports fresh cached state.
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"audit", "--audit-file", auditPath, "--json"}, &out, &errBuf); code != 0 {
		t.Fatalf("grab audit failed (code=%d): %s", code, errBuf.String())
	}
	var auditResp map[string]any
	if err := json.Unmarshal(out.Bytes(), &auditResp); err != nil || auditResp["status"] != "fresh" {
		t.Fatalf("unexpected grab audit JSON: %s", out.String())
	}
}
