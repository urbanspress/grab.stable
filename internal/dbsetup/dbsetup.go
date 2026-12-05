package dbsetup

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var reValidIdent = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]{0,62}$`)

// SchemaOption describes a domain-tailored schema suggestion.
type SchemaOption struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description"`
	Tables      string `json:"tables"`
}

// DiscoveryResult holds live database discovery results for Step 3.
type DiscoveryResult struct {
	Engine      string   `json:"engine"`
	Connected   bool     `json:"connected"`
	DefaultPort int      `json:"default_port"`
	Databases   []string `json:"databases"`
	Notice      string   `json:"notice"`
}

// ProvisionRequest captures Step 3 database and seeding selections.
type ProvisionRequest struct {
	Engine          string `json:"engine"`           // "postgres", "sqlite", "mysql"
	Mode            string `json:"mode"`             // "existing" or "create"
	DatabaseName    string `json:"database_name"`    // desired or existing db name
	Username        string `json:"username"`         // db user
	Password        string `json:"password"`         // stored in untracked .env only
	SchemaTemplate  string `json:"schema_template"`  // "saas", "ecommerce", "cms", "api", "blank"
	SeedStarterData bool   `json:"seed_starter_data"`
	ProjectSlug     string `json:"project_slug"`
}

// ProvisionResult reports artifacts and execution status for Steps 3 and 4.
type ProvisionResult struct {
	FilesWritten      []string `json:"files_written"`
	ProvisionedLive   bool     `json:"provisioned_live"`
	SeededLive        bool     `json:"seeded_live"`
	ProvisionSummary  string   `json:"provision_summary"`
	SeedSummary       string   `json:"seed_summary"`
}

// Options allows deterministic unit testing of database discovery and execution.
type Options struct {
	LookPathFn    func(string) (string, error)
	RunCmdFn      func(ctx context.Context, name string, args ...string) ([]byte, error)
	DialTCPFn     func(addr string) error
	DiscoverDBsFn func(ctx context.Context, engine string) ([]string, error)
	ExecSQLFn     func(ctx context.Context, engine, dbName, sql string) error
}

// SchemaSuggestions returns the domain-tailored schema templates shown in Step 3.
func SchemaSuggestions() []SchemaOption {
	return []SchemaOption{
		{
			ID:          "saas",
			Label:       "SaaS App",
			Description: "Multi-tenant accounts, workspaces, plans, and audit trail.",
			Tables:      "users, workspaces, subscriptions, audit_logs",
		},
		{
			ID:          "ecommerce",
			Label:       "E-Commerce Store",
			Description: "Catalog products with ADR-025c exact decimal pricing, customers, and orders.",
			Tables:      "products, customers, orders, order_items",
		},
		{
			ID:          "cms",
			Label:       "Content / CMS Site",
			Description: "Pages, posts, navigation menus, and automatic 301 redirects.",
			Tables:      "pages, posts, menus, redirects",
		},
		{
			ID:          "api",
			Label:       "REST / Grisp API",
			Description: "Scoped API keys and transactional inbox/outbox event queues.",
			Tables:      "api_keys, events_inbox, events_outbox",
		},
		{
			ID:          "blank",
			Label:       "Blank",
			Description: "Minimal metadata table ready for custom migrations.",
			Tables:      "app_meta",
		},
	}
}

// ValidateIdentifier enforces safe SQL identifiers (no quotes, spaces, or injection).
func ValidateIdentifier(name string) error {
	if !reValidIdent.MatchString(strings.TrimSpace(name)) {
		return fmt.Errorf("invalid SQL identifier %q: use 1-63 letters, digits, or underscores starting with a letter or underscore", name)
	}
	return nil
}

// NormalizeEngine normalizes UI database labels to "postgres", "sqlite", or "mysql".
func NormalizeEngine(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "postgres", "postgresql", "postgresql 18", "postgres-18":
		return "postgres"
	case "sqlite", "sqlite3":
		return "sqlite"
	case "mysql", "mariadb":
		return "mysql"
	default:
		return "sqlite"
	}
}

// NormalizeSchema normalizes schema suggestion IDs.
func NormalizeSchema(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "saas", "saas app":
		return "saas"
	case "ecommerce", "e-commerce", "e-commerce store":
		return "ecommerce"
	case "cms", "content", "content/cms site", "content / cms site":
		return "cms"
	case "api", "rest", "rest/grisp api", "rest / grisp api":
		return "api"
	case "blank":
		return "blank"
	default:
		return "saas"
	}
}

