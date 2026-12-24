package server

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/doccaz/dropbridge/internal/auth"
	"github.com/doccaz/dropbridge/internal/files"
	"github.com/doccaz/dropbridge/internal/notify"
	"github.com/doccaz/dropbridge/internal/store"
	"github.com/doccaz/dropbridge/internal/throttle"
	"github.com/doccaz/dropbridge/internal/transfer"
)

const (
	cookieName    = "dbs"
	defaultTTL    = 12 * time.Hour
	maxUploadSize = 8 << 40 // 8 TiB sanity cap
	xhrHeader     = "X-Dropbridge"
)

// msgUnavailable is the one text for unknown, revoked and expired links: the status code differs but the words
// must not reveal whether a token ever existed.
const msgUnavailable = "This link is not available."

type PublicConfig struct {
	Store          *store.Store
	Throttle       *throttle.Group
	SessionKey     []byte // HMAC key for session cookies
	TrustedProxies []netip.Prefix
	UI             http.Handler
	SessionTTL     time.Duration
	Now            func() time.Time
	Attempts       *auth.Limiter // failed password / unknown-token attempts per client IP
	ChunkCap       int64         // optional upper bound on the advertised chunk size (smaller is always safe)
	MaxZipEntries  int           // files allowed in one folder download (default 100000)
	Gate           *Gate         // optional: when closed, /s/* and /api/* are refused (health stays up)
	// MinFree is how much room (bytes) must stay free on the disk after a new upload; 0 switches the guard off.
	MinFree int64
	// Space reports a file system's size and free bytes (ok=false: unknown). Device identifies the file system
	// holding a path. Both default to the real thing; tests replace them.
	Space  func(path string) (total, free int64, ok bool)
	Device func(path string) uint64
	// Notify tells the administrator what happens (nil: nothing is sent).
	Notify *notify.Switch
	// DirectMax is the longest a direct download link may live; 0 turns direct links off (also for ones already handed out).
	DirectMax time.Duration
	// DeleteUploadsAfter is how long uploads are kept (0 = forever); it is only told to customers, the sweep is separate.
	DeleteUploadsAfter time.Duration
}

type public struct {
	PublicConfig
	idle     http.Handler
	onceMu   sync.Mutex
	once     map[string]bool      // alarms already raised and not yet cleared: one notification per crossing
	reportAt map[string]time.Time // when each session last reported a connection test (guarded by onceMu)
	diskMu   sync.Mutex           // makes "is there room" and "reserve it" one step across parallel upload starts
}

func NewPublic(c PublicConfig) http.Handler {
	if c.SessionTTL == 0 {
		c.SessionTTL = defaultTTL
	}
	if c.Now == nil {
		c.Now = time.Now
	}
	if c.Throttle == nil {
		c.Throttle = throttle.NewGroup()
	}
	if c.Space == nil {
		c.Space = newSpaceProbe(func(path string) (int64, int64, error) { return diskSpaceErr(path) }, 3*time.Second, 2*time.Second, time.Now)
	}
	if c.Device == nil {
		c.Device = deviceOf
	}
	if c.Attempts == nil {
		c.Attempts = auth.NewLimiter(10, 10*time.Minute)
	}
	p := &public{PublicConfig: c}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok\n")) })
	mux.HandleFunc("GET /s/{token}", p.page)
	mux.HandleFunc("POST /api/session", p.startSession)
	mux.Handle("GET /api/me", p.sess(p.me))
	mux.Handle("GET /api/files", p.sess(p.list))
	mux.Handle("GET /api/download", p.sess(p.download))
	mux.Handle("POST /api/direct", p.sess(p.directCreate))
	mux.Handle("GET /api/speedtest", p.sess(p.speedGet))
	mux.Handle("POST /api/speedtest", p.sess(p.speedPost))
	mux.Handle("POST /api/speedtest/report", p.sess(p.speedReport))
	// direct links carry their own signature and no cookie; anything else under /d/ is a plain 404, never the app
	mux.HandleFunc("GET /d/{token}/{name...}", p.direct)
	mux.HandleFunc("GET /d/{token}", p.direct)
	mux.HandleFunc("/d/", func(w http.ResponseWriter, r *http.Request) { http.Error(w, msgUnavailable, http.StatusNotFound) })
	mux.Handle("GET /api/preview", p.sess(p.preview))
	mux.Handle("POST /api/uploads", p.sess(p.uploadInit))
	mux.Handle("PUT /api/uploads/{id}/{n}", p.sess(p.uploadChunk))
	mux.Handle("POST /api/uploads/{id}/complete", p.sess(p.uploadComplete))
	mux.Handle("GET /api/zip", p.sess(p.zipDownload))
	mux.Handle("GET /api/hash", p.sess(p.hash))
	mux.Handle("DELETE /api/uploads/{id}", p.sess(p.uploadAbort))
	if c.UI != nil {
		mux.Handle("/", c.UI)
	}
	return headers(p.gated(mux))
}

