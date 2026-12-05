// What this file does: Tests workspace confinement (GRAB-E401), file map header summaries, read-only DB compliance, CSS/WCAG AA/AAA, .grab.html AST, SHA-256 snapshots, and embedded studio DOM purity.
// What happens if deleted: The grab current app studio package loses automated regression and security verification.
package studio

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

func TestWorkspaceConfinementAndSiblingReadOnly(t *testing.T) {
	parent := t.TempDir()
	activeDir := filepath.Join(parent, "app.progress")
	siblingDir := filepath.Join(parent, "other.progress")
	stableDir := filepath.Join(parent, "app.stable")

	for _, d := range []string{activeDir, siblingDir, stableDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(activeDir, "home.grab.html"), []byte("<main><h1>{title}</h1></main>\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(siblingDir, "notes.md"), []byte("// What this file does: Sibling reference notes.\n// What happens if deleted: Reference notes disappear.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stableDir, "secret.grab"), []byte("show \"stable\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	ws, err := NewWorkspace(activeDir, []string{siblingDir})
	if err != nil {
		t.Fatalf("NewWorkspace failed: %v", err)
	}
	if len(ws.Siblings) != 1 || ws.Siblings[0].Name != "other.progress" {
		t.Fatalf("expected 1 sibling other.progress, got %+v", ws.Siblings)
	}

	// Reject explicit *.stable sibling
	if _, err := NewWorkspace(activeDir, []string{stableDir}); err == nil || !strings.Contains(err.Error(), "GRAB-E401") {
		t.Fatalf("expected GRAB-E401 rejecting *.stable sibling, got %v", err)
	}

	srv, err := NewServer(ws)
	if err != nil {
		t.Fatal(err)
	}
	handler := srv.Handler()

	// 1. File map lists active + sibling, never *.stable
	req := httptest.NewRequest(http.MethodGet, "/api/app/file-map", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/app/file-map status=%d body=%s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "app.stable") {
		t.Fatalf("*.stable leaked into file-map: %s", rec.Body.String())
	}

	// 2. Read sibling file succeeds and surfaces header summary
	req = httptest.NewRequest(http.MethodGet, "/api/app/file?scope=sibling&repo=other.progress&path=notes.md", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 reading sibling, got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "Sibling reference notes.") {
		t.Fatalf("missing What-this-file-does summary in response: %s", rec.Body.String())
	}

	// 3. Write to sibling fails closed with 403 GRAB-E401
	body, _ := json.Marshal(map[string]any{
		"scope":   "sibling",
		"repo":    "other.progress",
		"path":    "notes.md",
		"content": "<main><p>Overwrite attempt</p></main>",
	})
	req = httptest.NewRequest(http.MethodPost, "/api/app/template/save", bytes.NewReader(body))
	req.Header.Set("X-CSRF-Token", srv.CSRFToken)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "GRAB-E401") {
		t.Fatalf("expected 403 GRAB-E401 on sibling write, got %d: %s", rec.Code, rec.Body.String())
	}

	// 4. Write with parent traversal or .git/.env fails with 403 GRAB-E401
	for _, badPath := range []string{"../other.progress/notes.md", ".env", ".git/config"} {
		b, _ := json.Marshal(map[string]any{
			"scope":   "active",
			"path":    badPath,
			"content": "<main><p>x</p></main>",
		})
		req = httptest.NewRequest(http.MethodPost, "/api/app/template/save", bytes.NewReader(b))
		req.Header.Set("X-CSRF-Token", srv.CSRFToken)
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "GRAB-E401") {
			t.Fatalf("expected 403 GRAB-E401 for %q, got %d: %s", badPath, rec.Code, rec.Body.String())
		}
	}

	// 5. Missing CSRF token returns 403
	req = httptest.NewRequest(http.MethodPost, "/api/app/template/save", bytes.NewReader(body))
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without X-CSRF-Token, got %d", rec.Code)
	}
}

