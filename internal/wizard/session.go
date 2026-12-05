package wizard

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"grab/internal/audit"
	"grab/internal/dbsetup"
	"grab/internal/manifest"
	"grab/internal/scaffolder"
)

// WizardConfig holds all user selections across Steps 1–3.
type WizardConfig struct {
	TargetDir              string `json:"target_dir"`
	ProjectName            string `json:"project_name"`
	WebServer              string `json:"web_server"`      // "grisp-nginx", "go-http", "caddy-go"
	DatabaseEngine         string `json:"database_engine"` // "postgres", "sqlite", "mysql"
	DatabaseMode           string `json:"database_mode"`   // "existing", "create"
	DatabaseName           string `json:"database_name"`
	DatabaseUser           string `json:"database_user"`
	DatabasePassword       string `json:"database_password,omitempty"`
	SchemaTemplate         string `json:"schema_template"` // "saas", "ecommerce", "cms", "api", "blank"
	SeedStarterData        bool   `json:"seed_starter_data"`
	PaymentsIntegration    string `json:"payments_integration"`
	FulfillmentIntegration string `json:"fulfillment_integration"`
	EmailIntegration       string `json:"email_integration"`
	EnableGrabLab          bool   `json:"enable_grablab"`
	EnableGrexJS           bool   `json:"enable_grex_js"`
	EnableGrexBuilder      bool   `json:"enable_grex_builder"`
	EnableGrexAI           bool   `json:"enable_grex_ai"`
	EnableDataGrab         bool   `json:"enable_datagrab"`
	EnableVPSPanel         bool   `json:"enable_vps_panel"`
	WithVibeReports        bool   `json:"with_vibe_reports"`
	Force                  bool   `json:"force"`
	UseCachedAudit         bool   `json:"use_cached_audit"`
}

// StepProgress tracks a single execution step from 0% to 100%.
type StepProgress struct {
	ID      string `json:"id"`
	Order   int    `json:"order"`
	Title   string `json:"title"`
	Status  string `json:"status"` // "pending", "running", "done", "error"
	Percent int    `json:"percent"`
	Detail  string `json:"detail"`
}

// ApproveResult summarizes the finalized project after Approve & Finish.
type ApproveResult struct {
	Workspace        string   `json:"workspace"`
	ProjectName      string   `json:"project_name"`
	Profile          string   `json:"profile"`
	EdgeProxy        string   `json:"edge_proxy"`
	ReadyScore       int      `json:"ready_score"`
	FilesCreated     []string `json:"files_created"`
	LockDigestSHA256 string   `json:"lock_digest_sha256"`
	VibeReportPDF    string   `json:"vibe_report_pdf,omitempty"`
}

// SessionSnapshot is the JSON-serializable state returned by /api/wizard/state and /api/wizard/progress.
type SessionSnapshot struct {
	Status            string                   `json:"status"` // "configuring", "running", "staged", "approved", "cancelled", "error"
	PreFlightNotice   string                   `json:"pre_flight_notice"`
	AuditState        audit.AuditState         `json:"audit_state"`
	Config            WizardConfig             `json:"config"`
	DBDiscovery       *dbsetup.DiscoveryResult `json:"db_discovery,omitempty"`
	SchemaSuggestions []dbsetup.SchemaOption   `json:"schema_suggestions"`
	Steps             []StepProgress           `json:"steps"`
	ReadyScore        int                      `json:"ready_score"`
	StagingActive     bool                     `json:"staging_active"`
	StagedFiles       []string                 `json:"staged_files"`
	Error             string                   `json:"error,omitempty"`
	ApprovedResult    *ApproveResult           `json:"approved_result,omitempty"`
}

// SessionOptions configures a Wizard Session (injectable hooks for unit testing).
type SessionOptions struct {
	InitialConfig  WizardConfig
	AuditOpts      audit.Options
	DBOpts         dbsetup.Options
	PrereqOpts     scaffolder.PrereqOptions
	FixedTimestamp string
	SkipPrereqGate bool
}