// gated refuses customer traffic once the gate is closed. /healthz and static assets stay available so
// container health checks keep passing and a closed server does not get restarted in a loop.
func (p *public) gated(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p.Gate != nil && p.Gate.Closed(p.Now()) {
			switch {
			case strings.HasPrefix(r.URL.Path, "/api/"):
				writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "closed"})
				return
			case strings.HasPrefix(r.URL.Path, "/d/"):
				http.Error(w, "This share has been closed.", http.StatusGone)
				return
			case strings.HasPrefix(r.URL.Path, "/s/"):
				if p.UI == nil || r.Method != http.MethodGet {
					http.Error(w, "This share has been closed.", http.StatusGone)
					return
				}
				// the status stays 410, the body is the app so a person sees the same card as at the bare address
				p.page(&fixedStatus{ResponseWriter: w, code: http.StatusGone}, r)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// fixedStatus makes whatever handler writes the body answer with one status code.
type fixedStatus struct {
	http.ResponseWriter
	code  int
	wrote bool
}

func (f *fixedStatus) WriteHeader(int) {
	if !f.wrote {
		f.wrote = true
		f.ResponseWriter.WriteHeader(f.code)
	}
}

func (f *fixedStatus) Write(b []byte) (int, error) {
	f.WriteHeader(0)
	return f.ResponseWriter.Write(b)
}

// audit records an event; a failing audit write is logged but must never fail the customer's request.
func (p *public) audit(r *http.Request, linkID int64, event, detail string, bytes int64) {
	if err := p.Store.AddAudit(store.AuditEvent{Time: p.Now(), LinkID: linkID, IP: p.clientIP(r), Event: event, Detail: detail, Bytes: bytes}); err != nil {
		log.Printf("audit: %v", err)
	}
}

func headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/s/") {
			h.Set("Cache-Control", "no-store")
		} else if strings.HasPrefix(r.URL.Path, "/d/") {
			h.Set("Cache-Control", "private, no-store") // a direct link's address is a credential: nothing may keep a copy of what it serves
		}
		next.ServeHTTP(w, r)
	})
}

// downloaded records that a customer took something, in the activity log and as a notification.
func (p *public) downloaded(r *http.Request, l store.Link, event, detail, name string, bytes int64) {
	p.audit(r, l.ID, event, detail, bytes)
	p.Notify.Notify(notify.Event{Kind: notify.Download, LinkID: l.ID, Link: l.Label, Names: []string{name}, Count: 1, Bytes: bytes})
}

// ---- client identity and sessions -------------------------------------------------

func (p *public) clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		addr = addr.Unmap()
		for _, pre := range p.TrustedProxies {
			if pre.Contains(addr) {
				if v := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); v != "" {
					if a, err := netip.ParseAddr(v); err == nil {
						return a.Unmap().String()
					}
				}
				if v := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-For"), ",")[0]); v != "" {
					if a, err := netip.ParseAddr(v); err == nil {
						return a.Unmap().String()
					}
				}
			}
		}
		return addr.String()
	}
	return host
}

func (p *public) sign(payload string) string {
	m := hmac.New(sha256.New, p.SessionKey)
	m.Write([]byte(payload))
	return hex.EncodeToString(m.Sum(nil))
}

func (p *public) issue(w http.ResponseWriter, r *http.Request, l store.Link) {
	exp := p.Now().Add(p.SessionTTL)
	if !l.ExpiresAt.IsZero() && l.ExpiresAt.Before(exp) {
		exp = l.ExpiresAt
	}
	nonce := make([]byte, 6)
	rand.Read(nonce)
	payload := fmt.Sprintf("%d.%d.%s.%s", l.ID, exp.Unix(), base64.RawURLEncoding.EncodeToString(nonce), p.sessionFingerprint(l))
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: payload + "." + p.sign(payload), Path: "/", Expires: exp,
		HttpOnly: true, SameSite: http.SameSiteStrictMode,
		Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
	})
}

