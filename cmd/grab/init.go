package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"

	"grab/internal/audit"
	"grab/internal/doctor"
	"grab/internal/manifest"
	"grab/internal/scaffolder"
	"grab/internal/sitedna"
	"grab/internal/solver"
	"grab/internal/wizard"
)

func runInit(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	return runInitContext(ctx, args, stdin, stdout, stderr, nil)
}

func runInitContext(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer, ready chan<- string) int {
	for _, a := range args {
		if a == "-h" || a == "--help" {
			fmt.Fprintln(stdout, usageText)
			return 0
		}
	}

	reordered := reorderFlags(args, map[string]bool{
		"dir":             true,
		"profile":         true,
		"name":            true,
		"edge-proxy":      true,
		"from-site-dna":   true,
		"fixed-timestamp": true,
		"grab-bin":        true,
		"addr":            true,
		"audit-file":      true,
	})

	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dir := fs.String("dir", "", "Target project directory")
	profile := fs.String("profile", "", "Ecosystem profile (app, cms-stack, ai-stack)")
	name := fs.String("name", "", "Project display name")
	edgeProxy := fs.String("edge-proxy", "caddy", "Edge proxy (caddy, nginx, cloudflare-tunnel)")
	fromDNA := fs.String("from-site-dna", "", "Optional Grex AI Site DNA JSON export to hydrate tokens & catalog")
	force := fs.Bool("force", false, "Overwrite existing scaffold files")
	reports := fs.Bool("with-vibe-reports", false, "Enable Vibe-Coding PDF Progress Reports")
	fixedTS := fs.String("fixed-timestamp", "", "Deterministic UTC RFC3339 timestamp override for grabman.lock")
	grabBin := fs.String("grab-bin", "", "Optional explicit path to GRAB CLI executable")
	requirePG := fs.Bool("require-postgres", false, "Fail if PostgreSQL is not detected when GrabLab CMS is selected")
	webMode := fs.Bool("web", false, "Launch Browser Pre-Flight Setup Wizard (default on desktop)")
	terminalMode := fs.Bool("terminal", false, "Run Terminal Pre-Flight Setup Wizard fallback")
	noOpen := fs.Bool("no-open", false, "Start browser wizard without launching desktop browser")
	addr := fs.String("addr", "127.0.0.1:0", "Loopback bind address for --web browser wizard")
	auditFile := fs.String("audit-file", "", "Optional custom path for persistent system-audit.json")
	interactive := fs.Bool("interactive", false, "Run interactive setup wizard")
	nonInteractive := fs.Bool("non-interactive", false, "Disable interactive wizard prompts")
	asJSON := fs.Bool("json", false, "Output JSON")

	if err := fs.Parse(reordered); err != nil {
		return writeCLIError(*asJSON, stdout, stderr, err, 2)
	}
	pos := fs.Args()
	targetDir := strings.TrimSpace(*dir)
	if len(pos) > 1 || (len(pos) == 1 && targetDir != "") {
		return writeCLIError(*asJSON, stdout, stderr, fmt.Errorf("unexpected positional arguments: %v", pos), 2)
	}
	if len(pos) == 1 {
		targetDir = pos[0]
	}

	auditOpts := audit.Options{
		AuditPath:  strings.TrimSpace(*auditFile),
		GrabBinary: strings.TrimSpace(*grabBin),
	}

	isTTY := isInteractiveStdin(stdin)
	explicitWizard := *webMode || *terminalMode || *interactive
	implicitWizard := !*nonInteractive && !*asJSON && strings.TrimSpace(*profile) == "" && strings.TrimSpace(*fromDNA) == "" && isTTY

	if explicitWizard || implicitWizard {
		useWeb := *webMode || (!*terminalMode && !*interactive && hasDesktopGUI())
		if *terminalMode {
			useWeb = false
		}
		if *webMode && *terminalMode {
			return writeCLIError(*asJSON, stdout, stderr, errors.New("cannot combine --web and --terminal"), 2)
		}

		initCfg := wizard.WizardConfig{
			TargetDir:       targetDir,
			ProjectName:     strings.TrimSpace(*name),
			WithVibeReports: *reports,
			Force:           *force,
			EnableGrexJS:    true,
		}
		if strings.TrimSpace(*edgeProxy) == "nginx" {
			initCfg.WebServer = "grisp-nginx"
		}
		sess := wizard.NewSession(wizard.SessionOptions{
			InitialConfig:  initCfg,
			AuditOpts:      auditOpts,
			FixedTimestamp: *fixedTS,
			PrereqOpts: scaffolder.PrereqOptions{
				GrabBinary:      *grabBin,
				RequirePostgres: *requirePG,
				SkipGrabCheck:   true,
			},
		})

		if useWeb {
			if err := wizard.Serve(ctx, sess, wizard.ServeOptions{
				Addr:    *addr,
				NoOpen:  *noOpen,
				Stdout:  stdout,
				Stderr:  stderr,
				ReadyCh: ready,
			}); err != nil {
				return writeCLIError(*asJSON, stdout, stderr, err, 1)
			}
			snap := sess.Snapshot()
			if snap.Status == "cancelled" {
				fmt.Fprintln(stdout, "Setup cancelled — zero files written to target directory.")
			}
			return 0
		}

		res, err := wizard.RunTerminalWizard(ctx, stdin, stdout, sess)
		if err != nil {
			return writeCLIError(*asJSON, stdout, stderr, err, 1)
		}
		if *asJSON && res != nil {
			writeCLIJSON(stdout, res)
		}
		return 0
	}

	if targetDir == "" {
		targetDir = "."
	}

	initOpts := scaffolder.InitOptions{
		TargetDir:       targetDir,
		Profile:         *profile,
		ProjectName:     *name,
		EdgeProxy:       *edgeProxy,
		FromSiteDNA:     *fromDNA,
		Force:           *force,
		WithVibeReports: *reports,
		FixedTimestamp:  *fixedTS,
		GrabBinary:      *grabBin,
		RequirePostgres: *requirePG,
		SkipPrereqGate:  true,
	}

	res, err := scaffolder.Init(initOpts)
	if err != nil {
		return writeCLIError(*asJSON, stdout, stderr, err, 1)
	}
	if *reports {
		summary := fmt.Sprintf("# %s — Project Initialization Summary\n\n## Configuration\nProfile: %s\nEdge Proxy: %s\nWorkspace: %s\n", res.ProjectName, res.Profile, res.EdgeProxy, res.Workspace)
		if pdfPath, pdfErr := scaffolder.GenerateVibeRunSummaryPDF(res.Workspace, summary); pdfErr == nil {
			res.FilesWritten = append(res.FilesWritten, "specifications/"+filepathBase(pdfPath))
		}
	}

	if *asJSON {
		writeCLIJSON(stdout, res)
		return 0
	}

	fmt.Fprintf(stdout, "Scaffolded GRAB workspace at %s\n", res.Workspace)
	fmt.Fprintf(stdout, "  Project:   %s (profile: %s, edge proxy: %s)\n", res.ProjectName, res.Profile, res.EdgeProxy)
	fmt.Fprintf(stdout, "  Included:  GRAB (>= 1.1.0) & Grex JS v1.0.0 (public/grex/)\n")
	if res.HydratedSiteDNA {
		fmt.Fprintf(stdout, "  Site DNA:  hydrated tokens & catalog into storage/site-dna.json\n")
	}
	fmt.Fprintf(stdout, "  Lock SHA:  %s\n", res.LockDigestSHA256)
	fmt.Fprintf(stdout, "  Files (%d):\n", len(res.FilesWritten))
	for _, f := range res.FilesWritten {
		fmt.Fprintf(stdout, "    - %s\n", f)
	}
	fmt.Fprintf(stdout, "\nNext steps:\n")
	fmt.Fprintf(stdout, "  grab doctor --dir %q\n", res.Workspace)
	fmt.Fprintf(stdout, "  grab serve --allow-scripts --static %q %q\n", "public", "src/app.grab")
	return 0
}

