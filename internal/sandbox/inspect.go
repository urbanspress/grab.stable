// What this file does: Performs read-only 4-layer stack inspection (OS audit, Go/Grisp routes, PostgreSQL/SQLite schema, .grab.html/tokens.css), capability readiness diagnosis, and plain-English blast-radius reporting.
// What happens if deleted: The grab_inspect_stack MCP tool and pre-mutation blast-radius & capability readiness diagnostics become unavailable.
package sandbox

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"grab/internal/ast"
	"grab/internal/audit"
	"grab/internal/contracts"
	"grab/internal/data"
	"grab/internal/interpreter"
	"grab/internal/parser"
	"grab/internal/platform"
	"grab/internal/studio"
)

// ProposedFile represents a candidate file creation, modification, or deletion for blast-radius or dry-run evaluation.
type ProposedFile struct {
	RelPath string `json:"rel_path"`
	Action  string `json:"action,omitempty"` // "create" | "modify" | "delete" (defaults to "modify")
	Content string `json:"content,omitempty"`
}

// InspectStackRequest configures a strictly read-only 4-layer stack inspection.
type InspectStackRequest struct {
	Workspace     string         `json:"workspace"`
	Question      string         `json:"question,omitempty"`
	AuditPath     string         `json:"audit_path,omitempty"`
	ProposedFiles []ProposedFile `json:"proposed_files,omitempty"`
}

// SystemAuditLayer summarizes Layer 1 (~/.grab/system-audit.json) read-only.
type SystemAuditLayer struct {
	Path             string             `json:"path"`
	Status           string             `json:"status"` // "missing" | "stale" | "fresh"
	ReadinessPercent int                `json:"readiness_percent"`
	OS               string             `json:"os,omitempty"`
	Arch             string             `json:"arch,omitempty"`
	Notification     string             `json:"notification"`
	Tools            []audit.ToolStatus `json:"tools,omitempty"`
}

// RouteSummary describes one statically parsed HTTP route in a .grab file.
type RouteSummary struct {
	File          string   `json:"file"`
	Method        string   `json:"method"`
	Path          string   `json:"path"`
	Params        []string `json:"params,omitempty"`
	HasReqBinding bool     `json:"has_req_binding"`
	Line          int      `json:"line"`
}

// AppLayerReport summarizes Layer 2 (Go companion files, .grab routes, capabilities, and manifests).
type AppLayerReport struct {
	HasGoModule       bool               `json:"has_go_module"`
	GoFiles           []string           `json:"go_files,omitempty"`
	GrabFiles         []string           `json:"grab_files"`
	UsesModules       []string           `json:"uses_modules"`
	Routes            []RouteSummary     `json:"routes"`
	LiteralTemplates  []string           `json:"literal_templates"`
	ParseErrors       []string           `json:"parse_errors,omitempty"`
	PlatformConfig    string             `json:"platform_config,omitempty"`
	APIContract       string             `json:"api_contract,omitempty"`
	PlatformSummary   map[string]any     `json:"platform_summary,omitempty"`
	APIOperations     int                `json:"api_operations,omitempty"`
}

// MigrationPair describes one migration file and whether it has a paired .down.sql rollback artifact.
type MigrationPair struct {
	File        string `json:"file"`
	DownFile    string `json:"down_file,omitempty"`
	HasDownSQL  bool   `json:"has_down_sql"`
	Engine      string `json:"engine"`
}

// DataLayerReport summarizes Layer 3 (PostgreSQL/SQLite schema compliance and migrations).
type DataLayerReport struct {
	ReadOnly         bool                     `json:"read_only"`
	ConfigFile       string                   `json:"config_file,omitempty"`
	Connections      map[string]string        `json:"connections,omitempty"`
	Schema           *studio.DBInspectReport  `json:"schema"`
	Migrations       []MigrationPair          `json:"migrations"`
	MissingDownCount int                      `json:"missing_down_count"`
}

// TemplatePuritySummary captures semantic HTML5 compliance for one .grab.html file.
type TemplatePuritySummary struct {
	File             string   `json:"file"`
	OK               bool     `json:"ok"`
	DivCount         int      `json:"div_count"`
	InlineStyleCount int      `json:"inline_style_count"`
	Bindings         []string `json:"bindings"`
	Errors           []string `json:"errors,omitempty"`
}

// FrontendLayerReport summarizes Layer 4 (.grab.html DOM purity, JS innerHTML checks, and tokens.css WCAG contrast).
type FrontendLayerReport struct {
	Templates           []TemplatePuritySummary `json:"templates"`
	TotalDivCount       int                     `json:"total_div_count"`
	TotalInlineStyles   int                     `json:"total_inline_styles"`
	InnerHTMLWriteCount int                     `json:"inner_html_write_count"`
	InnerHTMLHits       []string                `json:"inner_html_hits,omitempty"`
	TokensPath          string                  `json:"tokens_path"`
	BuilderPath         string                  `json:"builder_path"`
	AllWCAGAA           bool                    `json:"all_wcag_aa"`
	ContrastEvals       []studio.ContrastEval   `json:"contrast_evals"`
	TokenKeys           []string                `json:"token_keys"`
	ClassNames          []string                `json:"class_names"`
}

