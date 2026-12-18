// Package server implements the public and admin HTTP listeners.
package server

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/doccaz/dropbridge/internal/notify"
	"github.com/doccaz/dropbridge/internal/safefs"
	"github.com/doccaz/dropbridge/internal/store"
	"github.com/doccaz/dropbridge/internal/throttle"
	"github.com/doccaz/dropbridge/internal/transfer"
)

var nameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._ -]{0,63}$`)

// HashToken returns the hex SHA-256 of an admin token. Tokens are long random
// strings, so a fast hash is sufficient; passwords would need a KDF.
func HashToken(tok string) string {
	h := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(h[:])
}

type AdminConfig struct {
	Store              *store.Store
	Parent             string   // only directories beneath this can become roots
	TokenHash          string   // HashToken of the admin token
	AllowedHosts       []string // extra Host header values accepted (default: loopback only)
	UI                 http.Handler
	OnRevoke           func(linkID int64)                    // optional: called after a link is revoked
	Throttle           *throttle.Group                       // optional: enables the global bandwidth setting
	Gate               *Gate                                 // optional: enables the closing-time controls
	Now                func() time.Time                      // test hook; defaults to time.Now
	About              AboutInfo                             // version, commit and build time shown on the About page
	Authorizer         Authorizer                            // who may change files; nil allows the one administrator everything
	TrashKeepDays      int                                   // how long deleted items stay recoverable; 0 means 7
	Mounts             MountSource                           // lists mounted file systems; defaults to /proc/self/mountinfo
	Space              func(path string) (total, free int64) // size and free space of the file system holding a path; defaults to statfs
	Notify             *notify.Switch                        // optional: status and test endpoints for the webhook
	DeleteUploadsAfter time.Duration                         // retention as configured, for the status line (the sweeps run in main)
	ForgetIPsAfter     time.Duration
	RetentionDryRun    bool
	MaxExportRows      int   // the most rows one CSV export holds (0: 100000)
	MinFree            int64 // the upload guard's margin in bytes (0: off); the disk page warns at it
}

type admin struct {
	AdminConfig
	startedAt time.Time
}

func NewAdmin(c AdminConfig) http.Handler { return newAdmin(c).handler() }

func newAdmin(c AdminConfig) *admin {
	if c.Now == nil {
		c.Now = time.Now
	}
	if c.Notify == nil {
		c.Notify = notify.NewSwitch(notify.Config{}) // always present, so the page can switch notifications on
	}
	return &admin{AdminConfig: c, startedAt: c.Now()}
}

// audit records an admin action. Admin requests come from the operator, so the peer address is logged as is.
func (a *admin) audit(r *http.Request, linkID int64, event, detail string, bytes int64) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if err := a.Store.AddAudit(store.AuditEvent{Time: a.Now(), LinkID: linkID, IP: host, Event: event, Detail: detail, Bytes: bytes, Actor: a.actor(r).ID}); err != nil {
		log.Printf("audit: %v", err)
	}
}

func (a *admin) handler() http.Handler {
	c := a.AdminConfig
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok\n")) })
	mux.Handle("GET /api/roots", a.auth(a.listRoots))
	mux.Handle("GET /api/disk", a.auth(a.disk))
	mux.Handle("GET /api/retention", a.auth(a.retention))
	mux.Handle("GET /api/notify", a.auth(a.notifyStatus))
	mux.Handle("PUT /api/notify", a.auth(a.putNotify))
	mux.Handle("POST /api/notify/test", a.auth(a.notifyTest))
	mux.Handle("POST /api/roots", a.auth(a.addRoot))
	mux.Handle("DELETE /api/roots/{id}", a.auth(a.deleteRoot))
	mux.Handle("GET /api/browse", a.auth(a.browse))
	mux.Handle("GET /api/settings", a.auth(a.getSettings))
	mux.Handle("PUT /api/settings", a.auth(a.putSettings))
	mux.Handle("GET /api/audit", a.auth(a.listAudit))
	mux.Handle("GET /api/audit.csv", a.auth(a.auditCSV))
	mux.Handle("GET /api/config/export", a.auth(a.configExport))
	mux.Handle("POST /api/config/import", a.auth(a.configImport))
	a.registerFileRoutes(mux)
	mux.Handle("GET /api/network-shares", a.auth(a.networkShares))
	mux.Handle("GET /api/about", a.auth(a.about))
	mux.Handle("GET /api/about/licenses", a.auth(a.licenses))
	mux.Handle("GET /api/public-url", a.auth(a.getPublicURL))
	mux.Handle("PUT /api/public-url", a.auth(a.putPublicURL))
	mux.Handle("GET /api/closing", a.auth(a.getClosing))
	mux.Handle("POST /api/closing", a.auth(a.postClosing))
	mux.Handle("GET /api/links", a.auth(a.listLinks))
	mux.Handle("GET /api/links/{id}/checksums", a.auth(a.linkChecksums))
	mux.Handle("POST /api/links", a.auth(a.createLink))
	mux.Handle("PATCH /api/links/{id}", a.auth(a.updateLink))
	mux.Handle("DELETE /api/links/{id}", a.auth(a.revokeLink))
	if c.UI != nil {
		mux.Handle("/", c.UI)
	}
	return a.hostCheck(mux)
}

// hostCheck rejects unexpected Host headers, which blocks DNS-rebinding attacks
// against an admin port that is only meant for localhost.
func (a *admin) hostCheck(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		host = strings.Trim(host, "[]")
		ok := host == "localhost" || host == "127.0.0.1" || host == "::1"
		for _, h := range a.AllowedHosts {
			if strings.EqualFold(host, h) {
				ok = true
			}
		}
		if !ok {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (a *admin) auth(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || subtle.ConstantTimeCompare([]byte(HashToken(tok)), []byte(a.TokenHash)) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="dropbridge-admin"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next(w, r)
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func (a *admin) listRoots(w http.ResponseWriter, r *http.Request) {
	roots, err := a.Store.ListRoots()
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, roots)
}

func (a *admin) addRoot(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name     string `json:"name"`
		Path     string `json:"path"` // relative to Parent
		ReadOnly bool   `json:"readOnly"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil || !nameRE.MatchString(in.Name) {
		http.Error(w, "invalid name or body", http.StatusBadRequest)
		return
	}
	real, err := safefs.Resolve(a.Parent, in.Path)
	if err != nil {
		code := http.StatusBadRequest
		if errors.Is(err, safefs.ErrOutside) {
			code = http.StatusForbidden
		}
		http.Error(w, "path not allowed", code)
		return
	}
	if st, err := os.Stat(real); err != nil || !st.IsDir() {
		http.Error(w, "path is not a directory", http.StatusBadRequest)
		return
	}
	root, err := a.Store.AddRoot(in.Name, real, in.ReadOnly)
	switch {
	case errors.Is(err, store.ErrExists):
		http.Error(w, "name or path already used", http.StatusConflict)
	case err != nil:
		http.Error(w, "internal error", http.StatusInternalServerError)
	default:
		a.audit(r, 0, "root_add", root.Name, 0)
		writeJSON(w, http.StatusCreated, root)
	}
}