func TestDatabaseInspectorReadOnlyCompliance(t *testing.T) {
	dir := t.TempDir()
	dbDir := filepath.Join(dir, "storage")
	migDir := filepath.Join(dir, "migrations")
	if err := os.MkdirAll(dbDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(migDir, 0o755); err != nil {
		t.Fatal(err)
	}

	dbPath := filepath.Join(dbDir, "studio.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`
		CREATE TABLE products (
			id INTEGER PRIMARY KEY,
			slug TEXT NOT NULL,
			legacy_sku VARCHAR(32),
			price_cents BIGINT NOT NULL,
			bad_float REAL
		);
	`)
	_ = db.Close()
	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(migDir, "002_postgres.sql"), []byte(`
		CREATE TABLE orders (
			id TEXT PRIMARY KEY,
			total_cents BIGINT NOT NULL,
			legacy_code VARCHAR(64),
			legacy_num INT
		);
	`), 0o644); err != nil {
		t.Fatal(err)
	}

	rep, err := InspectDatabases(context.Background(), dir)
	if err != nil {
		t.Fatalf("InspectDatabases failed: %v", err)
	}
	if !rep.ReadOnly {
		t.Fatal("expected ReadOnly=true")
	}
	if rep.Summary.TotalTables < 2 {
		t.Fatalf("expected at least 2 tables, got %d", rep.Summary.TotalTables)
	}
	if rep.Summary.VarcharViolations < 2 {
		t.Fatalf("expected >= 2 VARCHAR violations, got %d", rep.Summary.VarcharViolations)
	}
	if rep.Summary.FloatViolations != 1 {
		t.Fatalf("expected 1 FLOAT/REAL violation, got %d", rep.Summary.FloatViolations)
	}
	if rep.Summary.SmallIntWarnings != 1 {
		t.Fatalf("expected 1 INT vs BIGINT warning, got %d", rep.Summary.SmallIntWarnings)
	}
}

func TestCSSManagerStatesContrastAndSave(t *testing.T) {
	dir := t.TempDir()
	ws, err := NewWorkspace(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	srv, err := NewServer(ws)
	if err != nil {
		t.Fatal(err)
	}
	h := srv.Handler()

	// Reject low-contrast Light mode token pair (GREX-A11Y-001)
	badTokens, _ := json.Marshal(map[string]any{
		"scope": "active",
		"base_tokens": map[string]string{
			"--grex-color-bg":   "#ffffff",
			"--grex-color-text": "#cbd5e1",
		},
		"light_tokens": map[string]string{
			"--grex-color-bg":   "#ffffff",
			"--grex-color-text": "#cbd5e1",
		},
		"dark_tokens": map[string]string{
			"--grex-color-bg":   "#0f172a",
			"--grex-color-text": "#f8fafc",
		},
	})
	req := httptest.NewRequest(http.MethodPost, "/api/app/tokens/save", bytes.NewReader(badTokens))
	req.Header.Set("X-CSRF-Token", srv.CSRFToken)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "GREX-A11Y-001") {
		t.Fatalf("expected 422 GREX-A11Y-001, got %d: %s", rec.Code, rec.Body.String())
	}

	// Save valid class with :hover and :focus states
	goodClasses, _ := json.Marshal(map[string]any{
		"scope": "active",
		"classes": map[string]ClassRule{
			"cta-btn": {
				Base:  map[string]string{"background-color": "#047857", "color": "#ffffff"},
				Hover: map[string]string{"background-color": "#065f46"},
				Focus: map[string]string{"outline": "2px solid #0284c7"},
			},
		},
	})
	req = httptest.NewRequest(http.MethodPost, "/api/app/classes/save", bytes.NewReader(goodClasses))
	req.Header.Set("X-CSRF-Token", srv.CSRFToken)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 saving classes, got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), ".grex-c-cta-btn:hover") || !strings.Contains(rec.Body.String(), ".grex-c-cta-btn:focus") {
		t.Fatalf("compiled CSS missing :hover/:focus selectors: %s", rec.Body.String())
	}

	// Evaluate WCAG AAA contrast
	eval, ok := EvaluateWCAG("#0f172a", "#ffffff", false)
	if !ok || !eval.AAPass || !eval.AAAPass || eval.Level != "AAA" {
		t.Fatalf("expected AAA pass for #0f172a on #ffffff, got %+v", eval)
	}
}

func TestTemplateASTBindingProtectionSnapshotAndRestore(t *testing.T) {
	dir := t.TempDir()
	origHTML := "<!doctype html>\n<main>\n  <header><h1>Welcome {site_title}</h1></header>\n  <section><p>Price: {price}</p></section>\n  <footer><p>Footer</p></footer>\n</main>\n"
	if err := os.WriteFile(filepath.Join(dir, "page.grab.html"), []byte(origHTML), 0o644); err != nil {
		t.Fatal(err)
	}

	ws, err := NewWorkspace(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	srv, err := NewServer(ws)
	if err != nil {
		t.Fatal(err)
	}
	h := srv.Handler()

	// Reject <div> and inline style=""
	for _, badHTML := range []string{
		"<main><div>{site_title} {price}</div></main>",
		`<main><section style="color:red">{site_title} {price}</section></main>`,
	} {
		b, _ := json.Marshal(map[string]any{"scope": "active", "path": "page.grab.html", "content": badHTML})
		req := httptest.NewRequest(http.MethodPost, "/api/app/template/save", bytes.NewReader(b))
		req.Header.Set("X-CSRF-Token", srv.CSRFToken)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("expected 422 for impure HTML %s, got %d: %s", badHTML, rec.Code, rec.Body.String())
		}
	}

	// Reject dropping protected {price} binding
	missingBindingHTML := "<main><header><h1>Welcome {site_title}</h1></header></main>"
	b, _ := json.Marshal(map[string]any{"scope": "active", "path": "page.grab.html", "content": missingBindingHTML})
	req := httptest.NewRequest(http.MethodPost, "/api/app/template/save", bytes.NewReader(b))
	req.Header.Set("X-CSRF-Token", srv.CSRFToken)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "{price}") {
		t.Fatalf("expected 422 protecting {price}, got %d: %s", rec.Code, rec.Body.String())
	}

	// Save valid edit -> produces SHA-256 snapshot, then restore restores exact original bytes
	updatedHTML := "<!doctype html>\n<main>\n  <header><h1>Hello {site_title}</h1></header>\n  <section><p>Updated: {price}</p></section>\n  <footer><p>Footer</p></footer>\n</main>\n"
	b, _ = json.Marshal(map[string]any{"scope": "active", "path": "page.grab.html", "content": updatedHTML, "summary": "Update copy"})
	req = httptest.NewRequest(http.MethodPost, "/api/app/template/save", bytes.NewReader(b))
	req.Header.Set("X-CSRF-Token", srv.CSRFToken)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 saving valid template, got %d: %s", rec.Code, rec.Body.String())
	}
	var saveResp struct {
		OK       bool             `json:"ok"`
		Snapshot SnapshotManifest `json:"snapshot"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &saveResp); err != nil {
		t.Fatal(err)
	}
	if saveResp.Snapshot.SnapshotID == "" || saveResp.Snapshot.BundleSHA256 == "" {
		t.Fatalf("expected valid SHA-256 snapshot manifest, got %+v", saveResp.Snapshot)
	}

	// Restore snapshot
	req = httptest.NewRequest(http.MethodPost, "/api/app/snapshots/"+saveResp.Snapshot.SnapshotID+"/restore", bytes.NewReader([]byte("{}")))
	req.Header.Set("X-CSRF-Token", srv.CSRFToken)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 restoring snapshot, got %d: %s", rec.Code, rec.Body.String())
	}
	restoredBytes, err := os.ReadFile(filepath.Join(dir, "page.grab.html"))
	if err != nil {
		t.Fatal(err)
	}
	if string(restoredBytes) != origHTML {
		t.Fatalf("restored template does not match original:\ngot:\n%s\nwant:\n%s", string(restoredBytes), origHTML)
	}
}

