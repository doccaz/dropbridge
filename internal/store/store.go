// Package store persists dropbridge state in SQLite (pure Go driver).
package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

var (
	ErrExists   = errors.New("already exists")
	ErrNotFound = errors.New("not found")
)

type Store struct{ db *sql.DB }

type Root struct {
	ID       int64     `json:"id"`
	Name     string    `json:"name"`
	Path     string    `json:"path"`
	ReadOnly bool      `json:"readOnly"`
	Created  time.Time `json:"created"`
}

// migrations[i] upgrades the database from user_version i to i+1. Never edit
// an entry once released; append a new one instead.
var migrations = []string{
	// v1: settings and shared roots
	`CREATE TABLE IF NOT EXISTS settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
	CREATE TABLE IF NOT EXISTS roots (
		id         INTEGER PRIMARY KEY AUTOINCREMENT,
		name       TEXT NOT NULL UNIQUE,
		path       TEXT NOT NULL UNIQUE,
		read_only  INTEGER NOT NULL DEFAULT 0,
		created_at INTEGER NOT NULL
	);`,
	// v2: share links and resumable upload sessions
	`CREATE TABLE links (
		id            INTEGER PRIMARY KEY AUTOINCREMENT,
		token         TEXT NOT NULL UNIQUE,
		label         TEXT NOT NULL DEFAULT '',
		root_id       INTEGER NOT NULL REFERENCES roots(id) ON DELETE RESTRICT,
		subpath       TEXT NOT NULL DEFAULT '',
		mode          TEXT NOT NULL CHECK (mode IN ('download','upload','both')),
		password_hash TEXT NOT NULL DEFAULT '',
		expires_at    INTEGER NOT NULL DEFAULT 0,
		max_bytes     INTEGER NOT NULL DEFAULT 0,
		used_bytes    INTEGER NOT NULL DEFAULT 0,
		rate_kbps     INTEGER NOT NULL DEFAULT 0,
		created_at    INTEGER NOT NULL,
		revoked_at    INTEGER NOT NULL DEFAULT 0
	);
	CREATE TABLE uploads (
		id         TEXT PRIMARY KEY,
		link_id    INTEGER NOT NULL REFERENCES links(id) ON DELETE CASCADE,
		resume_key TEXT NOT NULL,
		rel_path   TEXT NOT NULL,
		size       INTEGER NOT NULL,
		chunk_size INTEGER NOT NULL,
		received   BLOB NOT NULL,
		created_at INTEGER NOT NULL,
		updated_at INTEGER NOT NULL,
		UNIQUE (link_id, resume_key)
	);`,
	// v3: audit trail (no foreign key on link_id: events outlive their links)
	`CREATE TABLE audit (
		id      INTEGER PRIMARY KEY AUTOINCREMENT,
		ts      INTEGER NOT NULL,
		link_id INTEGER NOT NULL DEFAULT 0,
		ip      TEXT NOT NULL DEFAULT '',
		event   TEXT NOT NULL,
		detail  TEXT NOT NULL DEFAULT '',
		bytes   INTEGER NOT NULL DEFAULT 0
	);`,
	// v4: whole-file SHA-256 of uploaded files (computed in the background after upload)
	`CREATE TABLE file_hashes (
		id         INTEGER PRIMARY KEY AUTOINCREMENT,
		link_id    INTEGER NOT NULL REFERENCES links(id) ON DELETE CASCADE,
		rel_path   TEXT NOT NULL,
		size       INTEGER NOT NULL,
		sha256     TEXT NOT NULL DEFAULT '',
		created_at INTEGER NOT NULL,
		UNIQUE (link_id, rel_path)
	);`,
	// v5: who did it (audit) and what the administrator deleted. A trash row keeps the share's path, not its id, and
	// has no foreign key: removing a share from the list must not lose track of what was deleted from it.
	`ALTER TABLE audit ADD COLUMN actor TEXT NOT NULL DEFAULT '';
	CREATE TABLE trash (
		id         TEXT PRIMARY KEY,
		root_path  TEXT NOT NULL,
		orig_path  TEXT NOT NULL,
		name       TEXT NOT NULL,
		is_dir     INTEGER NOT NULL DEFAULT 0,
		size       INTEGER NOT NULL DEFAULT 0,
		actor      TEXT NOT NULL DEFAULT '',
		deleted_at INTEGER NOT NULL
	);
	CREATE INDEX trash_root ON trash(root_path, deleted_at);`,
	// v6: when a link was first opened, so "first opened" is announced once and survives restarts. Links that were
	// opened before this version get their first recorded visit, not 0, so they are not announced as new.
	`ALTER TABLE links ADD COLUMN opened_at INTEGER NOT NULL DEFAULT 0;` + backfillOpenedSQL,
	// v7: what a link tells and asks of its customer: a message shown on the page, the kinds of file an upload
	// may be (comma-separated, normalised extensions; empty = any) and the largest single file (0 = no limit).
	`ALTER TABLE links ADD COLUMN message TEXT NOT NULL DEFAULT '';
	ALTER TABLE links ADD COLUMN allowed_types TEXT NOT NULL DEFAULT '';
	ALTER TABLE links ADD COLUMN max_file_bytes INTEGER NOT NULL DEFAULT 0;`,
	// v8: download limits. max_downloads is how many files a link may serve (0 = no limit), used_downloads how many
	// have been claimed. A claim is held by a session (credential) for one file and is what lets that session's
	// parallel and resumed requests finish after the last allowed download has been used.
	`ALTER TABLE links ADD COLUMN max_downloads INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE links ADD COLUMN used_downloads INTEGER NOT NULL DEFAULT 0;
	CREATE TABLE download_claims (
		link_id    INTEGER NOT NULL REFERENCES links(id) ON DELETE CASCADE,
		credential TEXT NOT NULL,
		path       TEXT NOT NULL,
		created_at INTEGER NOT NULL,
		PRIMARY KEY (link_id, credential, path)
	);`,
}