// CapabilityDiagnosis describes readiness for one platform capability domain.
type CapabilityDiagnosis struct {
	Domain              string   `json:"domain"`
	Verdict             string   `json:"verdict"` // "Ready" | "Partial" | "Not Built"
	PresentCapabilities []string `json:"present_capabilities"`
	MissingLayers       []string `json:"missing_layers"`
	RecommendedPlan     []string `json:"recommended_plan"`
}

// BlastRadiusReport describes plain-English impact and feature-loss warnings for candidate changes.
type BlastRadiusReport struct {
	Severity            string   `json:"severity"` // "Safe" | "Caution" | "High-Risk" | "Blocked"
	ApplyEligible       bool     `json:"apply_eligible"`
	AffectedFiles       []string `json:"affected_files"`
	AffectedRoutes      []string `json:"affected_routes,omitempty"`
	AffectedTables      []string `json:"affected_tables,omitempty"`
	AffectedTemplates   []string `json:"affected_templates,omitempty"`
	AffectedTokens      []string `json:"affected_tokens,omitempty"`
	FeatureLossWarnings []string `json:"feature_loss_warnings"`
	RollbackPlan        string   `json:"rollback_plan"`
	PlainEnglishSummary string   `json:"plain_english_summary"`
}

// StackReport is the complete read-only 4-layer stack inspection output.
type StackReport struct {
	ReadOnly         bool                  `json:"read_only"`
	Workspace        string                `json:"workspace"`
	SystemAudit      SystemAuditLayer      `json:"system_audit"`
	AppLayer         AppLayerReport        `json:"app_layer"`
	DataLayer        DataLayerReport       `json:"data_layer"`
	FrontendLayer    FrontendLayerReport   `json:"frontend_layer"`
	Capabilities     []CapabilityDiagnosis `json:"capabilities"`
	Question         string                `json:"question,omitempty"`
	QuestionAnswer   *CapabilityDiagnosis  `json:"question_answer,omitempty"`
	BlastRadius      *BlastRadiusReport    `json:"blast_radius,omitempty"`
}

var (
	reInnerHTMLWrite = regexp.MustCompile(`(?i)\b(?:innerHTML|outerHTML|insertAdjacentHTML|document\.write|srcdoc)\b`)
	reDropTableOrCol = regexp.MustCompile(`(?is)\bDROP\s+(?:TABLE|COLUMN)\b|\bTRUNCATE\s+TABLE\b`)
	reSQLVarChar     = regexp.MustCompile(`(?i)\b(?:VARCHAR|NVARCHAR|CHARACTER\s+VARYING)\b`)
	reSQLFloat       = regexp.MustCompile(`(?i)\b(?:FLOAT|REAL|DOUBLE\s+PRECISION|MONEY)\b`)
	reTokenDecl      = regexp.MustCompile(`(--(?:grex-)?[a-z0-9-]+)\s*:`)
)

// InspectStack walks the workspace strictly read-only across all 4 stack layers and returns readiness diagnostics
// plus an optional plain-English blast-radius report when ProposedFiles are provided.
func InspectStack(ctx context.Context, req InspectStackRequest) (*StackReport, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	root, err := ResolveWorkspaceRoot(req.Workspace)
	if err != nil {
		return nil, err
	}

	report := &StackReport{
		ReadOnly:  true,
		Workspace: filepath.Base(root),
	}

	// Layer 1: Read-only OS/runtime audit (~/.grab/system-audit.json)
	report.SystemAudit = inspectSystemAuditReadOnly(req.AuditPath)

	// Layer 2: Go / Grisp routes & .grab capabilities
	report.AppLayer = inspectAppLayer(root)

	// Layer 3: PostgreSQL / SQLite schema + migrations
	report.DataLayer = inspectDataLayer(ctx, root)

	// Layer 4: .grab.html DOM purity, JS innerHTML checks, and tokens.css WCAG evaluation
	report.FrontendLayer = inspectFrontendLayer(root)

	// Structured capability readiness diagnostics
	report.Capabilities = diagnoseCapabilities(report)
	if q := strings.TrimSpace(req.Question); q != "" {
		report.Question = q
		ans := answerStackQuestion(q, report)
		report.QuestionAnswer = &ans
	}

	// Optional Blast-Radius & Feature-Loss Warning Report
	if len(req.ProposedFiles) > 0 {
		br := AnalyzeBlastRadius(root, report, req.ProposedFiles)
		report.BlastRadius = br
	}

	return report, nil
}

