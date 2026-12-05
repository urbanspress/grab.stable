// What this file does: Inspects PostgreSQL and SQLite tables and columns in read-only mode to verify TEXT vs. VARCHAR and int64 compliance.
// What happens if deleted: The Database Inspector tab in grab current app cannot inspect schemas or flag VARCHAR/float violations.
package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	_ "modernc.org/sqlite"

	"grab/internal/interpreter"
)

// DBColumnReport describes one database column and its Urbanspress schema compliance.
type DBColumnReport struct {
	Name           string `json:"name"`
	DataType       string `json:"data_type"`
	Nullable       bool   `json:"nullable"`
	PrimaryKey     bool   `json:"primary_key"`
	TextCompliant  bool   `json:"text_compliant"`
	Int64Compliant bool   `json:"int64_compliant"`
	Status         string `json:"status"` // "pass" | "warn" | "violation"
	Notes          string `json:"notes,omitempty"`
}

// DBTableReport describes one inspected table and its columns.
type DBTableReport struct {
	Name       string           `json:"name"`
	Source     string           `json:"source"`
	Engine     string           `json:"engine"`
	Columns    []DBColumnReport `json:"columns"`
	Violations int              `json:"violations"`
}

// DBComplianceSummary aggregates table and column compliance counts.
type DBComplianceSummary struct {
	TotalTables         int `json:"total_tables"`
	TotalColumns        int `json:"total_columns"`
	TextCompliantCount  int `json:"text_compliant_count"`
	VarcharViolations   int `json:"varchar_violations"`
	Int64CompliantCount int `json:"int64_compliant_count"`
	FloatViolations     int `json:"float_violations"`
	SmallIntWarnings    int `json:"smallint_warnings"`
}

// DBInspectReport is returned by GET /api/app/db/inspect.
type DBInspectReport struct {
	ReadOnly bool                `json:"read_only"`
	Sources  []string            `json:"sources"`
	Notices  []string            `json:"notices,omitempty"`
	Tables   []DBTableReport     `json:"tables"`
	Summary  DBComplianceSummary `json:"summary"`
}

type dataManifestPreview struct {
	Connections map[string]struct {
		Driver      string `json:"driver"`
		Path        string `json:"path"`
		Host        string `json:"host"`
		Port        int    `json:"port"`
		Database    string `json:"database"`
		User        string `json:"user"`
		PasswordEnv string `json:"password_env"`
		TLS         string `json:"tls"`
	} `json:"connections"`
}

