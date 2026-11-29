package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/Cypher-CP0/atlas/internal/inventory"
)

func TestRunAtOrBeforePreservesSubsecondCutoff(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "inventory.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	snapshot := inventory.Sample()
	second := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	cutoff := second.Add(time.Millisecond)
	whole := insertLegacyRun(t, db.db, snapshot, second)
	exact := insertLegacyRun(t, db.db, snapshot, cutoff)
	later := insertLegacyRun(t, db.db, snapshot, cutoff.Add(time.Nanosecond))
	other := snapshot
	other.Program = "other"
	insertLegacyRun(t, db.db, other, cutoff)
	target := insertLegacyRun(t, db.db, snapshot, cutoff.Add(24*time.Hour))
	// The wall clock can move backwards without changing the committed order.
	insertLegacyRun(t, db.db, snapshot, cutoff)
	anchor := Run{ID: target, Program: snapshot.Program}

	for _, test := range []struct {
		at   time.Time
		want int64
	}{
		{at: second.Add(-time.Nanosecond)},
		{at: second, want: whole},
		{at: cutoff, want: exact},
		{at: cutoff.Add(time.Nanosecond), want: later},
	} {
		id, err := db.RunAtOrBefore(ctx, anchor, test.at)
		if err != nil || id != test.want {
			t.Errorf("cutoff %s returned %d, want %d, error = %v", test.at.Format(time.RFC3339Nano), id, test.want, err)
		}
	}
}
