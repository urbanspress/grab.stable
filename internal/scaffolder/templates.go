package scaffolder

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"html"
	"sort"
	"strings"
	"unicode"

	"grab/internal/manifest"
	"grab/internal/sitedna"
)

type scaffoldContext struct {
	ProjectName            string
	ProjectSlug            string
	Profile                string
	EdgeProxy              string
	WebServer              string
	DatabaseEngine         string
	DatabaseName           string
	DatabaseUser           string
	DatabasePassword       string
	SchemaTemplate         string
	SeedStarterData        bool
	PaymentsIntegration    string
	FulfillmentIntegration string
	EmailIntegration       string
	EnableGrabLab          bool
	EnableGrexBuilder      bool
	EnableGrexAI           bool
	EnableDataGrab         bool
	EnableVPSPanel         bool
	WithVibeReports        bool
	StylePackID            string
	StylePackLabel         string
	PrimaryColor           string
	SurfaceColor           string
	InkColor               string
	AccentColor            string
	MutedColor             string
	FontHeading            string
	FontBody               string
	ProductCount           int
	Products               []sitedna.Product
	SiteURL                string
	BundleName             string
	FromSiteDNA            bool
}

func buildScaffoldContext(opts InitOptions, dna *sitedna.Bundle) scaffoldContext {
	name := strings.TrimSpace(opts.ProjectName)
	if name == "" && dna != nil && strings.TrimSpace(dna.SiteName) != "" {
		name = strings.TrimSpace(dna.SiteName)
	}
	if name == "" {
		name = "grab-project"
	}
	slug := sanitizeSlug(name)
	sqlSlug := strings.ReplaceAll(slug, "-", "_")
	dbEngine := strings.ToLower(strings.TrimSpace(opts.DatabaseEngine))
	if dbEngine == "" {
		dbEngine = "sqlite"
	}
	dbName := strings.TrimSpace(opts.DatabaseName)
	if dbName == "" {
		dbName = sqlSlug
	}
	dbUser := strings.TrimSpace(opts.DatabaseUser)
	if dbUser == "" {
		dbUser = sqlSlug + "_user"
	}
	webServer := strings.TrimSpace(opts.WebServer)
	if webServer == "" {
		switch opts.EdgeProxy {
		case "nginx":
			webServer = "grisp-nginx"
		default:
			webServer = "caddy-go"
		}
	}

	ctx := scaffoldContext{
		ProjectName:            name,
		ProjectSlug:            slug,
		Profile:                opts.Profile,
		EdgeProxy:              opts.EdgeProxy,
		WebServer:              webServer,
		DatabaseEngine:         dbEngine,
		DatabaseName:           dbName,
		DatabaseUser:           dbUser,
		DatabasePassword:       opts.DatabasePassword,
		SchemaTemplate:         opts.SchemaTemplate,
		SeedStarterData:        opts.SeedStarterData,
		PaymentsIntegration:    defaultNone(opts.PaymentsIntegration),
		FulfillmentIntegration: defaultNone(opts.FulfillmentIntegration),
		EmailIntegration:       defaultNone(opts.EmailIntegration),
		EnableGrabLab:          opts.EnableGrabLab || opts.Profile == "cms-stack" || opts.Profile == "ai-stack",
		EnableGrexBuilder:      opts.EnableGrexBuilder || opts.Profile == "cms-stack" || opts.Profile == "ai-stack",
		EnableGrexAI:           opts.EnableGrexAI || opts.Profile == "ai-stack",
		EnableDataGrab:         opts.EnableDataGrab,
		EnableVPSPanel:         opts.EnableVPSPanel,
		WithVibeReports:        opts.WithVibeReports,
		StylePackID:            "clean-editorial",
		StylePackLabel:         "Clean Editorial",
		PrimaryColor:           "#047857",
		SurfaceColor:           "#F8FAFC",
		InkColor:               "#0F172A",
		AccentColor:            "#10B981",
		MutedColor:             "#475569",
		FontHeading:            "system-ui, -apple-system, sans-serif",
		FontBody:               "system-ui, -apple-system, sans-serif",
		ProductCount:           0,
		SiteURL:                "http://127.0.0.1:8080",
	}

	if dna == nil {
		return ctx
	}

	ctx.FromSiteDNA = true
	ctx.BundleName = dna.BundleName
	if strings.TrimSpace(dna.ActiveStylePackID) != "" {
		ctx.StylePackID = strings.TrimSpace(dna.ActiveStylePackID)
	}
	if strings.TrimSpace(dna.ActiveStylePackLabel) != "" {
		ctx.StylePackLabel = strings.TrimSpace(dna.ActiveStylePackLabel)
	}
	if strings.TrimSpace(dna.SiteURL) != "" {
		ctx.SiteURL = strings.TrimSpace(dna.SiteURL)
	}
	ctx.PrimaryColor = firstSafeCSS(dna.Tokens, []string{"primary", "brand", "color-primary", "accent"}, ctx.PrimaryColor, false)
	ctx.SurfaceColor = firstSafeCSS(dna.Tokens, []string{"surface", "background", "bg", "color-surface"}, ctx.SurfaceColor, false)
	ctx.InkColor = firstSafeCSS(dna.Tokens, []string{"ink", "text", "foreground", "color-ink"}, ctx.InkColor, false)
	ctx.AccentColor = firstSafeCSS(dna.Tokens, []string{"accent", "highlight", "secondary", "color-accent"}, ctx.AccentColor, false)
	ctx.MutedColor = firstSafeCSS(dna.Tokens, []string{"muted", "subtext", "color-muted"}, ctx.MutedColor, false)
	ctx.FontHeading = firstSafeCSS(dna.Tokens, []string{"font_heading", "font-heading", "heading-font"}, ctx.FontHeading, true)
	ctx.FontBody = firstSafeCSS(dna.Tokens, []string{"font_body", "font-body", "body-font"}, ctx.FontBody, true)
	ctx.Products = append([]sitedna.Product(nil), dna.Products...)
	ctx.ProductCount = len(ctx.Products)
	return ctx
}