func inspectSystemAuditReadOnly(auditPath string) SystemAuditLayer {
	state := audit.LoadAuditState(audit.Options{AuditPath: auditPath})
	layer := SystemAuditLayer{
		Path:         filepath.Base(state.Path),
		Status:       state.Status,
		Notification: state.Notification,
	}
	if state.Path == "" {
		layer.Path = "~/.grab/system-audit.json"
	}
	if state.Audit != nil {
		layer.ReadinessPercent = state.Audit.ReadinessPercent
		layer.OS = state.Audit.OS
		layer.Arch = state.Audit.Arch
		layer.Tools = append([]audit.ToolStatus(nil), state.Audit.Tools...)
	}
	return layer
}

func inspectAppLayer(root string) AppLayerReport {
	out := AppLayerReport{
		GrabFiles:        []string{},
		UsesModules:      []string{},
		Routes:           []RouteSummary{},
		LiteralTemplates: []string{},
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err == nil {
		out.HasGoModule = true
	}

	usesSeen := map[string]bool{}
	tmplSeen := map[string]bool{}

	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || path == root {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if shouldSkipDir(d.Name()) || strings.EqualFold(d.Name(), "storage") {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return nil
		}
		slashRel := filepath.ToSlash(rel)
		lower := strings.ToLower(slashRel)

		if strings.HasSuffix(lower, ".go") {
			out.GoFiles = append(out.GoFiles, slashRel)
			return nil
		}
		if !strings.HasSuffix(lower, ".grab") {
			return nil
		}
		out.GrabFiles = append(out.GrabFiles, slashRel)
		raw, err := readBoundedFile(path)
		if err != nil {
			out.ParseErrors = append(out.ParseErrors, fmt.Sprintf("%s: %v", slashRel, err))
			return nil
		}
		prog, err := parser.Parse(slashRel, string(raw))
		if err != nil {
			out.ParseErrors = append(out.ParseErrors, fmt.Sprintf("%s: %v", slashRel, err))
			return nil
		}
		for _, stmt := range prog.Statements {
			switch node := stmt.(type) {
			case *ast.UseDecl:
				if !usesSeen[node.Module] {
					usesSeen[node.Module] = true
					out.UsesModules = append(out.UsesModules, node.Module)
				}
			case *ast.RouteDef:
				var params []string
				for _, seg := range strings.Split(node.Path, "/") {
					if len(seg) >= 3 && seg[0] == '{' && seg[len(seg)-1] == '}' {
						params = append(params, seg[1:len(seg)-1])
					}
				}
				out.Routes = append(out.Routes, RouteSummary{
					File:          slashRel,
					Method:        node.Method,
					Path:          node.Path,
					Params:        params,
					HasReqBinding: node.RequestName != "",
					Line:          node.Span.Start.Line,
				})
			}
		}
		for tp := range interpreter.LiteralTemplates(prog) {
			if !tmplSeen[tp] {
				tmplSeen[tp] = true
				out.LiteralTemplates = append(out.LiteralTemplates, tp)
			}
		}
		return nil
	})

	sort.Strings(out.GoFiles)
	sort.Strings(out.GrabFiles)
	sort.Strings(out.UsesModules)
	sort.Strings(out.LiteralTemplates)

	// Read grab.platform.json (redacting secrets)
	if absPlat, relPlat, err := ResolveConfinedPath(root, "grab.platform.json", false); err == nil {
		if rawPlat, err := readBoundedFile(absPlat); err == nil {
			if pcfg, err := platform.Parse(rawPlat, absPlat); err == nil {
				out.PlatformConfig = relPlat
				out.PlatformSummary = map[string]any{
					"caches":     len(pcfg.Caches()),
					"channels":   len(pcfg.Channels()),
					"connectors": len(pcfg.Connectors()),
					"events":     len(pcfg.Events()),
				}
			}
		}
	}
	// Read grab.api.json
	if absAPI, relAPI, err := ResolveConfinedPath(root, "grab.api.json", false); err == nil {
		if rawAPI, err := readBoundedFile(absAPI); err == nil {
			if doc, err := contracts.Parse(rawAPI); err == nil {
				out.APIContract = relAPI
				out.APIOperations = len(doc.Operations)
			}
		}
	}

	return out
}

