package wizard

import (
	"context"
	"embed"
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

//go:embed assets/index.html assets/wizard.css assets/wizard.js
var wizardAssets embed.FS

// ServeOptions configures the local Browser Pre-Flight Setup Wizard HTTP server.
type ServeOptions struct {
	Addr     string
	NoOpen   bool
	Stdout   io.Writer
	Stderr   io.Writer
	ReadyCh  chan<- string
	OpenFn   func(url string) error
}

// NewHandler returns the HTTP handler for the Browser Pre-Flight Setup Wizard.
func NewHandler(session *Session) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		serveEmbeddedAsset(w, "assets/index.html", "text/html; charset=utf-8")
	})
	mux.HandleFunc("GET /wizard.css", func(w http.ResponseWriter, r *http.Request) {
		serveEmbeddedAsset(w, "assets/wizard.css", "text/css; charset=utf-8")
	})
	mux.HandleFunc("GET /wizard.js", func(w http.ResponseWriter, r *http.Request) {
		serveEmbeddedAsset(w, "assets/wizard.js", "application/javascript; charset=utf-8")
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

	mux.HandleFunc("GET /api/wizard/state", func(w http.ResponseWriter, r *http.Request) {
		writeJSONResp(w, http.StatusOK, session.Snapshot())
	})

	mux.HandleFunc("GET /api/wizard/progress", func(w http.ResponseWriter, r *http.Request) {
		snap := session.Snapshot()
		writeJSONResp(w, http.StatusOK, map[string]any{
			"status":         snap.Status,
			"ready_score":    snap.ReadyScore,
			"steps":          snap.Steps,
			"staged_files":   snap.StagedFiles,
			"staging_active": snap.StagingActive,
			"error":          snap.Error,
		})
	})

	mux.HandleFunc("POST /api/wizard/audit", func(w http.ResponseWriter, r *http.Request) {
		st, err := session.RunAudit(r.Context())
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSONResp(w, http.StatusOK, map[string]any{
			"ok":                true,
			"pre_flight_notice": st.Notification,
			"audit_state":       st,
		})
	})

	mux.HandleFunc("POST /api/wizard/install-tool", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ToolID    string `json:"tool_id"`
			Confirmed bool   `json:"confirmed"`
		}
		if err := decodeLimitedJSON(r, &req); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		res, st, err := session.InstallMissingTool(r.Context(), req.ToolID, req.Confirmed)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSONResp(w, http.StatusOK, map[string]any{
			"ok":          true,
			"result":      res,
			"audit_state": st,
		})
	})

	mux.HandleFunc("POST /api/wizard/db/discover", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Engine string `json:"engine"`
		}
		if err := decodeLimitedJSON(r, &req); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		res := session.DiscoverDatabases(r.Context(), req.Engine)
		writeJSONResp(w, http.StatusOK, res)
	})

	mux.HandleFunc("POST /api/wizard/execute", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			WizardConfig
			Async *bool `json:"async,omitempty"`
		}
		if err := decodeLimitedJSON(r, &req); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		async := true
		if req.Async != nil {
			async = *req.Async
		}
		if err := session.Execute(context.Background(), req.WizardConfig, async); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		statusCode := http.StatusOK
		if async {
			statusCode = http.StatusAccepted
		}
		writeJSONResp(w, statusCode, session.Snapshot())
	})

	mux.HandleFunc("POST /api/wizard/approve", func(w http.ResponseWriter, r *http.Request) {
		res, err := session.Approve(r.Context())
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSONResp(w, http.StatusOK, map[string]any{
			"ok":     true,
			"result": res,
		})
	})

	mux.HandleFunc("POST /api/wizard/cancel", func(w http.ResponseWriter, r *http.Request) {
		if err := session.Cancel(); err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSONResp(w, http.StatusOK, map[string]any{
			"ok":     true,
			"status": "cancelled",
		})
	})

	return mux
}

// Serve starts the loopback-only Browser Pre-Flight Setup Wizard on 127.0.0.1:0 (or opts.Addr)
// and blocks until the user clicks Approve & Finish, Cancel, or ctx is cancelled.
func Serve(ctx context.Context, session *Session, opts ServeOptions) error {
	if ctx == nil {
		ctx = context.Background()
	}
	addr := strings.TrimSpace(opts.Addr)
	if addr == "" {
		addr = "127.0.0.1:0"
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("invalid wizard bind address %q: %w", addr, err)
	}
	if host != "127.0.0.1" && host != "::1" && host != "localhost" {
		return fmt.Errorf("wizard must bind to loopback only (got %q)", host)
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
		snap := session.Snapshot()
		fmt.Fprintln(opts.Stdout, "GRAB Pre-Flight Setup Wizard (Browser Mode)")
		fmt.Fprintf(opts.Stdout, "  Pre-Flight: %s\n", snap.PreFlightNotice)
		fmt.Fprintf(opts.Stdout, "  Wizard URL: %s\n", url)
		fmt.Fprintln(opts.Stdout, "  Complete setup in your browser (Approve & Finish or Cancel to exit).")
	}

	srv := &http.Server{
		Handler:           NewHandler(session),
		ReadHeaderTimeout: 10 * time.Second,
	}

	serveErrCh := make(chan error, 1)
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErrCh <- err
			return
		}
		serveErrCh <- nil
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
		_ = session.Cancel()
	case <-session.Done():
	case err := <-serveErrCh:
		return err
	}

	shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutCtx)
	return <-serveErrCh
}

func openBrowser(url string) error {
	switch runtime.GOOS {
	case "windows":
		return exec.Command("cmd", "/c", "start", "", url).Start()
	case "darwin":
		return exec.Command("open", url).Start()
	default:
		return exec.Command("xdg-open", url).Start()
	}
}

func serveEmbeddedAsset(w http.ResponseWriter, assetPath, contentType string) {
	data, err := wizardAssets.ReadFile(assetPath)
	if err != nil {
		http.Error(w, "asset not found", http.StatusNotFound)
		return
	}
	setSecurityHeaders(w)
	w.Header().Set("Content-Type", contentType)
	_, _ = w.Write(data)
}

func setSecurityHeaders(w http.ResponseWriter) {
	w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self'; script-src 'self'; object-src 'none'; base-uri 'none'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
}

func writeJSONResp(w http.ResponseWriter, code int, payload any) {
	setSecurityHeaders(w)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(payload)
}

func writeJSONError(w http.ResponseWriter, code int, msg string) {
	writeJSONResp(w, code, map[string]any{
		"ok":    false,
		"error": msg,
	})
}

func decodeLimitedJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	return dec.Decode(dst)
}
