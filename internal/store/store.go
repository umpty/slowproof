// Package store keeps the contract, the settings, the plan and every run in one SQLite file that only its owner can read.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"time"

	// The driver needs no cgo, which the release is built without.
	_ "modernc.org/sqlite"
)

// Errors that callers act on.
var (
	ErrNoContract  = errors.New("there is no contract yet")
	ErrNewerSchema = errors.New("the database was made by a newer slowproof")
	ErrNoPath      = errors.New("no place for the database: set SLOWPROOF_DB, XDG_DATA_HOME or HOME")
)

const (
	schemaVersion = 3
	busyMillis    = 10000
	dirMode       = 0o700
	fileMode      = 0o600
	groupOther    = 0o077
)

// Store is an open database.
type Store struct {
	db *sql.DB
}

// DefaultPath is where the database lives when the user names no file.
func DefaultPath(getenv func(string) string, goos string) (string, error) {
	if base := getenv("XDG_DATA_HOME"); base != "" {
		return filepath.Join(base, "slowproof", "slowproof.db"), nil
	}

	switch goos {
	case "windows":
		if base := getenv("LOCALAPPDATA"); base != "" {
			return filepath.Join(base, "slowproof", "slowproof.db"), nil
		}
	case "darwin":
		if home := getenv("HOME"); home != "" {
			return filepath.Join(home, "Library", "Application Support", "slowproof", "slowproof.db"), nil
		}
	default:
		if home := getenv("HOME"); home != "" {
			return filepath.Join(home, ".local", "share", "slowproof", "slowproof.db"), nil
		}
	}

	return "", ErrNoPath
}

// Open opens the database, creating it for its owner alone when it is not there.
func Open(ctx context.Context, path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), dirMode); err != nil {
		return nil, fmt.Errorf("making the directory of the database: %w", err)
	}

	if err := prepareFile(path); err != nil {
		return nil, err
	}

	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?_pragma=busy_timeout("+strconv.Itoa(busyMillis)+")")
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w", path, err)
	}

	db.SetMaxOpenConns(1)

	store := &Store{db: db}
	if err := store.migrate(ctx); err != nil {
		return nil, errors.Join(fmt.Errorf("reading %s: %w", path, err), db.Close())
	}

	return store, nil
}

func prepareFile(path string) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, fileMode) //nolint:gosec // the user names the database
	if err != nil {
		return fmt.Errorf("opening the database file: %w", err)
	}

	info, statErr := file.Stat()
	closeErr := file.Close()

	if statErr != nil || closeErr != nil {
		return fmt.Errorf("reading the database file: %w", errors.Join(statErr, closeErr))
	}

	if runtime.GOOS != "windows" && info.Mode().Perm()&groupOther != 0 {
		if err := os.Chmod(path, fileMode); err != nil {
			return fmt.Errorf("closing the database to others: %w", err)
		}
	}

	return nil
}

// Close closes the database.
func (store *Store) Close() error {
	if err := store.db.Close(); err != nil {
		return fmt.Errorf("closing the database: %w", err)
	}

	return nil
}

func (store *Store) migrate(ctx context.Context) error {
	var version int
	if err := store.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("reading the version: %w", err)
	}

	switch {
	case version > schemaVersion:
		return fmt.Errorf("%w: version %d, this one reads up to %d", ErrNewerSchema, version, schemaVersion)
	case version == schemaVersion:
		return nil
	}

	if version == 1 {
		if _, err := store.db.ExecContext(ctx, upgradeFromOne); err != nil {
			return fmt.Errorf("adding the counts of the system: %w", err)
		}
	}

	if version == 1 || version == 2 {
		if _, err := store.db.ExecContext(ctx, upgradeFromTwo); err != nil {
			return fmt.Errorf("adding the traffic of the other direction: %w", err)
		}
	}

	if _, err := store.db.ExecContext(ctx, schema+fmt.Sprintf("PRAGMA user_version = %d;", schemaVersion)); err != nil {
		return fmt.Errorf("making the tables: %w", err)
	}

	return nil
}