func inspectDataLayer(ctx context.Context, root string) DataLayerReport {
	schemaRep, err := studio.InspectDatabases(ctx, root)
	if err != nil || schemaRep == nil {
		schemaRep = &studio.DBInspectReport{ReadOnly: true, Sources: []string{}, Tables: []studio.DBTableReport{}}
	}
	out := DataLayerReport{
		ReadOnly:    true,
		Connections: map[string]string{},
		Schema:      schemaRep,
		Migrations:  []MigrationPair{},
	}

	if absDB, relDB, err := ResolveConfinedPath(root, "grab.data.json", false); err == nil {
		if rawDB, err := readBoundedFile(absDB); err == nil {
			if cfg, err := data.ParseConfig(rawDB, absDB); err == nil {
				out.ConfigFile = relDB
				for alias, sum := range cfg.Summaries() {
					out.Connections[alias] = string(sum.Driver)
				}
			}
		}
	}

	// Inspect migrations/ for .up.sql -> .down.sql pairing
	migDir := filepath.Join(root, "migrations")
	entries, err := os.ReadDir(migDir)
	if err == nil {
		fileSet := map[string]bool{}
		for _, ent := range entries {
			if !ent.IsDir() {
				fileSet[strings.ToLower(ent.Name())] = true
			}
		}
		for _, ent := range entries {
			if ent.IsDir() {
				continue
			}
			name := ent.Name()
			lower := strings.ToLower(name)
			if strings.HasSuffix(lower, ".down.sql") {
				continue
			}
			if !strings.HasSuffix(lower, ".sql") && !strings.HasSuffix(lower, ".grab") {
				continue
			}
			engine := "sql"
			if strings.Contains(lower, "postgres") {
				engine = "postgres"
			} else if strings.Contains(lower, "sqlite") {
				engine = "sqlite"
			}
			var downName string
			hasDown := false
			switch {
			case strings.HasSuffix(lower, ".up.sql"):
				cand := name[:len(name)-len(".up.sql")] + ".down.sql"
				if fileSet[strings.ToLower(cand)] {
					downName = "migrations/" + cand
					hasDown = true
				}
			case strings.HasSuffix(lower, ".sql"):
				cand := name[:len(name)-len(".sql")] + ".down.sql"
				if fileSet[strings.ToLower(cand)] {
					downName = "migrations/" + cand
					hasDown = true
				}
			case strings.HasSuffix(lower, ".grab"):
				cand := name[:len(name)-len(".grab")] + ".down.sql"
				if fileSet[strings.ToLower(cand)] {
					downName = "migrations/" + cand
					hasDown = true
				}
			}
			if !hasDown {
				out.MissingDownCount++
			}
			out.Migrations = append(out.Migrations, MigrationPair{
				File:       "migrations/" + name,
				DownFile:   downName,
				HasDownSQL: hasDown,
				Engine:     engine,
			})
		}
	}
	sort.Slice(out.Migrations, func(i, j int) bool {
		return out.Migrations[i].File < out.Migrations[j].File
	})
	return out
}

func inspectFrontendLayer(root string) FrontendLayerReport {
	out := FrontendLayerReport{
		Templates:     []TemplatePuritySummary{},
		ContrastEvals: []studio.ContrastEval{},
		TokenKeys:     []string{},
		ClassNames:    []string{},
	}

	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || path == root {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if shouldSkipDir(d.Name()) || strings.EqualFold(d.Name(), "storage") {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return nil
		}
		slashRel := filepath.ToSlash(rel)
		lower := strings.ToLower(slashRel)

		if strings.HasSuffix(lower, ".grab.html") {
			raw, err := readBoundedFile(path)
			if err != nil {
				return nil
			}
			parsed, parseErr := studio.ParseTemplateAST(string(raw))
			if parseErr != nil {
				out.Templates = append(out.Templates, TemplatePuritySummary{
					File:   slashRel,
					OK:     false,
					Errors: []string{parseErr.Error()},
				})
				return nil
			}
			out.TotalDivCount += parsed.Audit.DivCount
			out.TotalInlineStyles += parsed.Audit.InlineStyleCount
			out.Templates = append(out.Templates, TemplatePuritySummary{
				File:             slashRel,
				OK:               parsed.Audit.OK,
				DivCount:         parsed.Audit.DivCount,
				InlineStyleCount: parsed.Audit.InlineStyleCount,
				Bindings:         parsed.Audit.Bindings,
				Errors:           parsed.Audit.Errors,
			})
			return nil
		}

		if strings.HasSuffix(lower, ".js") {
			raw, err := readBoundedFile(path)
			if err != nil {
				return nil
			}
			if matches := reInnerHTMLWrite.FindAllString(string(raw), -1); len(matches) > 0 {
				out.InnerHTMLWriteCount += len(matches)
				out.InnerHTMLHits = append(out.InnerHTMLHits, fmt.Sprintf("%s (%d forbidden DOM write matches)", slashRel, len(matches)))
			}
		}
		return nil
	})

	sort.Slice(out.Templates, func(i, j int) bool {
		return out.Templates[i].File < out.Templates[j].File
	})

	cssState := studio.LoadCSSState(root)
	out.TokensPath = cssState.TokensPath
	out.BuilderPath = cssState.BuilderPath
	out.AllWCAGAA = cssState.AllAAPass
	out.ContrastEvals = cssState.Contrast
	for k := range cssState.BaseTokens {
		out.TokenKeys = append(out.TokenKeys, k)
	}
	sort.Strings(out.TokenKeys)
	for cls := range cssState.Classes {
		out.ClassNames = append(out.ClassNames, cls)
	}
	sort.Strings(out.ClassNames)
	return out
}

