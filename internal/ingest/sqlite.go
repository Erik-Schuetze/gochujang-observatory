package ingest

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"path/filepath"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// requiredTables is the base schema the receiver has always required. The
// count keys in the manifest map to these tables; a snapshot missing any table
// is rejected. Schema v2 snapshots must additionally carry schemaV2Tables.
var requiredTables = []string{
	"actions",
	"artifacts",
	"episodes",
	"experiment_runs",
	"experiments",
	"notes",
	"observations",
	"predictions",
	"questions",
	"retrieval_log",
	"revisions",
	"sessions",
	"steps",
	"surprises",
	"theories",
}

// schemaV2Tables are the tables introduced by Gochujang schema v2. They are only
// required when the manifest declares schema_version >= 2.
var schemaV2Tables = []string{
	"observation_sources",
	"question_events",
}

// countedTables maps manifest count keys to their SQLite table.
var countedTables = map[string]string{
	"sessions":            "sessions",
	"steps":               "steps",
	"observations":        "observations",
	"observation_sources": "observation_sources",
	"questions":           "questions",
	"question_events":     "question_events",
	"theories":            "theories",
	"predictions":         "predictions",
	"experiments":         "experiments",
	"experiment_runs":     "experiment_runs",
	"episodes":            "episodes",
	"artifacts":           "artifacts",
	"notes":               "notes",
	"retrieval_log":       "retrieval_log",
}

// requiredTablesFor returns the tables a snapshot of the declared schema
// version must contain. Extra tables never invalidate a snapshot.
func requiredTablesFor(schemaVersion int) []string {
	tables := requiredTables
	if schemaVersion >= 2 {
		tables = append(append([]string(nil), tables...), schemaV2Tables...)
	}
	return tables
}

// ValidateSQLite opens path read-only and verifies integrity, schema version,
// required tables and row counts.
func ValidateSQLite(ctx context.Context, path string, m *Manifest) *reqError {
	if !filepath.IsAbs(path) {
		return unprocessable("invalid_manifest", "internal snapshot path is not absolute")
	}
	u := url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro&immutable=1"}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return unprocessable("integrity_check_failed", "cannot open snapshot: "+err.Error())
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	vctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()

	var integrity string
	if err := db.QueryRowContext(vctx, "PRAGMA integrity_check").Scan(&integrity); err != nil {
		return unprocessable("integrity_check_failed", "integrity_check failed: "+err.Error())
	}
	if !strings.EqualFold(strings.TrimSpace(integrity), "ok") {
		return unprocessable("integrity_check_failed", "SQLite integrity_check returned "+integrity)
	}

	var journalMode string
	if err := db.QueryRowContext(vctx, "PRAGMA journal_mode").Scan(&journalMode); err != nil {
		return unprocessable("integrity_check_failed", "cannot read journal_mode: "+err.Error())
	}
	if !strings.EqualFold(strings.TrimSpace(journalMode), "delete") {
		return unprocessable("integrity_check_failed", "snapshot journal_mode is "+journalMode+", expected delete")
	}

	tables, rerr := listTables(vctx, db)
	if rerr != nil {
		return rerr
	}
	missing := make([]string, 0)
	for _, name := range requiredTablesFor(m.SchemaVersion) {
		if !tables[name] {
			missing = append(missing, name)
		}
	}
	if !tables["schema_migrations"] {
		missing = append(missing, "schema_migrations")
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return unprocessable("schema_mismatch", "snapshot is missing required tables: "+strings.Join(missing, ", "))
	}

	var maxVersion int64
	if err := db.QueryRowContext(vctx, "SELECT COALESCE(MAX(version), 0) FROM schema_migrations").Scan(&maxVersion); err != nil {
		return unprocessable("schema_mismatch", "cannot read schema_migrations: "+err.Error())
	}
	if maxVersion != int64(m.SchemaVersion) {
		return unprocessable("schema_mismatch",
			fmt.Sprintf("schema_migrations max version is %d, manifest declares %d", maxVersion, m.SchemaVersion))
	}

	for key, want := range m.Counts {
		table, ok := countedTables[key]
		if !ok {
			continue
		}
		var got int64
		// #nosec G201 -- table comes from the fixed countedTables map above.
		if err := db.QueryRowContext(vctx, "SELECT COUNT(*) FROM "+table).Scan(&got); err != nil {
			return unprocessable("count_mismatch", fmt.Sprintf("cannot count %s: %v", table, err))
		}
		if got != want {
			return unprocessable("count_mismatch",
				fmt.Sprintf("%s count is %d, manifest declares %d", table, got, want))
		}
	}

	if rerr := checkForeignKeys(vctx, db); rerr != nil {
		return rerr
	}
	return nil
}

// checkForeignKeys rejects snapshots with dangling foreign-key edges. Schema v2
// adds the observation_sources and question_events references; the publisher
// verifies them before upload, so a violation here means the snapshot is
// inconsistent.
func checkForeignKeys(ctx context.Context, db *sql.DB) *reqError {
	rows, err := db.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return unprocessable("integrity_check_failed", "foreign_key_check failed: "+err.Error())
	}
	defer rows.Close()

	violations := make([]string, 0)
	for rows.Next() {
		var table, parent string
		var rowid, fkid sql.NullInt64
		if err := rows.Scan(&table, &rowid, &parent, &fkid); err != nil {
			return unprocessable("integrity_check_failed", "cannot read foreign_key_check result: "+err.Error())
		}
		violations = append(violations, fmt.Sprintf("%s references missing %s", table, parent))
		if len(violations) >= 5 {
			break
		}
	}
	if err := rows.Err(); err != nil {
		return unprocessable("integrity_check_failed", "cannot read foreign_key_check result: "+err.Error())
	}
	if len(violations) > 0 {
		return unprocessable("integrity_check_failed",
			"foreign_key_check found dangling references: "+strings.Join(violations, "; "))
	}
	return nil
}

func listTables(ctx context.Context, db *sql.DB) (map[string]bool, *reqError) {
	rows, err := db.QueryContext(ctx, "SELECT name FROM sqlite_master WHERE type = 'table'")
	if err != nil {
		return nil, unprocessable("schema_mismatch", "cannot list tables: "+err.Error())
	}
	defer rows.Close()
	out := make(map[string]bool)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, unprocessable("schema_mismatch", "cannot read table list: "+err.Error())
		}
		out[name] = true
	}
	if err := rows.Err(); err != nil {
		return nil, unprocessable("schema_mismatch", "cannot read table list: "+err.Error())
	}
	return out, nil
}
