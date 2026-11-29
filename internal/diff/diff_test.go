package diff

import (
	"context"
	"errors"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/Cypher-CP0/atlas/internal/inventory"
	"github.com/Cypher-CP0/atlas/internal/store"
)

func TestSelectedBaselineKeepsTargetPinned(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "inventory.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	snapshot := inventory.Sample()
	first, err := db.Save(ctx, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	snapshot.Nodes[0].Label += " updated"
	second, err := db.Save(ctx, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	latest, err := db.Save(ctx, snapshot)
	if err != nil {
		t.Fatal(err)
	}

	baseline, err := ParseBaseline(strconv.FormatInt(first.ID, 10), "")
	if err != nil {
		t.Fatal(err)
	}
	report, err := Load(ctx, db, snapshot.Program, latest.ID, baseline)
	if err != nil || report.Before == nil || report.Before.ID != first.ID || len(report.Changes.ChangedNodes) != 1 {
		t.Fatalf("explicit baseline report = %+v, error = %v", report, err)
	}
	previous, err := Load(ctx, db, snapshot.Program, latest.ID, Baseline{})
	if err != nil || previous.Before == nil || previous.Before.ID != second.ID || len(previous.Changes.ChangedNodes) != 0 {
		t.Fatalf("previous snapshot report = %+v, error = %v", previous, err)
	}
	if _, err := Load(ctx, db, snapshot.Program, first.ID, baseline); !errors.Is(err, ErrBaselineOrder) {
		t.Fatalf("self comparison returned %v", err)
	}

	window, err := ParseBaseline("", "24h")
	if err != nil {
		t.Fatal(err)
	}
	dated, err := Load(ctx, db, snapshot.Program, second.ID, window)
	if err != nil || dated.After.ID != second.ID || dated.Before != nil || dated.WindowStart == nil ||
		!dated.WindowStart.Equal(second.ImportedAt.Add(-24*time.Hour)) {
		t.Fatalf("window report = %+v, error = %v", dated, err)
	}
}
