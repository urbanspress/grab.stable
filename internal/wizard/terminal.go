package wizard

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"strings"

	"grab/internal/audit"
)

// RunTerminalWizard runs the interactive cross-OS Terminal Pre-Flight Setup Wizard fallback (--terminal).
func RunTerminalWizard(ctx context.Context, in io.Reader, out io.Writer, session *Session) (*ApproveResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if session == nil {
		return nil, fmt.Errorf("wizard session cannot be nil")
	}
	r := bufio.NewReader(in)
	snap := session.Snapshot()
	cfg := snap.Config

	fmt.Fprintln(out, "============================================================")
	fmt.Fprintln(out, "  GRAB Pre-Flight Setup Wizard (Terminal Mode)")
	fmt.Fprintln(out, "============================================================")
	fmt.Fprintf(out, "Pre-Flight Notice: %s\n\n", snap.PreFlightNotice)

	// Step 1: System Audit / Re-Audit & Missing Tools
	fmt.Fprintln(out, "[Step 1/5] Pre-Flight System Audit")
	var currentAudit *audit.SystemAudit
	if snap.AuditState.Status == "fresh" && snap.AuditState.Audit != nil {
		currentAudit = snap.AuditState.Audit
		fmt.Fprintf(out, "  Cached audit: %s (%s/%s) — %d%% Ready\n", currentAudit.AuditedAtUTC, currentAudit.OS, currentAudit.Arch, currentAudit.ReadinessPercent)
		for _, t := range currentAudit.Tools {
			mark := "[OK]"
			if !t.Detected {
				mark = "[MISSING]"
			}
			fmt.Fprintf(out, "    %s %-26s %s\n", mark, t.Name, t.Detail)
		}
		if promptYesNo(r, out, "Use cached audit? (Y/n to Re-Audit System Now): ", true) {
			cfg.UseCachedAudit = true
		} else {
			st, err := session.RunAudit(ctx)
			if err != nil {
				return nil, err
			}
			currentAudit = st.Audit
			cfg.UseCachedAudit = true
		}
	} else {
		if promptYesNo(r, out, "Run Pre-Flight System Audit now? (Y/n): ", true) {
			st, err := session.RunAudit(ctx)
			if err != nil {
				return nil, err
			}
			currentAudit = st.Audit
			cfg.UseCachedAudit = true
		}
	}

	if currentAudit != nil {
		fmt.Fprintf(out, "  System Readiness: %d%%\n", currentAudit.ReadinessPercent)
		for _, t := range currentAudit.Tools {
			mark := "[OK]"
			if !t.Detected {
				mark = "[MISSING]"
			}
			fmt.Fprintf(out, "    %s %-26s %s\n", mark, t.Name, t.Detail)
			if !t.Detected {
				fmt.Fprintf(out, "      Suggested install: %s\n", t.InstallCommand)
				if promptYesNo(r, out, fmt.Sprintf("      Install missing tool %s now? (y/N): ", t.Name), false) {
					res, st, err := session.InstallMissingTool(ctx, t.ID, true)
					if err != nil {
						fmt.Fprintf(out, "      Install error: %v\n", err)
					} else {
						fmt.Fprintf(out, "      %s\n", res.Message)
						if st.Audit != nil {
							currentAudit = st.Audit
						}
					}
				}
			}
		}
	}

	// Project Name & Target Directory
	fmt.Fprintln(out, "\n[Step 2/5] Project, Stack & Ecosystem Selection")
	cfg.ProjectName = promptText(r, out, "Project name", cfg.ProjectName)
	defaultDir := "./" + sanitizeSlug(cfg.ProjectName)
	if strings.TrimSpace(snap.Config.TargetDir) != "" && !strings.HasSuffix(snap.Config.TargetDir, "my-grab-app") {
		defaultDir = snap.Config.TargetDir
	}
	cfg.TargetDir = promptText(r, out, "Target directory", defaultDir)

	cfg.WebServer = promptChoice(r, out, "Web Server", []string{"grisp-nginx", "go-http", "caddy-go"}, []string{"Grisp + Nginx", "Go net/http", "Caddy + Go"}, cfg.WebServer)
	cfg.DatabaseEngine = promptChoice(r, out, "Database Engine", []string{"postgres", "sqlite", "mysql"}, []string{"PostgreSQL 18", "SQLite", "MySQL"}, cfg.DatabaseEngine)
	cfg.PaymentsIntegration = promptChoice(r, out, "Payments Integration", []string{"none", "stripe", "paypal", "lemonsqueezy", "paddle"}, []string{"None", "Stripe", "PayPal", "LemonSqueezy", "Paddle"}, cfg.PaymentsIntegration)
	cfg.FulfillmentIntegration = promptChoice(r, out, "Fulfillment Integration", []string{"none", "printful", "shipstation", "webhook"}, []string{"None", "Printful", "ShipStation", "Custom Webhook"}, cfg.FulfillmentIntegration)
	cfg.EmailIntegration = promptChoice(r, out, "Email Integration", []string{"none", "smtp", "postmark", "resend", "ses"}, []string{"None", "SMTP", "Postmark", "Resend", "Amazon SES"}, cfg.EmailIntegration)

	cfg.EnableGrabLab = promptYesNo(r, out, "Include GrabLab CMS? (y/N): ", cfg.EnableGrabLab)
	cfg.EnableGrexJS = true
	cfg.EnableGrexBuilder = promptYesNo(r, out, "Include GrexBuilder visual studio? (y/N): ", cfg.EnableGrexBuilder)
	cfg.EnableGrexAI = promptYesNo(r, out, "Include Grex AI companion? (y/N): ", cfg.EnableGrexAI)
	cfg.EnableDataGrab = promptYesNo(r, out, "Include DataGrab bridge? (y/N): ", cfg.EnableDataGrab)
	cfg.EnableVPSPanel = promptYesNo(r, out, "Include VPS Panel deploy profile? (y/N): ", cfg.EnableVPSPanel)
	cfg.WithVibeReports = promptYesNo(r, out, "Include Vibe PDF Run Reports (specifications/VIBE-RUN-SUMMARY-001.pdf)? (y/N): ", cfg.WithVibeReports)

	// Step 3: Live Database Discovery & Schema Suggestions
	fmt.Fprintln(out, "\n[Step 3/5] Database Discovery, Schema & Starter Data")
	disc := session.DiscoverDatabases(ctx, cfg.DatabaseEngine)
	fmt.Fprintf(out, "  Discovery: %s\n", disc.Notice)
	if cfg.DatabaseEngine != "sqlite" {
		if len(disc.Databases) > 0 {
			fmt.Fprintln(out, "  Existing databases found:")
			for i, db := range disc.Databases {
				fmt.Fprintf(out, "    %d) %s\n", i+1, db)
			}
			fmt.Fprintf(out, "    %d) Haven't created one yet\n", len(disc.Databases)+1)
			ans := promptText(r, out, "Select database number or 'new'", "new")
			idx := parseChoiceIndex(ans, len(disc.Databases)+1)
			if idx >= 1 && idx <= len(disc.Databases) {
				cfg.DatabaseMode = "existing"
				cfg.DatabaseName = disc.Databases[idx-1]
			} else {
				cfg.DatabaseMode = "create"
			}
		} else {
			cfg.DatabaseMode = "create"
		}
		if cfg.DatabaseMode == "create" {
			sqlSlug := strings.ReplaceAll(sanitizeSlug(cfg.ProjectName), "-", "_")
			cfg.DatabaseName = promptText(r, out, "Desired Database Name", sqlSlug)
			cfg.DatabaseUser = promptText(r, out, "Database Username", sqlSlug+"_user")
			cfg.DatabasePassword = promptText(r, out, "Database Password (leave blank to auto-generate in .env)", "")
		} else {
			cfg.DatabaseUser = promptText(r, out, "Database Username", cfg.DatabaseUser)
			cfg.DatabasePassword = promptText(r, out, "Database Password (leave blank to auto-generate in .env)", "")
		}
	}

	cfg.SchemaTemplate = promptChoice(r, out, "Schema Suggestion", []string{"saas", "ecommerce", "cms", "api", "blank"}, []string{"SaaS App", "E-Commerce Store", "Content/CMS Site", "REST/Grisp API", "Blank"}, cfg.SchemaTemplate)
	cfg.SeedStarterData = promptYesNo(r, out, "Seed Starter Data (migrations/01_sample_data.sql)? (Y/n): ", true)

	// Step 4: Execute inside isolated staging directory & print 0% -> 100% progress
	fmt.Fprintln(out, "\n[Step 4/5] Staging Project in Isolated Temporary Workspace...")
	if err := session.Execute(ctx, cfg, false); err != nil {
		_ = session.Cancel()
		return nil, err
	}
	finalSnap := session.Snapshot()
	for _, st := range finalSnap.Steps {
		fmt.Fprintf(out, "  [%3d%%] %d. %s — %s\n", st.Percent, st.Order, st.Title, st.Detail)
	}

	// Step 5: 100% Ready Score & Approve & Finish / Cancel Gate
	fmt.Fprintf(out, "\n[Step 5/5] Ready Score: %d%% Ready (%d staged files)\n", finalSnap.ReadyScore, len(finalSnap.StagedFiles))
	if promptYesNo(r, out, "Approve & Finish and write files to target directory? (Y/n to Cancel): ", true) {
		res, err := session.Approve(ctx)
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(out, "\n[APPROVED] Workspace created at %s (%d files, %d%% Ready Score)\n", res.Workspace, len(res.FilesCreated), res.ReadyScore)
		if res.VibeReportPDF != "" {
			fmt.Fprintf(out, "  Vibe Run Report: %s\n", res.VibeReportPDF)
		}
		return res, nil
	}

	if err := session.Cancel(); err != nil {
		return nil, err
	}
	fmt.Fprintln(out, "\n[CANCELLED] Staging directory removed — zero files written to target directory.")
	return nil, nil
}