// sessionFingerprint ties a session to the link's current password (or to having none). When the admin sets,
// changes or removes the password the fingerprint changes and every session opened before is refused, so a
// public share made restricted does not leave the people who were already inside with access.
func (p *public) sessionFingerprint(l store.Link) string {
	return p.sign("pw:" + l.PasswordHash)[:12]
}

func (p *public) linkIDFromCookie(r *http.Request) (id int64, fingerprint, nonce string, ok bool) {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return 0, "", "", false
	}
	i := strings.LastIndex(c.Value, ".")
	if i < 0 {
		return 0, "", "", false
	}
	payload, mac := c.Value[:i], c.Value[i+1:]
	if subtle.ConstantTimeCompare([]byte(p.sign(payload)), []byte(mac)) != 1 {
		return 0, "", "", false
	}
	parts := strings.Split(payload, ".")
	if len(parts) != 4 {
		return 0, "", "", false
	}
	id, err1 := strconv.ParseInt(parts[0], 10, 64)
	exp, err2 := strconv.ParseInt(parts[1], 10, 64)
	if err1 != nil || err2 != nil || !p.Now().Before(time.Unix(exp, 0)) {
		return 0, "", "", false
	}
	return id, parts[3], parts[2], true // the nonce is random per sign-in: it identifies this session
}

type session struct {
	link store.Link
	root store.Root
	lim  *throttle.Limits
	cred string // the session's own random id: what a download claim is held by
}

func (s *session) space() (*files.Space, error) { return files.Open(s.root.Path, s.link.Subpath) }

// liveLink is the check every request has to pass, whether it carries a session cookie or a direct link: the link
// still exists and is active (not revoked, not expired), and the password has not changed since the credential was
// issued. It returns a non-zero status and a message when the request must be refused.
func (p *public) liveLink(id int64, fingerprint string) (store.Link, store.Root, int, string) {
	l, root, err := p.Store.LinkByID(id)
	if err != nil || l.State(p.Now()) != store.StateActive {
		return store.Link{}, store.Root{}, http.StatusGone, msgUnavailable
	}
	if subtle.ConstantTimeCompare([]byte(fingerprint), []byte(p.sessionFingerprint(l))) != 1 {
		return store.Link{}, store.Root{}, http.StatusUnauthorized, "session required" // the password changed since it was issued
	}
	return l, root, 0, ""
}

// sess authenticates via the session cookie and re-checks the link (revoked,
// expired, folder permissions) on every single request.
func (p *public) sess(h func(http.ResponseWriter, *http.Request, *session)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Header.Get(xhrHeader) == "" {
			http.Error(w, "missing "+xhrHeader+" header", http.StatusForbidden)
			return
		}
		id, fp, nonce, ok := p.linkIDFromCookie(r)
		if !ok {
			http.Error(w, "session required", http.StatusUnauthorized)
			return
		}
		l, root, status, msg := p.liveLink(id, fp)
		if status != 0 {
			http.Error(w, msg, status)
			return
		}
		h(w, r, &session{link: l, root: root, lim: p.Throttle.Link(l.ID, l.RateKbps), cred: nonce})
	})
}

func (p *public) page(w http.ResponseWriter, r *http.Request) {
	if p.UI == nil {
		http.NotFound(w, r)
		return
	}
	r2 := r.Clone(r.Context())
	r2.URL.Path = "/"
	p.UI.ServeHTTP(w, r2)
}