func firstSafeCSS(tokens map[string]string, keys []string, fallback string, isFont bool) string {
	for _, k := range keys {
		for tk, tv := range tokens {
			if strings.EqualFold(strings.TrimSpace(tk), k) {
				if sanitized := sanitizeCSSValue(tv, isFont); sanitized != "" {
					return sanitized
				}
			}
		}
	}
	return fallback
}

func sanitizeCSSValue(raw string, isFont bool) string {
	val := strings.TrimSpace(raw)
	if val == "" || len(val) > 120 {
		return ""
	}
	lower := strings.ToLower(val)
	for _, bad := range []string{";", "{", "}", "<", ">", "`", "\"", "'", "url(", "expression(", "javascript:", "data:", "vbscript:"} {
		if strings.Contains(lower, bad) && !(isFont && (bad == "'" || bad == "\"")) {
			return ""
		}
	}
	for _, r := range val {
		if r < 0x20 || r == 0x7f {
			return ""
		}
	}
	return val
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
	slug := strings.Trim(b.String(), "-")
	if slug == "" {
		return "grab-project"
	}
	return slug
}

func escapeGrabString(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r == '\\' || r == '"' {
			b.WriteByte('\\')
			b.WriteRune(r)
		} else if unicode.IsControl(r) {
			b.WriteByte(' ')
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func renderManifest(ctx scaffoldContext) ([]byte, error) {
	siteDNAPath := ""
	if ctx.FromSiteDNA {
		siteDNAPath = "storage/site-dna.json"
	}
	m := manifest.Manifest{
		SchemaVersion: manifest.SchemaVersionV100,
		ProjectName:   ctx.ProjectName,
		Profile:       ctx.Profile,
		TargetRuntime: map[string]string{
			"grab":         ">=1.1.0 <2.0.0",
			"grex-js":      "^1.0.0",
			"grablab-cms":  "^1.0.1",
			"grex-builder": "^1.0.0",
			"groxy-ai":     "^1.0.0",
			"step-5":       ">=0.1.0 <2.0.0",
		},
		SiteDNAPath: siteDNAPath,
		DeploySecurity: manifest.DeploySecurity{
			ReadOnlyRoot:      true,
			NonRootUID:        "10001:10001",
			LoopbackOnlyPorts: true,
			EdgeProxy:         ctx.EdgeProxy,
		},
	}
	return manifest.CanonicalJSON(m)
}

func renderPlatformConfig(ctx scaffoldContext) ([]byte, error) {
	cfg := map[string]any{
		"version": 1,
		"caches": map[string]any{
			"app_cache": map[string]any{
				"driver":    "memory",
				"namespace": ctx.ProjectSlug,
				"max_keys":  5000,
				"max_bytes": 16777216,
			},
		},
	}
	return manifest.CanonicalJSON(cfg)
}

func defaultNone(v string) string {
	trimmed := strings.TrimSpace(v)
	if trimmed == "" {
		return "none"
	}
	return trimmed
}

func renderDataConfig(ctx scaffoldContext) ([]byte, error) {
	var mainConn map[string]any
	switch ctx.DatabaseEngine {
	case "postgres":
		mainConn = map[string]any{
			"driver":       "postgres",
			"host":         "127.0.0.1",
			"port":         5432,
			"database":     ctx.DatabaseName,
			"user":         ctx.DatabaseUser,
			"password_env": "GRAB_DB_PASSWORD",
			"tls":          "disabled",
		}
	case "mysql":
		mainConn = map[string]any{
			"driver":       "mariadb",
			"host":         "127.0.0.1",
			"port":         3306,
			"database":     ctx.DatabaseName,
			"user":         ctx.DatabaseUser,
			"password_env": "GRAB_DB_PASSWORD",
			"tls":          "disabled",
		}
	default:
		mainConn = map[string]any{
			"driver": "sqlite",
			"path":   fmt.Sprintf("storage/%s.db", ctx.ProjectSlug),
		}
	}
	cfg := map[string]any{
		"connections": map[string]any{
			"main": mainConn,
		},
	}
	return manifest.CanonicalJSON(cfg)
}

func renderThemeConfig(ctx scaffoldContext) ([]byte, error) {
	cfg := map[string]any{
		"schema_version":     "1.0.0",
		"mode":               "visual",
		"style_pack_id":      ctx.StylePackID,
		"style_pack_label":   ctx.StylePackLabel,
		"builder_contract":   "GREX-BUILDER-SPEC-100",
		"zero_wrapper_divs":  true,
		"tokens": map[string]string{
			"primary":      ctx.PrimaryColor,
			"surface":      ctx.SurfaceColor,
			"ink":          ctx.InkColor,
			"accent":       ctx.AccentColor,
			"muted":        ctx.MutedColor,
			"font_heading": ctx.FontHeading,
			"font_body":    ctx.FontBody,
		},
	}
	return manifest.CanonicalJSON(cfg)
}

func renderGrabEntry(ctx scaffoldContext) []byte {
	var b strings.Builder
	b.WriteString("# What this file does: Main GRAB application entrypoint defining HTTP routes, templates, and database bindings.\n")
	b.WriteString("# What happens if deleted: The Grisp server (`grab serve`) will have no routes or entrypoint and cannot start.\n\n")
	b.WriteString("use cache\n")
	b.WriteString("use data\n")
	b.WriteString("use server\n\n")
	b.WriteString("set app_cache to cache.open using \"app_cache\"\n")
	b.WriteString("set db to data.open using \"main\"\n\n")
	b.WriteString("route \"GET\" \"/\" using request\n")
	fmt.Fprintf(&b, "  give back server.html using \"../views/index.grab.html\", record {project_name: %q, profile: %q, style_pack: %q, primary_color: %q, product_count: \"%d\"}\n",
		escapeGrabString(ctx.ProjectName),
		escapeGrabString(ctx.Profile),
		escapeGrabString(ctx.StylePackLabel),
		escapeGrabString(ctx.PrimaryColor),
		ctx.ProductCount,
	)
	b.WriteString("end\n\n")
	b.WriteString("route \"GET\" \"/home\" using request\n")
	fmt.Fprintf(&b, "  give back server.html using \"../views/home.grab.html\", record {project_name: %q, profile: %q, style_pack: %q, primary_color: %q, product_count: \"%d\"}\n",
		escapeGrabString(ctx.ProjectName),
		escapeGrabString(ctx.Profile),
		escapeGrabString(ctx.StylePackLabel),
		escapeGrabString(ctx.PrimaryColor),
		ctx.ProductCount,
	)
	b.WriteString("end\n\n")
	b.WriteString("route \"GET\" \"/health\" using request\n")
	fmt.Fprintf(&b, "  give back server.json using 200, record {status: \"ok\", project: %q, profile: %q, style_pack: %q, decimal_mode: \"ADR-025c\"}\n",
		escapeGrabString(ctx.ProjectName),
		escapeGrabString(ctx.Profile),
		escapeGrabString(ctx.StylePackID),
	)
	b.WriteString("end\n\n")
	b.WriteString("route \"GET\" \"/_ready\" using request\n")
	fmt.Fprintf(&b, "  give back server.json using 200, record {status: \"ready\", project: %q, profile: %q}\n",
		escapeGrabString(ctx.ProjectName),
		escapeGrabString(ctx.Profile),
	)
	b.WriteString("end\n")
	return []byte(b.String())
}

func renderHomeTemplate(ctx scaffoldContext) []byte {
	var productsBlock strings.Builder
	if len(ctx.Products) > 0 {
		productsBlock.WriteString("    <section aria-labelledby=\"catalog-heading\">\n")
		productsBlock.WriteString("      <h2 id=\"catalog-heading\">Verified ADR-025c Catalog</h2>\n")
		productsBlock.WriteString("      <ul>\n")
		for _, p := range ctx.Products {
			title := html.EscapeString(strings.TrimSpace(p.Title))
			if title == "" {
				title = html.EscapeString(strings.TrimSpace(p.SKU))
			}
			price := html.EscapeString(strings.TrimSpace(p.Price))
			currency := html.EscapeString(strings.TrimSpace(p.Currency))
			if currency == "" {
				currency = "USD"
			}
			fmt.Fprintf(&productsBlock, "        <li><strong>%s</strong> — <data value=\"%s\">%s %s</data></li>\n", title, price, currency, price)
		}
		productsBlock.WriteString("      </ul>\n")
		productsBlock.WriteString("    </section>\n")
	}

	return []byte(fmt.Sprintf(`<!-- What this file does: Semantic HTML5 landing template rendered by the Grisp server with Grex JS tokens. -->
<!-- What happens if deleted: Requests to "/" and "/home" will fail template validation (`+"`grab check`"+`) until restored. -->
<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>{project_name} — GRAB Workspace</title>
  <link rel="stylesheet" href="/grex/tokens.css">
  <link rel="stylesheet" href="/assets/site.css">
</head>
<body>
  <main>
    <header>
      <h1>{project_name}</h1>
      <p>Profile: <strong>{profile}</strong> | Style Pack: <strong>{style_pack}</strong></p>
    </header>
    <section aria-labelledby="runtime-heading">
      <h2 id="runtime-heading">Ecosystem Runtime Contract</h2>
      <p>Scaffolded deterministically by grabman with Grex JS v1.0.0, pinned SHA-256 contracts, semantic HTML5 layout (zero wrapper div tags), and ADR-025c base-10 wire precision.</p>
      <ul>
        <li>Primary Accent Token: <code>{primary_color}</code></li>
        <li>Hydrated Catalog Items: <code>{product_count}</code></li>
        <li>Grex Runtime: <code>/grex/grex.js</code> + <code>/grex/tokens.css</code></li>
        <li>Health Endpoint: <a href="/health">/health</a></li>
      </ul>
    </section>
%s    <footer>
      <p>Built on the GRAB Ecosystem (v1.1.0 + Grex JS v1.0.0).</p>
    </footer>
  </main>
</body>
</html>
`,
		productsBlock.String(),
	))
}

func renderStylesheet(ctx scaffoldContext) []byte {
	return []byte(fmt.Sprintf(`/* What this file does: Project-specific theme stylesheet extending Grex JS design tokens. */
/* What happens if deleted: Pages still function with tokens.css defaults, but custom project styling is lost. */

:root {
  --grab-primary: %s;
  --grab-surface: %s;
  --grab-ink: %s;
  --grab-accent: %s;
  --grab-muted: %s;
  --grab-font-heading: %s;
  --grab-font-body: %s;
}

body {
  margin: 0;
  padding: 2rem;
  font-family: var(--grab-font-body);
  color: var(--grab-ink);
  background: var(--grab-surface);
  line-height: 1.6;
}

main {
  max-width: 56rem;
  margin: 0 auto;
}

header {
  border-bottom: 2px solid var(--grab-accent);
  padding-bottom: 1rem;
  margin-bottom: 1.5rem;
}

h1, h2 {
  font-family: var(--grab-font-heading);
  color: var(--grab-primary);
}

article, section {
  background: #ffffff;
  border: 1px solid #e2e8f0;
  border-radius: 0.75rem;
  padding: 1.25rem;
  margin-bottom: 1.25rem;
}

footer {
  color: var(--grab-muted);
  font-size: 0.9rem;
  margin-top: 2rem;
}
`,
		ctx.PrimaryColor,
		ctx.SurfaceColor,
		ctx.InkColor,
		ctx.AccentColor,
		ctx.MutedColor,
		ctx.FontHeading,
		ctx.FontBody,
	))
}

func renderDockerCompose(ctx scaffoldContext) []byte {
	var b strings.Builder
	b.WriteString("# What this file does: Hardened read-only production Docker Compose manifest generated by grabman.\n")
	b.WriteString("# What happens if deleted: Local development still works, but containerized production deployment manifests are removed.\n")
	b.WriteString("services:\n")

	writeHardenedService(&b, "grab-app", "ghcr.io/urbanspress/grab:v1.1.0",
		[]string{"127.0.0.1:8080:8080"},
		[]string{"../:/app:ro", "app-storage:/app/storage", "app-uploads:/app/uploads"},
		[]string{
			fmt.Sprintf("GRAB_PROJECT_NAME=%s", ctx.ProjectSlug),
			"GRAB_PLATFORM_CONFIG=/app/grab.platform.json",
			"GRAB_DB_CONFIG=/app/grab.data.json",
			"GRAB_APP_SECRET=${GRAB_APP_SECRET}",
		},
		[]string{
			"grab", "serve",
			"--addr", "0.0.0.0:8080",
			"--allow-public",
			"--allow-scripts",
			"--static", "/app/public",
			"--allow-read", "/app",
			"--platform-config", "/app/grab.platform.json",
			"--db-config", "/app/grab.data.json",
			"/app/src/app.grab",
		},
	)

	if ctx.Profile == "cms-stack" || ctx.Profile == "ai-stack" {
		writeHardenedService(&b, "grablab-cms", "ghcr.io/urbanspress/grablab-cms:v1.0.1",
			[]string{"127.0.0.1:8081:8081"},
			[]string{"cms-storage:/app/storage"},
			[]string{
				"GRABLAB_MASTER_KEY=${GRABLAB_MASTER_KEY}",
				"GRABLAB_VISUAL_MODE=true",
			},
			nil,
		)
	}

	if ctx.Profile == "ai-stack" {
		writeHardenedService(&b, "groxy-ai", "ghcr.io/urbanspress/groxy-ai:v1.0.0",
			[]string{"127.0.0.1:8090:8090"},
			[]string{"groxy-storage:/app/storage"},
			[]string{
				"GROXY_PROVIDER_API_KEY=${GROXY_PROVIDER_API_KEY}",
				"GROXY_SITE_DNA_EXPORT=readonly",
			},
			nil,
		)
	}

	switch ctx.EdgeProxy {
	case "nginx":
		writeHardenedService(&b, "edge-proxy", "nginx:1.27-alpine",
			[]string{"127.0.0.1:8443:8443"},
			[]string{"nginx-cache:/var/cache/nginx"},
			nil,
			nil,
		)
	case "cloudflare-tunnel":
		writeHardenedService(&b, "edge-proxy", "cloudflare/cloudflared:2025.2.1",
			nil,
			nil,
			[]string{"TUNNEL_TOKEN=${CLOUDFLARE_TUNNEL_TOKEN}"},
			nil,
		)
	default:
		writeHardenedService(&b, "edge-proxy", "caddy:2.8-alpine",
			[]string{"127.0.0.1:8443:8443"},
			[]string{"caddy-data:/data", "caddy-config:/config"},
			nil,
			nil,
		)
	}

	b.WriteString("\nvolumes:\n")
	b.WriteString("  app-storage:\n")
	b.WriteString("  app-uploads:\n")
	if ctx.Profile == "cms-stack" || ctx.Profile == "ai-stack" {
		b.WriteString("  cms-storage:\n")
	}
	if ctx.Profile == "ai-stack" {
		b.WriteString("  groxy-storage:\n")
	}
	switch ctx.EdgeProxy {
	case "nginx":
		b.WriteString("  nginx-cache:\n")
	case "caddy":
		b.WriteString("  caddy-data:\n")
		b.WriteString("  caddy-config:\n")
	}

	return []byte(b.String())
}

func writeHardenedService(b *strings.Builder, name, image string, ports, volumes, env, cmd []string) {
	fmt.Fprintf(b, "  %s:\n", name)
	fmt.Fprintf(b, "    image: %s\n", image)
	b.WriteString("    read_only: true\n")
	b.WriteString("    user: \"10001:10001\"\n")
	b.WriteString("    cap_drop:\n")
	b.WriteString("      - ALL\n")
	b.WriteString("    security_opt:\n")
	b.WriteString("      - no-new-privileges:true\n")
	b.WriteString("    tmpfs:\n")
	b.WriteString("      - /tmp:rw,noexec,nosuid,size=64m\n")
	if len(ports) > 0 {
		b.WriteString("    ports:\n")
		for _, p := range ports {
			fmt.Fprintf(b, "      - %q\n", p)
		}
	}
	if len(volumes) > 0 {
		b.WriteString("    volumes:\n")
		for _, v := range volumes {
			fmt.Fprintf(b, "      - %s\n", v)
		}
	}
	if len(env) > 0 {
		sort.Strings(env)
		b.WriteString("    environment:\n")
		for _, e := range env {
			fmt.Fprintf(b, "      - %s\n", e)
		}
	}
	if len(cmd) > 0 {
		b.WriteString("    command:\n")
		for _, c := range cmd {
			fmt.Fprintf(b, "      - %q\n", c)
		}
	}
	b.WriteString("    restart: unless-stopped\n")
}

func renderEnvExample(ctx scaffoldContext) []byte {
	var b strings.Builder
	b.WriteString("# What this file does: Non-secret environment variable template showing required keys for production.\n")
	b.WriteString("# What happens if deleted: Operators lose the reference checklist of environment variables expected in .env.\n")
	fmt.Fprintf(&b, "GRAB_PROJECT_NAME=%s\n", ctx.ProjectSlug)
	b.WriteString("GRAB_APP_SECRET=<set-via-secret-manager>\n")
	if ctx.DatabaseEngine == "postgres" || ctx.DatabaseEngine == "mysql" {
		b.WriteString("GRAB_DB_PASSWORD=<set-via-secret-manager>\n")
	}
	if ctx.Profile == "cms-stack" || ctx.Profile == "ai-stack" {
		b.WriteString("GRABLAB_MASTER_KEY=<set-via-secret-manager>\n")
	}
	if ctx.Profile == "ai-stack" {
		b.WriteString("GROXY_PROVIDER_API_KEY=<set-via-secret-manager>\n")
	}
	if ctx.PaymentsIntegration != "" && ctx.PaymentsIntegration != "none" {
		fmt.Fprintf(&b, "PAYMENTS_%s_SECRET=<set-via-secret-manager>\n", strings.ToUpper(sanitizeIdentEnv(ctx.PaymentsIntegration)))
	}
	if ctx.FulfillmentIntegration != "" && ctx.FulfillmentIntegration != "none" {
		fmt.Fprintf(&b, "FULFILLMENT_%s_KEY=<set-via-secret-manager>\n", strings.ToUpper(sanitizeIdentEnv(ctx.FulfillmentIntegration)))
	}
	if ctx.EmailIntegration != "" && ctx.EmailIntegration != "none" {
		fmt.Fprintf(&b, "EMAIL_%s_KEY=<set-via-secret-manager>\n", strings.ToUpper(sanitizeIdentEnv(ctx.EmailIntegration)))
	}
	if ctx.EdgeProxy == "cloudflare-tunnel" {
		b.WriteString("CLOUDFLARE_TUNNEL_TOKEN=<set-via-secret-manager>\n")
	}
	return []byte(b.String())
}

func sanitizeIdentEnv(v string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(strings.TrimSpace(v)) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), "_")
	if out == "" {
		return "PROVIDER"
	}
	return out
}

