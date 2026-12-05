package scaffolder

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"grab/internal/manifest"
	"grab/internal/sitedna"
	"grab/internal/solver"
)

// InitOptions configures `grabman init` and the Pre-Flight Setup Wizard.
type InitOptions struct {
	TargetDir       string
	Profile         string
	ProjectName     string
	EdgeProxy       string
	FromSiteDNA     string
	Force           bool
	WithVibeReports bool
	FixedTimestamp  string
	GrabBinary      string
	SkipPrereqGate  bool
	RequirePostgres bool
	PrereqHooks     *PrereqOptions

	// Wizard-tailored options (optional; safe defaults preserve legacy CLI behavior).
	WebServer              string // "grisp-nginx", "go-http", "caddy-go"
	DatabaseEngine         string // "postgres", "sqlite", "mysql"
	DatabaseMode           string // "existing", "create"
	DatabaseName           string
	DatabaseUser           string
	DatabasePassword       string
	SchemaTemplate         string // "saas", "ecommerce", "cms", "api", "blank"
	SeedStarterData        bool
	PaymentsIntegration    string
	FulfillmentIntegration string
	EmailIntegration       string
	EnableGrabLab          bool
	EnableGrexBuilder      bool
	EnableGrexAI           bool
	EnableDataGrab         bool
	EnableVPSPanel         bool
}

// ValidateTargetDir checks GRAB-E401 path confinement and overwrite safety for targetDir
// without creating the directory on disk (used before staging in os.MkdirTemp).
func ValidateTargetDir(targetDir string, force bool) (string, error) {
	ws := strings.TrimSpace(targetDir)
	if ws == "" {
		wd, err := os.Getwd()
		if err != nil {
			return "", manifest.WrapError(manifest.ErrPathConfinement, "GRAB-E401 parity: unable to resolve current working directory", "Pass --dir explicitly.", err)
		}
		ws = wd
	}
	if strings.ContainsRune(ws, '\x00') || strings.HasPrefix(ws, `\\`) || strings.HasPrefix(ws, "//") || manifest.HasBlockedSegments(ws, false) {
		return "", manifest.NewError(
			manifest.ErrPathConfinement,
			fmt.Sprintf("GRAB-E401 parity: target directory %q is not permitted", targetDir),
			"Choose a clean local directory outside .git, .env, .ssh, or parent traversal paths.",
		)
	}
	absWS, err := filepath.Abs(ws)
	if err != nil {
		return "", manifest.WrapError(manifest.ErrPathConfinement, fmt.Sprintf("GRAB-E401 parity: invalid target directory %q", targetDir), "Provide a valid directory path.", err)
	}
	realWS, err := manifest.EvalExistingSymlinks(absWS)
	if err != nil {
		return "", manifest.WrapError(manifest.ErrPathConfinement, fmt.Sprintf("GRAB-E401 parity: target directory %q cannot be resolved", targetDir), "Verify parent directory permissions.", err)
	}
	for _, seg := range strings.FieldsFunc(realWS, func(r rune) bool { return r == '/' || r == '\\' }) {
		if seg == ".." || manifest.IsSensitiveSegment(seg, false) {
			return "", manifest.NewError(manifest.ErrPathConfinement, fmt.Sprintf("GRAB-E401 parity: target directory %q resolves into sensitive segment %q", targetDir, seg), "Choose a clean project directory.")
		}
	}
	if st, statErr := os.Stat(realWS); statErr == nil {
		if !st.IsDir() {
			return "", manifest.NewError(manifest.ErrPathConfinement, fmt.Sprintf("GRAB-E401 parity: target %q exists and is not a directory", targetDir), "Specify a directory path.")
		}
		if !force {
			for _, guard := range []string{"grabman.json", "grabman.lock", ".env", filepath.Join("src", "app.grab")} {
				if _, gErr := os.Stat(filepath.Join(realWS, guard)); gErr == nil {
					return "", manifest.NewError(
						manifest.ErrManifestMalformed,
						fmt.Sprintf("refusing to overwrite existing %q without --force", filepath.ToSlash(guard)),
						"Choose an empty directory or pass --force to replace scaffolded files.",
					)
				}
			}
		}
	} else if !os.IsNotExist(statErr) {
		return "", manifest.WrapError(manifest.ErrPathConfinement, fmt.Sprintf("GRAB-E401 parity: cannot access %q", targetDir), "Check filesystem permissions.", statErr)
	}
	return realWS, nil
}

// InitResult summarizes files created by `grabman init`.
type InitResult struct {
	SchemaVersion    string        `json:"schema_version"`
	Workspace        string        `json:"workspace"`
	ProjectName      string        `json:"project_name"`
	Profile          string        `json:"profile"`
	EdgeProxy        string        `json:"edge_proxy"`
	HydratedSiteDNA  bool          `json:"hydrated_site_dna"`
	FilesWritten     []string      `json:"files_written"`
	LockDigestSHA256 string        `json:"lock_digest_sha256"`
	Prerequisites    *PrereqStatus `json:"prerequisites,omitempty"`
}

