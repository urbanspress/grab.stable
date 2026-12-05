package audit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"grab/internal/doctor"
)

const (
	// UnauditedNotification is displayed in both terminal and browser UI when ~/.grab/system-audit.json is missing or stale.
	UnauditedNotification = "System has not been audited yet — run Pre-Flight System Audit before installing your app."

	// AuditMaxAge defines when a cached audit snapshot is considered stale.
	AuditMaxAge = 7 * 24 * time.Hour
)

// ToolStatus captures detection and installation details for one audited toolchain component.
type ToolStatus struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Detected       bool   `json:"detected"`
	Version        string `json:"version,omitempty"`
	Path           string `json:"path,omitempty"`
	Detail         string `json:"detail,omitempty"`
	Required       bool   `json:"required"`
	InstallCommand string `json:"install_command,omitempty"`
	InstallGuide   string `json:"install_guide,omitempty"`
}

// SystemAudit is persisted to ~/.grab/system-audit.json.
type SystemAudit struct {
	SchemaVersion    string       `json:"schema_version"`
	AuditedAtUTC     string       `json:"audited_at_utc"`
	OS               string       `json:"os"`
	Arch             string       `json:"arch"`
	Hostname         string       `json:"hostname,omitempty"`
	ReadinessPercent int          `json:"readiness_percent"`
	Tools            []ToolStatus `json:"tools"`
}

// AuditState describes the loaded state of ~/.grab/system-audit.json.
type AuditState struct {
	Path         string       `json:"path"`
	Status       string       `json:"status"` // "missing", "stale", "fresh"
	Notification string       `json:"notification"`
	Audit        *SystemAudit `json:"audit,omitempty"`
}

// InstallResult describes the outcome of an opt-in missing tool installation.
type InstallResult struct {
	ToolID   string `json:"tool_id"`
	Executed bool   `json:"executed"`
	Success  bool   `json:"success"`
	Command  string `json:"command"`
	Output   string `json:"output"`
	Message  string `json:"message"`
}

// Options configures system audit and installation hooks (injectable for unit tests).
type Options struct {
	AuditPath    string
	GrabBinary   string
	OS           string
	Arch         string
	Now          func() time.Time
	LookPathFn   func(string) (string, error)
	RunCmdFn     func(ctx context.Context, name string, args ...string) ([]byte, error)
	DialTCPFn    func(addr string) error
	RunInstallFn func(ctx context.Context, name string, args ...string) ([]byte, error)
}

var (
	reGoVersion   = regexp.MustCompile(`go(\d+\.\d+(?:\.\d+)?)`)
	reGrabVersion = regexp.MustCompile(`GRAB\s+v?(\d+\.\d+\.\d+)`)
	reSemver      = regexp.MustCompile(`(\d+\.\d+(?:\.\d+)?)`)
)

// DefaultAuditPath returns ~/.grab/system-audit.json using os.UserHomeDir().
func DefaultAuditPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return "", fmt.Errorf("unable to resolve user home directory: %w", err)
	}
	return filepath.Join(home, ".grab", "system-audit.json"), nil
}

// ResolveAuditPath returns opts.AuditPath when set, otherwise DefaultAuditPath().
func ResolveAuditPath(opts Options) (string, error) {
	if strings.TrimSpace(opts.AuditPath) != "" {
		return filepath.Clean(strings.TrimSpace(opts.AuditPath)), nil
	}
	return DefaultAuditPath()
}

// LoadAuditState reads ~/.grab/system-audit.json and reports whether it is missing, stale, or fresh.
func LoadAuditState(opts Options) AuditState {
	path, err := ResolveAuditPath(opts)
	if err != nil {
		return AuditState{
			Status:       "missing",
			Notification: UnauditedNotification,
		}
	}
	state := AuditState{
		Path: path,
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		state.Status = "missing"
		state.Notification = UnauditedNotification
		return state
	}
	var a SystemAudit
	if err := json.Unmarshal(raw, &a); err != nil || len(a.Tools) == 0 {
		state.Status = "stale"
		state.Notification = UnauditedNotification
		return state
	}

	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	targetOS := opts.OS
	if targetOS == "" {
		targetOS = runtime.GOOS
	}
	targetArch := opts.Arch
	if targetArch == "" {
		targetArch = runtime.GOARCH
	}

	auditedAt, parseErr := time.Parse(time.RFC3339, strings.TrimSpace(a.AuditedAtUTC))
	if parseErr != nil || nowFn().UTC().Sub(auditedAt) > AuditMaxAge || a.OS != targetOS || a.Arch != targetArch {
		state.Status = "stale"
		state.Audit = &a
		state.Notification = UnauditedNotification
		return state
	}

	state.Status = "fresh"
	state.Audit = &a
	state.Notification = fmt.Sprintf(
		"Cached audit from %s (%s/%s) — %d%% ready. You can use the cached audit or re-audit your system now.",
		a.AuditedAtUTC, a.OS, a.Arch, a.ReadinessPercent,
	)
	return state
}

