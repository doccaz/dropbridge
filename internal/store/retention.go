package store

import "time"

// UploadedFile is a file that arrived through an upload, as recorded when the upload completed. It is the only record
// of what retention may delete: a file nobody uploaded through dropbridge has no row here and is never touched.
type UploadedFile struct {
	LinkID   int64
	RelPath  string // relative to the link's folder
	Size     int64
	Created  time.Time // when the upload completed
	RootPath string    // the share's folder on disk
	Subpath  string    // the link's sub-folder inside it (fixed for the life of the link)
	ReadOnly bool
}

// UploadedBefore returns up to limit recorded uploads that completed before the cutoff, oldest first. It reads and
// returns: nothing is held open, because the caller then works on files, which can be slow.
func (s *Store) UploadedBefore(before time.Time, limit int) ([]UploadedFile, error) {
	rows, err := s.db.Query(`SELECT h.link_id, h.rel_path, h.size, h.created_at, r.path, l.subpath, r.read_only
		FROM file_hashes h JOIN links l ON l.id = h.link_id JOIN roots r ON r.id = l.root_id
		WHERE h.created_at < ? ORDER BY h.created_at, h.id LIMIT ?`, before.Unix(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []UploadedFile
	for rows.Next() {
		var f UploadedFile
		var created, ro int64
		if err := rows.Scan(&f.LinkID, &f.RelPath, &f.Size, &created, &f.RootPath, &f.Subpath, &ro); err != nil {
			return nil, err
		}
		f.Created, f.ReadOnly = fromUnix(created), ro != 0
		out = append(out, f)
	}
	return out, rows.Err()
}

// ForgetIPs blanks the client address in every activity-log entry older than the cutoff and says how many it
// changed. The events themselves stay (what happened, to which file, how big), only who from is forgotten.
func (s *Store) ForgetIPs(before time.Time) (int64, error) {
	res, err := s.db.Exec(`UPDATE audit SET ip = '' WHERE ts < ? AND ip <> ''`, before.Unix())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
