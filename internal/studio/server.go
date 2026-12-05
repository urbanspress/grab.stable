// What this file does: Serves the loopback-only HTTP server and REST endpoints for grab current app with strict CSP, CSRF protection, and GRAB-E401 write isolation.
// What happens if deleted: The grab current app browser hub cannot start or respond to studio API requests.
package studio

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"grab/internal/scaffolder"
)

//go:embed assets/index.html assets/studio.css assets/icons.js assets/studio.js
var studioAssets embed.FS

// ServeOptions configures the grab current app local browser studio HTTP server.
type ServeOptions struct {
	Addr     string
	NoOpen   bool
	Stdout   io.Writer
	Stderr   io.Writer
	ReadyCh  chan<- string
	OpenFn   func(url string) error
}

// Server holds the workspace confinement state and session CSRF token for grab current app.
type Server struct {
	Workspace *Workspace
	CSRFToken string
}

// NewServer creates a Server bound to ws with a fresh cryptographic CSRF token.
func NewServer(ws *Workspace) (*Server, error) {
	if ws == nil {
		return nil, errors.New("workspace is required")
	}
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return nil, err
	}
	return &Server{
		Workspace: ws,
		CSRFToken: base64.RawURLEncoding.EncodeToString(raw[:]),
	}, nil
}