// SaveSystemAudit writes the SystemAudit snapshot atomically to disk.
func SaveSystemAudit(path string, a *SystemAudit) error {
	if a == nil {
		return errors.New("system audit cannot be nil")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create audit directory %s: %w", dir, err)
	}
	data, err := json.MarshalIndent(a, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(dir, ".system-audit-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

// RunSystemAudit inspects go, postgres/psql, grisp, nginx/caddy, and git on the host machine.
func RunSystemAudit(ctx context.Context, opts Options) (*SystemAudit, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	targetOS := opts.OS
	if targetOS == "" {
		targetOS = runtime.GOOS
	}
	targetArch := opts.Arch
	if targetArch == "" {
		targetArch = runtime.GOARCH
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	lookPath := opts.LookPathFn
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	runCmd := opts.RunCmdFn
	if runCmd == nil {
		runCmd = func(c context.Context, name string, args ...string) ([]byte, error) {
			tctx, cancel := context.WithTimeout(c, 4*time.Second)
			defer cancel()
			return exec.CommandContext(tctx, name, args...).CombinedOutput()
		}
	}
	dialTCP := opts.DialTCPFn
	if dialTCP == nil {
		dialTCP = func(addr string) error {
			conn, err := net.DialTimeout("tcp", addr, 500*time.Millisecond)
			if err != nil {
				return err
			}
			_ = conn.Close()
			return nil
		}
	}

	tools := []ToolStatus{
		auditGo(ctx, targetOS, lookPath, runCmd),
		auditPostgres(ctx, targetOS, lookPath, runCmd, dialTCP),
		auditGrisp(ctx, targetOS, opts.GrabBinary, lookPath, runCmd),
		auditProxy(ctx, targetOS, lookPath, runCmd),
		auditGit(ctx, targetOS, lookPath, runCmd),
	}

	detectedCount := 0
	for _, t := range tools {
		if t.Detected {
			detectedCount++
		}
	}
	readiness := 0
	if len(tools) > 0 {
		readiness = (detectedCount * 100) / len(tools)
	}
	host, _ := os.Hostname()

	return &SystemAudit{
		SchemaVersion:    "1.0.0",
		AuditedAtUTC:     nowFn().UTC().Format(time.RFC3339),
		OS:               targetOS,
		Arch:             targetArch,
		Hostname:         host,
		ReadinessPercent: readiness,
		Tools:            tools,
	}, nil
}

// InstallTool executes an explicit user-confirmed OS-appropriate installation command for a missing tool,
// then refreshes and saves ~/.grab/system-audit.json.
func InstallTool(ctx context.Context, toolID string, confirmed bool, opts Options) (*InstallResult, *SystemAudit, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if !confirmed {
		return nil, nil, errors.New("explicit user confirmation is required before installing a missing tool")
	}

	targetOS := opts.OS
	if targetOS == "" {
		targetOS = runtime.GOOS
	}
	lookPath := opts.LookPathFn
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	runInstall := opts.RunInstallFn
	if runInstall == nil {
		runInstall = func(c context.Context, name string, args ...string) ([]byte, error) {
			tctx, cancel := context.WithTimeout(c, 120*time.Second)
			defer cancel()
			return exec.CommandContext(tctx, name, args...).CombinedOutput()
		}
	}

	binName, binArgs, displayCmd, guide, ok := installSpecForTool(toolID, targetOS, lookPath)
	if !ok {
		return nil, nil, fmt.Errorf("unsupported tool id %q (expected go, postgres, grisp, proxy, or git)", toolID)
	}

	res := &InstallResult{
		ToolID:  toolID,
		Command: displayCmd,
	}

	if binName == "" {
		res.Executed = false
		res.Success = false
		res.Message = guide
	} else {
		out, err := runInstall(ctx, binName, binArgs...)
		res.Executed = true
		res.Output = strings.TrimSpace(string(out))
		if err != nil {
			res.Success = false
			res.Message = fmt.Sprintf("Command %q did not complete automatically (%v). %s", displayCmd, err, guide)
		} else {
			res.Success = true
			res.Message = fmt.Sprintf("Executed %q successfully.", displayCmd)
		}
	}

	updated, err := RunSystemAudit(ctx, opts)
	if err != nil {
		return res, nil, err
	}
	if auditPath, pathErr := ResolveAuditPath(opts); pathErr == nil {
		if saveErr := SaveSystemAudit(auditPath, updated); saveErr != nil {
			return res, updated, saveErr
		}
	}
	return res, updated, nil
}

func auditGo(ctx context.Context, targetOS string, lookPath func(string) (string, error), runCmd func(context.Context, string, ...string) ([]byte, error)) ToolStatus {
	_, _, cmdStr, guide, _ := installSpecForTool("go", targetOS, lookPath)
	st := ToolStatus{
		ID:             "go",
		Name:           "Go Compiler",
		Required:       true,
		InstallCommand: cmdStr,
		InstallGuide:   guide,
	}
	p, err := lookPath("go")
	if err != nil || p == "" {
		st.Detail = "Go compiler not found on PATH."
		return st
	}
	st.Path = p
	out, err := runCmd(ctx, p, "version")
	if err != nil {
		st.Detail = fmt.Sprintf("Found go at %s, but 'go version' failed: %v", p, err)
		return st
	}
	st.Detected = true
	if m := reGoVersion.FindStringSubmatch(string(out)); len(m) == 2 {
		st.Version = m[1]
	}
	st.Detail = strings.TrimSpace(string(out))
	return st
}

func auditPostgres(ctx context.Context, targetOS string, lookPath func(string) (string, error), runCmd func(context.Context, string, ...string) ([]byte, error), dialTCP func(string) error) ToolStatus {
	_, _, cmdStr, guide, _ := installSpecForTool("postgres", targetOS, lookPath)
	st := ToolStatus{
		ID:             "postgres",
		Name:           "PostgreSQL / psql",
		Required:       false,
		InstallCommand: cmdStr,
		InstallGuide:   guide,
	}
	if pgReady, err := lookPath("pg_isready"); err == nil && pgReady != "" {
		st.Detected = true
		st.Path = pgReady
		if out, rErr := runCmd(ctx, pgReady, "-h", "127.0.0.1", "-p", "5432", "-t", "2"); rErr == nil {
			st.Detail = fmt.Sprintf("pg_isready accepting connections (%s)", strings.TrimSpace(string(out)))
		} else {
			st.Detail = fmt.Sprintf("pg_isready installed (%s)", pgReady)
		}
	}
	if psqlPath, err := lookPath("psql"); err == nil && psqlPath != "" {
		st.Detected = true
		st.Path = psqlPath
		if out, rErr := runCmd(ctx, psqlPath, "--version"); rErr == nil {
			txt := strings.TrimSpace(string(out))
			if m := reSemver.FindStringSubmatch(txt); len(m) == 2 {
				st.Version = m[1]
			}
			st.Detail = txt
			return st
		}
		if st.Detail == "" {
			st.Detail = fmt.Sprintf("psql client installed (%s)", psqlPath)
		}
		return st
	}
	if st.Detected {
		return st
	}
	if err := dialTCP("127.0.0.1:5432"); err == nil {
		st.Detected = true
		st.Detail = "PostgreSQL TCP port 127.0.0.1:5432 reachable"
		return st
	}
	if dockerPath, err := lookPath("docker"); err == nil && dockerPath != "" {
		if out, rErr := runCmd(ctx, dockerPath, "ps", "--format", "{{.Names}} {{.Image}}"); rErr == nil {
			for _, line := range strings.Split(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n") {
				if strings.Contains(strings.ToLower(line), "postgres") {
					st.Detected = true
					st.Path = dockerPath
					st.Detail = "Docker Postgres container running: " + strings.TrimSpace(line)
					return st
				}
			}
		}
	}
	st.Detail = "PostgreSQL / psql not detected locally (SQLite remains available for single-node dev)."
	return st
}

func auditGrisp(ctx context.Context, targetOS, explicitGrab string, lookPath func(string) (string, error), runCmd func(context.Context, string, ...string) ([]byte, error)) ToolStatus {
	_, _, cmdStr, guide, _ := installSpecForTool("grisp", targetOS, lookPath)
	st := ToolStatus{
		ID:             "grisp",
		Name:           "Grisp / GRAB Runtime",
		Required:       true,
		InstallCommand: cmdStr,
		InstallGuide:   guide,
	}
	if grispPath, err := lookPath("grisp"); err == nil && grispPath != "" {
		st.Detected = true
		st.Path = grispPath
		if out, rErr := runCmd(ctx, grispPath, "version"); rErr == nil {
			txt := strings.TrimSpace(string(out))
			if m := reSemver.FindStringSubmatch(txt); len(m) == 2 {
				st.Version = m[1]
			}
			st.Detail = txt
			return st
		}
		st.Detail = fmt.Sprintf("grisp found at %s", grispPath)
		return st
	}
	grabPath := strings.TrimSpace(explicitGrab)
	if grabPath == "" && lookPath != nil {
		if p, err := lookPath("grab"); err == nil && p != "" {
			grabPath = p
		}
	}
	if grabPath == "" {
		grabPath = doctor.LocateGrabBinary("")
	}
	if grabPath == "" {
		st.Detail = "Grisp / GRAB CLI not found on PATH or standard install locations."
		return st
	}
	out, err := runCmd(ctx, grabPath, "version")
	if err != nil {
		st.Path = grabPath
		st.Detail = fmt.Sprintf("Found GRAB at %s, but 'grab version' failed: %v", grabPath, err)
		return st
	}
	st.Detected = true
	st.Path = grabPath
	if m := reGrabVersion.FindStringSubmatch(string(out)); len(m) == 2 {
		st.Version = m[1]
	}
	st.Detail = fmt.Sprintf("Grisp engine active via GRAB v%s (%s)", st.Version, grabPath)
	return st
}

func auditProxy(ctx context.Context, targetOS string, lookPath func(string) (string, error), runCmd func(context.Context, string, ...string) ([]byte, error)) ToolStatus {
	_, _, cmdStr, guide, _ := installSpecForTool("proxy", targetOS, lookPath)
	st := ToolStatus{
		ID:             "proxy",
		Name:           "Nginx / Caddy Reverse Proxy",
		Required:       false,
		InstallCommand: cmdStr,
		InstallGuide:   guide,
	}
	if caddyPath, err := lookPath("caddy"); err == nil && caddyPath != "" {
		st.Detected = true
		st.Path = caddyPath
		if out, rErr := runCmd(ctx, caddyPath, "version"); rErr == nil {
			txt := strings.TrimSpace(string(out))
			if m := reSemver.FindStringSubmatch(txt); len(m) == 2 {
				st.Version = m[1]
			}
			st.Detail = "Caddy " + txt
			return st
		}
		st.Detail = fmt.Sprintf("caddy installed (%s)", caddyPath)
		return st
	}
	if nginxPath, err := lookPath("nginx"); err == nil && nginxPath != "" {
		st.Detected = true
		st.Path = nginxPath
		if out, rErr := runCmd(ctx, nginxPath, "-v"); rErr == nil || len(out) > 0 {
			txt := strings.TrimSpace(string(out))
			if m := reSemver.FindStringSubmatch(txt); len(m) == 2 {
				st.Version = m[1]
			}
			st.Detail = txt
			return st
		}
		st.Detail = fmt.Sprintf("nginx installed (%s)", nginxPath)
		return st
	}
	st.Detail = "Neither nginx nor caddy was found locally (optional for local dev; recommended for production TLS)."
	return st
}

func auditGit(ctx context.Context, targetOS string, lookPath func(string) (string, error), runCmd func(context.Context, string, ...string) ([]byte, error)) ToolStatus {
	_, _, cmdStr, guide, _ := installSpecForTool("git", targetOS, lookPath)
	st := ToolStatus{
		ID:             "git",
		Name:           "Git Version Control",
		Required:       false,
		InstallCommand: cmdStr,
		InstallGuide:   guide,
	}
	gitPath, err := lookPath("git")
	if err != nil || gitPath == "" {
		st.Detail = "Git was not found on PATH."
		return st
	}
	st.Path = gitPath
	out, err := runCmd(ctx, gitPath, "--version")
	if err != nil {
		st.Detail = fmt.Sprintf("Found git at %s, but 'git --version' failed: %v", gitPath, err)
		return st
	}
	st.Detected = true
	txt := strings.TrimSpace(string(out))
	if m := reSemver.FindStringSubmatch(txt); len(m) == 2 {
		st.Version = m[1]
	}
	st.Detail = txt
	return st
}

func installSpecForTool(toolID, targetOS string, lookPath func(string) (string, error)) (bin string, args []string, display string, guide string, ok bool) {
	switch toolID {
	case "go":
		switch targetOS {
		case "windows":
			return checkMgr(lookPath, "winget", []string{"install", "--exact", "--id", "GoLang.Go", "--accept-package-agreements", "--accept-source-agreements"}, "winget install --exact --id GoLang.Go", "Download Go 1.26+ from https://go.dev/dl/ and restart your terminal.")
		case "darwin":
			return checkMgr(lookPath, "brew", []string{"install", "go"}, "brew install go", "Install Homebrew from https://brew.sh or download Go from https://go.dev/dl/.")
		default:
			return linuxPkgCmd(lookPath, "golang", "sudo apt-get install -y golang-go", "Install Go 1.26+ via your distro package manager or https://go.dev/dl/.")
		}
	case "postgres":
		switch targetOS {
		case "windows":
			return checkMgr(lookPath, "winget", []string{"install", "--exact", "--id", "PostgreSQL.PostgreSQL.18", "--accept-package-agreements", "--accept-source-agreements"}, "winget install --exact --id PostgreSQL.PostgreSQL.18", "Install PostgreSQL 18 via winget or Docker Compose ('docker compose -f deploy/docker-compose.yml up -d').")
		case "darwin":
			return checkMgr(lookPath, "brew", []string{"install", "postgresql@18"}, "brew install postgresql@18", "Install PostgreSQL 18 via Homebrew ('brew install postgresql@18') or Postgres.app.")
		default:
			return linuxPkgCmd(lookPath, "postgresql", "sudo apt-get install -y postgresql postgresql-client", "Install PostgreSQL 18 via apt/dnf or run locally via Docker.")
		}
	case "grisp":
		switch targetOS {
		case "windows":
			return "", nil, "Install GRAB v1.1.0+ (includes Grisp)", "Download GRAB-Setup-1.1.0.exe from https://github.com/urbanspress/grab.stable/releases and add it to PATH.", true
		case "darwin":
			return "", nil, "Install GRAB v1.1.0+ (includes Grisp)", "Download the macOS GRAB v1.1.0+ binary from https://github.com/urbanspress/grab.stable/releases or build with 'go install ./cmd/grab'.", true
		default:
			return "", nil, "Install GRAB v1.1.0+ (includes Grisp)", "Place grab-linux-amd64 in /usr/local/bin/grab from https://github.com/urbanspress/grab.stable/releases.", true
		}
	case "proxy":
		switch targetOS {
		case "windows":
			return checkMgr(lookPath, "winget", []string{"install", "--exact", "--id", "CaddyServer.Caddy", "--accept-package-agreements", "--accept-source-agreements"}, "winget install --exact --id CaddyServer.Caddy", "Install Caddy or Nginx via winget or use the generated deploy/docker-compose.yml edge proxy.")
		case "darwin":
			return checkMgr(lookPath, "brew", []string{"install", "caddy"}, "brew install caddy", "Install Caddy ('brew install caddy') or Nginx ('brew install nginx').")
		default:
			return linuxPkgCmd(lookPath, "caddy", "sudo apt-get install -y caddy", "Install Caddy or Nginx via apt/dnf ('sudo apt-get install -y nginx' or 'caddy').")
		}
	case "git":
		switch targetOS {
		case "windows":
			return checkMgr(lookPath, "winget", []string{"install", "--exact", "--id", "Git.Git", "--accept-package-agreements", "--accept-source-agreements"}, "winget install --exact --id Git.Git", "Download Git for Windows from https://git-scm.com/downloads.")
		case "darwin":
			return checkMgr(lookPath, "brew", []string{"install", "git"}, "brew install git", "Run 'xcode-select --install' or 'brew install git'.")
		default:
			return linuxPkgCmd(lookPath, "git", "sudo apt-get install -y git", "Install Git using your Linux package manager.")
		}
	default:
		return "", nil, "", "", false
	}
}

func checkMgr(lookPath func(string) (string, error), mgr string, args []string, display, guide string) (string, []string, string, string, bool) {
	if lookPath != nil {
		if p, err := lookPath(mgr); err == nil && p != "" {
			return p, args, display, guide, true
		}
	}
	return "", nil, display, guide, true
}

func linuxPkgCmd(lookPath func(string) (string, error), pkg, display, guide string) (string, []string, string, string, bool) {
	if lookPath != nil {
		if p, err := lookPath("apt-get"); err == nil && p != "" {
			if os.Geteuid() == 0 {
				return p, []string{"install", "-y", pkg}, display, guide, true
			}
			if sp, sErr := lookPath("sudo"); sErr == nil && sp != "" {
				return sp, []string{"-n", p, "install", "-y", pkg}, display, guide, true
			}
		}
		if p, err := lookPath("dnf"); err == nil && p != "" {
			if os.Geteuid() == 0 {
				return p, []string{"install", "-y", pkg}, "sudo dnf install -y " + pkg, guide, true
			}
		}
	}
	return "", nil, display, guide, true
}