type meView struct {
	Label       string    `json:"label"`
	CanUpload   bool      `json:"canUpload"`
	CanDownload bool      `json:"canDownload"`
	RateKbps    int64     `json:"rateKbps"`
	ChunkSize   int64     `json:"chunkSize"`
	Parallel    int       `json:"parallel"`
	MaxBytes    int64     `json:"maxBytes"`
	UsedBytes   int64     `json:"usedBytes"`
	ExpiresAt   time.Time `json:"expiresAt"`
	ClosesAt    time.Time `json:"closesAt"` // zero when the server has no closing time
	// what the link tells and asks of the customer; only ever sent to someone who has signed in
	Message      string   `json:"message"`
	AllowedTypes []string `json:"allowedTypes"` // empty = any kind of file
	MaxFileBytes int64    `json:"maxFileBytes"` // 0 = no limit
	// the longest a direct download link may last, in minutes; 0 when they are off or this link cannot download
	DirectMaxMinutes int `json:"directMaxMinutes"`
	// download limit (0 = none) and how many are used; a limited link has no previews, ZIPs or direct links
	MaxDownloads  int64 `json:"maxDownloads"`
	UsedDownloads int64 `json:"usedDownloads"`
	// how many days an upload is kept before it is deleted automatically; 0 = for good (or nothing can be uploaded)
	DeleteAfterDays int `json:"deleteAfterDays"`
}

func (p *public) effectiveRate(l store.Link) int64 {
	g := p.Throttle.GlobalKbps()
	if g > 0 && (l.RateKbps == 0 || g < l.RateKbps) {
		return g
	}
	return l.RateKbps
}

func (p *public) plan(l store.Link) transfer.Plan {
	plan := transfer.PlanChunks(p.effectiveRate(l), 4)
	if p.ChunkCap > 0 && plan.ChunkSize > p.ChunkCap {
		plan.ChunkSize = max(p.ChunkCap, 1)
	}
	return plan
}

func (p *public) meOf(s *session) meView {
	plan := p.plan(s.link)
	var closes time.Time
	if p.Gate != nil {
		closes = p.Gate.ClosesAt()
	}
	return meView{ClosesAt: closes, Label: s.link.Label, CanUpload: s.link.CanUpload(s.root), CanDownload: s.link.CanDownload(s.root),
		RateKbps: s.link.RateKbps, ChunkSize: plan.ChunkSize, Parallel: plan.Parallel,
		MaxBytes: s.link.MaxBytes, UsedBytes: s.link.UsedBytes, ExpiresAt: s.link.ExpiresAt,
		Message: s.link.Message, AllowedTypes: splitTypes(s.link.AllowedTypes), MaxFileBytes: s.link.MaxFileBytes,
		DirectMaxMinutes: p.directMinutes(s), MaxDownloads: s.link.MaxDownloads, UsedDownloads: s.link.UsedDownloads, DeleteAfterDays: p.deleteAfterDays(s)}
}

// me is what a returning page (a reload, a new tab) asks for. Unlike the response to starting a session it
// includes the link's own path, so the page can offer "Copy link" although the address bar no longer shows it.
func (p *public) me(w http.ResponseWriter, r *http.Request, s *session) {
	writeJSON(w, http.StatusOK, struct {
		meView
		LinkPath string `json:"linkPath"`
	}{p.meOf(s), "/s/" + url.PathEscape(s.link.Token)})
}

