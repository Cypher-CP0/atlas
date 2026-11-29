package store

import (
	"context"
	"database/sql"
	"fmt"
)

const schemaVersion = 1

const observationSchema = `
CREATE TABLE asset_observations (
	program TEXT NOT NULL,
	asset_id TEXT NOT NULL,
	run_id INTEGER NOT NULL,
	PRIMARY KEY (program, asset_id, run_id)
) STRICT, WITHOUT ROWID;

CREATE TABLE relationship_observations (
	program TEXT NOT NULL,
	from_id TEXT NOT NULL,
	to_id TEXT NOT NULL,
	kind TEXT NOT NULL,
	run_id INTEGER NOT NULL,
	PRIMARY KEY (program, from_id, to_id, kind, run_id)
) STRICT, WITHOUT ROWID;

CREATE INDEX relationships_by_target
	ON relationship_observations(program, to_id, from_id, kind, run_id);

INSERT INTO asset_observations(program, asset_id, run_id)
SELECT r.program, json_extract(n.value, '$.id'), r.id
FROM runs AS r, json_each(CAST(r.snapshot AS TEXT), '$.nodes') AS n;

INSERT INTO relationship_observations(program, from_id, to_id, kind, run_id)
SELECT r.program, json_extract(e.value, '$.from'), json_extract(e.value, '$.to'), json_extract(e.value, '$.kind'), r.id
FROM runs AS r, json_each(CAST(r.snapshot AS TEXT), '$.edges') AS e;

CREATE TRIGGER record_observations AFTER INSERT ON runs
BEGIN
	INSERT INTO asset_observations(program, asset_id, run_id)
	SELECT NEW.program, json_extract(n.value, '$.id'), NEW.id
	FROM json_each(CAST(NEW.snapshot AS TEXT), '$.nodes') AS n;

	INSERT INTO relationship_observations(program, from_id, to_id, kind, run_id)
	SELECT NEW.program, json_extract(e.value, '$.from'), json_extract(e.value, '$.to'), json_extract(e.value, '$.kind'), NEW.id
	FROM json_each(CAST(NEW.snapshot AS TEXT), '$.edges') AS e;
END;
`

func migrate(ctx context.Context, db *sql.DB) error {
	var version int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version == schemaVersion {
		return nil
	}

	// The writer lock serializes upgrades across atlasctl and atlasd processes.
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	switch version {
	case schemaVersion:
		// Another process migrated while this connection waited for the lock.
	case 0:
		if _, err := tx.ExecContext(ctx, runsSchema+observationSchema); err != nil {
			return fmt.Errorf("backfill inventory observations: %w", err)
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", schemaVersion)); err != nil {
			return err
		}
	default:
		return fmt.Errorf("unsupported database schema version %d (expected %d)", version, schemaVersion)
	}
	return tx.Commit()
}
