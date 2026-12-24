package server

import (
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/doccaz/dropbridge/internal/files"
	"github.com/doccaz/dropbridge/internal/store"
)

// A direct link is a signed address for ONE file, that works without a cookie, so that a script on a server can
// fetch it (curl -C -, aria2c). It is a credential: it is signed with its own domain prefix (so a session cookie
// can never pass as one, nor the reverse), bound to the link, the file, an end time and the link's password
// fingerprint, and every request re-checks the link the same way a session does (liveLink). It is never logged.
//
// token = linkID.expiry.fingerprint.base64url(path).signature   (all URL-safe)

func (p *public) signDirect(payload string) string { return p.sign("dl1:" + payload) }

func (p *public) directToken(l store.Link, rel string, exp time.Time) string {
	payload := fmt.Sprintf("%d.%d.%s.%s", l.ID, exp.Unix(), p.sessionFingerprint(l), base64.RawURLEncoding.EncodeToString([]byte(rel)))
	return payload + "." + p.signDirect(payload)
}

// directMinutes is what the page is told: how long a direct link may live, or 0 when the page should not offer them.
func (p *public) directMinutes(s *session) int {
	if p.DirectMax <= 0 || !s.link.CanDownload(s.root) || s.link.MaxDownloads > 0 {
		return 0
	}
	return int(p.DirectMax / time.Minute)
}

// verifyDirect returns the link, its folder and the file a token is for, or ok=false for any reason at all.
func (p *public) verifyDirect(token string) (l store.Link, root store.Root, rel string, ok bool) {
	if p.DirectMax <= 0 { // switched off: links already handed out stop too
		return
	}
	i := strings.LastIndex(token, ".")
	if i < 0 {
		return
	}
	payload, mac := token[:i], token[i+1:]
	if subtle.ConstantTimeCompare([]byte(p.signDirect(payload)), []byte(mac)) != 1 {
		return
	}
	parts := strings.Split(payload, ".")
	if len(parts) != 4 {
		return
	}
	id, err1 := strconv.ParseInt(parts[0], 10, 64)
	exp, err2 := strconv.ParseInt(parts[1], 10, 64)
	raw, err3 := base64.RawURLEncoding.DecodeString(parts[3])
	if err1 != nil || err2 != nil || err3 != nil || !p.Now().Before(time.Unix(exp, 0)) {
		return
	}
	l, root, status, _ := p.liveLink(id, parts[2])
	if status != 0 || !l.CanDownload(root) || l.MaxDownloads > 0 { // limited at use time: fail closed
		return
	}
	return l, root, string(raw), true
}

// directCreate makes a direct link for one file the signed-in customer can download.
func (p *public) directCreate(w http.ResponseWriter, r *http.Request, s *session) {
	if p.DirectMax <= 0 {
		http.NotFound(w, r)
		return
	}
	if !s.link.CanDownload(s.root) {
		http.Error(w, "this link does not allow downloads", http.StatusForbidden)
		return
	}
	if s.link.MaxDownloads > 0 { // a mail or chat link scanner that fetches the address would spend the download
		http.Error(w, "direct links are not available on a link with a download limit", http.StatusForbidden)
		return
	}
	var in struct {
		Path    string `json:"path"`
		Minutes int    `json:"minutes"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	rel, err := files.CleanRel(in.Path)
	if err != nil || rel == "" {
		http.Error(w, "invalid file name", http.StatusBadRequest)
		return
	}
	sp, err := s.space()
	if err != nil {
		http.Error(w, "folder unavailable", http.StatusNotFound)
		return
	}
	defer sp.Close()
	f, _, err := sp.OpenFile(rel) // a regular file inside the folder, through the same confinement as a download
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	f.Close()
	life := time.Duration(in.Minutes) * time.Minute
	if life <= 0 {
		life = time.Hour
	}
	life = min(life, p.DirectMax)
	exp := p.Now().Add(life).UTC().Truncate(time.Second)
	if !s.link.ExpiresAt.IsZero() && s.link.ExpiresAt.Before(exp) {
		exp = s.link.ExpiresAt.UTC()
	}
	name := path.Base(rel)
	writeJSON(w, http.StatusOK, map[string]any{
		"path": "/d/" + p.directToken(s.link, rel, exp) + "/" + url.PathEscape(name), "expiresAt": exp, "name": name,
	})
}

// direct serves the file a valid token is for. Everything that can go wrong gets the same plain answer.
func (p *public) direct(w http.ResponseWriter, r *http.Request) {
	l, root, rel, ok := p.verifyDirect(r.PathValue("token"))
	if !ok {
		http.Error(w, msgUnavailable, http.StatusNotFound)
		return
	}
	sp, err := files.Open(root.Path, l.Subpath)
	if err != nil {
		http.Error(w, msgUnavailable, http.StatusNotFound)
		return
	}
	defer sp.Close()
	f, st, err := sp.OpenFile(rel)
	if err != nil {
		http.Error(w, msgUnavailable, http.StatusNotFound)
		return
	}
	defer f.Close()
	name := path.Base(rel) // from the file the token is for; the name in the address is only for show
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(name))
	// a resumed download asks for later parts: record only the request that starts at byte 0, and not HEAD
	if rg := r.Header.Get("Range"); r.Method == http.MethodGet && (rg == "" || strings.HasPrefix(rg, "bytes=0-")) {
		p.downloaded(r, l, "download_direct", rel, rel, st.Size())
	}
	lim := p.Throttle.Link(l.ID, l.RateKbps)
	http.ServeContent(throttledWriter{w, lim.Writer(r.Context(), w)}, r, name, st.ModTime(), f)
}