// InspectDatabases inspects SQLite databases, optional read-only PostgreSQL connections from grab.data.json,
// and SQL/GRAB migration DDL files within activeRoot without executing writes.
func InspectDatabases(ctx context.Context, activeRoot string) (*DBInspectReport, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	report := &DBInspectReport{
		ReadOnly: true,
		Sources:  []string{},
		Tables:   []DBTableReport{},
	}

	seenSQLite := map[string]bool{}
	manifestPath := filepath.Join(activeRoot, "grab.data.json")
	if raw, err := os.ReadFile(manifestPath); err == nil {
		var manifest dataManifestPreview
		if json.Unmarshal(raw, &manifest) == nil {
			for alias, conn := range manifest.Connections {
				drv := strings.ToLower(strings.TrimSpace(conn.Driver))
				switch drv {
				case "sqlite":
					if conn.Path != "" && !interpreter.HasBlockedSegments(conn.Path) {
						absDB := filepath.Join(activeRoot, filepath.FromSlash(conn.Path))
						if realDB, err := interpreter.EvalExistingSymlinks(absDB); err == nil && interpreter.IsPathWithinRoot(realDB, activeRoot) {
							if _, stErr := os.Stat(realDB); stErr == nil {
								seenSQLite[strings.ToLower(realDB)] = true
								rel, _ := filepath.Rel(activeRoot, realDB)
								relSlash := filepath.ToSlash(rel)
								report.Sources = append(report.Sources, "sqlite:"+relSlash)
								tbls, err := inspectSQLiteFile(ctx, realDB, "sqlite:"+alias+" ("+relSlash+")")
								if err != nil {
									report.Notices = append(report.Notices, fmt.Sprintf("SQLite %s: %v", relSlash, err))
								} else {
									report.Tables = append(report.Tables, tbls...)
								}
							} else {
								report.Notices = append(report.Notices, fmt.Sprintf("SQLite database %s not yet created on disk; showing migration schemas if available.", conn.Path))
							}
						}
					}
				case "postgres", "postgresql":
					tbls, notice := inspectPostgresReadOnly(ctx, alias, conn.Host, conn.Port, conn.Database, conn.User, conn.PasswordEnv, conn.TLS)
					if notice != "" {
						report.Notices = append(report.Notices, notice)
					}
					if len(tbls) > 0 {
						report.Sources = append(report.Sources, "postgres:"+alias)
						report.Tables = append(report.Tables, tbls...)
					}
				}
			}
		}
	}

	// Discover any workspace *.db / *.sqlite files not already listed in grab.data.json.
	_ = filepath.WalkDir(activeRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if interpreter.IsSensitiveSegment(name) || isStableProjectName(name) || name == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		lower := strings.ToLower(d.Name())
		if !strings.HasSuffix(lower, ".db") && !strings.HasSuffix(lower, ".sqlite") {
			return nil
		}
		if seenSQLite[strings.ToLower(path)] {
			return nil
		}
		seenSQLite[strings.ToLower(path)] = true
		rel, _ := filepath.Rel(activeRoot, path)
		relSlash := filepath.ToSlash(rel)
		report.Sources = append(report.Sources, "sqlite:"+relSlash)
		tbls, inspectErr := inspectSQLiteFile(ctx, path, "sqlite:"+relSlash)
		if inspectErr != nil {
			report.Notices = append(report.Notices, fmt.Sprintf("SQLite %s: %v", relSlash, inspectErr))
		} else {
			report.Tables = append(report.Tables, tbls...)
		}
		return nil
	})

	// Also parse DDL CREATE TABLE statements inside migrations/*.sql and migrations/*.grab.
	migTables := inspectMigrationFiles(activeRoot)
	if len(migTables) > 0 {
		report.Sources = append(report.Sources, "migrations:ddl")
		existing := map[string]bool{}
		for _, t := range report.Tables {
			existing[strings.ToLower(t.Name)] = true
		}
		for _, mt := range migTables {
			if !existing[strings.ToLower(mt.Name)] {
				report.Tables = append(report.Tables, mt)
			}
		}
	}

	sort.Slice(report.Tables, func(i, j int) bool {
		if report.Tables[i].Name != report.Tables[j].Name {
			return report.Tables[i].Name < report.Tables[j].Name
		}
		return report.Tables[i].Source < report.Tables[j].Source
	})

	for i := range report.Tables {
		tbl := &report.Tables[i]
		report.Summary.TotalTables++
		for _, col := range tbl.Columns {
			report.Summary.TotalColumns++
			upper := strings.ToUpper(col.DataType)
			if isTextFamilyType(upper) {
				if col.TextCompliant {
					report.Summary.TextCompliantCount++
				} else {
					report.Summary.VarcharViolations++
				}
			}
			if isNumericFamilyType(upper) {
				if col.Int64Compliant {
					report.Summary.Int64CompliantCount++
				} else if strings.Contains(upper, "FLOAT") || strings.Contains(upper, "REAL") || strings.Contains(upper, "DOUBLE") || strings.Contains(upper, "MONEY") {
					report.Summary.FloatViolations++
				} else {
					report.Summary.SmallIntWarnings++
				}
			}
		}
	}

	return report, nil
}

func inspectSQLiteFile(ctx context.Context, dbPath, sourceLabel string) ([]DBTableReport, error) {
	qCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}
	defer db.Close()

	if _, err := db.ExecContext(qCtx, "PRAGMA query_only = ON"); err != nil {
		return nil, err
	}

	rows, err := db.QueryContext(qCtx, "SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' ORDER BY name")
	if err != nil {
		return nil, err
	}
	var tableNames []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err == nil {
			tableNames = append(tableNames, name)
		}
	}
	_ = rows.Close()

	var tables []DBTableReport
	for _, tblName := range tableNames {
		if !isSafeSQLIdent(tblName) {
			continue
		}
		tRows, err := db.QueryContext(qCtx, fmt.Sprintf(`PRAGMA table_info("%s")`, tblName))
		if err != nil {
			continue
		}
		tbl := DBTableReport{
			Name:   tblName,
			Source: sourceLabel,
			Engine: "sqlite",
		}
		for tRows.Next() {
			var cid, notNull, pk int
			var colName, colType string
			var dflt sql.NullString
			if err := tRows.Scan(&cid, &colName, &colType, &notNull, &dflt, &pk); err == nil {
				col := EvaluateColumnCompliance(colName, colType, "sqlite", notNull == 0, pk > 0)
				if col.Status != "pass" {
					tbl.Violations++
				}
				tbl.Columns = append(tbl.Columns, col)
			}
		}
		_ = tRows.Close()
		tables = append(tables, tbl)
	}
	return tables, nil
}

