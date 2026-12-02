package store

import (
	"database/sql"
	"errors"
	"strings"
	"time"
)

var (
	ErrBadMode        = errors.New("invalid link mode")
	ErrModeNotAllowed = errors.New("link mode exceeds the folder's permission")
	ErrQuota          = errors.New("upload quota exceeded")
	ErrInUse          = errors.New("in use")
	ErrRevoked        = errors.New("link is revoked")
)

type Mode string

const (
	ModeDownload Mode = "download"
	ModeUpload   Mode = "upload"
	ModeBoth     Mode = "both"
)

type LinkState string

const (
	StateActive  LinkState = "active"
	StateExpired LinkState = "expired"
	StateRevoked LinkState = "revoked"
)

type Link struct {
	ID            int64     `json:"id"`
	Token         string    `json:"token"`
	Label         string    `json:"label"`
	RootID        int64     `json:"rootId"`
	Subpath       string    `json:"subpath"`
	Mode          Mode      `json:"mode"`
	PasswordHash  string    `json:"-"`
	HasPassword   bool      `json:"hasPassword"`
	ExpiresAt     time.Time `json:"expiresAt"` // zero = never
	MaxBytes      int64     `json:"maxBytes"`  // 0 = unlimited
	UsedBytes     int64     `json:"usedBytes"`
	RateKbps      int64     `json:"rateKbps"`      // 0 = unlimited
	Message       string    `json:"message"`       // shown to the customer on the page
	AllowedTypes  string    `json:"allowedTypes"`  // normalised, comma-separated; empty = any kind of file
	MaxFileBytes  int64     `json:"maxFileBytes"`  // largest single upload; 0 = no limit
	MaxDownloads  int64     `json:"maxDownloads"`  // files the link may serve in all; 0 = no limit (1 = a one-time link)
	UsedDownloads int64     `json:"usedDownloads"` // how many have been claimed so far
	Created       time.Time `json:"created"`
	Revoked       bool      `json:"revoked"`
}

type NewLink struct {
	Token        string
	Label        string
	RootID       int64
	Subpath      string
	Mode         Mode
	PasswordHash string
	ExpiresAt    time.Time
	MaxBytes     int64
	RateKbps     int64
	Message      string
	AllowedTypes string // already normalised (NormalizeTypes)
	MaxFileBytes int64
	MaxDownloads int64
}

// State reports whether the link may currently be used.
func (l Link) State(now time.Time) LinkState {
	switch {
	case l.Revoked:
		return StateRevoked
	case !l.ExpiresAt.IsZero() && !now.Before(l.ExpiresAt):
		return StateExpired
	}
	return StateActive
}

// CanUpload / CanDownload apply the root's read-only flag at request time, so a
// root that becomes read-only after the link was made cannot be written to.
func (l Link) CanUpload(r Root) bool {
	return !r.ReadOnly && (l.Mode == ModeUpload || l.Mode == ModeBoth)
}
func (l Link) CanDownload(r Root) bool { return l.Mode == ModeDownload || l.Mode == ModeBoth }

func validMode(m Mode) bool { return m == ModeDownload || m == ModeUpload || m == ModeBoth }

func unix(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}

func fromUnix(n int64) time.Time {
	if n == 0 {
		return time.Time{}
	}
	return time.Unix(n, 0).UTC()
}