// Session manages the Pre-Flight Setup Wizard lifecycle with isolated os.MkdirTemp staging.
type Session struct {
	mu             sync.RWMutex
	opts           SessionOptions
	status         string
	auditState     audit.AuditState
	cfg            WizardConfig
	dbDiscovery    *dbsetup.DiscoveryResult
	stagingDir     string
	resolvedTarget string
	steps          []StepProgress
	readyScore     int
	stagedFiles    []string
	lockDigest     string
	errMsg         string
	approvedResult *ApproveResult
	doneCh         chan struct{}
	doneOnce       sync.Once
}

// NewSession initializes a wizard session and immediately checks ~/.grab/system-audit.json.
func NewSession(opts SessionOptions) *Session {
	cfg := normalizeConfig(opts.InitialConfig)
	auditState := audit.LoadAuditState(opts.AuditOpts)
	return &Session{
		opts:       opts,
		status:     "configuring",
		auditState: auditState,
		cfg:        cfg,
		steps:      freshSteps(),
		doneCh:     make(chan struct{}),
	}
}

func freshSteps() []StepProgress {
	return []StepProgress{
		{ID: "audit", Order: 1, Title: "System Audit", Status: "pending", Percent: 0, Detail: "Waiting to verify machine runtime snapshot."},
		{ID: "prerequisites", Order: 2, Title: "Missing Prerequisites", Status: "pending", Percent: 0, Detail: "Waiting to validate stack dependencies."},
		{ID: "database", Order: 3, Title: "Database & Schema Creation", Status: "pending", Percent: 0, Detail: "Waiting to prepare database & schema."},
		{ID: "seeding", Order: 4, Title: "Starter Data Seeding", Status: "pending", Percent: 0, Detail: "Waiting to check starter data seeding."},
		{ID: "codegen", Order: 5, Title: "Project Codebase Generation", Status: "pending", Percent: 0, Detail: "Waiting to scaffold project into isolated staging."},
	}
}

func normalizeConfig(cfg WizardConfig) WizardConfig {
	if strings.TrimSpace(cfg.ProjectName) == "" {
		if td := strings.TrimSpace(cfg.TargetDir); td != "" && td != "." {
			base := filepath.Base(td)
			if base != "" && base != "." && base != string(filepath.Separator) {
				cfg.ProjectName = base
			}
		}
	}
	if strings.TrimSpace(cfg.ProjectName) == "" {
		cfg.ProjectName = "my-grab-app"
	}
	slug := sanitizeSlug(cfg.ProjectName)
	if strings.TrimSpace(cfg.TargetDir) == "" || strings.TrimSpace(cfg.TargetDir) == "." {
		cfg.TargetDir = "." + string(filepath.Separator) + slug
	}
	if strings.TrimSpace(cfg.WebServer) == "" {
		cfg.WebServer = "grisp-nginx"
	}
	cfg.DatabaseEngine = dbsetup.NormalizeEngine(cfg.DatabaseEngine)
	if strings.TrimSpace(cfg.DatabaseMode) == "" {
		cfg.DatabaseMode = "create"
	}
	sqlSlug := strings.ReplaceAll(slug, "-", "_")
	if strings.TrimSpace(cfg.DatabaseName) == "" {
		cfg.DatabaseName = sqlSlug
	}
	if strings.TrimSpace(cfg.DatabaseUser) == "" {
		cfg.DatabaseUser = sqlSlug + "_user"
	}
	cfg.SchemaTemplate = dbsetup.NormalizeSchema(cfg.SchemaTemplate)
	if strings.TrimSpace(cfg.PaymentsIntegration) == "" {
		cfg.PaymentsIntegration = "none"
	}
	if strings.TrimSpace(cfg.FulfillmentIntegration) == "" {
		cfg.FulfillmentIntegration = "none"
	}
	if strings.TrimSpace(cfg.EmailIntegration) == "" {
		cfg.EmailIntegration = "none"
	}
	cfg.EnableGrexJS = true
	return cfg
}

func sanitizeSlug(name string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastDash = false
		} else if !lastDash && b.Len() > 0 {
			b.WriteByte('-')
			lastDash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "my-grab-app"
	}
	return out
}

// Done returns a channel closed once the session finishes via Approve & Finish or Cancel.
func (s *Session) Done() <-chan struct{} {
	return s.doneCh
}

