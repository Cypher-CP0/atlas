package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/Cypher-CP0/atlas/internal/inventory"
)

func TestSnapshotsPersistAndRemainIsolated(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "inventory # &.sqlite")
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { db.Close() }()
	snapshot := inventory.Snapshot{
		Version: inventory.Version,
		Program: "first",
		Source:  "manual inventory",
		Nodes:   []inventory.Node{{ID: "domain", Kind: inventory.Domain, Label: "example.test"}},
		Edges:   []inventory.Edge{},
	}
	first, err := db.Save(ctx, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	snapshot.Program = "second"
	if _, err := db.Save(ctx, snapshot); err != nil {
		t.Fatal(err)
	}
	snapshot.Program = "first"
	snapshot.Edges = []inventory.Edge{{From: "domain", To: "missing", Kind: "contains"}}
	if _, err := db.Save(ctx, snapshot); err == nil {
		t.Fatal("saved an invalid inventory")
	}
	snapshot.Nodes, snapshot.Edges = []inventory.Node{}, []inventory.Edge{}
	newest, err := db.Save(ctx, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	latest, loaded, err := db.Load(ctx, "first", 0)
	if err != nil || latest != newest || loaded.Nodes == nil || len(loaded.Nodes) != 0 {
		t.Fatalf("latest run = %+v, inventory = %+v, error = %v", latest, loaded, err)
	}
	runs, err := db.Runs(ctx, "first", latest.ID, 20)
	if err != nil || len(runs) != 1 || runs[0] != first {
		t.Fatalf("previous runs = %+v, error = %v", runs, err)
	}
	if _, _, err := db.Load(ctx, "second", first.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-program access returned %v", err)
	}
}