func (p *public) startSession(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get(xhrHeader) == "" {
		http.Error(w, "missing "+xhrHeader+" header", http.StatusForbidden)
		return
	}
	ip := p.clientIP(r)
	if !p.Attempts.Allow(ip) {
		w.Header().Set("Retry-After", "600")
		http.Error(w, "too many failed attempts; try again later", http.StatusTooManyRequests)
		return
	}
	var in struct{ Token, Password string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	l, root, err := p.Store.LinkByToken(in.Token)
	if err != nil {
		p.Attempts.Fail(ip)
		p.audit(r, 0, "unknown_token", "", 0)
		http.Error(w, msgUnavailable, http.StatusNotFound)
		return
	}
	switch l.State(p.Now()) {
	case store.StateRevoked:
		http.Error(w, msgUnavailable, http.StatusGone)
		return
	case store.StateExpired:
		http.Error(w, msgUnavailable, http.StatusGone)
		return
	}
	if l.Exhausted() && !l.CanUpload(root) {
		// nothing is left to serve: a download-only link that has served its downloads looks like an expired one, so
		// the file names, sizes and message are not shown to whoever opens it later
		http.Error(w, msgUnavailable, http.StatusGone)
		return
	}
	if l.HasPassword && !auth.VerifyPassword(l.PasswordHash, in.Password) {
		p.Attempts.Fail(ip)
		p.audit(r, l.ID, "password_fail", "", 0)
		http.Error(w, "wrong password", http.StatusUnauthorized)
		return
	}
	p.Attempts.Success(ip)
	p.audit(r, l.ID, "session_start", "", 0)
	if first, err := p.Store.MarkOpened(l.ID, p.Now()); err != nil {
		log.Printf("mark opened: %v", err)
	} else if first {
		p.Notify.Notify(notify.Event{Kind: notify.FirstOpen, LinkID: l.ID, Link: l.Label})
	}
	p.issue(w, r, l)
	s := &session{link: l, root: root}
	writeJSON(w, http.StatusOK, p.meOf(s))
}

// ---- browsing and download --------------------------------------------------------

func (p *public) list(w http.ResponseWriter, r *http.Request, s *session) {
	if !s.link.CanDownload(s.root) {
		http.Error(w, "this link does not allow browsing", http.StatusForbidden)
		return
	}
	sp, err := s.space()
	if err != nil {
		http.Error(w, "folder unavailable", http.StatusNotFound)
		return
	}
	defer sp.Close()
	es, err := sp.List(r.URL.Query().Get("path"))
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	type entry struct {
		Name     string    `json:"name"`
		Size     int64     `json:"size"`
		Dir      bool      `json:"dir"`
		Modified time.Time `json:"modified"`
	}
	out := make([]entry, 0, len(es))
	for _, e := range es {
		out = append(out, entry{e.Name, e.Size, e.Dir, e.ModTime.UTC()})
	}
	writeJSON(w, http.StatusOK, out)
}

type throttledWriter struct {
	http.ResponseWriter
	w interface{ Write([]byte) (int, error) }
}

func (t throttledWriter) Write(b []byte) (int, error) { return t.w.Write(b) }

func (p *public) download(w http.ResponseWriter, r *http.Request, s *session) {
	if !s.link.CanDownload(s.root) {
		http.Error(w, "this link does not allow downloads", http.StatusForbidden)
		return
	}
	sp, err := s.space()
	if err != nil {
		http.Error(w, "folder unavailable", http.StatusNotFound)
		return
	}
	defer sp.Close()
	rel := r.URL.Query().Get("path")
	f, st, err := sp.OpenFile(rel)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	defer f.Close()
	if !p.claim(w, r, s, rel) {
		return
	}
	name := rel[strings.LastIndex(rel, "/")+1:]
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(name))
	// parallel downloads fetch many ranges of one file: record only the request that starts at byte 0
	if rg := r.Header.Get("Range"); r.Method == http.MethodGet && (rg == "" || strings.HasPrefix(rg, "bytes=0-")) {
		p.downloaded(r, s.link, "download", rel, rel, st.Size())
	}
	http.ServeContent(throttledWriter{w, s.lim.Writer(r.Context(), w)}, r, name, st.ModTime(), f)
}

// ---- uploads -----------------------------------------------------------------------

func newID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return hex.EncodeToString(b)
}

type uploadView struct {
	ID        string `json:"id"`
	ChunkSize int64  `json:"chunkSize"`
	Parallel  int    `json:"parallel"`
	Size      int64  `json:"size"`
	Received  []int  `json:"received"`
}

func (p *public) viewUpload(s *session, u store.Upload) uploadView {
	rec := []int{}
	for i := 0; i < u.NumChunks(); i++ {
		if u.Has(i) {
			rec = append(rec, i)
		}
	}
	plan := p.plan(s.link)
	return uploadView{ID: u.ID, ChunkSize: u.ChunkSize, Parallel: plan.Parallel, Size: u.Size, Received: rec}
}

