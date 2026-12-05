// What this file does: Tests 4-layer stack inspection, blast-radius warnings, os.MkdirTemp(0700) dry-run verification, SHA-256 + .down.sql snapshot restore, and offline screenshot-to-tokens.css palette extraction.
// What happens if deleted: Milestone 3A safety gates, sandbox verification, snapshot rollback, and palette extraction lose automated regression coverage.
package sandbox

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"grab/internal/audit"
	"grab/internal/parser"
	"grab/internal/studio"
)

func setupTestWorkspace(t *testing.T) (string, string) {
	t.Helper()
	ws := t.TempDir()
	for _, dir := range []string{
		filepath.Join(ws, "src"),
		filepath.Join(ws, "templates"),
		filepath.Join(ws, "migrations"),
		filepath.Join(ws, "public", "grex"),
		filepath.Join(ws, "storage"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	appSrc, err := parser.Format("src/app.grab", `use server
use crypto

route "GET" "/"
  give back server.html using "../templates/home.grab.html", record {title: "Storefront"}
end

route "GET" "/products"
  give back server.json using 200, record {ok: yes}
end
`)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "src", "app.grab"), []byte(appSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	homeHTML := "<!doctype html>\n<html lang=\"en\">\n<body><main><h1>{title}</h1></main></body>\n</html>\n"
	if err := os.WriteFile(filepath.Join(ws, "templates", "home.grab.html"), []byte(homeHTML), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "public", "grex", "app.js"), []byte("document.addEventListener('DOMContentLoaded', () => { const el = document.querySelector('h1'); if (el) el.textContent = 'Ready'; });\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	upSQL := "CREATE TABLE products (\n  id TEXT PRIMARY KEY,\n  title TEXT NOT NULL CHECK (length(title) > 0),\n  price_cents BIGINT NOT NULL,\n  created_at_ms BIGINT NOT NULL\n);\n"
	downSQL := "DROP TABLE IF EXISTS products;\n"
	if err := os.WriteFile(filepath.Join(ws, "migrations", "001_products.up.sql"), []byte(upSQL), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "migrations", "001_products.down.sql"), []byte(downSQL), 0o644); err != nil {
		t.Fatal(err)
	}

	// Write cached ~/.grab/system-audit.json fixture
	auditPath := filepath.Join(t.TempDir(), "system-audit.json")
	sysAudit := &audit.SystemAudit{
		SchemaVersion:    "1.0",
		AuditedAtUTC:     time.Now().UTC().Format(time.RFC3339),
		OS:               "windows",
		Arch:             "amd64",
		ReadinessPercent: 100,
		Tools: []audit.ToolStatus{
			{ID: "go", Name: "Go", Detected: true, Version: "1.26.0", Required: true},
		},
	}
	if err := audit.SaveSystemAudit(auditPath, sysAudit); err != nil {
		t.Fatal(err)
	}

	return ws, auditPath
}

func TestInspectStack_FourLayersAndBlastRadius(t *testing.T) {
	ws, auditPath := setupTestWorkspace(t)

	rep, err := InspectStack(context.Background(), InspectStackRequest{
		Workspace: ws,
		AuditPath: auditPath,
		Question:  "Is my system built for subscription handling?",
	})
	if err != nil {
		t.Fatalf("InspectStack failed: %v", err)
	}
	if !rep.ReadOnly {
		t.Fatal("expected ReadOnly=true")
	}
	if len(rep.AppLayer.Routes) != 2 {
		t.Fatalf("expected 2 routes, got %d", len(rep.AppLayer.Routes))
	}
	if rep.DataLayer.Schema == nil || rep.DataLayer.Schema.Summary.TotalTables != 1 {
		t.Fatalf("expected 1 schema table from migrations, got %+v", rep.DataLayer.Schema)
	}
	if rep.DataLayer.Schema.Summary.VarcharViolations != 0 || rep.DataLayer.Schema.Summary.FloatViolations != 0 {
		t.Fatalf("expected 0 schema violations, got %+v", rep.DataLayer.Schema.Summary)
	}
	if rep.FrontendLayer.TotalDivCount != 0 || rep.FrontendLayer.InnerHTMLWriteCount != 0 || !rep.FrontendLayer.AllWCAGAA {
		t.Fatalf("unexpected frontend purity failure: %+v", rep.FrontendLayer)
	}
	if rep.QuestionAnswer == nil || rep.QuestionAnswer.Domain != "subscriptions" || rep.QuestionAnswer.Verdict != "Not Built" {
		t.Fatalf("expected subscriptions Not Built diagnosis, got %+v", rep.QuestionAnswer)
	}

	// Test Blast-Radius & Feature-Loss warnings for route removal + <div> + VARCHAR + traversal
	cases := []struct {
		name         string
		proposed     []ProposedFile
		wantSeverity string
		wantEligible bool
		wantNeedle   string
	}{
		{
			name: "safe_additive_change",
			proposed: []ProposedFile{
				{RelPath: "templates/about.grab.html", Action: "create", Content: "<main><h1>About</h1></main>\n"},
			},
			wantSeverity: "Safe",
			wantEligible: true,
		},
		{
			name: "removed_route_high_risk",
			proposed: []ProposedFile{
				{RelPath: "src/app.grab", Action: "modify", Content: "use server\n\nroute \"GET\" \"/\"\n  give back server.json using 200, record {ok: yes}\nend\n"},
			},
			wantSeverity: "High-Risk",
			wantEligible: true,
			wantNeedle:   "GET /products",
		},
		{
			name: "div_wrapper_blocked",
			proposed: []ProposedFile{
				{RelPath: "templates/bad.grab.html", Action: "create", Content: "<main><div>Bad</div></main>\n"},
			},
			wantSeverity: "Blocked",
			wantEligible: false,
			wantNeedle:   "divCount must be 0",
		},
		{
			name: "varchar_blocked",
			proposed: []ProposedFile{
				{RelPath: "migrations/002_bad.up.sql", Action: "create", Content: "CREATE TABLE bad (name VARCHAR(40));"},
			},
			wantSeverity: "Blocked",
			wantEligible: false,
			wantNeedle:   "VARCHAR",
		},
		{
			name: "path_traversal_blocked",
			proposed: []ProposedFile{
				{RelPath: "../outside.grab", Action: "create", Content: "set x to 1\n"},
			},
			wantSeverity: "Blocked",
			wantEligible: false,
			wantNeedle:   "GRAB-E401",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, err := InspectStack(context.Background(), InspectStackRequest{
				Workspace:     ws,
				AuditPath:     auditPath,
				ProposedFiles: tc.proposed,
			})
			if err != nil {
				t.Fatalf("InspectStack error: %v", err)
			}
			if r.BlastRadius == nil {
				t.Fatal("expected BlastRadius")
			}
			if r.BlastRadius.Severity != tc.wantSeverity {
				t.Fatalf("severity=%s want %s (warnings=%v)", r.BlastRadius.Severity, tc.wantSeverity, r.BlastRadius.FeatureLossWarnings)
			}
			if r.BlastRadius.ApplyEligible != tc.wantEligible {
				t.Fatalf("apply_eligible=%v want %v", r.BlastRadius.ApplyEligible, tc.wantEligible)
			}
			if tc.wantNeedle != "" && !strings.Contains(strings.Join(r.BlastRadius.FeatureLossWarnings, "\n"), tc.wantNeedle) {
				t.Fatalf("expected warning containing %q, got %v", tc.wantNeedle, r.BlastRadius.FeatureLossWarnings)
			}
		})
	}
}

func TestVerifyDryRun_PassAndFailBlocking(t *testing.T) {
	ws, _ := setupTestWorkspace(t)

	// 1. Clean baseline passes check + format parity + DOM/WCAG + migration reversibility
	rep, err := VerifyDryRun(context.Background(), DryRunRequest{
		Workspace:         ws,
		CheckFormatParity: true,
	})
	if err != nil {
		t.Fatalf("VerifyDryRun failed: %v", err)
	}
	if !rep.OK || !rep.ApplyEligible {
		t.Fatalf("expected clean dry-run pass, got %+v", rep)
	}
	if rep.SandboxMode != "os.MkdirTemp(0700)" {
		t.Fatalf("unexpected sandbox mode: %s", rep.SandboxMode)
	}

	// 2. Broken .down.sql (doesn't drop table) hard-blocks apply
	badMig, err := VerifyDryRun(context.Background(), DryRunRequest{
		Workspace:         ws,
		CheckFormatParity: true,
		ProposedFiles: []ProposedFile{
			{RelPath: "migrations/002_subs.up.sql", Action: "create", Content: "CREATE TABLE subs (id TEXT PRIMARY KEY, amount_cents BIGINT NOT NULL);"},
			{RelPath: "migrations/002_subs.down.sql", Action: "create", Content: "SELECT 1;"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if badMig.OK || badMig.ApplyEligible {
		t.Fatalf("expected broken .down.sql to block dry-run, got %+v", badMig)
	}

	// 3. innerHTML write in JS hard-blocks apply
	badJS, err := VerifyDryRun(context.Background(), DryRunRequest{
		Workspace: ws,
		ProposedFiles: []ProposedFile{
			{RelPath: "public/grex/bad.js", Action: "create", Content: "document.body.innerHTML = '<p>xss</p>';"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if badJS.OK || badJS.ApplyEligible {
		t.Fatalf("expected innerHTML write to block dry-run, got %+v", badJS)
	}

	// 4. Reject *.stable workspace
	stableDir := filepath.Join(t.TempDir(), "grab.stable")
	if err := os.MkdirAll(stableDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyDryRun(context.Background(), DryRunRequest{Workspace: stableDir}); err == nil || !strings.Contains(err.Error(), "GRAB-E401") {
		t.Fatalf("expected GRAB-E401 rejecting *.stable workspace, got %v", err)
	}
}

func TestApplyWithSnapshot_DriftAndOneClickRestore(t *testing.T) {
	ws, _ := setupTestWorkspace(t)
	dbRel := "storage/test.db"
	absDB := filepath.Join(ws, filepath.FromSlash(dbRel))
	db, err := sql.Open("sqlite", absDB)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("CREATE TABLE products (id TEXT PRIMARY KEY, price_cents BIGINT NOT NULL);"); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	origHomeBytes, err := os.ReadFile(filepath.Join(ws, "templates", "home.grab.html"))
	if err != nil {
		t.Fatal(err)
	}

	upSQL := "CREATE TABLE memberships (id TEXT PRIMARY KEY, price_cents BIGINT NOT NULL);"
	downSQL := "DROP TABLE IF EXISTS memberships;"
	newHome := "<!doctype html>\n<html lang=\"en\">\n<body><main><h1>{title}</h1><section><p>Updated</p></section></main></body>\n</html>\n"

	applyRes, err := ApplyWithSnapshot(context.Background(), ApplyRequest{
		Workspace:    ws,
		Summary:      "Add memberships table and update home template",
		SQLiteDBPath: dbRel,
		UpSQL:        upSQL,
		DownSQL:      downSQL,
		ProposedFiles: []ProposedFile{
			{RelPath: "templates/home.grab.html", Action: "modify", Content: newHome},
			{RelPath: "templates/members.grab.html", Action: "create", Content: "<main><h1>Members</h1></main>\n"},
		},
	})
	if err != nil {
		t.Fatalf("ApplyWithSnapshot failed: %v", err)
	}
	snapID := applyRes.Snapshot.SnapshotID

	// Verify human-edit drift protection blocks accidental overwrite
	if err := os.WriteFile(filepath.Join(ws, "templates", "home.grab.html"), []byte("<main><h1>Human Edit</h1></main>\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	driftRes, err := RestoreSnapshot(context.Background(), RestoreRequest{
		Workspace:  ws,
		SnapshotID: snapID,
	})
	if err != nil {
		t.Fatalf("RestoreSnapshot drift check errored: %v", err)
	}
	if driftRes.Restored || !driftRes.DriftDetected || len(driftRes.DriftedFiles) != 1 {
		t.Fatalf("expected drift detection without force flag, got %+v", driftRes)
	}

	// Force overwrite restores exact pre-mutation file bytes, removes newly created file, and runs rollback.down.sql
	restoreRes, err := RestoreSnapshot(context.Background(), RestoreRequest{
		Workspace:                ws,
		SnapshotID:               snapID,
		SQLiteDBPath:             dbRel,
		ForceOverwriteHumanEdits: true,
	})
	if err != nil {
		t.Fatalf("RestoreSnapshot force failed: %v", err)
	}
	if !restoreRes.Restored || !restoreRes.DownSQLApplied || !restoreRes.PostCheckOK {
		t.Fatalf("unexpected restore result: %+v", restoreRes)
	}
	restoredHome, _ := os.ReadFile(filepath.Join(ws, "templates", "home.grab.html"))
	if !bytes.Equal(restoredHome, origHomeBytes) {
		t.Fatalf("home.grab.html bytes mismatch after restore")
	}
	if _, err := os.Stat(filepath.Join(ws, "templates", "members.grab.html")); !os.IsNotExist(err) {
		t.Fatalf("expected newly created members.grab.html to be removed on restore")
	}

	// Verify memberships table was dropped by rollback.down.sql
	db2, err := sql.Open("sqlite", absDB)
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	var tblCount int
	if err := db2.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='memberships'").Scan(&tblCount); err != nil {
		t.Fatal(err)
	}
	if tblCount != 0 {
		t.Fatalf("expected memberships table rolled back, found %d", tblCount)
	}

	// Tampered bundle_sha256 must fail closed
	manifestPath := filepath.Join(ws, "storage", "snapshots", snapID, "manifest.json")
	rawMan, _ := os.ReadFile(manifestPath)
	var man SnapshotManifest
	_ = json.Unmarshal(rawMan, &man)
	man.Summary = "Tampered summary"
	tamperedBytes, _ := json.MarshalIndent(man, "", "  ")
	_ = os.WriteFile(manifestPath, tamperedBytes, 0o644)

	if _, err := RestoreSnapshot(context.Background(), RestoreRequest{
		Workspace:                ws,
		SnapshotID:               snapID,
		ForceOverwriteHumanEdits: true,
	}); err == nil || !strings.Contains(err.Error(), "bundle_sha256") {
		t.Fatalf("expected bundle_sha256 failure on tampered manifest, got %v", err)
	}
}

func TestExtractBrandPalette_PNG_JPEG_WCAGAndSecurity(t *testing.T) {
	// Build a deterministic 40x40 brand screenshot (white surface, deep indigo primary, warm coral accent)
	img := image.NewRGBA(image.Rect(0, 0, 40, 40))
	for y := 0; y < 40; y++ {
		for x := 0; x < 40; x++ {
			switch {
			case y < 12:
				img.Set(x, y, color.RGBA{R: 30, G: 58, B: 138, A: 255}) // deep indigo
			case y < 20 && x < 20:
				img.Set(x, y, color.RGBA{R: 217, G: 119, B: 6, A: 255}) // amber accent
			default:
				img.Set(x, y, color.RGBA{R: 248, G: 250, B: 252, A: 255}) // light surface
			}
		}
	}

	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}
	var jpgBuf bytes.Buffer
	if err := jpeg.Encode(&jpgBuf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}

	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws, "brand.png"), pngBuf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	resPNG, err := ExtractBrandPalette(PaletteExtractRequest{
		Workspace: ws,
		ImagePath: "brand.png",
		TargetAAA: true,
	})
	if err != nil {
		t.Fatalf("ExtractBrandPalette PNG failed: %v", err)
	}
	if resPNG.Format != "png" || !resPNG.AllAAPass || !resPNG.AllAAAPass {
		t.Fatalf("expected passing WCAG AA & AAA for PNG, got %+v", resPNG)
	}
	for _, token := range []string{"--color-primary:", "--color-surface:", "--color-accent:", "--color-text:", "--color-muted:", "--grex-color-primary:", `[data-grex-theme="dark"]`} {
		if !strings.Contains(resPNG.TokensCSS, token) {
			t.Fatalf("expected tokens.css to contain %q\n%s", token, resPNG.TokensCSS)
		}
	}

	// Verify studio.LoadCSSState accepts the generated tokens.css cleanly
	if err := os.WriteFile(filepath.Join(ws, "tokens.css"), []byte(resPNG.TokensCSS), 0o644); err != nil {
		t.Fatal(err)
	}
	cssState := studio.LoadCSSState(ws)
	if !cssState.AllAAPass {
		t.Fatalf("studio.LoadCSSState reported contrast failure on generated tokens.css: %+v", cssState.Contrast)
	}

	// Verify JPEG decoding
	resJPG, err := ExtractBrandPalette(PaletteExtractRequest{
		ImageData: jpgBuf.Bytes(),
	})
	if err != nil || resJPG.Format != "jpeg" || !resJPG.AllAAPass {
		t.Fatalf("ExtractBrandPalette JPEG failed: res=%+v err=%v", resJPG, err)
	}

	// Reject non-image magic bytes (even with .png extension)
	if err := os.WriteFile(filepath.Join(ws, "fake.png"), []byte("not really a png"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ExtractBrandPalette(PaletteExtractRequest{Workspace: ws, ImagePath: "fake.png"}); err == nil {
		t.Fatal("expected magic-byte rejection for fake.png")
	}

	// Reject path traversal under GRAB-E401
	if _, err := ExtractBrandPalette(PaletteExtractRequest{Workspace: ws, ImagePath: "../secret.png"}); err == nil || !strings.Contains(err.Error(), "GRAB-E401") {
		t.Fatalf("expected GRAB-E401 path traversal rejection, got %v", err)
	}
}