// Discover inspects locally available databases for the selected engine.
func Discover(ctx context.Context, engine string, opts Options) DiscoveryResult {
	if ctx == nil {
		ctx = context.Background()
	}
	eng := NormalizeEngine(engine)
	lookPath := opts.LookPathFn
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	runCmd := opts.RunCmdFn
	if runCmd == nil {
		runCmd = func(c context.Context, name string, args ...string) ([]byte, error) {
			tctx, cancel := context.WithTimeout(c, 3*time.Second)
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

	if eng == "sqlite" {
		return DiscoveryResult{
			Engine:      "sqlite",
			Connected:   true,
			DefaultPort: 0,
			Databases:   []string{"storage/app.db"},
			Notice:      "SQLite stores data locally inside storage/<project>.db with zero external daemon required.",
		}
	}

	if eng == "mysql" {
		res := DiscoveryResult{
			Engine:      "mysql",
			DefaultPort: 3306,
			Databases:   []string{},
		}
		if opts.DiscoverDBsFn != nil {
			if dbs, err := opts.DiscoverDBsFn(ctx, "mysql"); err == nil {
				res.Connected = true
				res.Databases = dbs
				res.Notice = fmt.Sprintf("Discovered %d MySQL/MariaDB database(s).", len(dbs))
				return res
			}
		}
		if mysqlPath, err := lookPath("mysql"); err == nil && mysqlPath != "" {
			if out, rErr := runCmd(ctx, mysqlPath, "-h", "127.0.0.1", "-P", "3306", "-N", "-e", "SHOW DATABASES;"); rErr == nil {
				res.Connected = true
				res.Databases = parseDBLines(string(out), "information_schema", "performance_schema", "mysql", "sys")
				res.Notice = fmt.Sprintf("Discovered %d MySQL/MariaDB database(s) on 127.0.0.1:3306.", len(res.Databases))
				return res
			}
		}
		if err := dialTCP("127.0.0.1:3306"); err == nil {
			res.Connected = true
			res.Notice = "MySQL/MariaDB port 127.0.0.1:3306 is reachable; choose \"Haven't created one yet\" to generate provisioning SQL."
			return res
		}
		res.Notice = "MySQL/MariaDB server was not reachable locally. Choose \"Haven't created one yet\" to prepare your database name, credentials, and migrations."
		return res
	}

	// Default: PostgreSQL 18
	res := DiscoveryResult{
		Engine:      "postgres",
		DefaultPort: 5432,
		Databases:   []string{},
	}
	if opts.DiscoverDBsFn != nil {
		if dbs, err := opts.DiscoverDBsFn(ctx, "postgres"); err == nil {
			res.Connected = true
			res.Databases = dbs
			res.Notice = fmt.Sprintf("Discovered %d PostgreSQL database(s).", len(dbs))
			return res
		}
	}
	if psqlPath, err := lookPath("psql"); err == nil && psqlPath != "" {
		if out, rErr := runCmd(ctx, psqlPath, "-h", "127.0.0.1", "-p", "5432", "-U", "postgres", "-At", "-c", "SELECT datname FROM pg_database WHERE datistemplate = false ORDER BY datname;"); rErr == nil {
			res.Connected = true
			res.Databases = parseDBLines(string(out), "template0", "template1")
			res.Notice = fmt.Sprintf("Discovered %d PostgreSQL database(s) on 127.0.0.1:5432.", len(res.Databases))
			return res
		}
	}
	if err := dialTCP("127.0.0.1:5432"); err == nil {
		res.Connected = true
		res.Notice = "PostgreSQL is listening on 127.0.0.1:5432 (authentication required for listing). Choose \"Haven't created one yet\" or enter your database details."
		return res
	}
	res.Notice = "PostgreSQL server was not reachable on 127.0.0.1:5432. Choose \"Haven't created one yet\" to define your database name, username, and password."
	return res
}

func parseDBLines(raw string, skip ...string) []string {
	ignore := make(map[string]struct{}, len(skip))
	for _, s := range skip {
		ignore[strings.ToLower(s)] = struct{}{}
	}
	var out []string
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		name := strings.TrimSpace(line)
		if name == "" {
			continue
		}
		if _, skipped := ignore[strings.ToLower(name)]; skipped {
			continue
		}
		out = append(out, name)
	}
	return out
}

// WriteDatabaseArtifacts generates schema and optional starter data migrations inside stagingDir.
func WriteDatabaseArtifacts(ctx context.Context, req ProvisionRequest, stagingDir string, opts Options) (ProvisionResult, error) {
	eng := NormalizeEngine(req.Engine)
	schemaID := NormalizeSchema(req.SchemaTemplate)
	dbName := strings.TrimSpace(req.DatabaseName)
	if dbName == "" {
		dbName = sanitizeSQLIdent(req.ProjectSlug, "grab_app")
	}
	dbUser := strings.TrimSpace(req.Username)
	if dbUser == "" {
		dbUser = sanitizeSQLIdent(req.ProjectSlug+"_user", "grab_user")
	}
	if eng != "sqlite" {
		if err := ValidateIdentifier(dbName); err != nil {
			return ProvisionResult{}, err
		}
		if err := ValidateIdentifier(dbUser); err != nil {
			return ProvisionResult{}, err
		}
	}

	migDir := filepath.Join(stagingDir, "migrations")
	if err := os.MkdirAll(migDir, 0o755); err != nil {
		return ProvisionResult{}, fmt.Errorf("create migrations directory: %w", err)
	}

	res := ProvisionResult{}

	if req.Mode == "create" && eng != "sqlite" {
		createSQL := buildCreateDBSQL(eng, dbName, dbUser)
		createPath := filepath.Join(migDir, "00_create_database.sql")
		if err := os.WriteFile(createPath, []byte(createSQL), 0o644); err != nil {
			return res, err
		}
		res.FilesWritten = append(res.FilesWritten, "migrations/00_create_database.sql")
	}

	schemaSQL := BuildSchemaSQL(eng, schemaID)
	schemaPath := filepath.Join(migDir, "00_schema.sql")
	if err := os.WriteFile(schemaPath, []byte(schemaSQL), 0o644); err != nil {
		return res, err
	}
	res.FilesWritten = append(res.FilesWritten, "migrations/00_schema.sql")

	if opts.ExecSQLFn != nil {
		if err := opts.ExecSQLFn(ctx, eng, dbName, schemaSQL); err == nil {
			res.ProvisionedLive = true
		}
	}

	if res.ProvisionedLive {
		res.ProvisionSummary = fmt.Sprintf("Created %s schema (%s) on live %s database %q.", schemaID, eng, eng, dbName)
	} else {
		res.ProvisionSummary = fmt.Sprintf("Generated %s schema SQL (%s) at migrations/00_schema.sql.", schemaID, eng)
	}

	if req.SeedStarterData {
		seedSQL := BuildSeedSQL(eng, schemaID)
		seedPath := filepath.Join(migDir, "01_sample_data.sql")
		if err := os.WriteFile(seedPath, []byte(seedSQL), 0o644); err != nil {
			return res, err
		}
		res.FilesWritten = append(res.FilesWritten, "migrations/01_sample_data.sql")
		if opts.ExecSQLFn != nil {
			if err := opts.ExecSQLFn(ctx, eng, dbName, seedSQL); err == nil {
				res.SeededLive = true
			}
		}
		if res.SeededLive {
			res.SeedSummary = fmt.Sprintf("Seeded starter data for %s into live database %q.", schemaID, dbName)
		} else {
			res.SeedSummary = fmt.Sprintf("Generated starter data script migrations/01_sample_data.sql for %s.", schemaID)
		}
	} else {
		res.SeedSummary = "Starter data seeding skipped by user choice."
	}

	return res, nil
}

func sanitizeSQLIdent(raw, fallback string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' {
			b.WriteRune(r)
		} else if r == '-' {
			b.WriteByte('_')
		}
	}
	s := strings.Trim(b.String(), "_")
	if s == "" || (s[0] >= '0' && s[0] <= '9') {
		return fallback
	}
	if len(s) > 48 {
		s = s[:48]
	}
	return s
}

