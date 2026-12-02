package store

import (
	"database/sql"
	"errors"
	"time"
)

// TrashRow records one thing the administrator deleted. The bytes stay on disk, in the share's trash folder,
// until the row expires or is purged.
type TrashRow struct {
	ID        string    `json:"id"` // also the slot's name on disk
	RootPath  string    `json:"-"`
	OrigPath  string    `json:"origPath"`
	Name      string    `json:"name"`
	Dir       bool      `json:"dir"`
	Size      int64     `json:"size"`
	Actor     string    `json:"actor"`
	DeletedAt time.Time `json:"deletedAt"`
}

func (s *Store) AddTrash(r TrashRow) error {
	dir := 0
	if r.Dir {
		dir = 1
	}
	_, err := s.db.Exec(`INSERT INTO trash (id, root_path, orig_path, name, is_dir, size, actor, deleted_at) VALUES (?,?,?,?,?,?,?,?)`,
		r.ID, r.RootPath, r.OrigPath, r.Name, dir, r.Size, r.Actor, r.DeletedAt.Unix())
	return err
}

const trashCols = `id, root_path, orig_path, name, is_dir, size, actor, deleted_at`

func scanTrash(sc scanner) (TrashRow, error) {
	var r TrashRow
	var dir int
	var ts int64
	if err := sc.Scan(&r.ID, &r.RootPath, &r.OrigPath, &r.Name, &dir, &r.Size, &r.Actor, &ts); err != nil {
		return TrashRow{}, err
	}
	r.Dir, r.DeletedAt = dir != 0, time.Unix(ts, 0).UTC()
	return r, nil
}

func (s *Store) queryTrash(where string, args ...any) ([]TrashRow, error) {
	rows, err := s.db.Query(`SELECT `+trashCols+` FROM trash `+where+` ORDER BY deleted_at DESC, id DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TrashRow{}
	for rows.Next() {
		r, err := scanTrash(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ListTrash returns a share's trash, newest first.
func (s *Store) ListTrash(rootPath string) ([]TrashRow, error) {
	return s.queryTrash(`WHERE root_path = ?`, rootPath)
}

// ExpiredTrash returns every row deleted before t, across all shares, including shares that were since removed.
func (s *Store) ExpiredTrash(t time.Time) ([]TrashRow, error) {
	return s.queryTrash(`WHERE deleted_at < ?`, t.Unix())
}

func (s *Store) GetTrash(id string) (TrashRow, error) {
	r, err := scanTrash(s.db.QueryRow(`SELECT `+trashCols+` FROM trash WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return TrashRow{}, ErrNotFound
	}
	return r, err
}

func (s *Store) DeleteTrash(id string) error {
	_, err := s.db.Exec(`DELETE FROM trash WHERE id = ?`, id)
	return err
}