func TestStudioAssetsDOMPurityAndCSP(t *testing.T) {
	dir := t.TempDir()
	ws, err := NewWorkspace(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	srv, err := NewServer(ws)
	if err != nil {
		t.Fatal(err)
	}
	h := srv.Handler()

	// Check GET / HTML purity + CSP
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / status=%d", rec.Code)
	}
	csp := rec.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "style-src 'self'") || !strings.Contains(csp, "script-src 'self'") {
		t.Fatalf("unexpected CSP header: %q", csp)
	}
	htmlBody := rec.Body.String()
	if regexp.MustCompile(`(?i)<\s*/?\s*div[\s>]`).MatchString(htmlBody) {
		t.Fatal("forbidden <div> found in studio index.html")
	}
	if regexp.MustCompile(`(?i)\sstyle\s*=`).MatchString(htmlBody) {
		t.Fatal("forbidden inline style=\"\" found in studio index.html")
	}

	// Check studio.js and icons.js for zero innerHTML writes, zero eval, zero element.style, and createElementNS usage
	for _, asset := range []string{"assets/studio.js", "assets/icons.js"} {
		raw, err := studioAssets.ReadFile(asset)
		if err != nil {
			t.Fatal(err)
		}
		txt := string(raw)
		for _, forbidden := range []string{"innerHTML", "outerHTML", "insertAdjacentHTML", "document.write", "eval(", "new Function(", ".style."} {
			if strings.Contains(txt, forbidden) {
				t.Fatalf("forbidden pattern %q found in %s", forbidden, asset)
			}
		}
		if regexp.MustCompile(`createElement\s*\(\s*["']div["']`).MatchString(txt) {
			t.Fatalf("forbidden createElement('div') found in %s", asset)
		}
	}
	iconsRaw, _ := studioAssets.ReadFile("assets/icons.js")
	if !strings.Contains(string(iconsRaw), `createElementNS(`) || !strings.Contains(string(iconsRaw), `http://www.w3.org/2000/svg`) {
		t.Fatal("icons.js must use createElementNS('http://www.w3.org/2000/svg', ...)")
	}
}