// Init scaffolds a complete, grab check-ready GRAB Ecosystem workspace with zero remote scripts.
func Init(opts InitOptions) (*InitResult, error) {
	profile := strings.TrimSpace(opts.Profile)
	if profile == "" {
		if strings.TrimSpace(opts.FromSiteDNA) != "" {
			profile = "ai-stack"
		} else {
			profile = "app"
		}
	}
	switch profile {
	case "app", "cms-stack", "ai-stack":
	default:
		return nil, manifest.NewError(
			manifest.ErrManifestMalformed,
			fmt.Sprintf("invalid profile %q (expected app, cms-stack, or ai-stack)", profile),
			"Choose --profile app, --profile cms-stack, or --profile ai-stack.",
		)
	}
	opts.Profile = profile

	edgeProxy := strings.TrimSpace(opts.EdgeProxy)
	if edgeProxy == "" {
		edgeProxy = "caddy"
	}
	switch edgeProxy {
	case "caddy", "nginx", "cloudflare-tunnel":
	default:
		return nil, manifest.NewError(
			manifest.ErrSecurityPolicy,
			fmt.Sprintf("unsupported edge_proxy %q (expected caddy, nginx, or cloudflare-tunnel)", edgeProxy),
			"Choose --edge-proxy caddy, nginx, or cloudflare-tunnel.",
		)
	}
	opts.EdgeProxy = edgeProxy

	// Validate external Site DNA before touching or creating the target workspace directory.
	var dnaBundle *sitedna.Bundle
	var dnaFormatted []byte
	if dnaInput := strings.TrimSpace(opts.FromSiteDNA); dnaInput != "" {
		safePath, err := manifest.ResolveExternalReadFile(dnaInput)
		if err != nil {
			return nil, err
		}
		rawDNA, err := manifest.ReadBoundedFile(safePath)
		if err != nil {
			return nil, manifest.WrapError(manifest.ErrSiteDNAInvalid, fmt.Sprintf("unable to read Site DNA file %q", dnaInput), "Check file path and permissions.", err)
		}
		dnaBundle, err = sitedna.ValidateBytes(rawDNA)
		if err != nil {
			return nil, err
		}
		dnaFormatted = append([]byte(nil), rawDNA...)
		if len(dnaFormatted) > 0 && dnaFormatted[len(dnaFormatted)-1] != '\n' {
			dnaFormatted = append(dnaFormatted, '\n')
		}
	}

	realRoot, err := manifest.InitWorkspaceRoot(opts.TargetDir)
	if err != nil {
		return nil, err
	}

	var prereqPtr *PrereqStatus
	if !opts.SkipPrereqGate {
		pOpts := PrereqOptions{
			GrabBinary:      opts.GrabBinary,
			RequirePostgres: opts.RequirePostgres,
		}
		if opts.PrereqHooks != nil {
			pOpts = *opts.PrereqHooks
			if pOpts.GrabBinary == "" {
				pOpts.GrabBinary = opts.GrabBinary
			}
			if !pOpts.RequirePostgres {
				pOpts.RequirePostgres = opts.RequirePostgres
			}
		}
		status, pErr := CheckPrerequisites(opts.Profile, pOpts)
		if pErr != nil {
			return nil, pErr
		}
		prereqPtr = &status
	}

	ctx := buildScaffoldContext(opts, dnaBundle)

	manifestBytes, err := renderManifest(ctx)
	if err != nil {
		return nil, err
	}
	platformBytes, err := renderPlatformConfig(ctx)
	if err != nil {
		return nil, err
	}
	dataBytes, err := renderDataConfig(ctx)
	if err != nil {
		return nil, err
	}
	dotEnvBytes, err := renderDotEnv(ctx)
	if err != nil {
		return nil, err
	}
	homeHTML := renderHomeTemplate(ctx)

	type fileSpec struct {
		rel  string
		data []byte
		opts manifest.ResolveOptions
	}

	files := []fileSpec{
		{rel: "grabman.json", data: manifestBytes, opts: manifest.ResolveOptions{AllowMissing: true}},
		{rel: "grab.platform.json", data: platformBytes, opts: manifest.ResolveOptions{AllowMissing: true}},
		{rel: "grab.data.json", data: dataBytes, opts: manifest.ResolveOptions{AllowMissing: true}},
		{rel: "go.mod", data: renderProjectGoMod(ctx), opts: manifest.ResolveOptions{AllowMissing: true}},
		{rel: "cmd/server/main.go", data: renderGoServerMain(ctx), opts: manifest.ResolveOptions{AllowMissing: true}},
		{rel: "src/app.grab", data: renderGrabEntry(ctx), opts: manifest.ResolveOptions{AllowMissing: true}},
		{rel: "views/index.grab.html", data: homeHTML, opts: manifest.ResolveOptions{AllowMissing: true}},
		{rel: "views/home.grab.html", data: homeHTML, opts: manifest.ResolveOptions{AllowMissing: true}},
		{rel: "public/grex/grex.js", data: embeddedGrexJS, opts: manifest.ResolveOptions{AllowMissing: true}},
		{rel: "public/grex/tokens.css", data: embeddedGrexTokensCSS, opts: manifest.ResolveOptions{AllowMissing: true}},
		{rel: "public/grex/grex.elements.json", data: embeddedGrexElementsJSON, opts: manifest.ResolveOptions{AllowMissing: true}},
		{rel: "public/assets/site.css", data: renderStylesheet(ctx), opts: manifest.ResolveOptions{AllowMissing: true}},
		{rel: "storage/.gitkeep", data: []byte{}, opts: manifest.ResolveOptions{AllowMissing: true}},
		{rel: "uploads/.gitkeep", data: []byte{}, opts: manifest.ResolveOptions{AllowMissing: true}},
		{rel: "deploy/docker-compose.yml", data: renderDockerCompose(ctx), opts: manifest.ResolveOptions{AllowMissing: true}},
		{rel: ".env.example", data: renderEnvExample(ctx), opts: manifest.ResolveOptions{AllowMissing: true, AllowEnvExample: true}},
		{rel: "deploy/.env.example", data: renderEnvExample(ctx), opts: manifest.ResolveOptions{AllowMissing: true, AllowEnvExample: true}},
		{rel: ".gitignore", data: renderGitignore(), opts: manifest.ResolveOptions{AllowMissing: true}},
		{rel: "README.md", data: renderProjectReadme(ctx), opts: manifest.ResolveOptions{AllowMissing: true}},
	}

	if opts.WithVibeReports {
		files = append(files, fileSpec{rel: "AGENTS.md", data: renderAgentsMD(), opts: manifest.ResolveOptions{AllowMissing: true}})
	}
	if ctx.Profile == "cms-stack" || ctx.Profile == "ai-stack" {
		themeBytes, err := renderThemeConfig(ctx)
		if err != nil {
			return nil, err
		}
		files = append(files, fileSpec{rel: "theme/theme.json", data: themeBytes, opts: manifest.ResolveOptions{AllowMissing: true}})
	}
	if ctx.FromSiteDNA {
		files = append(files, fileSpec{rel: "storage/site-dna.json", data: dnaFormatted, opts: manifest.ResolveOptions{AllowMissing: true}})
	}

	// Pre-flight confinement and non-overwrite checks before any write occurs.
	checkTargets := make([]string, 0, len(files)+2)
	for _, f := range files {
		abs, _, err := manifest.ResolveWorkspaceFile(realRoot, f.rel, f.opts)
		if err != nil {
			return nil, err
		}
		checkTargets = append(checkTargets, f.rel)
		if !opts.Force {
			if _, statErr := os.Stat(abs); statErr == nil {
				return nil, manifest.NewError(
					manifest.ErrManifestMalformed,
					fmt.Sprintf("refusing to overwrite existing %q without --force", f.rel),
					"Choose an empty directory or pass --force to replace scaffolded files.",
				)
			}
		}
	}
	lockAbs, _, err := manifest.ResolveWorkspaceFile(realRoot, "grabman.lock", manifest.ResolveOptions{AllowMissing: true})
	if err != nil {
		return nil, err
	}
	if !opts.Force {
		if _, statErr := os.Stat(lockAbs); statErr == nil {
			return nil, manifest.NewError(
				manifest.ErrManifestMalformed,
				"refusing to overwrite existing \"grabman.lock\" without --force",
				"Choose an empty directory or pass --force.",
			)
		}
		if _, statErr := os.Stat(filepath.Join(realRoot, ".env")); statErr == nil {
			return nil, manifest.NewError(
				manifest.ErrManifestMalformed,
				"refusing to overwrite existing \".env\" without --force",
				"Choose an empty directory or pass --force.",
			)
		}
	}
	_ = checkTargets

	written := make([]string, 0, len(files)+2)
	for _, f := range files {
		if err := manifest.WriteFileAtomic(realRoot, f.rel, f.data, f.opts); err != nil {
			return nil, err
		}
		written = append(written, f.rel)
	}
	if err := manifest.WriteWorkspaceDotEnv(realRoot, dotEnvBytes); err != nil {
		return nil, err
	}
	written = append(written, ".env")

	solveRes, err := solver.Solve(realRoot, solver.SolveOptions{FixedTimestamp: opts.FixedTimestamp})
	if err != nil {
		return nil, err
	}
	written = append(written, "grabman.lock")

	return &InitResult{
		SchemaVersion:    manifest.SchemaVersionV100,
		Workspace:        realRoot,
		ProjectName:      ctx.ProjectName,
		Profile:          ctx.Profile,
		EdgeProxy:        ctx.EdgeProxy,
		HydratedSiteDNA:  ctx.FromSiteDNA,
		FilesWritten:     written,
		LockDigestSHA256: solveRes.LockDigestSHA256,
		Prerequisites:    prereqPtr,
	}, nil
}