func (s *Session) signalDone() {
	s.doneOnce.Do(func() {
		close(s.doneCh)
	})
}

// Snapshot returns a safe copy of the current session state.
func (s *Session) Snapshot() SessionSnapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()

	stepsCopy := make([]StepProgress, len(s.steps))
	copy(stepsCopy, s.steps)
	filesCopy := append([]string(nil), s.stagedFiles...)
	var discCopy *dbsetup.DiscoveryResult
	if s.dbDiscovery != nil {
		d := *s.dbDiscovery
		d.Databases = append([]string(nil), s.dbDiscovery.Databases...)
		discCopy = &d
	}
	var approvedCopy *ApproveResult
	if s.approvedResult != nil {
		ar := *s.approvedResult
		ar.FilesCreated = append([]string(nil), s.approvedResult.FilesCreated...)
		approvedCopy = &ar
	}
	cfgSafe := s.cfg
	cfgSafe.DatabasePassword = "" // never echo raw passwords back over HTTP GET state

	return SessionSnapshot{
		Status:            s.status,
		PreFlightNotice:   s.auditState.Notification,
		AuditState:        s.auditState,
		Config:            cfgSafe,
		DBDiscovery:       discCopy,
		SchemaSuggestions: dbsetup.SchemaSuggestions(),
		Steps:             stepsCopy,
		ReadyScore:        s.readyScore,
		StagingActive:     s.stagingDir != "",
		StagedFiles:       filesCopy,
		Error:             s.errMsg,
		ApprovedResult:    approvedCopy,
	}
}

// RunAudit executes a fresh machine audit and saves ~/.grab/system-audit.json.
func (s *Session) RunAudit(ctx context.Context) (audit.AuditState, error) {
	a, err := audit.RunSystemAudit(ctx, s.opts.AuditOpts)
	if err != nil {
		return audit.AuditState{}, err
	}
	path, err := audit.ResolveAuditPath(s.opts.AuditOpts)
	if err != nil {
		return audit.AuditState{}, err
	}
	if err := audit.SaveSystemAudit(path, a); err != nil {
		return audit.AuditState{}, err
	}
	st := audit.LoadAuditState(s.opts.AuditOpts)
	s.mu.Lock()
	s.auditState = st
	s.mu.Unlock()
	return st, nil
}

// InstallMissingTool runs an explicit user-confirmed installation command and refreshes the audit snapshot.
func (s *Session) InstallMissingTool(ctx context.Context, toolID string, confirmed bool) (*audit.InstallResult, audit.AuditState, error) {
	res, _, err := audit.InstallTool(ctx, toolID, confirmed, s.opts.AuditOpts)
	st := audit.LoadAuditState(s.opts.AuditOpts)
	s.mu.Lock()
	s.auditState = st
	s.mu.Unlock()
	return res, st, err
}

// DiscoverDatabases queries available databases for the selected engine.
func (s *Session) DiscoverDatabases(ctx context.Context, engine string) dbsetup.DiscoveryResult {
	res := dbsetup.Discover(ctx, engine, s.opts.DBOpts)
	s.mu.Lock()
	s.dbDiscovery = &res
	s.mu.Unlock()
	return res
}

// Execute validates target confinement, creates an isolated os.MkdirTemp staging directory,
// and executes Steps 1–5 while advancing each step from 0% to 100%.
func (s *Session) Execute(ctx context.Context, rawCfg WizardConfig, async bool) error {
	cfg := normalizeConfig(rawCfg)
	if cfg.DatabaseEngine != "sqlite" {
		if err := dbsetup.ValidateIdentifier(cfg.DatabaseName); err != nil {
			return err
		}
		if err := dbsetup.ValidateIdentifier(cfg.DatabaseUser); err != nil {
			return err
		}
	}
	resolvedTarget, err := scaffolder.ValidateTargetDir(cfg.TargetDir, cfg.Force)
	if err != nil {
		return err
	}

	s.mu.Lock()
	if s.status == "running" {
		s.mu.Unlock()
		return errors.New("wizard execution is already running")
	}
	if s.stagingDir != "" {
		_ = os.RemoveAll(s.stagingDir)
		s.stagingDir = ""
	}
	stageDir, err := os.MkdirTemp("", "grab-wizard-stage-*")
	if err != nil {
		s.mu.Unlock()
		return fmt.Errorf("create staging directory: %w", err)
	}
	s.cfg = cfg
	s.resolvedTarget = resolvedTarget
	s.stagingDir = stageDir
	s.steps = freshSteps()
	s.readyScore = 0
	s.stagedFiles = nil
	s.lockDigest = ""
	s.errMsg = ""
	s.status = "running"
	s.mu.Unlock()

	if async {
		go s.runPipeline(ctx, cfg, stageDir)
		return nil
	}
	s.runPipeline(ctx, cfg, stageDir)
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.status == "error" {
		return errors.New(s.errMsg)
	}
	return nil
}