func inspectPostgresReadOnly(ctx context.Context, alias, host string, port int, dbName, user, passEnv, tlsMode string) ([]DBTableReport, string) {
	host = strings.TrimSpace(host)
	dbName = strings.TrimSpace(dbName)
	if host == "" || dbName == "" {
		return nil, fmt.Sprintf("PostgreSQL %s skipped: missing host or database name", alias)
	}
	if port <= 0 {
		port = 5432
	}
	sslMode := "disable"
	switch strings.ToLower(strings.TrimSpace(tlsMode)) {
	case "require":
		sslMode = "require"
	case "verify-full", "verify":
		sslMode = "verify-full"
	}
	pass := ""
	if strings.TrimSpace(passEnv) != "" {
		pass = os.Getenv(strings.TrimSpace(passEnv))
	}
	dsn := fmt.Sprintf("host=%s port=%d dbname=%s user=%s sslmode=%s default_transaction_read_only=on connect_timeout=2",
		host, port, dbName, user, sslMode)
	if pass != "" {
		dsn += " password=" + pass
	}

	qCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, fmt.Sprintf("PostgreSQL %s unavailable (%v)", alias, err)
	}
	defer db.Close()

	rows, err := db.QueryContext(qCtx, `
		SELECT table_name, column_name, data_type, is_nullable
		FROM information_schema.columns
		WHERE table_schema = 'public'
		ORDER BY table_name, ordinal_position
	`)
	if err != nil {
		return nil, fmt.Sprintf("PostgreSQL %s offline or unreachable (read-only metadata skipped)", alias)
	}
	defer rows.Close()

	byTable := map[string]*DBTableReport{}
	var order []string
	for rows.Next() {
		var tName, cName, dType, isNull string
		if err := rows.Scan(&tName, &cName, &dType, &isNull); err != nil {
			continue
		}
		tbl := byTable[tName]
		if tbl == nil {
			tbl = &DBTableReport{Name: tName, Source: "postgres:" + alias, Engine: "postgres"}
			byTable[tName] = tbl
			order = append(order, tName)
		}
		col := EvaluateColumnCompliance(cName, dType, "postgres", strings.EqualFold(isNull, "YES"), cName == "id")
		if col.Status != "pass" {
			tbl.Violations++
		}
		tbl.Columns = append(tbl.Columns, col)
	}
	var out []DBTableReport
	for _, name := range order {
		out = append(out, *byTable[name])
	}
	return out, ""
}

var createTableRe = regexp.MustCompile(`(?is)CREATE\s+TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?["` + "`" + `]?([a-zA-Z_][a-zA-Z0-9_]*)["` + "`" + `]?\s*\((.*?)\)\s*;`)

func inspectMigrationFiles(activeRoot string) []DBTableReport {
	var tables []DBTableReport
	migDir := filepath.Join(activeRoot, "migrations")
	entries, err := os.ReadDir(migDir)
	if err != nil {
		return nil
	}
	for _, ent := range entries {
		if ent.IsDir() {
			continue
		}
		lower := strings.ToLower(ent.Name())
		if !strings.HasSuffix(lower, ".sql") && !strings.HasSuffix(lower, ".grab") {
			continue
		}
		if strings.HasSuffix(lower, ".down.sql") {
			continue
		}
		raw, err := readBoundedStudioFile(filepath.Join(migDir, ent.Name()))
		if err != nil {
			continue
		}
		engine := "sql"
		if strings.Contains(lower, "postgres") {
			engine = "postgres"
		} else if strings.Contains(lower, "sqlite") {
			engine = "sqlite"
		}
		matches := createTableRe.FindAllStringSubmatch(string(raw), -1)
		for _, m := range matches {
			tblName := m[1]
			body := m[2]
			tbl := DBTableReport{
				Name:   tblName,
				Source: "migrations/" + ent.Name(),
				Engine: engine,
			}
			for _, defLine := range splitTopLevelComma(body) {
				line := strings.TrimSpace(defLine)
				if line == "" {
					continue
				}
				upperLine := strings.ToUpper(line)
				if strings.HasPrefix(upperLine, "PRIMARY KEY") || strings.HasPrefix(upperLine, "FOREIGN KEY") ||
					strings.HasPrefix(upperLine, "UNIQUE") || strings.HasPrefix(upperLine, "CHECK") ||
					strings.HasPrefix(upperLine, "CONSTRAINT") {
					continue
				}
				fields := strings.Fields(line)
				if len(fields) < 2 {
					continue
				}
				colName := strings.Trim(fields[0], "`\"[]")
				colType := strings.TrimRight(fields[1], ",")
				if len(fields) >= 3 && strings.EqualFold(colType, "DOUBLE") && strings.EqualFold(fields[2], "PRECISION") {
					colType = "DOUBLE PRECISION"
				}
				if len(fields) >= 3 && strings.EqualFold(colType, "CHARACTER") && strings.EqualFold(fields[2], "VARYING") {
					colType = "CHARACTER VARYING"
				}
				notNull := strings.Contains(upperLine, "NOT NULL")
				pk := strings.Contains(upperLine, "PRIMARY KEY")
				col := EvaluateColumnCompliance(colName, colType, engine, !notNull, pk)
				if col.Status != "pass" {
					tbl.Violations++
				}
				tbl.Columns = append(tbl.Columns, col)
			}
			if len(tbl.Columns) > 0 {
				tables = append(tables, tbl)
			}
		}
	}
	return tables
}