// Handler returns the HTTP handler for grab current app.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		raw, err := studioAssets.ReadFile("assets/index.html")
		if err != nil {
			http.Error(w, "missing studio shell", http.StatusInternalServerError)
			return
		}
		rendered := strings.ReplaceAll(string(raw), "__GREX_CSRF_TOKEN__", s.CSRFToken)
		setSecurityHeaders(w)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, rendered)
	})

	mux.HandleFunc("GET /studio.css", func(w http.ResponseWriter, r *http.Request) {
		serveEmbeddedAsset(w, "assets/studio.css", "text/css; charset=utf-8")
	})
	mux.HandleFunc("GET /studio.js", func(w http.ResponseWriter, r *http.Request) {
		serveEmbeddedAsset(w, "assets/studio.js", "application/javascript; charset=utf-8")
	})
	mux.HandleFunc("GET /icons.js", func(w http.ResponseWriter, r *http.Request) {
		serveEmbeddedAsset(w, "assets/icons.js", "application/javascript; charset=utf-8")
	})
	mux.HandleFunc("GET /grex/grex.js", func(w http.ResponseWriter, r *http.Request) {
		setSecurityHeaders(w)
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		_, _ = w.Write(scaffolder.EmbeddedGrexJS())
	})
	mux.HandleFunc("GET /grex/tokens.css", func(w http.ResponseWriter, r *http.Request) {
		setSecurityHeaders(w)
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		_, _ = w.Write(scaffolder.EmbeddedGrexTokensCSS())
	})

	mux.HandleFunc("GET /api/app/session", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":         true,
			"csrf_token": s.CSRFToken,
			"active":     s.Workspace.Active,
			"siblings":   s.Workspace.Siblings,
		})
	})

	mux.HandleFunc("GET /api/app/file-map", func(w http.ResponseWriter, r *http.Request) {
		rep, err := BuildFileMap(s.Workspace)
		if err != nil {
			writeJSONErr(w, statusForError(err), err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":       true,
			"active":   rep.Active,
			"siblings": rep.Siblings,
		})
	})

	mux.HandleFunc("GET /api/app/file", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		detail, err := ReadFileDetail(s.Workspace, q.Get("scope"), q.Get("repo"), q.Get("path"))
		if err != nil {
			writeJSONErr(w, statusForError(err), err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":   true,
			"file": detail,
		})
	})

	mux.HandleFunc("GET /api/app/db/inspect", func(w http.ResponseWriter, r *http.Request) {
		rep, err := InspectDatabases(r.Context(), s.Workspace.Active.Root)
		if err != nil {
			writeJSONErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"inspect": rep,
		})
	})

	mux.HandleFunc("GET /api/app/css", func(w http.ResponseWriter, r *http.Request) {
		state := LoadCSSState(s.Workspace.Active.Root)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":  true,
			"css": state,
		})
	})

	mux.HandleFunc("GET /api/app/live.css", func(w http.ResponseWriter, r *http.Request) {
		state := LoadCSSState(s.Workspace.Active.Root)
		setSecurityHeaders(w)
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = io.WriteString(w, state.CompiledCSS)
	})

	mux.HandleFunc("POST /api/app/css/contrast", func(w http.ResponseWriter, r *http.Request) {
		if !s.verifyCSRF(r) {
			writeJSONErr(w, http.StatusForbidden, "Invalid or missing X-CSRF-Token")
			return
		}
		var req struct {
			FgColor   string `json:"fg_color"`
			BgColor   string `json:"bg_color"`
			LargeText bool   `json:"large_text"`
		}
		if err := decodeJSONBody(r, &req); err != nil {
			writeJSONErr(w, http.StatusBadRequest, err.Error())
			return
		}
		eval, ok := EvaluateWCAG(req.FgColor, req.BgColor, req.LargeText)
		if !ok {
			writeJSONErr(w, http.StatusUnprocessableEntity, "Colors must be valid #RGB, #RRGGBB, or rgb() values")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":       true,
			"contrast": eval,
		})
	})

	mux.HandleFunc("GET /api/app/template/parse", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		detail, err := ReadFileDetail(s.Workspace, q.Get("scope"), q.Get("repo"), q.Get("path"))
		if err != nil {
			writeJSONErr(w, statusForError(err), err.Error())
			return
		}
		parsed, err := ParseTemplateAST(detail.Content)
		if err != nil {
			writeJSONErr(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"file":      detail,
			"template":  parsed,
		})
	})

	mux.HandleFunc("POST /api/app/template/save", func(w http.ResponseWriter, r *http.Request) {
		if !s.verifyCSRF(r) {
			writeJSONErr(w, http.StatusForbidden, "Invalid or missing X-CSRF-Token")
			return
		}
		var req struct {
			Scope            string        `json:"scope"`
			Repo             string        `json:"repo"`
			Path             string        `json:"path"`
			Content          string        `json:"content"`
			AST              *ParsedTemplate `json:"ast,omitempty"`
			ExpectedBindings []string      `json:"expected_bindings,omitempty"`
			Summary          string        `json:"summary"`
		}
		if err := decodeJSONBody(r, &req); err != nil {
			writeJSONErr(w, http.StatusBadRequest, err.Error())
			return
		}
		if _, _, err := s.Workspace.ResolveWrite(req.Scope, req.Repo, req.Path); err != nil {
			writeJSONErr(w, http.StatusForbidden, err.Error())
			return
		}
		source := req.Content
		if strings.TrimSpace(source) == "" && req.AST != nil {
			source = SerializeTemplateAST(req.AST)
		}
		if strings.TrimSpace(source) == "" {
			writeJSONErr(w, http.StatusUnprocessableEntity, "template content cannot be empty")
			return
		}
		// Preserve pre-existing bindings if caller didn't explicitly supply expected_bindings.
		expected := req.ExpectedBindings
		if len(expected) == 0 {
			if existing, err := ReadFileDetail(s.Workspace, "active", "", req.Path); err == nil {
				if prevParsed, pErr := ParseTemplateAST(existing.Content); pErr == nil {
					expected = prevParsed.Audit.Bindings
				}
			}
		}
		parsed, err := ValidateTemplateSource(req.Path, source, expected)
		if err != nil {
			writeJSONErr(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		manifest, postSHA, err := SaveWithSnapshot(s.Workspace, req.Path, []byte(source), req.Summary)
		if err != nil {
			writeJSONErr(w, statusForError(err), err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":          true,
			"path":        req.Path,
			"post_sha256": postSHA,
			"snapshot":    manifest,
			"template":    parsed,
		})
	})

	mux.HandleFunc("POST /api/app/tokens/save", func(w http.ResponseWriter, r *http.Request) {
		if !s.verifyCSRF(r) {
			writeJSONErr(w, http.StatusForbidden, "Invalid or missing X-CSRF-Token")
			return
		}
		var req struct {
			Scope       string            `json:"scope"`
			Repo        string            `json:"repo"`
			Path        string            `json:"path"`
			BaseTokens  map[string]string `json:"base_tokens"`
			LightTokens map[string]string `json:"light_tokens"`
			DarkTokens  map[string]string `json:"dark_tokens"`
		}
		if err := decodeJSONBody(r, &req); err != nil {
			writeJSONErr(w, http.StatusBadRequest, err.Error())
			return
		}
		targetRel := strings.TrimSpace(req.Path)
		if targetRel == "" {
			targetRel, _ = ResolveCSSPaths(s.Workspace.Active.Root)
		}
		if _, _, err := s.Workspace.ResolveWrite(req.Scope, req.Repo, targetRel); err != nil {
			writeJSONErr(w, http.StatusForbidden, err.Error())
			return
		}
		evals, allAA := EvaluateThemeContrast(req.BaseTokens, req.LightTokens, req.DarkTokens)
		if !allAA {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
				"ok":       false,
				"code":     "GREX-A11Y-001",
				"error":    "Light or Dark mode color pair falls below WCAG AA 4.5:1 contrast minimum.",
				"contrast": evals,
			})
			return
		}
		compiled, err := CompileTokensCSS(req.BaseTokens, req.LightTokens, req.DarkTokens)
		if err != nil {
			writeJSONErr(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		manifest, postSHA, err := SaveWithSnapshot(s.Workspace, targetRel, []byte(compiled), "Update tokens.css design tokens")
		if err != nil {
			writeJSONErr(w, statusForError(err), err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":          true,
			"path":        targetRel,
			"post_sha256": postSHA,
			"snapshot":    manifest,
			"contrast":    evals,
			"tokens_css":  compiled,
		})
	})

	mux.HandleFunc("POST /api/app/classes/save", func(w http.ResponseWriter, r *http.Request) {
		if !s.verifyCSRF(r) {
			writeJSONErr(w, http.StatusForbidden, "Invalid or missing X-CSRF-Token")
			return
		}
		var req struct {
			Scope   string               `json:"scope"`
			Repo    string               `json:"repo"`
			Path    string               `json:"path"`
			Classes map[string]ClassRule `json:"classes"`
		}
		if err := decodeJSONBody(r, &req); err != nil {
			writeJSONErr(w, http.StatusBadRequest, err.Error())
			return
		}
		targetRel := strings.TrimSpace(req.Path)
		if targetRel == "" {
			_, targetRel = ResolveCSSPaths(s.Workspace.Active.Root)
		}
		if _, _, err := s.Workspace.ResolveWrite(req.Scope, req.Repo, targetRel); err != nil {
			writeJSONErr(w, http.StatusForbidden, err.Error())
			return
		}
		cur := LoadCSSState(s.Workspace.Active.Root)
		compiled, err := CompileBuilderCSS(cur.TokensCSS, req.Classes)
		if err != nil {
			writeJSONErr(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		manifest, postSHA, err := SaveWithSnapshot(s.Workspace, targetRel, []byte(compiled), "Update builder.css .grex-c-* classes")
		if err != nil {
			writeJSONErr(w, statusForError(err), err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":           true,
			"path":         targetRel,
			"post_sha256":  postSHA,
			"snapshot":     manifest,
			"compiled_css": compiled,
		})
	})

	mux.HandleFunc("GET /api/app/snapshots", func(w http.ResponseWriter, r *http.Request) {
		snaps, err := ListSnapshots(s.Workspace.Active.Root)
		if err != nil {
			writeJSONErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"snapshots": snaps,
		})
	})

	mux.HandleFunc("POST /api/app/snapshots/{id}/restore", func(w http.ResponseWriter, r *http.Request) {
		if !s.verifyCSRF(r) {
			writeJSONErr(w, http.StatusForbidden, "Invalid or missing X-CSRF-Token")
			return
		}
		snapID := r.PathValue("id")
		manifest, err := RestoreSnapshot(s.Workspace, snapID)
		if err != nil {
			writeJSONErr(w, statusForError(err), err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":       true,
			"restored": manifest,
		})
	})

	return mux
}

func (s *Server) verifyCSRF(r *http.Request) bool {
	got := strings.TrimSpace(r.Header.Get("X-CSRF-Token"))
	if got == "" || len(got) != len(s.CSRFToken) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(s.CSRFToken)) == 1
}

// Serve binds to loopback (127.0.0.1 / ::1 / localhost) and runs the grab current app studio server until ctx is cancelled.
func Serve(ctx context.Context, srvState *Server, opts ServeOptions) error {
	if ctx == nil {
		ctx = context.Background()
	}
	addr := strings.TrimSpace(opts.Addr)
	if addr == "" {
		addr = "127.0.0.1:0"
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("invalid studio bind address %q: %w", addr, err)
	}
	if host != "127.0.0.1" && host != "::1" && host != "localhost" {
		return fmt.Errorf("grab current app must bind to loopback only (got %q)", host)
	}

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", addr, err)
	}
	url := "http://" + ln.Addr().String() + "/"
	if opts.ReadyCh != nil {
		select {
		case opts.ReadyCh <- url:
		default:
		}
	}

	if opts.Stdout != nil {
		fmt.Fprintln(opts.Stdout, "GRAB Current App Visual Studio (Local Loopback)")
		fmt.Fprintf(opts.Stdout, "  Active Project: %s (%s)\n", srvState.Workspace.Active.Name, srvState.Workspace.Active.Root)
		fmt.Fprintf(opts.Stdout, "  Sibling Refs:   %d read-only *.progress repo(s)\n", len(srvState.Workspace.Siblings))
		fmt.Fprintf(opts.Stdout, "  Studio URL:     %s\n", url)
		fmt.Fprintln(opts.Stdout, "  Press Ctrl+C to stop.")
	}

	httpSrv := &http.Server{
		Handler:           srvState.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		if err := httpSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		errCh <- nil
	}()

	if !opts.NoOpen {
		openFn := opts.OpenFn
		if openFn == nil {
			openFn = openBrowser
		}
		if err := openFn(url); err != nil && opts.Stderr != nil {
			fmt.Fprintf(opts.Stderr, "Note: could not auto-open browser (%v). Open %s manually.\n", err, url)
		}
	}

	select {
	case <-ctx.Done():
	case err := <-errCh:
		return err
	}

	shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(shutCtx)
	return <-errCh
}

