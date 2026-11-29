package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
)

var ErrUpgradePending = errors.New("database upgrade pending. Run atlasctl status with this database to upgrade it")

type Diagnostics struct {
	Path                  string `json:"path"`
	SchemaVersion         *int   `json:"schema_version,omitempty"`
	ExpectedSchemaVersion int    `json:"expected_schema_version"`
	Integrity             string `json:"integrity,omitempty"`
	Revision              *int64 `json:"revision,omitempty"`
}

// Inspect checks an existing database through a read-only connection.
func Inspect(ctx context.Context, path string) (Diagnostics, error) {
	report := Diagnostics{Path: path, ExpectedSchemaVersion: schemaVersion}
	absolute, location, err := databaseLocation(path)
	if err != nil {
		return report, err
	}
	report.Path = absolute
	info, err := os.Stat(absolute)
	if errors.Is(err, os.ErrNotExist) {
		return report, errors.New("database does not exist. Import an inventory to create it")
	}
	if err != nil {
		return report, err
	}
	if !info.Mode().IsRegular() {
		return report, errors.New("database path must point to a regular file")
	}
	query := url.Values{"mode": {"ro"}, "_pragma": {"busy_timeout(1000)"}}
	location.RawQuery = query.Encode()
	db, err := sql.Open("sqlite", location.String())
	if err != nil {
		return report, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)

	var version int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return report, fmt.Errorf("read database schema version: %w", err)
	}
	report.SchemaVersion = &version
	if err := db.QueryRowContext(ctx, "PRAGMA quick_check(1)").Scan(&report.Integrity); err != nil {
		return report, fmt.Errorf("check database integrity: %w", err)
	}
	if report.Integrity != "ok" {
		return report, errors.New("SQLite integrity check failed")
	}
	if version != 0 && version != schemaVersion {
		return report, fmt.Errorf("unsupported database schema version %d (expected %d)", version, schemaVersion)
	}
	columns, err := db.QueryContext(ctx, "SELECT "+runColumns+", snapshot FROM runs LIMIT 0")
	if err != nil {
		return report, fmt.Errorf("read Atlas snapshot schema: %w", err)
	}
	if err := columns.Close(); err != nil {
		return report, err
	}
	revision, err := (&Store{db: db}).Revision(ctx)
	if err != nil {
		return report, fmt.Errorf("read inventory revision: %w", err)
	}
	report.Revision = &revision
	if version == 0 {
		return report, ErrUpgradePending
	}
	var objects int
	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM sqlite_schema
		WHERE (type = 'table' AND name IN ('asset_observations', 'relationship_observations'))
		   OR (type = 'index' AND name IN ('runs_by_program', 'relationships_by_target'))
		   OR (type = 'trigger' AND name = 'record_observations')`).Scan(&objects); err != nil {
		return report, err
	}
	if objects != 5 {
		return report, errors.New("Atlas database schema is incomplete")
	}
	return report, nil
}
