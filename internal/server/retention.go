package server

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/doccaz/dropbridge/internal/files"
	"github.com/doccaz/dropbridge/internal/store"
)

// Retention deletes what customers uploaded once it is old enough, and forgets the addresses they came from. It is
// opt-in (both off by default) and built to keep a file whenever there is any doubt:
//
//   - It only ever considers files that arrived through an upload, from the record made when the upload completed
//     (store.UploadedBefore). A file the administrator placed has no record and is never touched.
//   - It deletes a file only if it is still exactly what arrived: a plain file (never a link), the size on record, and
//     not written after the upload completed. Anything else is left in place and its record is dropped.
//   - It skips read-only shares and shares it cannot open (an unmounted network share), and keeps their records.
//   - It never removes folders: another link may point at one, and the administrator may have made it.
//   - It works through an os.Root confined to the link's folder, so no stored path can reach outside it.

// RetentionConfig is one sweep's settings. UploadsAfter 0 means retention is off; DryRun only counts.
type RetentionConfig struct {
	UploadsAfter time.Duration
	DryRun       bool
	Now          time.Time
	MaxFiles     int // at most this many records per sweep (default 100000); the rest wait for the next one
}

type RetentionResult struct {
	Deleted     int   // files removed
	WouldDelete int   // dry run: files that would be removed
	Bytes       int64 // size of what was (or would be) removed
	Modified    int   // changed since they arrived: kept, record dropped
	Missing     int   // already gone: record dropped
	Skipped     int   // read-only share: kept, with its record
	Errors      int   // could not be checked or removed: kept, with the record, to try again
}

// graceAfterUpload is how long after the recorded time a file's own write time may be and still count as the upload
// (the record is made just after the last chunk is written and the file renamed into place).
const graceAfterUpload = time.Minute

// SweepRetention deletes expired uploads. It reads the records first and then works on files, never holding the
// database open while it does.
func SweepRetention(ctx context.Context, st *store.Store, c RetentionConfig) (RetentionResult, error) {
	var res RetentionResult
	if c.UploadsAfter <= 0 {
		return res, nil
	}
	if c.Now.IsZero() {
		c.Now = time.Now()
	}
	limit := c.MaxFiles
	if limit <= 0 {
		limit = 100000
	}
	due, err := st.UploadedBefore(c.Now.Add(-c.UploadsAfter), limit)
	if err != nil {
		return res, err
	}
	type key struct{ root, sub string }
	spaces := map[key]*files.Space{}
	failed := map[key]bool{}
	defer func() {
		for _, sp := range spaces {
			sp.Close()
		}
	}()
	for _, f := range due {
		if ctx.Err() != nil {
			break
		}
		if f.ReadOnly {
			res.Skipped++
			continue
		}
		rel, err := files.CleanRel(f.RelPath)
		if err != nil || rel == "" {
			st.DeleteHash(f.LinkID, f.RelPath) // not a name we would ever have stored: nothing to act on
			continue
		}
		k := key{f.RootPath, f.Subpath}
		sp := spaces[k]
		if sp == nil && !failed[k] {
			if sp, err = files.Open(f.RootPath, f.Subpath); err != nil {
				failed[k] = true
			} else {
				spaces[k] = sp
			}
		}
		if sp == nil {
			res.Errors++ // the share is not there (an unmounted network share, say): keep the record
			continue
		}
		info, err := sp.StatRegular(rel)
		switch {
		case errors.Is(err, files.ErrNotFound):
			res.Missing++
			st.DeleteHash(f.LinkID, f.RelPath)
			continue
		case errors.Is(err, files.ErrNotRegular):
			res.Modified++ // a link or a folder is there now: not what arrived
			st.DeleteHash(f.LinkID, f.RelPath)
			continue
		case err != nil:
			res.Errors++
			continue
		}
		if info.Size() != f.Size || info.ModTime().After(f.Created.Add(graceAfterUpload)) {
			res.Modified++
			st.DeleteHash(f.LinkID, f.RelPath)
			continue
		}
		if c.DryRun {
			res.WouldDelete++
			res.Bytes += info.Size()
			continue
		}
		switch err := sp.RemoveRegular(rel); {
		case err == nil:
			res.Deleted++
			res.Bytes += info.Size()
			st.DeleteHash(f.LinkID, f.RelPath)
			if err := st.AddAudit(store.AuditEvent{Time: c.Now, LinkID: f.LinkID, Event: "retention_delete", Detail: rel, Bytes: info.Size(), Actor: "retention"}); err != nil {
				log.Printf("retention: audit: %v", err)
			}
		case errors.Is(err, files.ErrNotFound):
			res.Missing++
			st.DeleteHash(f.LinkID, f.RelPath)
		default:
			res.Errors++
			log.Printf("retention: %s: %v", rel, err)
		}
	}
	return res, nil
}
