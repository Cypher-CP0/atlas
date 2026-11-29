package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/Cypher-CP0/atlas/internal/inventory"
	_ "modernc.org/sqlite"
)

var ErrNotFound = errors.New("inventory run not found")

const runsSchema = `
CREATE TABLE IF NOT EXISTS runs (
	id INTEGER PRIMARY KEY,
	program TEXT NOT NULL,
	source TEXT NOT NULL,
	imported_at TEXT NOT NULL,
	node_count INTEGER NOT NULL,
	edge_count INTEGER NOT NULL,
	snapshot BLOB NOT NULL
) STRICT;
CREATE INDEX IF NOT EXISTS runs_by_program ON runs(program, id DESC);
`

type Run struct {
	ID         int64     `json:"id"`
	Program    string    `json:"program"`
	Source     string    `json:"source"`
	ImportedAt time.Time `json:"imported_at"`
	NodeCount  int       `json:"node_count"`
	EdgeCount  int       `json:"edge_count"`
}

type Store struct {
	db *sql.DB
}

func Open(ctx context.Context, path string) (*Store, error) {
	dsn, err := databaseURI(path)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err := migrate(ctx, db); err != nil {
		db.Close()
		return nil, fmt.Errorf("initialize inventory database: %w", err)
	}
	return &Store{db: db}, nil
}

func databaseURI(path string) (string, error) {
	_, location, err := databaseLocation(path)
	if err != nil {
		return "", err
	}
	query := url.Values{}
	query.Add("_pragma", "busy_timeout(5000)")
	query.Add("_pragma", "journal_mode(WAL)")
	query.Set("_txlock", "immediate")
	location.RawQuery = query.Encode()
	return location.String(), nil
}

func databaseLocation(path string) (string, url.URL, error) {
	if path == "" {
		return "", url.URL{}, errors.New("database path cannot be empty")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", url.URL{}, err
	}
	// Use a URI so that path characters cannot enter SQLite's connection options.
	uriPath := filepath.ToSlash(absolute)
	if !strings.HasPrefix(uriPath, "/") {
		uriPath = "/" + uriPath
	}
	return absolute, url.URL{Scheme: "file", Path: uriPath}, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) Save(ctx context.Context, snapshot inventory.Snapshot) (Run, error) {
	if err := snapshot.Validate(); err != nil {
		return Run{}, err
	}
	data, err := json.Marshal(snapshot.Sorted())
	if err != nil {
		return Run{}, err
	}
	// JSON escaping can increase the serialized length of a valid input.
	// The decoder limit applies to files, so stored snapshots are decoded separately.
	run := Run{
		Program:    snapshot.Program,
		Source:     snapshot.Source,
		ImportedAt: time.Now().UTC(),
		NodeCount:  len(snapshot.Nodes),
		EdgeCount:  len(snapshot.Edges),
	}
	result, err := s.db.ExecContext(ctx, `
		INSERT INTO runs(program, source, imported_at, node_count, edge_count, snapshot)
		VALUES(?, ?, ?, ?, ?, ?)`, run.Program, run.Source, run.ImportedAt.Format(time.RFC3339Nano),
		run.NodeCount, run.EdgeCount, data)
	if err != nil {
		return Run{}, fmt.Errorf("save inventory: %w", err)
	}
	run.ID, err = result.LastInsertId()
	return run, err
}

func (s *Store) Programs(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT DISTINCT program FROM runs ORDER BY program")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	programs := []string{}
	for rows.Next() {
		var program string
		if err := rows.Scan(&program); err != nil {
			return nil, err
		}
		programs = append(programs, program)
	}
	return programs, rows.Err()
}

// Revision identifies the newest committed import across all programs.
func (s *Store) Revision(ctx context.Context) (int64, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, "SELECT COALESCE(MAX(id), 0) FROM runs").Scan(&id)
	return id, err
}

const runColumns = "id, program, source, imported_at, node_count, edge_count"

const selectedRun = ` FROM runs WHERE program = ? AND (? = 0 OR id = ?) ORDER BY id DESC LIMIT 1`

func (s *Store) Runs(ctx context.Context, program string, before int64, limit int) ([]Run, error) {
	if before < 0 || limit < 1 || limit > 200 {
		return nil, errors.New("invalid run pagination")
	}
	rows, err := s.db.QueryContext(ctx, "SELECT "+runColumns+` FROM runs
		WHERE program = ? AND (? = 0 OR id < ?) ORDER BY id DESC LIMIT ?`, program, before, before, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	runs := []Run{}
	for rows.Next() {
		var run Run
		if err := scanRun(rows, &run); err != nil {
			return nil, err
		}
		runs = append(runs, run)
	}
	return runs, rows.Err()
}

// RunAtOrBefore finds the newest earlier import at the cutoff. Zero means none exists.
func (s *Store) RunAtOrBefore(ctx context.Context, anchor Run, cutoff time.Time) (int64, error) {
	// The stored UTC timestamps use variable-width fractions. Filter by whole
	// seconds in SQLite, then compare the full timestamps at Go's precision.
	second := cutoff.UTC().Format("2006-01-02T15:04:05")
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, imported_at FROM runs
		WHERE program = ? AND id < ? AND substr(imported_at, 1, 19) <= ?
		ORDER BY id DESC`, anchor.Program, anchor.ID, second)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var raw string
		if err := rows.Scan(&id, &raw); err != nil {
			return 0, err
		}
		importedAt, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			return 0, err
		}
		if !importedAt.After(cutoff) {
			return id, nil
		}
	}
	return 0, rows.Err()
}

// Load uses the newest run for the program when id is zero.
func (s *Store) Load(ctx context.Context, program string, id int64) (Run, inventory.Snapshot, error) {
	row := s.db.QueryRowContext(ctx, "SELECT "+runColumns+", snapshot"+selectedRun, program, id, id)
	var run Run
	var data []byte
	if err := scanRun(row, &run, &data); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			err = ErrNotFound
		}
		return Run{}, inventory.Snapshot{}, err
	}
	var snapshot inventory.Snapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return Run{}, inventory.Snapshot{}, fmt.Errorf("decode stored inventory: %w", err)
	}
	return run, snapshot, nil
}

func scanRun(row interface{ Scan(...any) error }, run *Run, extra ...any) error {
	var timestamp string
	columns := []any{&run.ID, &run.Program, &run.Source, &timestamp, &run.NodeCount, &run.EdgeCount}
	if err := row.Scan(append(columns, extra...)...); err != nil {
		return err
	}
	var err error
	run.ImportedAt, err = time.Parse(time.RFC3339Nano, timestamp)
	return err
}
