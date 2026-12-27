package state

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/RavaniRoshan/maintai/internal/core"
	_ "modernc.org/sqlite"
)

// Store manages durable SQLite state and private artifact storage.
type Store struct {
	db        *sql.DB
	clock     core.Clock
	artifacts *ArtifactStore
}

// OpenStore opens or bootstraps the SQLite database at dbPath and artifact root at artifactsDir.
func OpenStore(ctx context.Context, dbPath, artifactsDir string, clk core.Clock) (*Store, error) {
	if clk == nil {
		clk = core.RealClock{}
	}
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
		return nil, fmt.Errorf("create db dir: %w", err)
	}
	if err := os.MkdirAll(artifactsDir, 0o700); err != nil {
		return nil, fmt.Errorf("create artifacts dir: %w", err)
	}

	dsn := fmt.Sprintf("file:%s?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)", dbPath)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	// Single connection writer serializes local SQLite transactions cleanly without SQLITE_BUSY spikes.
	db.SetMaxOpenConns(1)

	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping sqlite: %w", err)
	}
	if _, err := db.ExecContext(ctx, `PRAGMA foreign_keys = ON; PRAGMA busy_timeout = 5000;`); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("configure sqlite pragmas: %w", err)
	}

	now := clk.Now().UTC().Format(time.RFC3339Nano)
	if err := applyMigrations(ctx, db, now); err != nil {
		_ = db.Close()
		return nil, err
	}

	s := &Store{
		db:    db,
		clock: clk,
	}
	s.artifacts = &ArtifactStore{
		rootDir: artifactsDir,
		store:   s,
	}
	return s, nil
}

// Close closes the underlying SQLite connection.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// Artifacts returns the Store's private ArtifactStore.
func (s *Store) Artifacts() *ArtifactStore {
	return s.artifacts
}

// ForeignKeysEnabled reports whether PRAGMA foreign_keys is active.
func (s *Store) ForeignKeysEnabled(ctx context.Context) (bool, error) {
	var on int
	if err := s.db.QueryRowContext(ctx, `PRAGMA foreign_keys`).Scan(&on); err != nil {
		return false, err
	}
	return on == 1, nil
}

// SchemaVersion returns the highest applied migration version.
func (s *Store) SchemaVersion(ctx context.Context) (int, error) {
	var v int
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&v)
	return v, err
}

func (s *Store) nowStr() string {
	return s.clock.Now().UTC().Format(time.RFC3339Nano)
}

func (s *Store) withinTx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}