func splitTopLevelComma(s string) []string {
	var parts []string
	var cur strings.Builder
	depth := 0
	for _, r := range s {
		switch r {
		case '(':
			depth++
			cur.WriteRune(r)
		case ')':
			if depth > 0 {
				depth--
			}
			cur.WriteRune(r)
		case ',':
			if depth == 0 {
				parts = append(parts, cur.String())
				cur.Reset()
				continue
			}
			cur.WriteRune(r)
		default:
			cur.WriteRune(r)
		}
	}
	if strings.TrimSpace(cur.String()) != "" {
		parts = append(parts, cur.String())
	}
	return parts
}

// EvaluateColumnCompliance checks a column against Urbanspress TEXT vs. VARCHAR and int64 (BIGINT) standards.
func EvaluateColumnCompliance(colName, rawType, engine string, nullable, primaryKey bool) DBColumnReport {
	upper := strings.ToUpper(strings.TrimSpace(rawType))
	if upper == "" {
		upper = "TEXT"
	}
	col := DBColumnReport{
		Name:           colName,
		DataType:       upper,
		Nullable:       nullable,
		PrimaryKey:     primaryKey,
		TextCompliant:  true,
		Int64Compliant: true,
		Status:         "pass",
	}

	var notes []string

	// TEXT vs. VARCHAR check
	if strings.Contains(upper, "VARCHAR") || strings.Contains(upper, "CHAR(") ||
		strings.Contains(upper, "CHARACTER VARYING") || strings.Contains(upper, "NVARCHAR") {
		col.TextCompliant = false
		col.Status = "violation"
		notes = append(notes, "Replace VARCHAR/CHAR with TEXT + CHECK constraint (SPEC-001 Sec 2.2)")
	}

	// int64 / exact math check
	if strings.Contains(upper, "FLOAT") || strings.Contains(upper, "REAL") ||
		strings.Contains(upper, "DOUBLE") || strings.Contains(upper, "MONEY") {
		col.Int64Compliant = false
		col.Status = "violation"
		notes = append(notes, "Forbidden float/money type; use BIGINT (int64) minor units or TEXT base-10")
	} else if isSmallIntegerType(upper, engine) {
		col.Int64Compliant = false
		if col.Status == "pass" {
			col.Status = "warn"
		}
		notes = append(notes, "Prefer BIGINT (int64) for exact 64-bit integer parity")
	} else if strings.Contains(upper, "NUMERIC") || strings.Contains(upper, "DECIMAL") {
		col.Int64Compliant = false
		if col.Status == "pass" {
			col.Status = "warn"
		}
		notes = append(notes, "Prefer BIGINT (int64) minor units + ADR-025c base-10 wire strings")
	}

	col.Notes = strings.Join(notes, "; ")
	return col
}

func isSmallIntegerType(upper, engine string) bool {
	base := strings.SplitN(upper, "(", 2)[0]
	base = strings.TrimSpace(base)
	if engine == "sqlite" && base == "INTEGER" {
		return false // SQLite INTEGER stores 64-bit signed int64
	}
	switch base {
	case "INT", "INT4", "INT2", "SMALLINT", "TINYINT", "MEDIUMINT", "SERIAL":
		return true
	default:
		return false
	}
}

func isTextFamilyType(upper string) bool {
	return strings.Contains(upper, "TEXT") || strings.Contains(upper, "CHAR") || strings.Contains(upper, "CLOB")
}

func isNumericFamilyType(upper string) bool {
	return strings.Contains(upper, "INT") || strings.Contains(upper, "FLOAT") ||
		strings.Contains(upper, "REAL") || strings.Contains(upper, "DOUBLE") ||
		strings.Contains(upper, "MONEY") || strings.Contains(upper, "NUMERIC") ||
		strings.Contains(upper, "DECIMAL") || strings.Contains(upper, "SERIAL")
}

func isSafeSQLIdent(name string) bool {
	if name == "" || len(name) > 64 {
		return false
	}
	for i, r := range name {
		isAlpha := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '_'
		isDigit := r >= '0' && r <= '9'
		if i == 0 && !isAlpha {
			return false
		}
		if !isAlpha && !isDigit {
			return false
		}
	}
	return true
}
