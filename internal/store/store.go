// Package store keeps the workbench's records in SQLite (var/workbench.db).
//
// Both processes open the same file: the web process creates jobs and edits films, the library and
// settings; the runner claims queued jobs and writes their progress. WAL mode lets them read while the
// other writes. Each record is a JSON document; the columns next to it are what queries filter or sort on,
// plus the two job flags only the web process sets (starred, cancel), so a runner saving a job's progress
// never overwrites them.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	_ "modernc.org/sqlite"
)

// DB is the open database.
type DB struct {
	sql *sql.DB
}

var migrations = []string{
	// 1: the first schema
	`CREATE TABLE jobs (
		id       TEXT PRIMARY KEY,
		created  REAL NOT NULL,
		status   TEXT NOT NULL,
		kind     TEXT NOT NULL,
		project  TEXT,
		shot     TEXT,
		starred  INTEGER NOT NULL DEFAULT 0,
		cancel   INTEGER NOT NULL DEFAULT 0,
		doc      TEXT NOT NULL
	);
	CREATE INDEX jobs_created ON jobs(created);
	CREATE INDEX jobs_status ON jobs(status);
	CREATE INDEX jobs_project ON jobs(project, created);
	CREATE TABLE projects (
		id       TEXT PRIMARY KEY,
		updated  REAL NOT NULL,
		doc      TEXT NOT NULL
	);
	CREATE TABLE library (
		id       TEXT PRIMARY KEY,
		kind     TEXT NOT NULL,
		pos      INTEGER NOT NULL,
		doc      TEXT NOT NULL
	);
	CREATE INDEX library_kind ON library(kind, pos);
	CREATE TABLE uploads (
		name     TEXT PRIMARY KEY,
		doc      TEXT NOT NULL
	);
	CREATE TABLE settings (
		key      TEXT PRIMARY KEY,
		doc      TEXT NOT NULL
	);`,
}

// Open opens (and creates or upgrades) the database at path.
func Open(path string) (*DB, error) {
	if err := private(path); err != nil {
		return nil, err
	}
	dsn := "file:" + path + "?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_txlock=immediate"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	d := &DB{sql: db}
	if err := d.migrate(); err != nil {
		db.Close()
		return nil, fmt.Errorf("database %s: %w", path, err)
	}
	return d, nil
}

// private makes the database readable by its owner only: it holds the AI providers' API keys. SQLite gives the
// -wal and -shm files it creates the main file's mode; ones left by an earlier version are fixed here too.
func private(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	f.Close()
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		if err := os.Chmod(p, 0o600); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

// Close closes the database.
func (d *DB) Close() error { return d.sql.Close() }

func (d *DB) migrate() error {
	var version int
	if err := d.sql.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return err
	}
	if version > len(migrations) {
		return fmt.Errorf("the database was made by a newer workbench (schema %d, this one knows %d)", version, len(migrations))
	}
	for i := version; i < len(migrations); i++ {
		err := d.tx(func(tx *sql.Tx) error {
			if _, err := tx.Exec(migrations[i]); err != nil {
				return err
			}
			_, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, i+1))
			return err
		})
		if err != nil {
			return fmt.Errorf("schema %d: %w", i+1, err)
		}
	}
	return nil
}

// tx runs fn in a write transaction (BEGIN IMMEDIATE, so two writers queue instead of deadlocking).
func (d *DB) tx(fn func(*sql.Tx) error) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

// ErrNotFound is returned when a record does not exist.
var ErrNotFound = errors.New("not found")

func marshal(v any) (string, error) {
	b, err := json.Marshal(v)
	return string(b), err
}

// ------------------------------------------------------------------ settings

// GetSetting reads a settings document into v; found is false when it was never saved.
func (d *DB) GetSetting(key string, v any) (found bool, err error) {
	var doc string
	err = d.sql.QueryRow(`SELECT doc FROM settings WHERE key = ?`, key).Scan(&doc)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal([]byte(doc), v)
}

// PutSetting saves a settings document.
func (d *DB) PutSetting(key string, v any) error {
	doc, err := marshal(v)
	if err != nil {
		return err
	}
	_, err = d.sql.Exec(`INSERT INTO settings(key, doc) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET doc = excluded.doc`, key, doc)
	return err
}

// UpdateSetting reads, changes and saves a settings document in one transaction.
func (d *DB) UpdateSetting(key string, v any, change func(found bool) error) error {
	return d.tx(func(tx *sql.Tx) error {
		var doc string
		err := tx.QueryRow(`SELECT doc FROM settings WHERE key = ?`, key).Scan(&doc)
		found := err == nil
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if found {
			if err := json.Unmarshal([]byte(doc), v); err != nil {
				return err
			}
		}
		if err := change(found); err != nil {
			return err
		}
		out, err := marshal(v)
		if err != nil {
			return err
		}
		_, err = tx.Exec(`INSERT INTO settings(key, doc) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET doc = excluded.doc`, key, out)
		return err
	})
}

// ------------------------------------------------------------------ uploads

// GetUpload reads an upload's info (probe result, original name, tela settings, scene cuts).
func (d *DB) GetUpload(name string) (map[string]any, error) {
	var doc string
	err := d.sql.QueryRow(`SELECT doc FROM uploads WHERE name = ?`, name).Scan(&doc)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var info map[string]any
	return info, json.Unmarshal([]byte(doc), &info)
}

// PutUpload saves an upload's info.
func (d *DB) PutUpload(name string, info map[string]any) error {
	doc, err := marshal(info)
	if err != nil {
		return err
	}
	_, err = d.sql.Exec(`INSERT INTO uploads(name, doc) VALUES(?, ?) ON CONFLICT(name) DO UPDATE SET doc = excluded.doc`, name, doc)
	return err
}

// AllUploads reads every upload's info.
func (d *DB) AllUploads() (map[string]map[string]any, error) {
	rows, err := d.sql.Query(`SELECT name, doc FROM uploads`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]map[string]any{}
	for rows.Next() {
		var name, doc string
		if err := rows.Scan(&name, &doc); err != nil {
			return nil, err
		}
		var info map[string]any
		if json.Unmarshal([]byte(doc), &info) == nil {
			out[name] = info
		}
	}
	return out, rows.Err()
}

// DeleteUpload forgets an upload's info.
func (d *DB) DeleteUpload(name string) error {
	_, err := d.sql.Exec(`DELETE FROM uploads WHERE name = ?`, name)
	return err
}
