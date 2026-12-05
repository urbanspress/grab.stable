package wizard

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"grab/internal/audit"
	"grab/internal/dbsetup"
	"grab/internal/doctor"
	"grab/internal/scaffolder"
)

func testAuditOpts(auditPath string, now time.Time) audit.Options {
	return audit.Options{
		AuditPath: auditPath,
		OS:        runtime.GOOS,
		Arch:      runtime.GOARCH,
		Now:       func() time.Time { return now },
		LookPathFn: func(bin string) (string, error) {
			switch bin {
			case "go", "git", "psql", "caddy", "grab":
				return "/usr/local/bin/" + bin, nil
			case "winget", "brew", "apt-get":
				return "/usr/bin/" + bin, nil
			default:
				return "", errors.New("not found")
			}
		},
		RunCmdFn: func(_ context.Context, name string, args ...string) ([]byte, error) {
			switch {
			case strings.Contains(name, "go"):
				return []byte("go version go1.26.0 linux/amd64\n"), nil
			case strings.Contains(name, "psql"):
				return []byte("psql (PostgreSQL) 18.1\n"), nil
			case strings.Contains(name, "grab"):
				return []byte("GRAB 1.1.0 (built: Nov 14 2026) (go1.26.0)\n"), nil
			case strings.Contains(name, "caddy"):
				return []byte("v2.8.4\n"), nil
			case strings.Contains(name, "git"):
				return []byte("git version 2.47.0\n"), nil
			default:
				return nil, errors.New("unknown")
			}
		},
		DialTCPFn: func(string) error { return errors.New("closed") },
	}
}

func TestSystemAuditDetectionPersistenceAndInstall(t *testing.T) {
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	auditPath := filepath.Join(t.TempDir(), ".grab", "system-audit.json")

	// 1. Missing ~/.grab/system-audit.json triggers unaudited notification.
	opts := testAuditOpts(auditPath, now)
	st := audit.LoadAuditState(opts)
	if st.Status != "missing" || st.Notification != audit.UnauditedNotification {
		t.Fatalf("expected missing state with unaudited notice, got %+v", st)
	}

	// 2. Run & save audit, then verify fresh cached state.
	a, err := audit.RunSystemAudit(context.Background(), opts)
	if err != nil {
		t.Fatalf("RunSystemAudit failed: %v", err)
	}
	if a.ReadinessPercent != 100 || len(a.Tools) != 5 {
		t.Fatalf("expected 100%% readiness across 5 tools, got %+v", a)
	}
	if err := audit.SaveSystemAudit(auditPath, a); err != nil {
		t.Fatalf("SaveSystemAudit failed: %v", err)
	}
	cached := audit.LoadAuditState(opts)
	if cached.Status != "fresh" || !strings.Contains(cached.Notification, "100% ready") {
		t.Fatalf("expected fresh cached audit notice, got %+v", cached)
	}

	// 3. Stale audit (>7 days old) triggers unaudited notice again.
	staleOpts := testAuditOpts(auditPath, now.Add(8*24*time.Hour))
	stale := audit.LoadAuditState(staleOpts)
	if stale.Status != "stale" || stale.Notification != audit.UnauditedNotification {
		t.Fatalf("expected stale state after 8 days, got %+v", stale)
	}

	// 4. InstallMissingTool requires explicit user confirmation and refreshes snapshot.
	if _, _, err := audit.InstallTool(context.Background(), "proxy", false, opts); err == nil {
		t.Fatal("expected error when confirmed == false")
	}
	var installedCmd string
	installOpts := opts
	installOpts.OS = "darwin"
	installOpts.RunInstallFn = func(_ context.Context, name string, args ...string) ([]byte, error) {
		installedCmd = name + " " + strings.Join(args, " ")
		return []byte("installed"), nil
	}
	res, updated, err := audit.InstallTool(context.Background(), "proxy", true, installOpts)
	if err != nil {
		t.Fatalf("InstallTool failed: %v", err)
	}
	if !res.Executed || !res.Success || !strings.Contains(installedCmd, "brew install caddy") {
		t.Fatalf("unexpected install result: res=%+v cmd=%q", res, installedCmd)
	}
	if updated == nil || updated.OS != "darwin" {
		t.Fatalf("expected updated audit saved for darwin, got %+v", updated)
	}
}