func promptText(r *bufio.Reader, out io.Writer, label, def string) string {
	if def != "" {
		fmt.Fprintf(out, "  %s (%s): ", label, def)
	} else {
		fmt.Fprintf(out, "  %s: ", label)
	}
	line, _ := r.ReadString('\n')
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return def
	}
	return trimmed
}

func promptChoice(r *bufio.Reader, out io.Writer, label string, ids, labels []string, def string) string {
	fmt.Fprintf(out, "  %s:\n", label)
	defIdx := 1
	for i, id := range ids {
		if id == def {
			defIdx = i + 1
		}
		fmt.Fprintf(out, "    %d) %s\n", i+1, labels[i])
	}
	fmt.Fprintf(out, "  Choose [1-%d] (default %d): ", len(ids), defIdx)
	line, _ := r.ReadString('\n')
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return ids[defIdx-1]
	}
	idx := parseChoiceIndex(trimmed, len(ids))
	if idx >= 1 && idx <= len(ids) {
		return ids[idx-1]
	}
	for i, id := range ids {
		if strings.EqualFold(trimmed, id) || strings.EqualFold(trimmed, labels[i]) {
			return id
		}
	}
	return ids[defIdx-1]
}

func parseChoiceIndex(raw string, max int) int {
	var n int
	if _, err := fmt.Sscanf(strings.TrimSpace(raw), "%d", &n); err == nil && n >= 1 && n <= max {
		return n
	}
	return 0
}

func promptYesNo(r *bufio.Reader, out io.Writer, prompt string, defaultYes bool) bool {
	fmt.Fprint(out, prompt)
	line, err := r.ReadString('\n')
	ans := strings.ToLower(strings.TrimSpace(line))
	if (err != nil && ans == "") || ans == "" {
		return defaultYes
	}
	if ans == "y" || ans == "yes" {
		return true
	}
	if ans == "n" || ans == "no" {
		return false
	}
	return defaultYes
}