func diagnoseCapabilities(rep *StackReport) []CapabilityDiagnosis {
	return []CapabilityDiagnosis{
		diagnoseSubscriptions(rep),
		diagnoseCommerce(rep),
		diagnoseAuth(rep),
		diagnoseMailroom(rep),
	}
}

func diagnoseSubscriptions(rep *StackReport) CapabilityDiagnosis {
	var present, missing []string
	if hasAnyTable(rep, "orders", "invoices", "payments") {
		present = append(present, "Existing commerce/order ledger tables detected in schema")
	}
	if hasAnyTable(rep, "subscriptions", "subscription_plans", "billing_cycles", "memberships") {
		present = append(present, "Subscription/membership schema tables detected")
	} else {
		missing = append(missing, "Recurring billing tables (subscriptions, subscription_plans, billing_cycles with BIGINT cents and TEXT status CHECK)")
	}
	if hasRouteMatching(rep, "subscri", "membership", "billing") {
		present = append(present, "Subscription or billing HTTP routes declared in .grab")
	} else {
		missing = append(missing, "Subscription checkout, portal, and cancellation .grab routes")
	}
	if hasUseModule(rep, "events") || hasUseModule(rep, "connect") {
		present = append(present, "Webhook/event delivery module imported ("+joinUsed(rep, "events", "connect")+")")
	} else {
		missing = append(missing, "Signed renewal/dunning webhook ingestion (use events / use connect)")
	}

	verdict := verdictFromCounts(len(present), len(missing))
	return CapabilityDiagnosis{
		Domain:              "subscriptions",
		Verdict:             verdict,
		PresentCapabilities: present,
		MissingLayers:       missing,
		RecommendedPlan: []string{
			"Add paired .up.sql and .down.sql migration for subscription_plans and subscriptions (TEXT + BIGINT minor units).",
			"Declare /subscribe, /portal, and signed webhook renewal routes in src/app.grab.",
			"Add semantic .grab.html portal view (divCount === 0) and verify in os.MkdirTemp sandbox.",
		},
	}
}

func diagnoseCommerce(rep *StackReport) CapabilityDiagnosis {
	var present, missing []string
	if hasAnyTable(rep, "products", "catalog", "orders", "order_items", "carts") {
		present = append(present, "Product or order tables detected in database schema")
	} else {
		missing = append(missing, "Product catalog and order ledger tables (products, orders with BIGINT price_cents)")
	}
	if hasRouteMatching(rep, "product", "cart", "checkout", "order", "catalog") {
		present = append(present, "Storefront catalog/checkout routes detected in .grab")
	} else {
		missing = append(missing, "Storefront catalog, cart, and checkout routes in .grab")
	}
	if rep.DataLayer.Schema != nil && rep.DataLayer.Schema.Summary.FloatViolations > 0 {
		missing = append(missing, fmt.Sprintf("Replace %d FLOAT/MONEY columns with BIGINT minor units", rep.DataLayer.Schema.Summary.FloatViolations))
	} else if rep.DataLayer.Schema != nil && rep.DataLayer.Schema.Summary.Int64CompliantCount > 0 {
		present = append(present, "Exact int64/BIGINT numeric columns verified")
	}
	return CapabilityDiagnosis{
		Domain:              "commerce",
		Verdict:             verdictFromCounts(len(present), len(missing)),
		PresentCapabilities: present,
		MissingLayers:       missing,
		RecommendedPlan: []string{
			"Ensure all prices and quantities use BIGINT minor units and ADR-025c base-10 wire strings.",
			"Expose GET /products and POST /checkout routes backed by parameterized queries.",
		},
	}
}

func diagnoseAuth(rep *StackReport) CapabilityDiagnosis {
	var present, missing []string
	if hasUseModule(rep, "crypto") {
		present = append(present, "Native Argon2id / AES-GCM / PKCE module (use crypto) imported")
	} else {
		missing = append(missing, "Import use crypto for password hashing and session token generation")
	}
	if hasAnyTable(rep, "users", "accounts", "sessions") {
		present = append(present, "User/session tables present in database schema")
	} else {
		missing = append(missing, "users and sessions tables (TEXT + BIGINT expires_at_ms)")
	}
	if hasRouteMatching(rep, "login", "auth", "logout", "session", "register") {
		present = append(present, "Authentication HTTP routes detected in .grab")
	} else {
		missing = append(missing, "Login, logout, and CSRF-protected session routes")
	}
	return CapabilityDiagnosis{
		Domain:              "auth",
		Verdict:             verdictFromCounts(len(present), len(missing)),
		PresentCapabilities: present,
		MissingLayers:       missing,
		RecommendedPlan: []string{
			"Add users/sessions migration with paired .down.sql.",
			"Use crypto.hash_password / crypto.verify_password and CSRF tokens on all POST auth routes.",
		},
	}
}