func (s *Session) updateStep(idx int, status string, percent int, detail string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if idx >= 0 && idx < len(s.steps) {
		s.steps[idx].Status = status
		s.steps[idx].Percent = percent
		s.steps[idx].Detail = detail
	}
	total := 0
	for _, st := range s.steps {
		total += st.Percent
	}
	if len(s.steps) > 0 {
		s.readyScore = total / len(s.steps)
	}
}

func (s *Session) failPipeline(idx int, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if idx >= 0 && idx < len(s.steps) {
		s.steps[idx].Status = "error"
		s.steps[idx].Detail = err.Error()
	}
	s.status = "error"
	s.errMsg = err.Error()
}

func (s *Session) runPipeline(ctx context.Context, cfg WizardConfig, stageDir string) {
	// Step 1: System Audit (0% -> 100%)
	s.updateStep(0, "running", 25, "Checking ~/.grab/system-audit.json...")
	auditState := audit.LoadAuditState(s.opts.AuditOpts)
	if !cfg.UseCachedAudit || auditState.Status != "fresh" {
		s.updateStep(0, "running", 60, "Running cross-OS toolchain audit...")
		var err error
		auditState, err = s.RunAudit(ctx)
		if err != nil {
			s.failPipeline(0, err)
			return
		}
	}
	readiness := 0
	if auditState.Audit != nil {
		readiness = auditState.Audit.ReadinessPercent
	}
	s.updateStep(0, "done", 100, fmt.Sprintf("System audit verified (%d%% toolchain readiness).", readiness))

	// Step 2: Missing Prerequisites (0% -> 100%)
	s.updateStep(1, "running", 35, "Checking GRAB, Go, and selected runtime prerequisites...")
	profile := resolveProfile(cfg)
	if !s.opts.SkipPrereqGate {
		pOpts := s.opts.PrereqOpts
		pOpts.SkipGrabCheck = true // allow browser wizard execution in environments where grab binary is optional or passed separately
		if cfg.EnableGrabLab && cfg.DatabaseEngine == "postgres" {
			pOpts.RequirePostgres = false // graceful SQLite fallback or guided Postgres setup
		}
		if _, err := scaffolder.CheckPrerequisites(profile, pOpts); err != nil {
			s.failPipeline(1, err)
			return
		}
	}
	s.updateStep(1, "done", 100, fmt.Sprintf("Prerequisites verified for %s (%s + %s).", profile, cfg.WebServer, cfg.DatabaseEngine))

	// Step 3: Database & Schema Creation (0% -> 100%)
	s.updateStep(2, "running", 30, fmt.Sprintf("Preparing %s schema (%s)...", cfg.SchemaTemplate, cfg.DatabaseEngine))
	dbPassword := strings.TrimSpace(cfg.DatabasePassword)
	if dbPassword == "" && (cfg.DatabaseEngine == "postgres" || cfg.DatabaseEngine == "mysql") {
		dbPassword = randomPasswordHex(16)
	}
	provReq := dbsetup.ProvisionRequest{
		Engine:          cfg.DatabaseEngine,
		Mode:            cfg.DatabaseMode,
		DatabaseName:    cfg.DatabaseName,
		Username:        cfg.DatabaseUser,
		Password:        dbPassword,
		SchemaTemplate:  cfg.SchemaTemplate,
		SeedStarterData: cfg.SeedStarterData,
		ProjectSlug:     sanitizeSlug(cfg.ProjectName),
	}
	s.updateStep(2, "running", 70, "Writing database schema migrations into isolated staging...")
	provRes, err := dbsetup.WriteDatabaseArtifacts(ctx, provReq, stageDir, s.opts.DBOpts)
	if err != nil {
		s.failPipeline(2, err)
		return
	}
	s.updateStep(2, "done", 100, provRes.ProvisionSummary)

	// Step 4: Starter Data Seeding (0% -> 100%)
	if cfg.SeedStarterData {
		s.updateStep(3, "running", 50, "Seeding starter records into migrations/01_sample_data.sql...")
		s.updateStep(3, "done", 100, provRes.SeedSummary)
	} else {
		s.updateStep(3, "running", 50, "Finalizing empty schema configuration...")
		s.updateStep(3, "done", 100, "Starter data seeding skipped by user choice.")
	}

	// Step 5: Project Codebase Generation (0% -> 100%)
	s.updateStep(4, "running", 30, "Generating tailored Grisp + Go + GRAB codebase in staging...")
	initOpts := scaffolder.InitOptions{
		TargetDir:              stageDir,
		Profile:                profile,
		ProjectName:            cfg.ProjectName,
		EdgeProxy:              resolveEdgeProxy(cfg.WebServer),
		Force:                  true,
		WithVibeReports:        cfg.WithVibeReports,
		FixedTimestamp:         s.opts.FixedTimestamp,
		SkipPrereqGate:         true,
		WebServer:              cfg.WebServer,
		DatabaseEngine:         cfg.DatabaseEngine,
		DatabaseMode:           cfg.DatabaseMode,
		DatabaseName:           cfg.DatabaseName,
		DatabaseUser:           cfg.DatabaseUser,
		DatabasePassword:       dbPassword,
		SchemaTemplate:         cfg.SchemaTemplate,
		SeedStarterData:        cfg.SeedStarterData,
		PaymentsIntegration:    cfg.PaymentsIntegration,
		FulfillmentIntegration: cfg.FulfillmentIntegration,
		EmailIntegration:       cfg.EmailIntegration,
		EnableGrabLab:          cfg.EnableGrabLab,
		EnableGrexBuilder:      cfg.EnableGrexBuilder,
		EnableGrexAI:           cfg.EnableGrexAI,
		EnableDataGrab:         cfg.EnableDataGrab,
		EnableVPSPanel:         cfg.EnableVPSPanel,
	}
	s.updateStep(4, "running", 75, "Solving deterministic 6-layer grabman.lock...")
	initRes, err := scaffolder.Init(initOpts)
	if err != nil {
		s.failPipeline(4, err)
		return
	}

	allFiles := append([]string(nil), provRes.FilesWritten...)
	allFiles = append(allFiles, initRes.FilesWritten...)
	sort.Strings(allFiles)

	s.mu.Lock()
	s.stagedFiles = allFiles
	s.lockDigest = initRes.LockDigestSHA256
	s.mu.Unlock()

	s.updateStep(4, "done", 100, fmt.Sprintf("Staged %d project files in isolated temp workspace.", len(allFiles)))

	s.mu.Lock()
	s.readyScore = 100
	s.status = "staged"
	s.mu.Unlock()
}