func (p *public) uploadInit(w http.ResponseWriter, r *http.Request, s *session) {
	if !s.link.CanUpload(s.root) {
		http.Error(w, "this link does not allow uploads", http.StatusForbidden)
		return
	}
	var in struct {
		Path      string `json:"path"`
		Size      int64  `json:"size"`
		ResumeKey string `json:"resumeKey"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	rel, err := files.CleanRel(in.Path)
	if err != nil || rel == "" || in.Size < 0 || in.Size > maxUploadSize || in.ResumeKey == "" || len(in.ResumeKey) > 200 {
		http.Error(w, "invalid file name, size or resume key", http.StatusBadRequest)
		return
	}
	// the link's rules come before anything is looked up or reserved: a refused file uses no quota, leaves no
	// staging file and never raises the quota or disk alarms
	if refusal, status := ruleRefusal(s.link, rel, in.Size); refusal != "" {
		if stale, err := p.Store.UploadByKey(s.link.ID, in.ResumeKey); err == nil {
			// a session started under the old rules: end it now so its quota is free at once
			if sp, err := s.space(); err == nil {
				sp.Discard(stale.ID)
				sp.Close()
			}
			p.Store.ReleaseBytes(s.link.ID, stale.Size)
			p.Store.DeleteUpload(stale.ID)
			p.audit(r, s.link.ID, "upload_abort", stale.RelPath, 0)
		}
		http.Error(w, refusal, status)
		return
	}
	if u, err := p.Store.UploadByKey(s.link.ID, in.ResumeKey); err == nil {
		if u.Size != in.Size || u.RelPath != rel {
			http.Error(w, "resume key belongs to a different file", http.StatusConflict)
			return
		}
		writeJSON(w, http.StatusOK, p.viewUpload(s, u))
		return
	}
	p.diskMu.Lock()
	defer p.diskMu.Unlock()
	diskKey := "disk:" + filepath.Join(s.root.Path, s.link.Subpath)
	if !p.enoughRoom(s, in.Size) {
		if p.raise(diskKey) {
			p.Notify.Notify(notify.Event{Kind: notify.LowDisk, Detail: s.root.Name})
		}
		http.Error(w, msgServerFull, http.StatusInsufficientStorage)
		return
	}
	p.clear(diskKey)
	quotaKey := "quota:" + strconv.FormatInt(s.link.ID, 10)
	if err := p.Store.ReserveBytes(s.link.ID, in.Size); err != nil {
		if errors.Is(err, store.ErrQuota) {
			if p.raise(quotaKey) {
				p.Notify.Notify(notify.Event{Kind: notify.QuotaFull, LinkID: s.link.ID, Link: s.link.Label})
			}
			http.Error(w, "upload quota exceeded", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	p.clear(quotaKey)
	sp, err := s.space()
	if err != nil {
		p.Store.ReleaseBytes(s.link.ID, in.Size)
		http.Error(w, "folder unavailable", http.StatusNotFound)
		return
	}
	defer sp.Close()
	id := newID()
	if err := sp.Stage(id, in.Size); err != nil {
		p.Store.ReleaseBytes(s.link.ID, in.Size)
		if isNoSpace(err) {
			http.Error(w, msgServerFull, http.StatusInsufficientStorage)
			return
		}
		http.Error(w, "cannot start upload", http.StatusInternalServerError)
		return
	}
	plan := p.plan(s.link)
	u, err := p.Store.CreateUpload(store.NewUpload{ID: id, LinkID: s.link.ID, ResumeKey: in.ResumeKey, RelPath: rel, Size: in.Size, ChunkSize: plan.ChunkSize})
	if err != nil {
		sp.Discard(id)
		p.Store.ReleaseBytes(s.link.ID, in.Size)
		if errors.Is(err, store.ErrExists) { // lost a race with a parallel init of the same key
			if u, err := p.Store.UploadByKey(s.link.ID, in.ResumeKey); err == nil {
				writeJSON(w, http.StatusOK, p.viewUpload(s, u))
				return
			}
		}
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusCreated, p.viewUpload(s, u))
}

func (p *public) uploadChunk(w http.ResponseWriter, r *http.Request, s *session) {
	if !s.link.CanUpload(s.root) {
		http.Error(w, "this link does not allow uploads", http.StatusForbidden)
		return
	}
	u, err := p.Store.UploadByID(r.PathValue("id"), s.link.ID)
	n, nerr := strconv.Atoi(r.PathValue("n"))
	if err != nil || nerr != nil || n < 0 || n >= u.NumChunks() {
		http.Error(w, "unknown upload or chunk", http.StatusNotFound)
		return
	}
	off := int64(n) * u.ChunkSize
	want := min(u.ChunkSize, u.Size-off)
	sp, err := s.space()
	if err != nil {
		http.Error(w, "folder unavailable", http.StatusNotFound)
		return
	}
	defer sp.Close()
	body := s.lim.Reader(r.Context(), http.MaxBytesReader(w, r.Body, want))
	if err := sp.WriteChunk(u.ID, off, body, want); err != nil {
		if errors.Is(err, files.ErrChunkSize) {
			http.Error(w, fmt.Sprintf("chunk must be exactly %d bytes", want), http.StatusBadRequest)
		} else if isNoSpace(err) {
			http.Error(w, msgServerFull, http.StatusInsufficientStorage)
		} else if r.Context().Err() == nil {
			http.Error(w, "write failed", http.StatusBadRequest)
		}
		return
	}
	if err := p.Store.MarkChunk(u.ID, n); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (p *public) uploadComplete(w http.ResponseWriter, r *http.Request, s *session) {
	if !s.link.CanUpload(s.root) {
		http.Error(w, "this link does not allow uploads", http.StatusForbidden)
		return
	}
	u, err := p.Store.UploadByID(r.PathValue("id"), s.link.ID)
	if err != nil {
		http.Error(w, "unknown upload", http.StatusNotFound)
		return
	}
	if miss := u.Missing(); len(miss) > 0 {
		http.Error(w, fmt.Sprintf("%d chunks missing", len(miss)), http.StatusConflict)
		return
	}
	sp, err := s.space()
	if err != nil {
		http.Error(w, "folder unavailable", http.StatusNotFound)
		return
	}
	defer sp.Close()
	// open the staged bytes first: the descriptor survives Finalize and lets us hash exactly what was uploaded
	staged, serr := sp.OpenStaged(u.ID)
	final, err := sp.Finalize(u.ID, u.RelPath)
	if err != nil {
		if serr == nil {
			staged.Close()
		}
		http.Error(w, "cannot finish upload", http.StatusInternalServerError)
		return
	}
	if serr == nil {
		if err := p.Store.AddPendingHash(s.link.ID, final, u.Size); err != nil {
			staged.Close()
			log.Printf("hash: %v", err)
		} else {
			go p.hashAsync(r, s.link.ID, final, staged)
		}
	}
	p.Store.DeleteUpload(u.ID) // bytes stay counted against the quota
	p.audit(r, s.link.ID, "upload_complete", final, u.Size)
	p.Notify.Notify(notify.Event{Kind: notify.Upload, LinkID: s.link.ID, Link: s.link.Label, Names: []string{final}, Count: 1, Bytes: u.Size})
	writeJSON(w, http.StatusOK, map[string]any{"name": final, "size": u.Size})
}

// hashSlots bounds concurrent background hashing so a burst of big uploads cannot saturate the disk.
var hashSlots = make(chan struct{}, 2)

func (p *public) hashAsync(r *http.Request, linkID int64, rel string, f *os.File) {
	defer f.Close()
	hashSlots <- struct{}{}
	defer func() { <-hashSlots }()
	sum, err := sumReader(f)
	if err != nil {
		log.Printf("hash %s: %v", rel, err)
		p.Store.DeleteHash(linkID, rel)
		return
	}
	if err := p.Store.SetHash(linkID, rel, sum); err != nil {
		log.Printf("hash: %v", err)
		return
	}
	p.audit(r, linkID, "file_hash", rel+" sha256:"+sum, 0)
}

func sumReader(r io.Reader) (string, error) {
	h := sha256.New()
	if _, err := io.Copy(h, r); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// hash reports the SHA-256 of a file stored through this link's uploads.
func (p *public) hash(w http.ResponseWriter, r *http.Request, s *session) {
	rel, err := files.CleanRel(r.URL.Query().Get("path"))
	if err != nil || rel == "" {
		http.Error(w, "invalid path", http.StatusBadRequest)
		return
	}
	h, err := p.Store.HashFor(s.link.ID, rel)
	if err != nil {
		http.Error(w, "no checksum for this file", http.StatusNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sha256": h.SHA256, "pending": h.SHA256 == "", "size": h.Size})
}

// ResumeHashes finishes checksums that were interrupted by a restart. Rows whose file is gone or whose size
// no longer matches are dropped rather than guessed at.
func ResumeHashes(ctx context.Context, st *store.Store) error {
	pending, err := st.PendingHashes()
	if err != nil {
		return err
	}
	for _, h := range pending {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		l, root, err := st.LinkByID(h.LinkID)
		if err != nil {
			st.DeleteHash(h.LinkID, h.RelPath)
			continue
		}
		sp, err := files.Open(root.Path, l.Subpath)
		if err != nil {
			continue // folder unavailable right now: keep the row for the next start
		}
		f, fi, err := sp.OpenFile(h.RelPath)
		sp.Close()
		if err != nil || fi.Size() != h.Size {
			st.DeleteHash(h.LinkID, h.RelPath)
			continue
		}
		sum, err := sumReader(f)
		f.Close()
		if err != nil {
			st.DeleteHash(h.LinkID, h.RelPath)
			continue
		}
		st.SetHash(h.LinkID, h.RelPath, sum)
	}
	return nil
}

func (p *public) uploadAbort(w http.ResponseWriter, r *http.Request, s *session) {
	u, err := p.Store.UploadByID(r.PathValue("id"), s.link.ID)
	if err != nil {
		http.Error(w, "unknown upload", http.StatusNotFound)
		return
	}
	if sp, err := s.space(); err == nil {
		sp.Discard(u.ID)
		sp.Close()
	}
	p.Store.ReleaseBytes(s.link.ID, u.Size)
	p.Store.DeleteUpload(u.ID)
	p.audit(r, s.link.ID, "upload_abort", u.RelPath, 0)
	w.WriteHeader(http.StatusNoContent)
}

// SweepUploads removes upload sessions idle since before, freeing their staging
// files and quota. It is safe to call repeatedly.
func SweepUploads(ctx context.Context, st *store.Store, before time.Time) (int, error) {
	stale, err := st.StaleUploads(before)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, u := range stale {
		if ctx.Err() != nil {
			break
		}
		if l, root, err := st.LinkByID(u.LinkID); err == nil {
			if sp, err := files.Open(root.Path, l.Subpath); err == nil {
				sp.Discard(u.ID)
				sp.Close()
			}
			st.ReleaseBytes(l.ID, u.Size)
		}
		if st.DeleteUpload(u.ID) == nil {
			n++
		}
	}
	return n, nil
}

// raise records that an alarm is on and reports whether it just came on (true) or already was (false), so a
// condition that refuses hundreds of requests is announced once. clear switches it off again.
func (p *public) raise(key string) bool {
	p.onceMu.Lock()
	defer p.onceMu.Unlock()
	if p.once == nil {
		p.once = map[string]bool{}
	}
	if p.once[key] {
		return false
	}
	p.once[key] = true
	return true
}

func (p *public) clear(key string) {
	p.onceMu.Lock()
	delete(p.once, key)
	p.onceMu.Unlock()
}

// The words the page matches on to tell a too-large file from a used-up quota (both are 413).
const (
	msgWrongType = "this link does not accept that kind of file"
	msgTooLarge  = "that file is larger than this link allows"
)

// ruleRefusal applies the link's own rules to one file. Empty text means the file is fine.
func ruleRefusal(l store.Link, rel string, size int64) (string, int) {
	if !store.AllowsFile(l.AllowedTypes, rel) {
		return msgWrongType, http.StatusUnsupportedMediaType
	}
	if l.MaxFileBytes > 0 && size > l.MaxFileBytes {
		return msgTooLarge, http.StatusRequestEntityTooLarge
	}
	return "", 0
}

func splitTypes(s string) []string {
	if s == "" {
		return []string{}
	}
	return strings.Split(s, ",")
}

const msgDownloadLimit = "this link has reached its download limit"

// claim counts a download on a limited link, once per session and file, however many requests it takes (see
// store.ClaimDownload). It is called after the file has opened. HEAD never claims. It reports whether to go on.
func (p *public) claim(w http.ResponseWriter, r *http.Request, s *session, rel string) bool {
	if s.link.MaxDownloads == 0 || r.Method == http.MethodHead {
		return true
	}
	key := rel
	if clean, err := files.CleanRel(rel); err == nil {
		key = clean // one file under several spellings is one download
	}
	res, err := p.Store.ClaimDownload(s.link.ID, s.cred, key, p.Now())
	switch {
	case err != nil:
		log.Printf("claim: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return false
	case res == store.ClaimRefused:
		http.Error(w, msgDownloadLimit, http.StatusForbidden)
		return false
	case res == store.ClaimLast:
		p.Notify.Notify(notify.Event{Kind: notify.UsedUp, LinkID: s.link.ID, Link: s.link.Label})
	}
	return true
}

// deleteAfterDays rounds up: a customer is never promised more time than the files get.
func (p *public) deleteAfterDays(s *session) int {
	if p.DeleteUploadsAfter <= 0 || !s.link.CanUpload(s.root) {
		return 0
	}
	return int((p.DeleteUploadsAfter + 24*time.Hour - 1) / (24 * time.Hour))
}