const backfillOpenedSQL = `UPDATE links SET opened_at = (SELECT MIN(ts) FROM audit WHERE link_id = links.id AND event = 'session_start')
	WHERE EXISTS (SELECT 1 FROM audit WHERE link_id = links.id AND event = 'session_start');`

func backfillOpened(db *sql.DB) error {
	_, err := db.Exec(backfillOpenedSQL)
	return err
}

func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // SQLite: one writer; keeps semantics simple
	if err := migrate(db); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db}, nil
}

func migrate(db *sql.DB) error {
	var v int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		return err
	}
	if v > len(migrations) {
		return fmt.Errorf("database is from a newer dropbridge (schema %d > %d)", v, len(migrations))
	}
	for ; v < len(migrations); v++ {
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(migrations[v]); err != nil {
			tx.Rollback()
			return fmt.Errorf("migrate to v%d: %w", v+1, err)
		}
		if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, v+1)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) Close() error { return s.db.Close() }

// DB exposes the underlying handle for tests.
func (s *Store) DB() *sql.DB { return s.db }

func (s *Store) Setting(key string) (string, bool, error) {
	var v string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key=?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return v, err == nil, err
}

func (s *Store) SetSetting(key, value string) error {
	_, err := s.db.Exec(`INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}

func (s *Store) AddRoot(name, path string, readOnly bool) (Root, error) {
	now := time.Now().UTC().Truncate(time.Second)
	ro := 0
	if readOnly {
		ro = 1
	}
	res, err := s.db.Exec(`INSERT INTO roots(name,path,read_only,created_at) VALUES(?,?,?,?)`, name, path, ro, now.Unix())
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return Root{}, ErrExists
		}
		return Root{}, err
	}
	id, _ := res.LastInsertId()
	return Root{ID: id, Name: name, Path: path, ReadOnly: readOnly, Created: now}, nil
}

func (s *Store) ListRoots() ([]Root, error) {
	rows, err := s.db.Query(`SELECT id,name,path,read_only,created_at FROM roots ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Root{}
	for rows.Next() {
		var r Root
		var ro, ts int64
		if err := rows.Scan(&r.ID, &r.Name, &r.Path, &ro, &ts); err != nil {
			return nil, err
		}
		r.ReadOnly, r.Created = ro != 0, time.Unix(ts, 0).UTC()
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) DeleteRoot(id int64) error {
	res, err := s.db.Exec(`DELETE FROM roots WHERE id=?`, id)
	if err != nil {
		if strings.Contains(err.Error(), "FOREIGN KEY") {
			return ErrInUse
		}
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
