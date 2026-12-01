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

const schema = `
CREATE TABLE IF NOT EXISTS settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS roots (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	name       TEXT NOT NULL UNIQUE,
	path       TEXT NOT NULL UNIQUE,
	read_only  INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL
);`

func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // SQLite: one writer; keeps semantics simple
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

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
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