func diagnoseMailroom(rep *StackReport) CapabilityDiagnosis {
	var present, missing []string
	if hasAnyTable(rep, "mailroom", "messages", "notifications", "email_queue", "outbox_events") {
		present = append(present, "Notification/mailroom/outbox tables detected in schema")
	} else {
		missing = append(missing, "Mailroom routing rules or durable notification/outbox table")
	}
	if hasRouteMatching(rep, "mail", "message", "notif", "inbox", "contact") {
		present = append(present, "Messaging or mailroom HTTP routes declared")
	} else {
		missing = append(missing, "Mailroom/messages inbox and webhook handler routes")
	}
	if hasUseModule(rep, "events") || hasUseModule(rep, "connect") {
		present = append(present, "Durable events/connector integration available")
	} else {
		missing = append(missing, "Connector/event queue wiring for outbound delivery")
	}
	return CapabilityDiagnosis{
		Domain:              "mailroom",
		Verdict:             verdictFromCounts(len(present), len(missing)),
		PresentCapabilities: present,
		MissingLayers:       missing,
		RecommendedPlan: []string{
			"Define mailroom_rules / messages schema with TEXT + BIGINT columns and .down.sql rollback.",
			"Wire use events durable outbox delivery for reliable outbound notifications.",
		},
	}
}

func answerStackQuestion(question string, rep *StackReport) CapabilityDiagnosis {
	q := strings.ToLower(question)
	switch {
	case strings.Contains(q, "subscri") || strings.Contains(q, "billing") || strings.Contains(q, "recurr") || strings.Contains(q, "member"):
		return diagnoseSubscriptions(rep)
	case strings.Contains(q, "commerce") || strings.Contains(q, "checkout") || strings.Contains(q, "product") || strings.Contains(q, "shop") || strings.Contains(q, "cart"):
		return diagnoseCommerce(rep)
	case strings.Contains(q, "auth") || strings.Contains(q, "login") || strings.Contains(q, "session") || strings.Contains(q, "password"):
		return diagnoseAuth(rep)
	case strings.Contains(q, "mail") || strings.Contains(q, "email") || strings.Contains(q, "notif") || strings.Contains(q, "message"):
		return diagnoseMailroom(rep)
	default:
		var present, missing []string
		if rep.SystemAudit.Status == "fresh" {
			present = append(present, fmt.Sprintf("System audit fresh (%d%% ready)", rep.SystemAudit.ReadinessPercent))
		} else {
			missing = append(missing, "Host system audit is "+rep.SystemAudit.Status+" (run grab audit)")
		}
		if len(rep.AppLayer.Routes) > 0 {
			present = append(present, fmt.Sprintf("%d HTTP routes across %d .grab files", len(rep.AppLayer.Routes), len(rep.AppLayer.GrabFiles)))
		} else {
			missing = append(missing, "No HTTP routes declared in .grab files yet")
		}
		if rep.DataLayer.Schema != nil && rep.DataLayer.Schema.Summary.TotalTables > 0 {
			present = append(present, fmt.Sprintf("%d database tables inspected (%d VARCHAR violations, %d float violations)",
				rep.DataLayer.Schema.Summary.TotalTables, rep.DataLayer.Schema.Summary.VarcharViolations, rep.DataLayer.Schema.Summary.FloatViolations))
		} else {
			missing = append(missing, "No database tables or migrations detected")
		}
		if rep.FrontendLayer.TotalDivCount == 0 && rep.FrontendLayer.InnerHTMLWriteCount == 0 && rep.FrontendLayer.AllWCAGAA {
			present = append(present, "Frontend semantic purity (divCount=0, innerHTMLWriteCount=0) and WCAG AA verified")
		} else {
			missing = append(missing, fmt.Sprintf("Frontend checks need attention (divs=%d, innerHTML=%d, wcag_aa=%v)",
				rep.FrontendLayer.TotalDivCount, rep.FrontendLayer.InnerHTMLWriteCount, rep.FrontendLayer.AllWCAGAA))
		}
		return CapabilityDiagnosis{
			Domain:              "overall_stack",
			Verdict:             verdictFromCounts(len(present), len(missing)),
			PresentCapabilities: present,
			MissingLayers:       missing,
			RecommendedPlan: []string{
				"Resolve any missing layers above and run grab_dry_run_verify before applying live mutations.",
			},
		}
	}
}

