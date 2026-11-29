package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Cypher-CP0/atlas/internal/inventory"
)

func TestHistoryBackfillsAndIncludesLegacyImports(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "legacy.sqlite")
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

	snapshot := inventory.Sample()
	snapshot.Source = "Asset catalog"
	firstDate := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	first := insertLegacyRun(t, legacy, snapshot, firstDate)
	other := snapshot
	other.Program = "other"
	other.Source = "Another program"
	otherID := insertLegacyRun(t, legacy, other, firstDate.Add(time.Second))

	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	otherConnection, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer otherConnection.Close()
	report, err := db.History(ctx, snapshot.Program, first, "portal-service")
	if err != nil || report.SnapshotCount != 1 || !report.FirstImportedAt.Equal(firstDate) {
		t.Fatalf("migrated report = %+v, error = %v", report, err)
	}

	review := snapshot.Sorted()
	review.Source = "Owner review"
	review.Nodes = slices.DeleteFunc(review.Nodes, func(node inventory.Node) bool { return node.ID == "proxy" })
	review.Edges = slices.DeleteFunc(review.Edges, func(edge inventory.Edge) bool { return edge.To == "proxy" })
	reviewDate := firstDate.Add(2 * time.Second)
	reviewID := insertLegacyRun(t, legacy, review, reviewDate)
	newest, err := db.Save(ctx, snapshot)
	if err != nil {
		t.Fatal(err)
	}

	pinned, err := db.History(ctx, snapshot.Program, reviewID, "portal-service")
	if err != nil || pinned.Run.ID != reviewID || pinned.SnapshotCount != 2 ||
		!pinned.LastImportedAt.Equal(reviewDate) || len(pinned.Relationships) != 1 {
		t.Fatalf("pinned report = %+v, error = %v", pinned, err)
	}
	if _, err := db.History(ctx, snapshot.Program, reviewID, "proxy"); !errors.Is(err, ErrAssetNotFound) {
		t.Fatalf("missing asset returned %v", err)
	}
	if _, err := db.History(ctx, snapshot.Program, otherID, "portal-service"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-program run returned %v", err)
	}
	latest, err := otherConnection.History(ctx, snapshot.Program, 0, "portal-service")
	if err != nil {
		t.Fatal(err)
	}
	if latest.Run.ID != newest.ID || latest.SnapshotCount != 3 ||
		!latest.FirstImportedAt.Equal(firstDate) || !latest.LastImportedAt.Equal(newest.ImportedAt) {
		t.Fatalf("latest report = %+v", latest)
	}
	if len(latest.Sources) != 2 || latest.Sources[0].Source != "Asset catalog" ||
		latest.Sources[0].SnapshotCount != 2 || latest.Sources[1].Source != "Owner review" ||
		latest.Sources[1].SnapshotCount != 1 {
		t.Fatalf("unexpected sources %+v", latest.Sources)
	}
	if len(latest.Relationships) != 2 || latest.Relationships[0].From != "https-port" ||
		latest.Relationships[0].SnapshotCount != 3 || latest.Relationships[1].To != "proxy" ||
		latest.Relationships[1].SnapshotCount != 2 ||
		!latest.Relationships[1].FirstImportedAt.Equal(firstDate) ||
		!latest.Relationships[1].LastImportedAt.Equal(newest.ImportedAt) {
		t.Fatalf("unexpected relationship history %+v", latest.Relationships)
	}
}

func insertLegacyRun(t *testing.T, legacy *sql.DB, snapshot inventory.Snapshot, importedAt time.Time) int64 {
	t.Helper()
	data, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	result, err := legacy.Exec(`
		INSERT INTO runs(program, source, imported_at, node_count, edge_count, snapshot)
		VALUES(?, ?, ?, ?, ?, ?)`, snapshot.Program, snapshot.Source, importedAt.Format(time.RFC3339Nano),
		len(snapshot.Nodes), len(snapshot.Edges), data)
	if err != nil {
		t.Fatal(err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	return id
}