func buildCreateDBSQL(engine, dbName, dbUser string) string {
	var b strings.Builder
	b.WriteString("-- What this file does: Creates the project database role and database instance safely.\n")
	b.WriteString("-- What happens if deleted: Automatic initial database provisioning cannot create a fresh database until recreated.\n\n")
	if engine == "mysql" {
		fmt.Fprintf(&b, "CREATE DATABASE IF NOT EXISTS `%s` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;\n", dbName)
		fmt.Fprintf(&b, "-- Set password via .env (GRAB_DB_PASSWORD) before granting privileges:\n")
		fmt.Fprintf(&b, "-- CREATE USER IF NOT EXISTS '%s'@'127.0.0.1' IDENTIFIED BY '<from-GRAB_DB_PASSWORD>';\n", dbUser)
		fmt.Fprintf(&b, "-- GRANT ALL PRIVILEGES ON `%s`.* TO '%s'@'127.0.0.1';\n", dbName, dbUser)
		return b.String()
	}
	fmt.Fprintf(&b, "-- Run as PostgreSQL superuser after substituting password from untracked .env (GRAB_DB_PASSWORD):\n")
	fmt.Fprintf(&b, "-- CREATE ROLE %s WITH LOGIN PASSWORD '<from-GRAB_DB_PASSWORD>';\n", dbUser)
	fmt.Fprintf(&b, "CREATE DATABASE %s OWNER %s;\n", dbName, dbUser)
	return b.String()
}