func runAudit(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("audit", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	refresh := fs.Bool("refresh", false, "Force a fresh machine audit")
	auditFile := fs.String("audit-file", "", "Optional custom path for system-audit.json")
	asJSON := fs.Bool("json", false, "Output JSON")
	if err := fs.Parse(reorderFlags(args, map[string]bool{"audit-file": true})); err != nil {
		return writeCLIError(*asJSON, stdout, stderr, err, 2)
	}
	opts := audit.Options{AuditPath: strings.TrimSpace(*auditFile)}
	state := audit.LoadAuditState(opts)
	if *refresh || state.Status != "fresh" {
		a, err := audit.RunSystemAudit(ctx, opts)
		if err != nil {
			return writeCLIError(*asJSON, stdout, stderr, err, 1)
		}
		path, err := audit.ResolveAuditPath(opts)
		if err != nil {
			return writeCLIError(*asJSON, stdout, stderr, err, 1)
		}
		if err := audit.SaveSystemAudit(path, a); err != nil {
			return writeCLIError(*asJSON, stdout, stderr, err, 1)
		}
		state = audit.LoadAuditState(opts)
	}
	if *asJSON {
		writeCLIJSON(stdout, state)
		return 0
	}
	fmt.Fprintf(stdout, "Audit State: %s\n%s\n", state.Status, state.Notification)
	if state.Audit != nil {
		for _, t := range state.Audit.Tools {
			mark := "[OK]"
			if !t.Detected {
				mark = "[MISSING]"
			}
			fmt.Fprintf(stdout, "  %s %-26s %s\n", mark, t.Name, t.Detail)
		}
	}
	return 0
}

func runDoctor(args []string, stdout, stderr io.Writer) int {
	reordered := reorderFlags(args, map[string]bool{"dir": true, "grab-bin": true})
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dir := fs.String("dir", "", "Target project directory")
	strict := fs.Bool("strict", false, "Treat warnings as errors")
	grabBin := fs.String("grab-bin", "", "Optional explicit path to GRAB CLI executable")
	asJSON := fs.Bool("json", false, "Output JSON report")
	if err := fs.Parse(reordered); err != nil {
		return writeCLIError(*asJSON, stdout, stderr, err, 2)
	}
	targetDir := strings.TrimSpace(*dir)
	if fs.NArg() == 1 && targetDir == "" {
		targetDir = fs.Arg(0)
	} else if fs.NArg() > 0 {
		return writeCLIError(*asJSON, stdout, stderr, fmt.Errorf("unexpected positional arguments: %v", fs.Args()), 2)
	}
	if targetDir == "" {
		targetDir = "."
	}
	rep, err := doctor.Run(targetDir, doctor.Options{GrabBinary: *grabBin, Strict: *strict})
	if err != nil {
		return writeCLIError(*asJSON, stdout, stderr, err, 1)
	}
	if *asJSON {
		raw, err := doctor.FormatJSON(rep)
		if err != nil {
			return writeCLIError(true, stdout, stderr, err, 1)
		}
		_, _ = stdout.Write(raw)
	} else {
		_, _ = io.WriteString(stdout, doctor.FormatPlainEnglish(rep))
	}
	return rep.ExitCode(*strict)
}

func runSolve(args []string, stdout, stderr io.Writer) int {
	reordered := reorderFlags(args, map[string]bool{"dir": true, "fixed-timestamp": true})
	fs := flag.NewFlagSet("solve", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dir := fs.String("dir", "", "Target project directory")
	verifyOnly := fs.Bool("verify", false, "Verify existing grabman.lock deterministically")
	warnIncompatible := fs.Bool("warn-incompatible", false, "Emit warnings instead of failing on <2.0.0 pins")
	fixedTS := fs.String("fixed-timestamp", "", "Deterministic UTC RFC3339 timestamp override")
	asJSON := fs.Bool("json", false, "Output JSON")
	if err := fs.Parse(reordered); err != nil {
		return writeCLIError(*asJSON, stdout, stderr, err, 2)
	}
	targetDir := strings.TrimSpace(*dir)
	if fs.NArg() == 1 && targetDir == "" {
		targetDir = fs.Arg(0)
	} else if fs.NArg() > 0 {
		return writeCLIError(*asJSON, stdout, stderr, fmt.Errorf("unexpected positional arguments: %v", fs.Args()), 2)
	}
	if targetDir == "" {
		targetDir = "."
	}
	opts := solver.SolveOptions{FixedTimestamp: *fixedTS, WarnIncompatible: *warnIncompatible}
	if *verifyOnly {
		res, err := solver.Verify(targetDir, opts)
		if err != nil {
			return writeCLIError(*asJSON, stdout, stderr, err, 1)
		}
		if *asJSON {
			writeCLIJSON(stdout, res)
			return 0
		}
		fmt.Fprintf(stdout, "grabman.lock verified cleanly across all %d ecosystem layers\n", len(solver.EcosystemMatrix()))
		fmt.Fprintf(stdout, "  Lock SHA: %s\n", res.LockDigestSHA256)
		return 0
	}
	res, err := solver.Solve(targetDir, opts)
	if err != nil {
		return writeCLIError(*asJSON, stdout, stderr, err, 1)
	}
	if *asJSON {
		writeCLIJSON(stdout, res)
		return 0
	}
	fmt.Fprintf(stdout, "Solved deterministic 6-layer lockfile: %s\n  Lock SHA: %s\n", res.LockfilePath, res.LockDigestSHA256)
	return 0
}

func runDNA(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "Usage: grab dna <validate|diff> ...")
		return 2
	}
	sub := strings.TrimSpace(args[0])
	rest := reorderFlags(args[1:], map[string]bool{})
	switch sub {
	case "validate":
		fs := flag.NewFlagSet("dna validate", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(rest); err != nil || fs.NArg() != 1 {
			return writeCLIError(*asJSON, stdout, stderr, errors.New("usage: grab dna validate <file.json> [--json]"), 2)
		}
		bundle, err := sitedna.ValidateFile(fs.Arg(0))
		if err != nil {
			return writeCLIError(*asJSON, stdout, stderr, err, 1)
		}
		if *asJSON {
			writeCLIJSON(stdout, map[string]any{
				"ok":                         true,
				"schema_version":             bundle.SchemaVersion,
				"bundle":                     bundle.BundleName,
				"site_name":                  bundle.SiteName,
				"decimal_integrity_verified": true,
				"sha256":                     bundle.RawSHA256,
			})
			return 0
		}
		fmt.Fprintf(stdout, "Site DNA VALID (%s / schema %s)\n", bundle.BundleName, bundle.SchemaVersion)
		return 0
	case "diff":
		fs := flag.NewFlagSet("dna diff", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(rest); err != nil || fs.NArg() != 2 {
			return writeCLIError(*asJSON, stdout, stderr, errors.New("usage: grab dna diff <old.json> <new.json> [--json]"), 2)
		}
		diffRep, err := sitedna.DiffFiles(fs.Arg(0), fs.Arg(1))
		if err != nil {
			return writeCLIError(*asJSON, stdout, stderr, err, 1)
		}
		if *asJSON {
			writeCLIJSON(stdout, diffRep)
			return 0
		}
		_, _ = io.WriteString(stdout, sitedna.FormatDiffText(diffRep))
		return 0
	default:
		fmt.Fprintf(stderr, "Error: unknown dna subcommand %q (expected validate or diff)\n", sub)
		return 2
	}
}

func filepathBase(p string) string {
	p = strings.ReplaceAll(p, `\`, "/")
	if idx := strings.LastIndexByte(p, '/'); idx >= 0 {
		return p[idx+1:]
	}
	return p
}

func isInteractiveStdin(r io.Reader) bool {
	f, ok := r.(*os.File)
	if !ok || f == nil {
		return false
	}
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return (fi.Mode() & os.ModeCharDevice) != 0
}

func hasDesktopGUI() bool {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return true
	}
	return os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != ""
}

func reorderFlags(args []string, valueFlags map[string]bool) []string {
	var flagsPart []string
	var posPart []string
	afterTerminator := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if afterTerminator {
			posPart = append(posPart, a)
			continue
		}
		if a == "--" {
			afterTerminator = true
			continue
		}
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			flagsPart = append(flagsPart, a)
			if !strings.Contains(a, "=") {
				name := strings.TrimLeft(a, "-")
				if valueFlags[name] && i+1 < len(args) {
					i++
					flagsPart = append(flagsPart, args[i])
				}
			}
			continue
		}
		posPart = append(posPart, a)
	}
	if afterTerminator {
		posPart = append([]string{"--"}, posPart...)
	}
	return append(flagsPart, posPart...)
}

func writeCLIJSON(w io.Writer, v any) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		fmt.Fprintf(w, `{"ok":false,"error":%q}`+"\n", err.Error())
		return
	}
	_, _ = w.Write(buf.Bytes())
}

func writeCLIError(asJSON bool, stdout, stderr io.Writer, err error, code int) int {
	diagCode := manifest.ExtractCode(err)
	var dErr *manifest.DiagError
	remediation := ""
	if errors.As(err, &dErr) {
		remediation = dErr.Remediation
	}
	if asJSON {
		payload := map[string]any{
			"ok":    false,
			"error": err.Error(),
		}
		if diagCode != "" {
			payload["code"] = string(diagCode)
		}
		if remediation != "" {
			payload["remediation"] = remediation
		}
		writeCLIJSON(stdout, payload)
		return code
	}
	if diagCode != "" {
		fmt.Fprintf(stderr, "Error [%s]: %s\n", diagCode, err.Error())
	} else {
		fmt.Fprintf(stderr, "Error: %s\n", err.Error())
	}
	if remediation != "" {
		fmt.Fprintf(stderr, "Remediation: %s\n", remediation)
	}
	return code
}