func randomHexSecret(nBytes int) (string, error) {
	buf := make([]byte, nBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func renderDotEnv(ctx scaffoldContext) ([]byte, error) {
	appSecret, err := randomHexSecret(32)
	if err != nil {
		return nil, err
	}
	masterKey, err := randomHexSecret(32)
	if err != nil {
		return nil, err
	}
	var b strings.Builder
	b.WriteString("# What this file does: Stores auto-generated local runtime secrets (0600, gitignored).\n")
	b.WriteString("# What happens if deleted: Local server sessions, DB passwords, and master keys must be reconfigured before startup.\n")
	fmt.Fprintf(&b, "GRAB_PROJECT_NAME=%s\n", ctx.ProjectSlug)
	b.WriteString("GRAB_ADDR=127.0.0.1:8080\n")
	fmt.Fprintf(&b, "GRAB_APP_SECRET=%s\n", appSecret)
	fmt.Fprintf(&b, "GRABLAB_MASTER_KEY=%s\n", masterKey)
	b.WriteString("GRABLAB_UPLOAD_DIR=./uploads\n")
	if ctx.DatabaseEngine == "postgres" || ctx.DatabaseEngine == "mysql" {
		dbPass := strings.TrimSpace(ctx.DatabasePassword)
		if dbPass == "" {
			dbPass, err = randomHexSecret(16)
			if err != nil {
				return nil, err
			}
		}
		fmt.Fprintf(&b, "GRAB_DB_PASSWORD=%s\n", dbPass)
	}
	if ctx.Profile == "ai-stack" {
		b.WriteString("GROXY_PROVIDER_API_KEY=\n")
	}
	if ctx.EdgeProxy == "cloudflare-tunnel" {
		b.WriteString("CLOUDFLARE_TUNNEL_TOKEN=\n")
	}
	return []byte(b.String()), nil
}

func renderGitignore() []byte {
	return []byte(`# What this file does: Prevents local secrets, database files, and build artifacts from being committed to Git.
# What happens if deleted: Sensitive .env credentials or local SQLite databases could be accidentally staged in Git commits.
.env
.env.*
!.env.example
!deploy/.env.example
*.key
*.pem
.ssh/
id_rsa
id_ed25519
storage/*.db
storage/*.db-wal
storage/*.db-shm
dist/
`)
}

func renderProjectGoMod(ctx scaffoldContext) []byte {
	return []byte(fmt.Sprintf(`// What this file does: Declares the Go module name and Go toolchain version for the companion Go server.
// What happens if deleted: Go build and test commands inside this project directory will fail to resolve the module root.
module %s

go 1.26.0
`, ctx.ProjectSlug))
}

func renderGoServerMain(ctx scaffoldContext) []byte {
	return []byte(fmt.Sprintf(`// What this file does: Runs the pure-Go (CGO_ENABLED=0) companion HTTP server and Grisp status bridge on 127.0.0.1.
// What happens if deleted: The standalone Go companion server entrypoint cannot be built, though src/app.grab still runs via 'grab serve'.
package main

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
)

func main() {
	addr := os.Getenv("GO_COMPANION_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8085"
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"status":     "ok",
			"project":    %q,
			"web_server": %q,
			"database":   %q,
		})
	})
	log.Printf("Go companion server for %%s listening on http://%%s", %q, addr)
	if err := http.ListenAndServe(addr, mux); err != nil {
		log.Fatal(err)
	}
}
`, ctx.ProjectName, ctx.WebServer, ctx.DatabaseEngine, ctx.ProjectName))
}

func renderAgentsMD() []byte {
	return []byte(`<!-- What this file does: Instructs coding agents to generate numbered Vibe PDF run summaries after each milestone using the permanent 3-part standard and enforce GitHub metadata and release parity. -->
<!-- What happens if deleted: Automated coding agents will not receive project-level reminders for Vibe PDF summaries or GitHub release parity. -->
# Project run reports

After every prompt run or roadmap phase, pipe a UTF-8 summary into ` + "`grab report pdf`" + ` from the project root (or call ` + "`runreport.GenerateSummary`" + `). Check the resulting numbered PDF in ` + "`specifications/VIBE-RUN-SUMMARY-XXX.pdf`" + `.

## Permanent VIBE-RUN-SUMMARY-XXX.pdf Standard

Every ` + "`VIBE-RUN-SUMMARY-XXX.pdf`" + ` generated across any repository MUST include all three sections below:

1. **## Technical Changes & Verification Gates** — List files added/modified and exact test/build/vet suites passed.
2. **## What This Means for Users & Everyday Examples** — Start with a plain-English headline summarizing the milestone's real-world leap, followed by **` + "`What Changed:`" + `** and **` + "`Real-World User Example:`" + `** subsections in clear, non-technical language.
3. **## Ecosystem Layer Impact & Upgrade Guide** - State how neighboring ecosystem layers (` + "`GrabLab CMS`" + `, ` + "`GrexBuilder`" + `, ` + "`Grex AI`" + `, ` + "`DataGrab`" + `, ` + "`GRAB`" + `) benefit from or interact with the changes, and explicitly tag EVERY layer with one of the three color-coded status badges: ` + "`[COMPATIBLE]`" + ` (Green: zero changes required), ` + "`[SLIGHTLY COMPATIBLE]`" + ` (Amber: backwards-compatible, minor upgrade recommended), or ` + "`[UPGRADE REQUIRED]`" + ` (Red: upgrade required for compatibility).

## GitHub Metadata & Release Parity Rule

1. Whenever a product or repository is renamed, update local code/docs **and** sync the GitHub repository slug (` + "`gh repo rename`" + `), GitHub "About" description (` + "`gh repo edit`" + `), and existing GitHub Release titles (` + "`gh release edit`" + `).
2. Whenever a version release is approved, verify ` + "`SHA256SUMS.txt`" + ` in ` + "`dist/v<version>*`" + ` (ignoring ` + "`dist/verify-*`" + `), push the annotated ` + "`v<version>`" + ` Git tag, and publish the official ` + "`gh release create v<version>`" + ` with all installers, binaries, bundles, and ` + "`SHA256SUMS.txt`" + ` attached.
3. Whenever a new release version is published, update ` + "`docs/badges/release-v<version>.svg`" + ` (and its ` + "`README.md`" + ` reference) and run ` + "`go run ./cmd/grab github audit`" + ` to verify local badge parity and release hygiene.

## Cross-OS Windows + Ubuntu 24.04 WSL Verification Gate

Every implementation run on Windows MUST execute and pass both verification gates before marking work complete:

1. **Native Windows Gate (` + "`CGO_ENABLED=0`" + `):**
   - ` + "`CGO_ENABLED=0 go test -count=1 ./...`" + `
   - ` + "`node --test`" + ` (when JS/frontend tests are present)
   - ` + "`python tests/integration_e2e.py`" + ` (when Python E2E tests are present)
2. **Cross-OS Linux / Ubuntu 24.04 WSL Gate (` + "`CGO_ENABLED=0`" + `):**
   - ` + "`CGO_ENABLED=0 GOOS=linux go build ./...`" + `
   - When ` + "`wsl -d Ubuntu-24.04`" + ` is available, run Linux verification inside WSL (` + "`wsl -d Ubuntu-24.04 -- bash -lc \"cd <wsl-repo-path> && CGO_ENABLED=0 go test -count=1 ./...\"`" + `, plus ` + "`node --test`" + ` / ` + "`python3 tests/integration_e2e.py`" + ` when present). If ` + "`go`" + ` or ` + "`grab`" + ` is missing in WSL Ubuntu-24.04, bootstrap them cleanly before running the Linux gate.
`)
}

func renderProjectReadme(ctx scaffoldContext) []byte {
	return []byte(fmt.Sprintf(`<!-- What this file does: Explains how to configure, check, migrate, and run this generated GRAB + Go + Grisp project. -->
<!-- What happens if deleted: The app still compiles and runs normally, but developer onboarding instructions are removed. -->
# %s

Generated by **GRAB Pre-Flight Setup Wizard**.

## Selected Stack
- **Web Server:** %s (Edge Proxy: %s)
- **Database:** %s
- **Profile:** %s
- **Integrations:** Payments=%s, Fulfillment=%s, Email=%s

## Quick Start
1. Verify workspace health:
   `+"```sh"+`
   grab doctor --dir . --strict
   grab check --platform-config grab.platform.json --db-config grab.data.json src/app.grab
   `+"```"+`
2. Run the Grisp web server:
   `+"```sh"+`
   grab serve --allow-scripts --static public --platform-config grab.platform.json --db-config grab.data.json src/app.grab
   `+"```"+`
3. Run the pure-Go companion server (`+"`CGO_ENABLED=0`"+`):
   `+"```sh"+`
   go run ./cmd/server
   `+"```"+`
`, ctx.ProjectName, ctx.WebServer, ctx.EdgeProxy, ctx.DatabaseEngine, ctx.Profile, ctx.PaymentsIntegration, ctx.FulfillmentIntegration, ctx.EmailIntegration))
}