// BuildSchemaSQL generates dialect-appropriate DDL with ADR-025c exact currency types.
func BuildSchemaSQL(engine, schemaTemplate string) string {
	eng := NormalizeEngine(engine)
	tmpl := NormalizeSchema(schemaTemplate)

	idType := "BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY"
	decimalType := "DECIMAL(20,5)"
	tsType := "TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP"
	switch eng {
	case "sqlite":
		idType = "INTEGER PRIMARY KEY AUTOINCREMENT"
		decimalType = "TEXT" // ADR-025c exact base-10 wire string for SQLite
		tsType = "TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP"
	case "mysql":
		idType = "BIGINT AUTO_INCREMENT PRIMARY KEY"
		decimalType = "DECIMAL(20,5)"
		tsType = "TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP"
	}

	var b strings.Builder
	b.WriteString("-- What this file does: Defines the initial relational database tables for your GRAB application.\n")
	b.WriteString("-- What happens if deleted: Fresh database setups will lack table definitions until recreated or re-migrated.\n\n")

	switch tmpl {
	case "ecommerce":
		fmt.Fprintf(&b, `CREATE TABLE IF NOT EXISTS products (
  id %s,
  sku VARCHAR(64) NOT NULL UNIQUE,
  title VARCHAR(200) NOT NULL,
  price %s NOT NULL,
  currency VARCHAR(8) NOT NULL DEFAULT 'USD',
  stock_qty INTEGER NOT NULL DEFAULT 0,
  created_at %s
);

CREATE TABLE IF NOT EXISTS customers (
  id %s,
  email VARCHAR(255) NOT NULL UNIQUE,
  full_name VARCHAR(200) NOT NULL,
  created_at %s
);

CREATE TABLE IF NOT EXISTS orders (
  id %s,
  customer_id BIGINT NOT NULL,
  status VARCHAR(32) NOT NULL DEFAULT 'pending',
  total_amount %s NOT NULL,
  currency VARCHAR(8) NOT NULL DEFAULT 'USD',
  created_at %s
);

CREATE TABLE IF NOT EXISTS order_items (
  id %s,
  order_id BIGINT NOT NULL,
  product_id BIGINT NOT NULL,
  quantity INTEGER NOT NULL,
  unit_price %s NOT NULL
);
`, idType, decimalType, tsType, idType, tsType, idType, decimalType, tsType, idType, decimalType)

	case "cms":
		fmt.Fprintf(&b, `CREATE TABLE IF NOT EXISTS pages (
  id %s,
  slug VARCHAR(180) NOT NULL UNIQUE,
  title VARCHAR(200) NOT NULL,
  status VARCHAR(32) NOT NULL DEFAULT 'published',
  body_html TEXT NOT NULL,
  updated_at %s
);

CREATE TABLE IF NOT EXISTS posts (
  id %s,
  slug VARCHAR(180) NOT NULL UNIQUE,
  title VARCHAR(200) NOT NULL,
  excerpt TEXT NOT NULL,
  body_html TEXT NOT NULL,
  published_at %s
);

CREATE TABLE IF NOT EXISTS menus (
  id %s,
  location VARCHAR(64) NOT NULL,
  label VARCHAR(120) NOT NULL,
  target_url VARCHAR(500) NOT NULL,
  sort_order INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS redirects (
  id %s,
  old_path VARCHAR(255) NOT NULL UNIQUE,
  target_path VARCHAR(255) NOT NULL,
  status_code INTEGER NOT NULL DEFAULT 301
);
`, idType, tsType, idType, tsType, idType, idType)

	case "api":
		fmt.Fprintf(&b, `CREATE TABLE IF NOT EXISTS api_keys (
  id %s,
  key_prefix VARCHAR(32) NOT NULL UNIQUE,
  key_hash VARCHAR(128) NOT NULL,
  label VARCHAR(120) NOT NULL,
  created_at %s
);

CREATE TABLE IF NOT EXISTS events_inbox (
  id %s,
  event_id VARCHAR(128) NOT NULL UNIQUE,
  topic VARCHAR(120) NOT NULL,
  payload_json TEXT NOT NULL,
  received_at %s
);

CREATE TABLE IF NOT EXISTS events_outbox (
  id %s,
  topic VARCHAR(120) NOT NULL,
  payload_json TEXT NOT NULL,
  attempts INTEGER NOT NULL DEFAULT 0,
  created_at %s
);
`, idType, tsType, idType, tsType, idType, tsType)

	case "blank":
		fmt.Fprintf(&b, `CREATE TABLE IF NOT EXISTS app_meta (
  meta_key VARCHAR(120) PRIMARY KEY,
  meta_value TEXT NOT NULL,
  updated_at %s
);
`, tsType)

	default: // "saas"
		fmt.Fprintf(&b, `CREATE TABLE IF NOT EXISTS users (
  id %s,
  email VARCHAR(255) NOT NULL UNIQUE,
  display_name VARCHAR(160) NOT NULL,
  password_hash TEXT NOT NULL,
  created_at %s
);

CREATE TABLE IF NOT EXISTS workspaces (
  id %s,
  slug VARCHAR(120) NOT NULL UNIQUE,
  name VARCHAR(160) NOT NULL,
  owner_user_id BIGINT NOT NULL,
  created_at %s
);

CREATE TABLE IF NOT EXISTS subscriptions (
  id %s,
  workspace_id BIGINT NOT NULL,
  plan_code VARCHAR(64) NOT NULL,
  monthly_price %s NOT NULL,
  status VARCHAR(32) NOT NULL DEFAULT 'active',
  created_at %s
);

CREATE TABLE IF NOT EXISTS audit_logs (
  id %s,
  actor_email VARCHAR(255) NOT NULL,
  action VARCHAR(120) NOT NULL,
  created_at %s
);
`, idType, tsType, idType, tsType, idType, decimalType, tsType, idType, tsType)
	}

	return b.String()
}

