package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Cypher-CP0/atlas/internal/inventory"
)

var ErrAssetNotFound = errors.New("asset not found in snapshot")

type Observations struct {
	FirstImportedAt time.Time `json:"first_imported_at"`
	LastImportedAt  time.Time `json:"last_imported_at"`
	SnapshotCount   int       `json:"snapshot_count"`
}

type SourceHistory struct {
	Source string `json:"source"`
	Observations
}

type RelationshipHistory struct {
	inventory.Edge
	Observations
}

type AssetHistory struct {
	Run     Run    `json:"run"`
	AssetID string `json:"asset_id"`
	Observations
	Sources       []SourceHistory       `json:"sources"`
	Relationships []RelationshipHistory `json:"relationships"`
}

// History describes an asset and its incident relationships as of the selected import.
// An id of zero uses the latest import for the program.
func (s *Store) History(ctx context.Context, program string, id int64, asset string) (AssetHistory, error) {
	var run Run
	if err := scanRun(s.db.QueryRowContext(ctx, "SELECT "+runColumns+selectedRun, program, id, id), &run); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			err = ErrNotFound
		}
		return AssetHistory{}, err
	}
	history, err := s.assetSources(ctx, run, asset)
	if err != nil {
		return AssetHistory{}, err
	}
	history.Relationships, err = s.relationships(ctx, run, asset)
	return history, err
}

func (s *Store) assetSources(ctx context.Context, run Run, asset string) (AssetHistory, error) {
	rows, err := s.db.QueryContext(ctx, `
		WITH observed AS (
			SELECT r.source, MIN(a.run_id) AS first_id, MAX(a.run_id) AS last_id, COUNT(*) AS snapshots
			FROM asset_observations AS a JOIN runs AS r ON r.id = a.run_id
			WHERE a.program = ? AND a.asset_id = ? AND a.run_id <= ?
			GROUP BY r.source
		)
		SELECT o.source, first.imported_at, last.imported_at, o.last_id, o.snapshots
		FROM observed AS o
		JOIN runs AS first ON first.id = o.first_id
		JOIN runs AS last ON last.id = o.last_id
		ORDER BY o.first_id`, run.Program, asset, run.ID)
	if err != nil {
		return AssetHistory{}, err
	}
	defer rows.Close()
	history := AssetHistory{Run: run, AssetID: asset, Sources: []SourceHistory{}}
	found := false
	for rows.Next() {
		var source SourceHistory
		var first, last string
		var lastID int64
		if err := rows.Scan(&source.Source, &first, &last, &lastID, &source.SnapshotCount); err != nil {
			return AssetHistory{}, err
		}
		if err := source.parseDates(first, last); err != nil {
			return AssetHistory{}, err
		}
		if len(history.Sources) == 0 {
			history.FirstImportedAt = source.FirstImportedAt
		}
		if lastID == run.ID {
			history.LastImportedAt = source.LastImportedAt
			found = true
		}
		history.SnapshotCount += source.SnapshotCount
		history.Sources = append(history.Sources, source)
	}
	if err := rows.Err(); err != nil {
		return AssetHistory{}, err
	}
	if !found {
		return AssetHistory{}, ErrAssetNotFound
	}
	return history, nil
}

func (s *Store) relationships(ctx context.Context, run Run, asset string) ([]RelationshipHistory, error) {
	rows, err := s.db.QueryContext(ctx, `
		WITH incident AS (
			SELECT from_id, to_id, kind, run_id FROM relationship_observations
			WHERE program = ?1 AND from_id = ?2 AND run_id <= ?3
			UNION ALL
			SELECT from_id, to_id, kind, run_id FROM relationship_observations
			WHERE program = ?1 AND to_id = ?2 AND run_id <= ?3
		), observed AS (
			SELECT from_id, to_id, kind, MIN(run_id) AS first_id, COUNT(*) AS snapshots
			FROM incident
			GROUP BY from_id, to_id, kind
			HAVING MAX(run_id) = ?3
		)
		SELECT o.from_id, o.to_id, o.kind, first.imported_at, o.snapshots
		FROM observed AS o JOIN runs AS first ON first.id = o.first_id
		ORDER BY o.from_id, o.to_id, o.kind`, run.Program, asset, run.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	relationships := []RelationshipHistory{}
	for rows.Next() {
		var relationship RelationshipHistory
		var first string
		if err := rows.Scan(&relationship.From, &relationship.To, &relationship.Kind, &first, &relationship.SnapshotCount); err != nil {
			return nil, err
		}
		relationship.FirstImportedAt, err = time.Parse(time.RFC3339Nano, first)
		if err != nil {
			return nil, err
		}
		relationship.LastImportedAt = run.ImportedAt
		relationships = append(relationships, relationship)
	}
	return relationships, rows.Err()
}

func (o *Observations) parseDates(first, last string) error {
	var err error
	o.FirstImportedAt, err = time.Parse(time.RFC3339Nano, first)
	if err != nil {
		return err
	}
	o.LastImportedAt, err = time.Parse(time.RFC3339Nano, last)
	return err
}
