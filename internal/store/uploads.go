package store

import (
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"time"
)

type Upload struct {
	ID        string
	LinkID    int64
	ResumeKey string
	RelPath   string
	Size      int64
	ChunkSize int64
	Received  []byte // bitmap, one bit per chunk
	Created   time.Time
	Updated   time.Time
}

type NewUpload struct {
	ID        string
	LinkID    int64
	ResumeKey string
	RelPath   string
	Size      int64
	ChunkSize int64
}

func (u Upload) NumChunks() int {
	if u.Size <= 0 {
		return 0
	}
	return int((u.Size + u.ChunkSize - 1) / u.ChunkSize)
}

func (u Upload) Has(n int) bool {
	return n >= 0 && n < u.NumChunks() && n/8 < len(u.Received) && u.Received[n/8]&(1<<(n%8)) != 0
}

func (u Upload) Missing() []int {
	out := []int{}
	for i := 0; i < u.NumChunks(); i++ {
		if !u.Has(i) {
			out = append(out, i)
		}
	}
	return out
}

func (u Upload) Complete() bool { return len(u.Missing()) == 0 }

func (s *Store) CreateUpload(n NewUpload) (Upload, error) {
	u := Upload{ID: n.ID, LinkID: n.LinkID, ResumeKey: n.ResumeKey, RelPath: n.RelPath, Size: n.Size, ChunkSize: n.ChunkSize}
	u.Received = make([]byte, (u.NumChunks()+7)/8)
	now := time.Now().UTC().Truncate(time.Second)
	u.Created, u.Updated = now, now
	_, err := s.db.Exec(`INSERT INTO uploads(id,link_id,resume_key,rel_path,size,chunk_size,received,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?)`,
		u.ID, u.LinkID, u.ResumeKey, u.RelPath, u.Size, u.ChunkSize, u.Received, now.Unix(), now.Unix())
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return Upload{}, ErrExists
		}
		return Upload{}, err
	}
	return u, nil
}

const uploadCols = `id,link_id,resume_key,rel_path,size,chunk_size,received,created_at,updated_at`

func scanUpload(sc scanner) (Upload, error) {
	var u Upload
	var c, up int64
	if err := sc.Scan(&u.ID, &u.LinkID, &u.ResumeKey, &u.RelPath, &u.Size, &u.ChunkSize, &u.Received, &c, &up); err != nil {
		return Upload{}, err
	}
	u.Created, u.Updated = fromUnix(c), fromUnix(up)
	return u, nil
}

func (s *Store) UploadByID(id string, linkID int64) (Upload, error) {
	u, err := scanUpload(s.db.QueryRow(`SELECT `+uploadCols+` FROM uploads WHERE id=? AND link_id=?`, id, linkID))
	if errors.Is(err, sql.ErrNoRows) {
		return Upload{}, ErrNotFound
	}
	return u, err
}

func (s *Store) UploadByKey(linkID int64, key string) (Upload, error) {
	u, err := scanUpload(s.db.QueryRow(`SELECT `+uploadCols+` FROM uploads WHERE link_id=? AND resume_key=?`, linkID, key))
	if errors.Is(err, sql.ErrNoRows) {
		return Upload{}, ErrNotFound
	}
	return u, err
}

// MarkChunk records chunk n as received (idempotent) and refreshes updated_at.
func (s *Store) MarkChunk(id string, n int) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	u, err := scanUpload(tx.QueryRow(`SELECT `+uploadCols+` FROM uploads WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if n < 0 || n >= u.NumChunks() {
		return ErrNotFound
	}
	u.Received[n/8] |= 1 << (n % 8)
	if _, err := tx.Exec(`UPDATE uploads SET received=?, updated_at=? WHERE id=?`, u.Received, time.Now().Unix(), id); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) DeleteUpload(id string) error {
	res, err := s.db.Exec(`DELETE FROM uploads WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// StaleUploads returns sessions with no activity since before.
func (s *Store) StaleUploads(before time.Time) ([]Upload, error) {
	rows, err := s.db.Query(`SELECT `+uploadCols+` FROM uploads WHERE updated_at < ? ORDER BY updated_at`, before.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Upload{}
	for rows.Next() {
		u, err := scanUpload(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// PendingBytes is how much room the unfinished uploads still need, per folder they are staged in (the share's
// path joined with the link's subfolder). Staging files are sparse, so the disk does not shrink as they are
// created: only the chunks that have not arrived yet are counted, the arrived ones are already on the disk.
func (s *Store) PendingBytes() (map[string]int64, error) {
	rows, err := s.db.Query(`SELECT u.size, u.chunk_size, u.received, r.path, l.subpath FROM uploads u
		JOIN links l ON l.id = u.link_id JOIN roots r ON r.id = l.root_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		u := Upload{}
		var root, sub string
		if err := rows.Scan(&u.Size, &u.ChunkSize, &u.Received, &root, &sub); err != nil {
			return nil, err
		}
		left := u.Size
		for i := 0; i < u.NumChunks(); i++ {
			if u.Has(i) {
				left -= min(u.ChunkSize, u.Size-int64(i)*u.ChunkSize)
			}
		}
		if left > 0 {
			out[filepath.Join(root, sub)] += left
		}
	}
	return out, rows.Err()
}