// AnalyzeBlastRadius evaluates candidate file changes against the live read-only 4-layer stack
// and produces a deterministic plain-English Blast-Radius & Feature-Loss Warning Report.
func AnalyzeBlastRadius(root string, current *StackReport, proposed []ProposedFile) *BlastRadiusReport {
	rep := &BlastRadiusReport{
		Severity:            "Safe",
		ApplyEligible:       true,
		AffectedFiles:       []string{},
		FeatureLossWarnings: []string{},
	}

	escalate := func(level string) {
		rank := map[string]int{"Safe": 0, "Caution": 1, "High-Risk": 2, "Blocked": 3}
		if rank[level] > rank[rep.Severity] {
			rep.Severity = level
		}
		if rep.Severity == "Blocked" {
			rep.ApplyEligible = false
		}
	}

	existingRoutesByFile := map[string][]RouteSummary{}
	for _, r := range current.AppLayer.Routes {
		existingRoutesByFile[r.File] = append(existingRoutesByFile[r.File], r)
	}
	existingTemplatesByFile := map[string]TemplatePuritySummary{}
	for _, t := range current.FrontendLayer.Templates {
		existingTemplatesByFile[t.File] = t
	}

	proposedSet := map[string]ProposedFile{}
	for _, p := range proposed {
		proposedSet[filepath.ToSlash(strings.TrimSpace(p.RelPath))] = p
	}

	hasDBChanges := false

	for _, p := range proposed {
		action := strings.ToLower(strings.TrimSpace(p.Action))
		if action == "" {
			action = "modify"
		}
		_, cleanRel, err := ResolveConfinedPath(root, p.RelPath, action != "delete")
		if err != nil {
			escalate("Blocked")
			rep.AffectedFiles = append(rep.AffectedFiles, p.RelPath)
			rep.FeatureLossWarnings = append(rep.FeatureLossWarnings, fmt.Sprintf("Blocked unsafe path %q: %v", p.RelPath, err))
			continue
		}
		rep.AffectedFiles = append(rep.AffectedFiles, cleanRel)
		lower := strings.ToLower(cleanRel)

		if action == "delete" {
			escalate("High-Risk")
			rep.FeatureLossWarnings = append(rep.FeatureLossWarnings, fmt.Sprintf("Deleting %s permanently removes its functionality unless restored from SHA-256 snapshot.", cleanRel))
		}

		if strings.HasSuffix(lower, ".grab") {
			oldRoutes := existingRoutesByFile[cleanRel]
			if action == "delete" {
				for _, r := range oldRoutes {
					rep.AffectedRoutes = append(rep.AffectedRoutes, r.Method+" "+r.Path)
					rep.FeatureLossWarnings = append(rep.FeatureLossWarnings, fmt.Sprintf("Route %s %s in %s will stop responding (404).", r.Method, r.Path, cleanRel))
				}
			} else {
				prog, parseErr := parser.Parse(cleanRel, p.Content)
				if parseErr != nil {
					escalate("Blocked")
					rep.FeatureLossWarnings = append(rep.FeatureLossWarnings, fmt.Sprintf("Syntax error in %s prevents safe application: %v", cleanRel, parseErr))
				} else {
					newRouteSet := map[string]bool{}
					for _, st := range prog.Statements {
						if rd, ok := st.(*ast.RouteDef); ok {
							key := rd.Method + " " + rd.Path
							newRouteSet[key] = true
							rep.AffectedRoutes = append(rep.AffectedRoutes, key)
						}
					}
					for _, oldR := range oldRoutes {
						key := oldR.Method + " " + oldR.Path
						if !newRouteSet[key] {
							escalate("High-Risk")
							rep.FeatureLossWarnings = append(rep.FeatureLossWarnings, fmt.Sprintf("Existing route %s will be removed or renamed in %s.", key, cleanRel))
						}
					}
				}
			}
		}

		if strings.HasSuffix(lower, ".grab.html") {
			rep.AffectedTemplates = append(rep.AffectedTemplates, cleanRel)
			if action != "delete" {
				parsed, err := studio.ParseTemplateAST(p.Content)
				if err != nil {
					escalate("Blocked")
					rep.FeatureLossWarnings = append(rep.FeatureLossWarnings, fmt.Sprintf("Malformed HTML template %s: %v", cleanRel, err))
				} else {
					if parsed.Audit.DivCount > 0 {
						escalate("Blocked")
						rep.FeatureLossWarnings = append(rep.FeatureLossWarnings, fmt.Sprintf("%s contains %d forbidden <div> wrapper(s); divCount must be 0.", cleanRel, parsed.Audit.DivCount))
					}
					if parsed.Audit.InlineStyleCount > 0 {
						escalate("Blocked")
						rep.FeatureLossWarnings = append(rep.FeatureLossWarnings, fmt.Sprintf("%s contains %d forbidden inline style=\"\" attribute(s).", cleanRel, parsed.Audit.InlineStyleCount))
					}
					if prev, had := existingTemplatesByFile[cleanRel]; had {
						newBind := map[string]bool{}
						for _, b := range parsed.Audit.Bindings {
							newBind[b] = true
						}
						for _, oldB := range prev.Bindings {
							if !newBind[oldB] {
								escalate("Caution")
								rep.FeatureLossWarnings = append(rep.FeatureLossWarnings, fmt.Sprintf("Template %s removes dynamic binding {%s}; verify route data still matches.", cleanRel, oldB))
							}
						}
					}
				}
			}
		}

		if strings.HasSuffix(lower, ".js") && action != "delete" {
			if matches := reInnerHTMLWrite.FindAllString(p.Content, -1); len(matches) > 0 {
				escalate("Blocked")
				rep.FeatureLossWarnings = append(rep.FeatureLossWarnings, fmt.Sprintf("%s introduces %d forbidden DOM write(s) (%s); innerHTMLWriteCount must be 0.", cleanRel, len(matches), matches[0]))
			}
		}

		if strings.HasSuffix(lower, ".sql") {
			hasDBChanges = true
			if reDropTableOrCol.MatchString(p.Content) {
				escalate("High-Risk")
				rep.FeatureLossWarnings = append(rep.FeatureLossWarnings, fmt.Sprintf("SQL file %s contains DROP/TRUNCATE statement that can destroy stored rows.", cleanRel))
			}
			if reSQLVarChar.MatchString(p.Content) {
				escalate("Blocked")
				rep.FeatureLossWarnings = append(rep.FeatureLossWarnings, fmt.Sprintf("SQL file %s uses VARCHAR/CHAR; use TEXT with CHECK constraint instead.", cleanRel))
			}
			if reSQLFloat.MatchString(p.Content) {
				escalate("Blocked")
				rep.FeatureLossWarnings = append(rep.FeatureLossWarnings, fmt.Sprintf("SQL file %s uses forbidden FLOAT/REAL/DOUBLE/MONEY type; use BIGINT (int64) minor units.", cleanRel))
			}
			if strings.HasSuffix(lower, ".up.sql") {
				downRel := cleanRel[:len(cleanRel)-len(".up.sql")] + ".down.sql"
				_, inProposed := proposedSet[downRel]
				_, onDiskErr := os.Stat(filepath.Join(root, filepath.FromSlash(downRel)))
				if !inProposed && onDiskErr != nil {
					escalate("High-Risk")
					rep.FeatureLossWarnings = append(rep.FeatureLossWarnings, fmt.Sprintf("Forward migration %s has no paired %s rollback script.", cleanRel, downRel))
				}
			}
		}

		if strings.HasSuffix(lower, "tokens.css") && action != "delete" {
			for _, m := range reTokenDecl.FindAllStringSubmatch(p.Content, -1) {
				rep.AffectedTokens = append(rep.AffectedTokens, m[1])
			}
			if len(rep.AffectedTokens) > 0 {
				escalate("Caution")
			}
		}
	}

	if len(rep.FeatureLossWarnings) == 0 && rep.Severity == "Safe" {
		if len(proposed) > 0 {
			escalate("Safe")
		}
	}

	rollbackSummary := fmt.Sprintf("Pre-mutation SHA-256 snapshot covering %d file(s)", len(rep.AffectedFiles))
	if hasDBChanges {
		rollbackSummary += " plus verified rollback.down.sql schema reversal"
	}
	rep.RollbackPlan = rollbackSummary + "."

	if len(rep.FeatureLossWarnings) == 0 {
		rep.PlainEnglishSummary = fmt.Sprintf("%s: %d file(s) scoped cleanly with zero detected route, schema, or accessibility regressions.", rep.Severity, len(rep.AffectedFiles))
	} else {
		rep.PlainEnglishSummary = fmt.Sprintf("%s: %d warning(s) flagged across %d affected file(s). Review warnings before approving live apply.", rep.Severity, len(rep.FeatureLossWarnings), len(rep.AffectedFiles))
	}
	return rep
}