// BuildSeedSQL generates sample starter records matching the selected schema suggestion.
func BuildSeedSQL(engine, schemaTemplate string) string {
	eng := NormalizeEngine(engine)
	tmpl := NormalizeSchema(schemaTemplate)

	var b strings.Builder
	b.WriteString("-- What this file does: Inserts starter sample rows so your app renders real data on first launch.\n")
	b.WriteString("-- What happens if deleted: Your database tables will start empty until you insert your own records.\n\n")

	priceVal := func(v string) string {
		if eng == "sqlite" {
			return fmt.Sprintf("'%s'", v)
		}
		return v
	}

	switch tmpl {
	case "ecommerce":
		fmt.Fprintf(&b, `INSERT INTO products (sku, title, price, currency, stock_qty) VALUES
  ('GRAB-STARTER-01', 'Starter Ceramic Mug', %s, 'USD', 25),
  ('GRAB-STARTER-02', 'Heavyweight Cotton Tote', %s, 'USD', 40);

INSERT INTO customers (email, full_name) VALUES
  ('demo@example.com', 'Demo Shopper');
`, priceVal("24.50000"), priceVal("18.00000"))

	case "cms":
		b.WriteString(`INSERT INTO pages (slug, title, status, body_html) VALUES
  ('home', 'Welcome Home', 'published', '<p>Your GrabLab + Grex JS workspace is ready.</p>'),
  ('about', 'About Us', 'published', '<p>Built with semantic HTML5 and zero wrapper divs.</p>');

INSERT INTO menus (location, label, target_url, sort_order) VALUES
  ('primary', 'Home', '/', 1),
  ('primary', 'About', '/about', 2);
`)

	case "api":
		b.WriteString(`INSERT INTO events_outbox (topic, payload_json, attempts) VALUES
  ('system.initialized', '{"status":"ready","engine":"grisp"}', 0);
`)

	case "blank":
		b.WriteString(`INSERT INTO app_meta (meta_key, meta_value) VALUES
  ('schema_version', '1.0.0');
`)

	default: // "saas"
		fmt.Fprintf(&b, `INSERT INTO users (email, display_name, password_hash) VALUES
  ('founder@example.com', 'Workspace Owner', '$argon2id$placeholder-set-at-signup');

INSERT INTO workspaces (slug, name, owner_user_id) VALUES
  ('starter-team', 'Starter Team', 1);

INSERT INTO subscriptions (workspace_id, plan_code, monthly_price, status) VALUES
  (1, 'pro-monthly', %s, 'active');
`, priceVal("29.00000"))
	}

	return b.String()
}