// Approve moves all staged files from os.MkdirTemp into the chosen target folder and
// optionally generates specifications/VIBE-RUN-SUMMARY-001.pdf, then finishes cleanly.
func (s *Session) Approve(ctx context.Context) (*ApproveResult, error) {
	s.mu.Lock()
	if s.status != "staged" || s.stagingDir == "" || s.readyScore != 100 {
		st := s.status
		rs := s.readyScore
		s.mu.Unlock()
		return nil, fmt.Errorf("cannot approve wizard while status=%q and ready_score=%d", st, rs)
	}
	cfg := s.cfg
	stageDir := s.stagingDir
	lockDigest := s.lockDigest
	s.mu.Unlock()

	targetRoot, err := scaffolder.ValidateTargetDir(cfg.TargetDir, cfg.Force)
	if err != nil {
		return nil, err
	}
	realTarget, err := manifest.InitWorkspaceRoot(targetRoot)
	if err != nil {
		return nil, err
	}

	created, err := copyDirTree(stageDir, realTarget)
	if err != nil {
		return nil, err
	}

	pdfRel := ""
	if cfg.WithVibeReports {
		summary := fmt.Sprintf(`# %s — Pre-Flight Setup Run Summary

## Setup Configuration
Project: %s
Profile: %s
Web Server: %s (Edge Proxy: %s)
Database: %s (%s)
Schema Suggestion: %s (Seed Starter Data: %v)
Integrations: Payments=%s, Fulfillment=%s, Email=%s

## Verification & Readiness
All 5 setup steps completed at 100%% with a 100%% Ready Score.
Deterministic 6-layer lockfile SHA-256: %s

## Next Steps
Run grab doctor --dir . --strict and grab serve --allow-scripts --static public src/app.grab.
`, cfg.ProjectName, cfg.ProjectName, resolveProfile(cfg), cfg.WebServer, resolveEdgeProxy(cfg.WebServer),
			cfg.DatabaseEngine, cfg.DatabaseName, cfg.SchemaTemplate, cfg.SeedStarterData,
			cfg.PaymentsIntegration, cfg.FulfillmentIntegration, cfg.EmailIntegration, lockDigest)

		pdfPath, pdfErr := scaffolder.GenerateVibeRunSummaryPDF(realTarget, summary)
		if pdfErr != nil {
			return nil, fmt.Errorf("generate VIBE-RUN-SUMMARY-001.pdf: %w", pdfErr)
		}
		if rel, rErr := filepath.Rel(realTarget, pdfPath); rErr == nil {
			pdfRel = filepath.ToSlash(rel)
			created = append(created, pdfRel)
		}
	}

	_ = os.RemoveAll(stageDir)
	sort.Strings(created)

	res := &ApproveResult{
		Workspace:        realTarget,
		ProjectName:      cfg.ProjectName,
		Profile:          resolveProfile(cfg),
		EdgeProxy:        resolveEdgeProxy(cfg.WebServer),
		ReadyScore:       100,
		FilesCreated:     created,
		LockDigestSHA256: lockDigest,
		VibeReportPDF:    pdfRel,
	}

	s.mu.Lock()
	s.stagingDir = ""
	s.status = "approved"
	s.approvedResult = res
	s.mu.Unlock()
	s.signalDone()
	return res, nil
}