func (s *Store) CreateLink(n NewLink) (Link, error) {
	if !validMode(n.Mode) {
		return Link{}, ErrBadMode
	}
	var ro int
	err := s.db.QueryRow(`SELECT read_only FROM roots WHERE id=?`, n.RootID).Scan(&ro)
	if errors.Is(err, sql.ErrNoRows) {
		return Link{}, ErrNotFound
	} else if err != nil {
		return Link{}, err
	}
	if ro != 0 && n.Mode != ModeDownload {
		return Link{}, ErrModeNotAllowed
	}
	now := time.Now().UTC().Truncate(time.Second)
	res, err := s.db.Exec(`INSERT INTO links(token,label,root_id,subpath,mode,password_hash,expires_at,max_bytes,rate_kbps,created_at,message,allowed_types,max_file_bytes,max_downloads)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, n.Token, n.Label, n.RootID, n.Subpath, string(n.Mode), n.PasswordHash, unix(n.ExpiresAt), n.MaxBytes, n.RateKbps, now.Unix(), n.Message, n.AllowedTypes, n.MaxFileBytes, n.MaxDownloads)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return Link{}, ErrExists
		}
		return Link{}, err
	}
	id, _ := res.LastInsertId()
	return Link{ID: id, Token: n.Token, Label: n.Label, RootID: n.RootID, Subpath: n.Subpath, Mode: n.Mode,
		PasswordHash: n.PasswordHash, HasPassword: n.PasswordHash != "", ExpiresAt: n.ExpiresAt.UTC(),
		MaxBytes: n.MaxBytes, RateKbps: n.RateKbps, Created: now, Message: n.Message, AllowedTypes: n.AllowedTypes, MaxFileBytes: n.MaxFileBytes, MaxDownloads: n.MaxDownloads}, nil
}

const linkCols = `l.id,l.token,l.label,l.root_id,l.subpath,l.mode,l.password_hash,l.expires_at,l.max_bytes,l.used_bytes,l.rate_kbps,l.created_at,l.revoked_at,l.message,l.allowed_types,l.max_file_bytes,l.max_downloads,l.used_downloads`

type scanner interface{ Scan(...any) error }

func scanLink(sc scanner) (Link, error) {
	var l Link
	var mode string
	var exp, created, revoked int64
	if err := sc.Scan(&l.ID, &l.Token, &l.Label, &l.RootID, &l.Subpath, &mode, &l.PasswordHash, &exp, &l.MaxBytes, &l.UsedBytes, &l.RateKbps, &created, &revoked, &l.Message, &l.AllowedTypes, &l.MaxFileBytes, &l.MaxDownloads, &l.UsedDownloads); err != nil {
		return Link{}, err
	}
	l.Mode, l.HasPassword = Mode(mode), l.PasswordHash != ""
	l.ExpiresAt, l.Created, l.Revoked = fromUnix(exp), fromUnix(created), revoked != 0
	return l, nil
}

const joinedCols = `SELECT ` + linkCols + `, r.id,r.name,r.path,r.read_only,r.created_at FROM links l JOIN roots r ON r.id=l.root_id`

func scanJoined(row *sql.Row) (Link, Root, error) {
	var l Link
	var r Root
	var mode string
	var exp, created, revoked, rro, rts int64
	err := row.Scan(&l.ID, &l.Token, &l.Label, &l.RootID, &l.Subpath, &mode, &l.PasswordHash, &exp, &l.MaxBytes, &l.UsedBytes, &l.RateKbps, &created, &revoked, &l.Message, &l.AllowedTypes, &l.MaxFileBytes, &l.MaxDownloads, &l.UsedDownloads,
		&r.ID, &r.Name, &r.Path, &rro, &rts)
	if errors.Is(err, sql.ErrNoRows) {
		return Link{}, Root{}, ErrNotFound
	} else if err != nil {
		return Link{}, Root{}, err
	}
	l.Mode, l.HasPassword = Mode(mode), l.PasswordHash != ""
	l.ExpiresAt, l.Created, l.Revoked = fromUnix(exp), fromUnix(created), revoked != 0
	r.ReadOnly, r.Created = rro != 0, fromUnix(rts)
	return l, r, nil
}

// LinkByToken returns the link and its root, regardless of link state; callers
// must check Link.State.
func (s *Store) LinkByToken(token string) (Link, Root, error) {
	return scanJoined(s.db.QueryRow(joinedCols+` WHERE l.token=?`, token))
}

func (s *Store) LinkByID(id int64) (Link, Root, error) {
	return scanJoined(s.db.QueryRow(joinedCols+` WHERE l.id=?`, id))
}

func (s *Store) ListLinks() ([]Link, error) {
	rows, err := s.db.Query(`SELECT ` + linkCols + ` FROM links l ORDER BY l.created_at DESC, l.id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Link{}
	for rows.Next() {
		l, err := scanLink(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func (s *Store) RevokeLink(id int64) error {
	res, err := s.db.Exec(`UPDATE links SET revoked_at=? WHERE id=? AND revoked_at=0`, time.Now().Unix(), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		var one int
		if err := s.db.QueryRow(`SELECT 1 FROM links WHERE id=?`, id).Scan(&one); err != nil {
			return ErrNotFound
		}
	}
	return nil
}

// ReserveBytes atomically adds n to the link's used bytes unless that would
// exceed max_bytes (0 = unlimited).
func (s *Store) ReserveBytes(id, n int64) error {
	res, err := s.db.Exec(`UPDATE links SET used_bytes=used_bytes+? WHERE id=? AND (max_bytes=0 OR used_bytes+?<=max_bytes)`, n, id, n)
	if err != nil {
		return err
	}
	if c, _ := res.RowsAffected(); c == 0 {
		return ErrQuota
	}
	return nil
}

func (s *Store) ReleaseBytes(id, n int64) error {
	_, err := s.db.Exec(`UPDATE links SET used_bytes=MAX(0,used_bytes-?) WHERE id=?`, n, id)
	return err
}

func (s *Store) DeleteRootAndLinks(id int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM download_claims WHERE link_id IN (SELECT id FROM links WHERE root_id=?)`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM links WHERE root_id=?`, id); err != nil {
		return err
	}
	res, err := tx.Exec(`DELETE FROM roots WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}

// LinkUpdate changes an existing link. A nil field is left alone; PasswordHash "" removes the password and a
// zero ExpiresAt removes the expiry. Which folder a link points at, its sub-folder and its token cannot change.
type LinkUpdate struct {
	Label        *string
	Mode         *Mode
	PasswordHash *string
	ExpiresAt    *time.Time
	MaxBytes     *int64
	RateKbps     *int64
	Message      *string
	AllowedTypes *string
	MaxFileBytes *int64
	MaxDownloads *int64 // UpdateLink never writes the count: a claim taken at the same moment must not be lost
}

// UpdateLink applies u with the same rules as CreateLink (a read-only folder keeps download-only links) and
// returns the link as stored. A revoked link cannot be edited.
func (s *Store) UpdateLink(id int64, u LinkUpdate) (Link, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return Link{}, err
	}
	defer tx.Rollback()
	l, root, err := scanJoined(tx.QueryRow(joinedCols+` WHERE l.id=?`, id))
	if err != nil {
		return Link{}, err
	}
	if l.Revoked {
		return Link{}, ErrRevoked
	}
	if u.Label != nil {
		l.Label = *u.Label
	}
	if u.Mode != nil {
		if !validMode(*u.Mode) {
			return Link{}, ErrBadMode
		}
		l.Mode = *u.Mode
	}
	if l.Mode != ModeDownload && root.ReadOnly {
		return Link{}, ErrModeNotAllowed
	}
	if u.PasswordHash != nil {
		l.PasswordHash, l.HasPassword = *u.PasswordHash, *u.PasswordHash != ""
	}
	if u.ExpiresAt != nil {
		l.ExpiresAt = u.ExpiresAt.UTC()
	}
	if u.MaxBytes != nil {
		l.MaxBytes = *u.MaxBytes
	}
	if u.RateKbps != nil {
		l.RateKbps = *u.RateKbps
	}
	if u.Message != nil {
		l.Message = *u.Message
	}
	if u.AllowedTypes != nil {
		l.AllowedTypes = *u.AllowedTypes
	}
	if u.MaxFileBytes != nil {
		l.MaxFileBytes = *u.MaxFileBytes
	}
	if u.MaxDownloads != nil {
		l.MaxDownloads = *u.MaxDownloads
	}
	if _, err := tx.Exec(`UPDATE links SET label=?, mode=?, password_hash=?, expires_at=?, max_bytes=?, rate_kbps=?, message=?, allowed_types=?, max_file_bytes=?, max_downloads=? WHERE id=?`,
		l.Label, string(l.Mode), l.PasswordHash, unix(l.ExpiresAt), l.MaxBytes, l.RateKbps, l.Message, l.AllowedTypes, l.MaxFileBytes, l.MaxDownloads, id); err != nil {
		return Link{}, err
	}
	return l, tx.Commit()
}

// MarkOpened records the link's first visit. It reports true for exactly one caller, however many arrive at once.
func (s *Store) MarkOpened(id int64, at time.Time) (bool, error) {
	res, err := s.db.Exec(`UPDATE links SET opened_at=? WHERE id=? AND opened_at=0`, at.Unix(), id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// Exhausted reports that a limited link has served all the downloads it was allowed.
func (l Link) Exhausted() bool { return l.MaxDownloads > 0 && l.UsedDownloads >= l.MaxDownloads }
