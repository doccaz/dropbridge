package store

import (
	"database/sql"
	"errors"
	"time"
)

// ClaimResult is what asking to start a download on a limited link came to.
type ClaimResult int

const (
	ClaimUnlimited ClaimResult = iota // the link has no limit: nothing was counted
	ClaimHeld                         // this session already holds a claim for this file: let it through, whatever its Range
	ClaimNew                          // a download was used up for this session and file
	ClaimLast                         // ... and it was the last one the link allowed
	ClaimRefused                      // none left, and this session has no claim
)

// ClaimDownload decides, in one transaction, whether the credential (a session) may fetch the file. A claim is what a
// download is counted by, not a request: a download is fetched with many ranges and resumed, so everything the same
// session asks for the same file after the first request holds the claim and passes, even when the first request used
// the last allowed download. A request without a claim always takes one, whatever its Range, so starting at a later
// byte is no way around the count. The file must already have been opened, so a missing file spends nothing.
func (s *Store) ClaimDownload(linkID int64, credential, path string, at time.Time) (ClaimResult, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return ClaimRefused, err
	}
	defer tx.Rollback()
	var max, used int64
	if err := tx.QueryRow(`SELECT max_downloads, used_downloads FROM links WHERE id=?`, linkID).Scan(&max, &used); err != nil {
		return ClaimRefused, err
	}
	if max == 0 {
		return ClaimUnlimited, nil
	}
	var one int
	switch err := tx.QueryRow(`SELECT 1 FROM download_claims WHERE link_id=? AND credential=? AND path=?`, linkID, credential, path).Scan(&one); {
	case err == nil:
		return ClaimHeld, nil
	case !errors.Is(err, sql.ErrNoRows):
		return ClaimRefused, err
	}
	res, err := tx.Exec(`UPDATE links SET used_downloads = used_downloads + 1 WHERE id=? AND used_downloads < max_downloads`, linkID)
	if err != nil {
		return ClaimRefused, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ClaimRefused, nil
	}
	if _, err := tx.Exec(`INSERT INTO download_claims(link_id, credential, path, created_at) VALUES(?,?,?,?)`, linkID, credential, path, at.Unix()); err != nil {
		return ClaimRefused, err
	}
	if err := tx.Commit(); err != nil {
		return ClaimRefused, err
	}
	if used+1 >= max {
		return ClaimLast, nil
	}
	return ClaimNew, nil
}