// Cancel deletes the isolated os.MkdirTemp staging directory and leaves zero files in the target path.
func (s *Session) Cancel() error {
	s.mu.Lock()
	stageDir := s.stagingDir
	s.stagingDir = ""
	s.stagedFiles = nil
	s.readyScore = 0
	s.status = "cancelled"
	s.mu.Unlock()

	var removeErr error
	if stageDir != "" {
		removeErr = os.RemoveAll(stageDir)
	}
	s.signalDone()
	return removeErr
}

func resolveProfile(cfg WizardConfig) string {
	if cfg.EnableGrexAI {
		return "ai-stack"
	}
	if cfg.EnableGrabLab || cfg.EnableGrexBuilder {
		return "cms-stack"
	}
	return "app"
}

func resolveEdgeProxy(webServer string) string {
	switch strings.ToLower(strings.TrimSpace(webServer)) {
	case "grisp-nginx", "nginx":
		return "nginx"
	case "cloudflare-tunnel":
		return "cloudflare-tunnel"
	default:
		return "caddy"
	}
}

func randomPasswordHex(nBytes int) string {
	buf := make([]byte, nBytes)
	if _, err := rand.Read(buf); err != nil {
		return "change_me_local_dev"
	}
	return hex.EncodeToString(buf)
}

func copyDirTree(srcRoot, dstRoot string) ([]string, error) {
	var copied []string
	err := filepath.WalkDir(srcRoot, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(srcRoot, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		target := filepath.Join(dstRoot, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		mode := os.FileMode(0o644)
		if filepath.Base(path) == ".env" {
			mode = 0o600
		}
		if err := copySingleFile(path, target, mode); err != nil {
			return err
		}
		copied = append(copied, filepath.ToSlash(rel))
		return nil
	})
	return copied, err
}

func copySingleFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}