const upgradeFromOne = `
ALTER TABLE run ADD COLUMN own_down INTEGER NOT NULL DEFAULT -1;
ALTER TABLE run ADD COLUMN own_up INTEGER NOT NULL DEFAULT -1;
ALTER TABLE run ADD COLUMN server_private INTEGER NOT NULL DEFAULT 0;
`

const upgradeFromTwo = `
ALTER TABLE run ADD COLUMN foreign_down_opp INTEGER NOT NULL DEFAULT 0;
ALTER TABLE run ADD COLUMN foreign_up_opp INTEGER NOT NULL DEFAULT 0;
`

const schema = `
CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT NOT NULL) STRICT;
CREATE TABLE IF NOT EXISTS contract (
	id INTEGER PRIMARY KEY, set_at INTEGER NOT NULL,
	down_max INTEGER NOT NULL, down_normal INTEGER NOT NULL, down_min INTEGER NOT NULL,
	up_max INTEGER NOT NULL, up_normal INTEGER NOT NULL, up_min INTEGER NOT NULL
) STRICT;
CREATE TABLE IF NOT EXISTS slot (
	day TEXT NOT NULL, idx INTEGER NOT NULL, at INTEGER NOT NULL, state TEXT NOT NULL,
	PRIMARY KEY (day, idx)
) STRICT;
CREATE TABLE IF NOT EXISTS run (
	id INTEGER PRIMARY KEY, contract_id INTEGER NOT NULL, at INTEGER NOT NULL, planned_at INTEGER NOT NULL, utc_offset INTEGER NOT NULL,
	day TEXT NOT NULL, origin TEXT NOT NULL, state TEXT NOT NULL, reason TEXT NOT NULL, detail TEXT NOT NULL,
	server_kind TEXT NOT NULL, server_host TEXT NOT NULL, connections INTEGER NOT NULL, seconds INTEGER NOT NULL,
	down_bps INTEGER NOT NULL, up_bps INTEGER NOT NULL, down_bytes INTEGER NOT NULL, up_bytes INTEGER NOT NULL,
	data_bytes INTEGER NOT NULL, rtt_ms REAL NOT NULL,
	link TEXT NOT NULL, link_mbit INTEGER NOT NULL, cpu_before REAL NOT NULL, cpu_during REAL NOT NULL,
	idle_rx INTEGER NOT NULL, idle_tx INTEGER NOT NULL, idle_after_rx INTEGER NOT NULL, idle_after_tx INTEGER NOT NULL, foreign_down INTEGER NOT NULL, foreign_up INTEGER NOT NULL,
	own_down INTEGER NOT NULL DEFAULT -1, own_up INTEGER NOT NULL DEFAULT -1, server_private INTEGER NOT NULL DEFAULT 0,
	foreign_down_opp INTEGER NOT NULL DEFAULT 0, foreign_up_opp INTEGER NOT NULL DEFAULT 0
) STRICT;
CREATE INDEX IF NOT EXISTS run_day ON run (day);
`

// Get reads a value that was set before.
func (store *Store) Get(ctx context.Context, key string) (value string, found bool, err error) {
	err = store.db.QueryRowContext(ctx, "SELECT value FROM meta WHERE key = ?", key).Scan(&value)

	switch {
	case errors.Is(err, sql.ErrNoRows):
		return "", false, nil
	case err != nil:
		return "", false, fmt.Errorf("reading %s: %w", key, err)
	default:
		return value, true, nil
	}
}

// Set stores a value under a key.
func (store *Store) Set(ctx context.Context, key, value string) error {
	_, err := store.db.ExecContext(ctx,
		"INSERT INTO meta (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value", key, value)
	if err != nil {
		return fmt.Errorf("storing %s: %w", key, err)
	}

	return nil
}

// Zone is the time zone a stored moment was written in.
func Zone(offsetSeconds int) *time.Location {
	return time.FixedZone("", offsetSeconds)
}