func TestWizardHTTPEndpointsProgressApproveAndCancel(t *testing.T) {
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	auditPath := filepath.Join(t.TempDir(), ".grab", "system-audit.json")
	targetDir := filepath.Join(t.TempDir(), "my-ecommerce-app")

	sess := NewSession(SessionOptions{
		InitialConfig: WizardConfig{
			ProjectName: "My Ecommerce App",
			TargetDir:   targetDir,
		},
		AuditOpts:      testAuditOpts(auditPath, now),
		FixedTimestamp: "2026-12-05T10:00:00Z",
		SkipPrereqGate: true,
		DBOpts: dbsetup.Options{
			DiscoverDBsFn: func(_ context.Context, engine string) ([]string, error) {
				if engine == "postgres" {
					return []string{"postgres", "existing_shop"}, nil
				}
				return nil, nil
			},
		},
	})
	handler := NewHandler(sess)

	// 1. Initial GET /api/wizard/state reports missing audit notice.
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("GET", "/api/wizard/state", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/wizard/state code=%d body=%s", rec.Code, rec.Body.String())
	}
	var state SessionSnapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &state); err != nil {
		t.Fatal(err)
	}
	if state.PreFlightNotice != audit.UnauditedNotification || state.ReadyScore != 0 {
		t.Fatalf("unexpected initial state: %+v", state)
	}

	// 2. POST /api/wizard/audit writes ~/.grab/system-audit.json and flips state to fresh.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("POST", "/api/wizard/audit", strings.NewReader("{}")))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/wizard/audit code=%d body=%s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(auditPath); err != nil {
		t.Fatalf("expected audit file saved at %s: %v", auditPath, err)
	}

	// 3. POST /api/wizard/db/discover returns live DB list.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("POST", "/api/wizard/db/discover", strings.NewReader(`{"engine":"postgres"}`)))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "existing_shop") {
		t.Fatalf("unexpected DB discovery response (code=%d): %s", rec.Code, rec.Body.String())
	}

	// 4. POST /api/wizard/execute stages files in os.MkdirTemp (targetDir MUST NOT exist yet).
	execBody := map[string]any{
		"project_name":            "My Ecommerce App",
		"target_dir":              targetDir,
		"web_server":              "grisp-nginx",
		"database_engine":         "postgres",
		"database_mode":           "create",
		"database_name":           "shop_db",
		"database_user":           "shop_user",
		"database_password":       "supersecret_local_only",
		"schema_template":         "ecommerce",
		"seed_starter_data":       true,
		"payments_integration":    "stripe",
		"fulfillment_integration": "printful",
		"email_integration":       "postmark",
		"enable_grablab":          true,
		"enable_grex_js":          true,
		"enable_grex_builder":     true,
		"enable_grex_ai":          true,
		"with_vibe_reports":       true,
		"async":                   false,
	}
	rawExec, _ := json.Marshal(execBody)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("POST", "/api/wizard/execute", bytes.NewReader(rawExec)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/wizard/execute code=%d body=%s", rec.Code, rec.Body.String())
	}

	// Target dir must still NOT exist before Approve & Finish.
	if _, err := os.Stat(targetDir); !os.IsNotExist(err) {
		t.Fatalf("targetDir %s must not exist prior to Approve & Finish", targetDir)
	}

	// 5. GET /api/wizard/progress reports all 5 steps at 100% and ready_score == 100.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("GET", "/api/wizard/progress", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/wizard/progress code=%d", rec.Code)
	}
	var prog struct {
		Status     string         `json:"status"`
		ReadyScore int            `json:"ready_score"`
		Steps      []StepProgress `json:"steps"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &prog); err != nil {
		t.Fatal(err)
	}
	if prog.Status != "staged" || prog.ReadyScore != 100 || len(prog.Steps) != 5 {
		t.Fatalf("unexpected progress payload: %+v", prog)
	}
	for _, st := range prog.Steps {
		if st.Percent != 100 || st.Status != "done" {
			t.Fatalf("expected step %s at 100%% done, got %+v", st.ID, st)
		}
	}

	// 6. POST /api/wizard/approve finalizes targetDir, writes PDF & plain-English header comments.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("POST", "/api/wizard/approve", strings.NewReader("{}")))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/wizard/approve code=%d body=%s", rec.Code, rec.Body.String())
	}

	pdfBytes, err := os.ReadFile(filepath.Join(targetDir, "specifications", "VIBE-RUN-SUMMARY-001.pdf"))
	if err != nil || !strings.HasPrefix(string(pdfBytes), "%PDF-") {
		t.Fatalf("expected valid VIBE-RUN-SUMMARY-001.pdf: err=%v", err)
	}

	// Verify generated comment-capable files start with plain-English header comments.
	headerChecks := []string{
		"src/app.grab",
		"cmd/server/main.go",
		"go.mod",
		"views/index.grab.html",
		"views/home.grab.html",
		"public/assets/site.css",
		"deploy/docker-compose.yml",
		".env",
		".env.example",
		"deploy/.env.example",
		".gitignore",
		"AGENTS.md",
		"README.md",
		"migrations/00_create_database.sql",
		"migrations/00_schema.sql",
		"migrations/01_sample_data.sql",
	}
	for _, rel := range headerChecks {
		b, rErr := os.ReadFile(filepath.Join(targetDir, filepath.FromSlash(rel)))
		if rErr != nil {
			t.Fatalf("missing generated file %s: %v", rel, rErr)
		}
		txt := string(b)
		if !strings.Contains(txt, "What this file does:") || !strings.Contains(txt, "What happens if deleted:") {
			t.Fatalf("file %s missing plain-English header comment:\n%s", rel, txt)
		}
	}

	// Verify doctor.Run (strict, skipping missing grab binary check if not installed on PATH) finds zero security/template/config violations.
	rep, err := doctor.Run(targetDir, doctor.Options{Strict: false})
	if err != nil {
		t.Fatalf("doctor.Run failed: %v", err)
	}
	if rep.Summary.Blocked > 0 {
		t.Fatalf("expected 0 blocked checks on approved project, got:\n%s", doctor.FormatPlainEnglish(rep))
	}

	// 7. Verify Cancel rollback leaves ZERO files in target directory.
	cancelTarget := filepath.Join(t.TempDir(), "cancelled-app")
	cancelSess := NewSession(SessionOptions{
		InitialConfig:  WizardConfig{ProjectName: "Cancelled App", TargetDir: cancelTarget},
		AuditOpts:      testAuditOpts(auditPath, now),
		SkipPrereqGate: true,
	})
	cancelHandler := NewHandler(cancelSess)
	cancelExec, _ := json.Marshal(map[string]any{
		"project_name":    "Cancelled App",
		"target_dir":      cancelTarget,
		"database_engine": "sqlite",
		"schema_template": "saas",
		"async":           false,
	})
	rec = httptest.NewRecorder()
	cancelHandler.ServeHTTP(rec, httptest.NewRequest("POST", "/api/wizard/execute", bytes.NewReader(cancelExec)))
	if rec.Code != http.StatusOK {
		t.Fatalf("cancel execute failed: code=%d body=%s", rec.Code, rec.Body.String())
	}
	stagePath := cancelSess.stagingDir
	if stagePath == "" {
		t.Fatal("expected non-empty staging directory before Cancel")
	}
	rec = httptest.NewRecorder()
	cancelHandler.ServeHTTP(rec, httptest.NewRequest("POST", "/api/wizard/cancel", strings.NewReader("{}")))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/wizard/cancel failed: code=%d", rec.Code)
	}
	if _, err := os.Stat(cancelTarget); !os.IsNotExist(err) {
		t.Fatalf("expected zero files / non-existent target dir after Cancel, stat err=%v", err)
	}
	if _, err := os.Stat(stagePath); !os.IsNotExist(err) {
		t.Fatalf("expected temp staging dir %s removed on Cancel", stagePath)
	}
}

func TestBrowserWizardDOMZeroDivZeroInnerHTMLZeroInlineStyle(t *testing.T) {
	sess := NewSession(SessionOptions{})
	handler := NewHandler(sess)

	// 1. HTML check: divCount === 0, zero inline style="", zero inline script/event handlers, all 5 step sections present.
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / failed: code=%d", rec.Code)
	}
	htmlBody := rec.Body.String()
	csp := rec.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "script-src 'self'") || strings.Contains(csp, "unsafe-inline") || strings.Contains(csp, "unsafe-eval") {
		t.Fatalf("unexpected strict CSP header: %q", csp)
	}
	if regexp.MustCompile(`(?i)<\s*/?\s*div\b`).MatchString(htmlBody) {
		t.Fatal("browser wizard index.html violates divCount === 0")
	}
	if regexp.MustCompile(`(?i)\bstyle\s*=`).MatchString(htmlBody) {
		t.Fatal("browser wizard index.html contains forbidden inline style=\"\" attribute")
	}
	if regexp.MustCompile(`(?i)\bon[a-z]{2,20}\s*=`).MatchString(htmlBody) {
		t.Fatal("browser wizard index.html contains forbidden inline event handler")
	}
	for _, id := range []string{`id="step-1"`, `id="step-2"`, `id="step-3"`, `id="step-4"`, `id="step-5"`} {
		if !strings.Contains(htmlBody, id) {
			t.Fatalf("browser wizard index.html missing %s", id)
		}
	}

	// 2. JS check: innerHTMLWriteCount === 0, zero eval(), zero .style writes, zero div creation, uses createElementNS + stroke-dashoffset.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("GET", "/wizard.js", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /wizard.js failed: code=%d", rec.Code)
	}
	jsBody := rec.Body.String()
	for _, forbidden := range []string{
		"innerHTML",
		"outerHTML",
		"insertAdjacentHTML",
		"document.write",
		"eval(",
		"new Function",
		".style.",
		`setAttribute("style"`,
		`setAttribute('style'`,
		`createElement("div")`,
		`createElement('div')`,
	} {
		if strings.Contains(jsBody, forbidden) {
			t.Fatalf("wizard.js contains forbidden token %q", forbidden)
		}
	}
	if !strings.Contains(jsBody, `createElementNS`) || !strings.Contains(jsBody, `stroke-dashoffset`) {
		t.Fatal("wizard.js must use createElementNS and setAttribute('stroke-dashoffset', ...)")
	}
	if !strings.Contains(jsBody, `"/grex/grex.js"`) {
		t.Fatal("wizard.js must import reactive primitives from /grex/grex.js")
	}

	// 3. Static Grex JS, tokens CSS, and wizard CSS endpoints respond 200 OK.
	for _, assetPath := range []string{"/grex/grex.js", "/grex/tokens.css", "/wizard.css"} {
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("GET", assetPath, nil))
		if rec.Code != http.StatusOK || rec.Body.Len() == 0 {
			t.Fatalf("GET %s failed: code=%d len=%d", assetPath, rec.Code, rec.Body.Len())
		}
	}
}

func TestScaffolderValidateTargetDirConfinement(t *testing.T) {
	ws := t.TempDir()
	for _, bad := range []string{
		"../escape",
		filepath.Join(ws, ".git"),
		filepath.Join(ws, ".env"),
		filepath.Join(ws, ".ssh"),
		filepath.Join(ws, "keys.pem"),
	} {
		if _, err := scaffolder.ValidateTargetDir(bad, false); err == nil {
			t.Fatalf("expected confinement error for %q", bad)
		}
	}
}

func TestTerminalWizardUnauditedNoticeAndCancelRollback(t *testing.T) {
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	auditPath := filepath.Join(t.TempDir(), ".grab", "system-audit.json")
	targetDir := filepath.Join(t.TempDir(), "term-cancel-app")

	sess := NewSession(SessionOptions{
		InitialConfig:  WizardConfig{ProjectName: "Term Cancel", TargetDir: targetDir},
		AuditOpts:      testAuditOpts(auditPath, now),
		SkipPrereqGate: true,
	})
	input := strings.Join([]string{
		"y",        // Run Pre-Flight System Audit now?
		"TermApp",  // Project name
		targetDir,  // Target directory
		"3",        // Web server: Caddy + Go
		"2",        // Database: SQLite
		"2",        // Payments: Stripe
		"1",        // Fulfillment: None
		"2",        // Email: SMTP
		"n",        // GrabLab
		"n",        // GrexBuilder
		"n",        // Grex AI
		"n",        // DataGrab
		"n",        // VPS Panel
		"n",        // Vibe PDF Run Reports
		"1",        // Schema: SaaS
		"y",        // Seed Starter Data
		"n",        // Cancel instead of Approve & Finish!
		"",
	}, "\n")

	var out bytes.Buffer
	res, err := RunTerminalWizard(context.Background(), strings.NewReader(input), &out, sess)
	if err != nil {
		t.Fatalf("RunTerminalWizard returned unexpected error: %v\nOut:\n%s", err, out.String())
	}
	if res != nil {
		t.Fatalf("expected nil result on Cancel, got %+v", res)
	}
	if !strings.Contains(out.String(), audit.UnauditedNotification) {
		t.Fatalf("expected unaudited notification in terminal output:\n%s", out.String())
	}
	if _, err := os.Stat(targetDir); !os.IsNotExist(err) {
		t.Fatalf("expected zero files created on Cancel, stat err=%v", err)
	}
}
