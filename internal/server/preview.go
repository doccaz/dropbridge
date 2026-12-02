package server

import (
	"net/http"
	"net/url"
	"path"
	"strings"
)

// previewTypes is the complete list of file types that may be shown inline. The Content-Type comes from
// this table, never from the file or the browser's sniffing, and anything that a browser could run or
// render as a page (HTML, SVG, XML, scripts) is deliberately absent: customers' files share our origin.
var previewTypes = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp", ".avif": "image/avif",
	".pdf": "application/pdf",
	".mp4": "video/mp4", ".m4v": "video/mp4", ".webm": "video/webm", ".mov": "video/quicktime",
	".mp3": "audio/mpeg", ".m4a": "audio/mp4", ".ogg": "audio/ogg", ".oga": "audio/ogg", ".wav": "audio/wav", ".flac": "audio/flac",
	".txt": text, ".log": text, ".md": text, ".csv": text, ".tsv": text, ".json": text, ".yaml": text, ".yml": text,
	".ini": text, ".conf": text, ".cfg": text, ".toml": text, ".sh": text, ".py": text, ".go": text, ".diff": text, ".patch": text,
}

const text = "text/plain; charset=utf-8"

func previewType(name string) (string, bool) {
	ct, ok := previewTypes[strings.ToLower(path.Ext(name))]
	return ct, ok
}

// previewCSP locks the response document down. PDFs are the one exception to `sandbox`: browsers refuse
// to run their built-in viewer inside a sandboxed document.
func previewCSP(contentType string) string {
	csp := "default-src 'none'; frame-ancestors 'self'; style-src 'unsafe-inline'; img-src 'self'; media-src 'self'"
	if contentType != "application/pdf" {
		csp += "; sandbox"
	}
	return csp
}

func (p *public) preview(w http.ResponseWriter, r *http.Request, s *session) {
	if !s.link.CanDownload(s.root) {
		http.Error(w, "this link does not allow downloads", http.StatusForbidden)
		return
	}
	if s.link.MaxDownloads > 0 { // a preview serves the whole file, which a download limit must be able to count
		http.Error(w, "previews are not available on a link with a download limit", http.StatusForbidden)
		return
	}
	rel := r.URL.Query().Get("path")
	name := rel[strings.LastIndex(rel, "/")+1:]
	ct, ok := previewType(name)
	if !ok {
		http.Error(w, "this file type cannot be previewed", http.StatusUnsupportedMediaType)
		return
	}
	sp, err := s.space()
	if err != nil {
		http.Error(w, "folder unavailable", http.StatusNotFound)
		return
	}
	defer sp.Close()
	f, st, err := sp.OpenFile(rel)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	defer f.Close()
	h := w.Header()
	h.Set("Content-Type", ct)
	h.Set("Content-Disposition", "inline; filename*=UTF-8''"+url.PathEscape(name))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", previewCSP(ct))
	h.Set("X-Frame-Options", "SAMEORIGIN") // the page frames PDFs; everything else keeps the global DENY
	h.Set("Cache-Control", "private, no-store")
	// a player seeks with many ranges: record the viewing once, at its start
	if rg := r.Header.Get("Range"); rg == "" || strings.HasPrefix(rg, "bytes=0-") {
		p.audit(r, s.link.ID, "preview", rel, st.Size())
	}
	http.ServeContent(throttledWriter{w, s.lim.Writer(r.Context(), w)}, r, name, st.ModTime(), f)
}