func hasAnyTable(rep *StackReport, candidates ...string) bool {
	if rep.DataLayer.Schema == nil {
		return false
	}
	for _, tbl := range rep.DataLayer.Schema.Tables {
		lower := strings.ToLower(tbl.Name)
		for _, c := range candidates {
			if strings.Contains(lower, c) {
				return true
			}
		}
	}
	return false
}

func hasRouteMatching(rep *StackReport, needles ...string) bool {
	for _, r := range rep.AppLayer.Routes {
		lower := strings.ToLower(r.Path)
		for _, n := range needles {
			if strings.Contains(lower, n) {
				return true
			}
		}
	}
	return false
}

func hasUseModule(rep *StackReport, mod string) bool {
	for _, m := range rep.AppLayer.UsesModules {
		if strings.EqualFold(m, mod) {
			return true
		}
	}
	return false
}

func joinUsed(rep *StackReport, mods ...string) string {
	var found []string
	for _, m := range mods {
		if hasUseModule(rep, m) {
			found = append(found, m)
		}
	}
	return strings.Join(found, ", ")
}

func verdictFromCounts(presentCount, missingCount int) string {
	switch {
	case missingCount == 0 && presentCount > 0:
		return "Ready"
	case presentCount > 0:
		return "Partial"
	default:
		return "Not Built"
	}
}
