package server

import (
	"archive/zip"
	"errors"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"

	"github.com/doccaz/dropbridge/internal/files"
)

const (
	defaultMaxZipEntries = 100000
	maxZipDepth          = 32
)

// Formats that are already compressed: storing them avoids burning CPU for nothing.
var storedExt = map[string]bool{".zip": true, ".gz": true, ".xz": true, ".bz2": true, ".zst": true, ".7z": true, ".rar": true,
	".jpg": true, ".jpeg": true, ".png": true, ".gif": true, ".webp": true, ".mp3": true, ".mp4": true, ".mkv": true, ".mov": true,
	".avi": true, ".pdf": true, ".docx": true, ".xlsx": true, ".pptx": true}

var errTooManyFiles = errors.New("too many files")

type zipItem struct {
	rel  string // path inside the folder being downloaded
	size int64
}

// collect lists every file below dir through the confined Space (hidden names and escaping symlinks are
// already filtered out by List).
func collect(sp *files.Space, dir string, limit int) ([]zipItem, error) {
	var out []zipItem
	var walk func(rel, prefix string, depth int) error
	walk = func(rel, prefix string, depth int) error {
		if depth > maxZipDepth {
			return nil
		}
		es, err := sp.List(rel)
		if err != nil {
			return err
		}
		for _, e := range es {
			if e.Dir {
				if err := walk(path.Join(rel, e.Name), prefix+e.Name+"/", depth+1); err != nil {
					return err
				}
				continue
			}
			if len(out) >= limit {
				return errTooManyFiles
			}
			out = append(out, zipItem{rel: prefix + e.Name, size: e.Size})
		}
		return nil
	}
	return out, walk(dir, "", 0)
}

// zipDownload streams a folder as a ZIP. The archive is written on the fly (no temp file, no length announced),
// through the link's throttle, so it works for folders larger than the free disk space.
func (p *public) zipDownload(w http.ResponseWriter, r *http.Request, s *session) {
	if !s.link.CanDownload(s.root) {
		http.Error(w, "this link does not allow downloads", http.StatusForbidden)
		return
	}
	if s.link.MaxDownloads > 0 { // a download limit counts files; a ZIP is many
		http.Error(w, "ZIP downloads are not available on a link with a download limit", http.StatusForbidden)
		return
	}
	sp, err := s.space()
	if err != nil {
		http.Error(w, "folder unavailable", http.StatusNotFound)
		return
	}
	defer sp.Close()
	dir, err := files.CleanRel(r.URL.Query().Get("path"))
	if err != nil {
		http.Error(w, "invalid path", http.StatusBadRequest)
		return
	}
	limit := p.MaxZipEntries
	if limit <= 0 {
		limit = defaultMaxZipEntries
	}
	items, err := collect(sp, dir, limit)
	switch {
	case errors.Is(err, errTooManyFiles):
		http.Error(w, "this folder has too many files to download as one ZIP; download a sub-folder instead", http.StatusRequestEntityTooLarge)
		return
	case err != nil:
		http.Error(w, "not found", http.StatusNotFound)
		return
	}

	name := path.Base(dir)
	if dir == "" {
		name = strings.Map(func(r rune) rune {
			if r < 0x20 || strings.ContainsRune(`/\"`, r) {
				return '_'
			}
			return r
		}, s.link.Label)
		if strings.TrimSpace(name) == "" {
			name = "files"
		}
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(name+".zip"))
	out := &countingWriter{w: throttledWriter{w, s.lim.Writer(r.Context(), w)}}
	zw := zip.NewWriter(out)
	for _, it := range items {
		if r.Context().Err() != nil {
			return
		}
		if err := addToZip(zw, sp, path.Join(dir, it.rel), it); err != nil {
			return // headers are gone; closing the connection mid-stream makes the client see a failed download
		}
	}
	if zw.Close() == nil && r.Method == http.MethodGet {
		p.downloaded(r, s.link, "download_zip", dir, name+".zip", out.n)
	}
}

func addToZip(zw *zip.Writer, sp *files.Space, rel string, it zipItem) error {
	f, st, err := sp.OpenFile(rel)
	if err != nil {
		return nil // vanished or became unreadable since listing: skip it rather than corrupt the archive
	}
	defer f.Close()
	h := &zip.FileHeader{Name: it.rel, Method: zip.Deflate, Modified: st.ModTime()}
	if storedExt[strings.ToLower(path.Ext(it.rel))] {
		h.Method = zip.Store
	}
	fw, err := zw.CreateHeader(h)
	if err != nil {
		return err
	}
	_, err = io.Copy(fw, f)
	return err
}

type countingWriter struct {
	w interface{ Write([]byte) (int, error) }
	n int64
}

func (c *countingWriter) Write(b []byte) (int, error) {
	n, err := c.w.Write(b)
	c.n += int64(n)
	return n, err
}