func (a *admin) deleteRoot(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.Error(w, "bad id", http.StatusBadRequest)
		return
	}
	del := a.Store.DeleteRoot
	if r.URL.Query().Get("withLinks") == "1" {
		del = a.Store.DeleteRootAndLinks
	}
	switch err := del(id); {
	case errors.Is(err, store.ErrNotFound):
		http.Error(w, "not found", http.StatusNotFound)
	case errors.Is(err, store.ErrInUse):
		http.Error(w, "folder still has share links; remove them too", http.StatusConflict)
	case err != nil:
		http.Error(w, "internal error", http.StatusInternalServerError)
	default:
		a.audit(r, 0, "root_remove", "folder "+strconv.FormatInt(id, 10), 0)
		w.WriteHeader(http.StatusNoContent)
	}
}

// browse lists the sub-directories of Parent/<path> so the admin UI can pick a folder.
func (a *admin) browse(w http.ResponseWriter, r *http.Request) {
	rel := r.URL.Query().Get("path")
	dir, err := safefs.Resolve(a.Parent, rel)
	if err != nil {
		http.Error(w, "path not allowed", http.StatusForbidden)
		return
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		http.Error(w, "cannot read directory", http.StatusBadRequest)
		return
	}
	type entry struct {
		Name string `json:"name"`
		Path string `json:"path"` // relative to Parent
	}
	out := []entry{}
	for _, e := range ents {
		full := filepath.Join(dir, e.Name())
		// Follow symlinks but only list those that stay inside Parent.
		if real, err := safefs.Resolve(a.Parent, relTo(a.Parent, full)); err != nil {
			continue
		} else if st, err := os.Stat(real); err != nil || !st.IsDir() {
			continue
		}
		out = append(out, entry{e.Name(), relTo(a.Parent, full)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	writeJSON(w, http.StatusOK, out)
}

func relTo(parent, full string) string {
	rp, _ := filepath.EvalSymlinks(parent)
	if rel, err := filepath.Rel(rp, full); err == nil {
		return rel
	}
	rel, _ := filepath.Rel(parent, full)
	return rel
}

func (a *admin) getSettings(w http.ResponseWriter, r *http.Request) {
	var kbps int64
	if a.Throttle != nil {
		kbps = a.Throttle.GlobalKbps()
	}
	writeJSON(w, http.StatusOK, map[string]any{"globalKbps": kbps})
}

// putSettings changes the server-wide bandwidth limit live and persists it.
func (a *admin) putSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		GlobalKbps int64 `json:"globalKbps"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil || !transfer.ValidRate(in.GlobalKbps) {
		http.Error(w, "invalid rate (0 = unlimited, otherwise at least "+strconv.Itoa(transfer.MinRateKbps)+" KiB/s)", http.StatusBadRequest)
		return
	}
	if a.Throttle == nil {
		http.Error(w, "throttling is not enabled", http.StatusNotImplemented)
		return
	}
	if err := a.Store.SetSetting(SettingGlobalKbps, strconv.FormatInt(in.GlobalKbps, 10)); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	a.Throttle.SetGlobal(in.GlobalKbps)
	a.audit(r, 0, "bandwidth", strconv.FormatInt(in.GlobalKbps, 10)+" KiB/s", 0)
	writeJSON(w, http.StatusOK, map[string]any{"globalKbps": in.GlobalKbps})
}

// disk reports the free space under every shared folder, and marks the ones at or below the upload guard's
// margin: from there customers' uploads are refused. A disk that cannot be read is never marked low.
// Deleted items stay in each share's trash until they expire and use space too.
func (a *admin) disk(w http.ResponseWriter, r *http.Request) {
	roots, err := a.Store.ListRoots()
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	type rv struct {
		ID         int64  `json:"id"`
		Name       string `json:"name"`
		TotalBytes int64  `json:"totalBytes"`
		FreeBytes  int64  `json:"freeBytes"`
		Low        bool   `json:"low"`
	}
	out := make([]rv, 0, len(roots))
	for _, root := range roots {
		total, free := a.spaceOf(root.Path)
		out = append(out, rv{root.ID, root.Name, total, free, a.MinFree > 0 && total > 0 && free <= a.MinFree})
	}
	writeJSON(w, http.StatusOK, map[string]any{"minFreeBytes": a.MinFree, "roots": out})
}

// notifyStatus says whether notifications are on and which format they use. The address is a secret (it carries
// the Slack or Discord token), so it is not part of any response.
func (a *admin) notifyStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"enabled": a.Notify.Enabled(), "format": a.Notify.Describe()})
}

func (a *admin) notifyTest(w http.ResponseWriter, r *http.Request) {
	if !a.Notify.Enabled() {
		http.Error(w, "notifications are not configured", http.StatusConflict)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	if err := a.Notify.Send(ctx, notify.Event{Kind: notify.Test}); err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway) // Send's errors never contain the address
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// retention reports what the automatic clean-up is set to, so the admin page can say it (both off by default).
func (a *admin) retention(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"uploadsAfterHours": ceilHours(a.DeleteUploadsAfter), // rounded up, so a setting under an hour does not read as "off"
		"ipsAfterHours":     ceilHours(a.ForgetIPsAfter),
		"dryRun":            a.RetentionDryRun,
	})
}

func ceilHours(d time.Duration) int {
	if d <= 0 {
		return 0
	}
	return int((d + time.Hour - 1) / time.Hour)
}

// linkChecksums is the list of what arrived through a link, in the format `sha256sum -c` reads, so the files can be
// checked against it. Comment lines (starting with #) say what it is; a label or file name never becomes a line of its
// own, because the label is cleaned of line breaks and uploaded names cannot contain them.
func (a *admin) linkChecksums(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.Error(w, "bad id", http.StatusBadRequest)
		return
	}
	l, _, err := a.Store.LinkByID(id)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	rows, err := a.Store.ChecksumsForLink(id)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	var lines []string
	var total int64
	pending := 0
	for _, c := range rows {
		if c.SHA256 == "" {
			pending++
			continue
		}
		lines = append(lines, c.SHA256+"  "+c.RelPath)
		total += c.Size
	}
	label := strings.Join(strings.FieldsFunc(l.Label, func(r rune) bool { return unicode.IsControl(r) || r == '\u2028' || r == '\u2029' }), " ")
	var b strings.Builder
	b.WriteString("# dropbridge: files that arrived through the link \"" + label + "\"\n")
	b.WriteString("# check them from the folder they are in with: sha256sum -c <this file>\n")
	b.WriteString(fmt.Sprintf("# %d files, %d bytes, listed %s\n", len(lines), total, time.Now().UTC().Format(time.RFC3339)))
	if pending > 0 {
		b.WriteString(fmt.Sprintf("# %d file(s) still being checksummed are not listed yet\n", pending))
	}
	for _, ln := range lines {
		b.WriteString(ln + "\n")
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	io.WriteString(w, b.String())
}
