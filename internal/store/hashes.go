package store

import (
	"database/sql"
	"errors"
	"time"
)

// FileHash is the SHA-256 of a file stored by an upload. SHA256 is empty while it is still being computed.
type FileHash struct {
	LinkID  int64
	RelPath string
	Size    int64
	SHA256  string
}

func (s *Store) AddPendingHash(linkID int64, rel string, size int64) error {
	_, err := s.db.Exec(`INSERT OR REPLACE INTO file_hashes (link_id, rel_path, size, sha256, created_at) VALUES (?,?,?,'',?)`,
		linkID, rel, size, time.Now().Unix())
	return err
}

func (s *Store) SetHash(linkID int64, rel, sum string) error {
	_, err := s.db.Exec(`UPDATE file_hashes SET sha256 = ? WHERE link_id = ? AND rel_path = ?`, sum, linkID, rel)
	return err
}

func (s *Store) HashFor(linkID int64, rel string) (FileHash, error) {
	h := FileHash{LinkID: linkID, RelPath: rel}
	err := s.db.QueryRow(`SELECT size, sha256 FROM file_hashes WHERE link_id = ? AND rel_path = ?`, linkID, rel).Scan(&h.Size, &h.SHA256)
	if errors.Is(err, sql.ErrNoRows) {
		return h, ErrNotFound
	}
	return h, err
}

func (s *Store) DeleteHash(linkID int64, rel string) error {
	_, err := s.db.Exec(`DELETE FROM file_hashes WHERE link_id = ? AND rel_path = ?`, linkID, rel)
	return err
}

func (s *Store) PendingHashes() ([]FileHash, error) {
	rows, err := s.db.Query(`SELECT link_id, rel_path, size FROM file_hashes WHERE sha256 = '' ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []FileHash
	for rows.Next() {
		var h FileHash
		if err := rows.Scan(&h.LinkID, &h.RelPath, &h.Size); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// Checksum is one recorded upload with its SHA-256 (empty while it is still being computed).
type Checksum struct {
	RelPath string
	Size    int64
	SHA256  string
	Created time.Time
}

// ChecksumsForLink lists what arrived through a link, oldest first: the data for a checksum list the administrator
// can check the files against.
func (s *Store) ChecksumsForLink(linkID int64) ([]Checksum, error) {
	rows, err := s.db.Query(`SELECT rel_path, size, sha256, created_at FROM file_hashes WHERE link_id = ? ORDER BY created_at, id`, linkID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Checksum
	for rows.Next() {
		var c Checksum
		var at int64
		if err := rows.Scan(&c.RelPath, &c.Size, &c.SHA256, &at); err != nil {
			return nil, err
		}
		c.Created = fromUnix(at)
		out = append(out, c)
	}
	return out, rows.Err()
}
