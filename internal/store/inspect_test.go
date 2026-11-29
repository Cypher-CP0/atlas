package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Cypher-CP0/atlas/internal/inventory"
)

func TestInspectLeavesMissingAndLegacyDatabasesUnchanged(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "inventory # &.sqlite")
	if _, err := Inspect(ctx, path); err == nil {
		t.Fatal("missing database passed inspection")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("inspection created a database: %v", err)
	}
	dsn, err := databaseURI(path)
	if err != nil {
		t.Fatal(err)
	}
	legacy, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer legacy.Close()
	if _, err := legacy.ExecContext(ctx, runsSchema); err != nil {
		t.Fatal(err)
	}
	runID := insertLegacyRun(t, legacy, inventory.Sample(), time.Now().UTC())

	previous, err := Inspect(ctx, path)
	if !errors.Is(err, ErrUpgradePending) || previous.SchemaVersion == nil || *previous.SchemaVersion != 0 ||
		previous.Revision == nil || *previous.Revision != runID || previous.Integrity != "ok" {
		t.Fatalf("legacy diagnostics = %+v, error = %v", previous, err)
	}
	var version int
	if err := legacy.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil || version != 0 {
		t.Fatalf("inspection migrated the database: version = %d, error = %v", version, err)
	}

	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	current, err := Inspect(ctx, path)
	if err != nil || current.SchemaVersion == nil || *current.SchemaVersion != schemaVersion ||
		current.Revision == nil || *current.Revision != runID || current.Integrity != "ok" {
		t.Fatalf("current diagnostics = %+v, error = %v", current, err)
	}
	if _, err := legacy.ExecContext(ctx, "DROP TRIGGER record_observations"); err != nil {
		t.Fatal(err)
	}
	if _, err := Inspect(ctx, path); err == nil {
		t.Fatal("database with missing observation trigger passed inspection")
	}
}