func openBrowser(url string) error {
	switch runtime.GOOS {
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	case "darwin":
		return exec.Command("open", url).Start()
	default:
		return exec.Command("xdg-open", url).Start()
	}
}

func serveEmbeddedAsset(w http.ResponseWriter, assetPath, contentType string) {
	data, err := studioAssets.ReadFile(assetPath)
	if err != nil {
		http.NotFound(w, nil)
		return
	}
	setSecurityHeaders(w)
	w.Header().Set("Content-Type", contentType)
	_, _ = w.Write(data)
}

func setSecurityHeaders(w http.ResponseWriter) {
	w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self'; script-src 'self'; object-src 'none'; base-uri 'none'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
}

func decodeJSONBody(r *http.Request, dst any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, maxStudioReadBytes))
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("invalid JSON body: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	setSecurityHeaders(w)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(payload)
}

func writeJSONErr(w http.ResponseWriter, status int, msg string) {
	code := ""
	if strings.Contains(msg, "GRAB-E401") {
		code = "GRAB-E401"
	} else if strings.Contains(msg, "GREX-A11Y-001") {
		code = "GREX-A11Y-001"
	} else if strings.Contains(msg, "GREX-SEC-003") {
		code = "GREX-SEC-003"
	}
	payload := map[string]any{"ok": false, "error": msg}
	if code != "" {
		payload["code"] = code
	}
	writeJSON(w, status, payload)
}

func statusForError(err error) int {
	if err == nil {
		return http.StatusOK
	}
	msg := err.Error()
	if strings.Contains(msg, "GRAB-E401") {
		return http.StatusForbidden
	}
	if strings.Contains(msg, "GREX-A11Y") || strings.Contains(msg, "GREX-SEC") {
		return http.StatusUnprocessableEntity
	}
	return http.StatusBadRequest
}
