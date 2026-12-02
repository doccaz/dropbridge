package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/doccaz/dropbridge/internal/files"
	"github.com/doccaz/dropbridge/internal/store"
)

const defaultTrashKeepDays = 7

var trashIDRE = regexp.MustCompile(`^[a-f0-9]{16}$`)

type route struct {
	Pattern string
	Perm    Permission
	Handler http.HandlerFunc
}

// fileRoutes is the complete list of routes that browse or change the shared folders' contents. They are
// registered from this table, with the permission check applied here, and a test walks the table.
func (a *admin) fileRoutes() []route {
	return []route{
		{"GET /api/roots/{id}/files", PermFilesBrowse, a.fsList},
		{"POST /api/roots/{id}/files/mkdir", PermFilesCreate, a.fsMkdir},
		{"POST /api/roots/{id}/files/rename", PermFilesRename, a.fsRename},
		{"POST /api/roots/{id}/files/move", PermFilesMove, a.fsMove},
		{"POST /api/roots/{id}/files/delete", PermFilesDelete, a.fsDelete},
		{"GET /api/roots/{id}/trash", PermFilesBrowse, a.trashList},
		{"POST /api/roots/{id}/trash/{tid}/restore", PermFilesRestore, a.trashRestore},
		{"DELETE /api/roots/{id}/trash/{tid}", PermFilesPurge, a.trashPurge},
		{"POST /api/browse/mkdir", PermFilesCreate, a.pickerMkdir},
	}
}

func (a *admin) registerFileRoutes(mux *http.ServeMux) {
	for _, rt := range a.fileRoutes() {
		mux.Handle(rt.Pattern, a.auth(a.permit(rt.Perm, rt.Handler)))
	}
}

// ---- helpers --------------------------------------------------------------------------------------------

// fail answers with the status that fits err.
func fail(w http.ResponseWriter, err error) {
	code := http.StatusInternalServerError
	switch {
	case errors.Is(err, files.ErrExists), errors.Is(err, files.ErrSame), errors.Is(err, files.ErrParentGone):
		code = http.StatusConflict
	case errors.Is(err, files.ErrNotFound), errors.Is(err, fs.ErrNotExist):
		code = http.StatusNotFound
	case errors.Is(err, files.ErrBadName), errors.Is(err, files.ErrIntoSelf), errors.Is(err, files.ErrNotDir), errors.Is(err, files.ErrRoot):
		code = http.StatusBadRequest
	}
	msg := err.Error()
	if code == http.StatusInternalServerError {
		msg = "the file system refused: " + msg
	}
	http.Error(w, msg, code)
}

// share finds the shared folder named in the URL.
func (a *admin) share(w http.ResponseWriter, r *http.Request) (store.Root, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.Error(w, "bad id", http.StatusBadRequest)
		return store.Root{}, false
	}
	roots, err := a.Store.ListRoots()
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return store.Root{}, false
	}
	for _, ro := range roots {
		if ro.ID == id {
			return ro, true
		}
	}
	http.Error(w, "unknown folder", http.StatusNotFound)
	return store.Root{}, false
}

// writable is share() for requests that change something: a read-only share is never changed.
func (a *admin) writable(w http.ResponseWriter, r *http.Request) (store.Root, bool) {
	root, ok := a.share(w, r)
	if ok && root.ReadOnly {
		http.Error(w, "this folder is shared read-only", http.StatusForbidden)
		return store.Root{}, false
	}
	return root, ok
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil && !errors.Is(err, io.EOF) {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return false
	}
	return true
}

func (a *admin) manager(w http.ResponseWriter, root store.Root) (*files.Manager, bool) {
	m, err := files.OpenManager(root.Path)
	if err != nil {
		http.Error(w, "the folder is not available on disk", http.StatusNotFound)
		return nil, false
	}
	return m, true
}

// linksBehind lists the links that would break if rel changed: those whose folder is rel or inside it.
func (a *admin) linksBehind(root store.Root, rel string) []map[string]any {
	rel, err := files.CleanRel(rel)
	if err != nil || rel == "" {
		return nil
	}
	links, err := a.Store.ListLinks()
	if err != nil {
		return nil
	}
	var out []map[string]any
	for _, l := range links {
		if l.RootID == root.ID && !l.Revoked && (l.Subpath == rel || strings.HasPrefix(l.Subpath, rel+"/")) {
			out = append(out, map[string]any{"id": l.ID, "label": l.Label})
		}
	}
	return out
}

// guardLinks answers 409 when links point into rel and the request did not say to go ahead.
func (a *admin) guardLinks(w http.ResponseWriter, root store.Root, rel string, force bool) bool {
	if force {
		return true
	}
	if ls := a.linksBehind(root, rel); len(ls) > 0 {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "links point into this folder; they would stop working", "links": ls})
		return false
	}
	return true
}

func (a *admin) trashKeepDays() int {
	if a.TrashKeepDays > 0 {
		return a.TrashKeepDays
	}
	return defaultTrashKeepDays
}

// ---- browsing ------------------------------------------------------------------------------------------

func (a *admin) fsList(w http.ResponseWriter, r *http.Request) {
	root, ok := a.share(w, r)
	if !ok {
		return
	}
	m, ok := a.manager(w, root)
	if !ok {
		return
	}
	defer m.Close()
	path := r.URL.Query().Get("path")
	clean, err := files.CleanRel(path)
	if err != nil {
		fail(w, err)
		return
	}
	es, err := m.List(clean)
	if err != nil {
		fail(w, err)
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
	trash, _ := a.Store.ListTrash(root.Path)
	writeJSON(w, http.StatusOK, map[string]any{"path": clean, "entries": out, "trashCount": len(trash), "readOnly": root.ReadOnly})
}

// ---- changes --------------------------------------------------------------------------------------------

func (a *admin) fsMkdir(w http.ResponseWriter, r *http.Request) {
	root, ok := a.writable(w, r)
	if !ok {
		return
	}
	var in struct{ Path, Name string }
	if !readJSON(w, r, &in) {
		return
	}
	m, ok := a.manager(w, root)
	if !ok {
		return
	}
	defer m.Close()
	rel, err := m.Mkdir(in.Path, in.Name)
	if err != nil {
		fail(w, err)
		return
	}
	a.audit(r, 0, "file_mkdir", root.Name+": "+rel, 0)
	writeJSON(w, http.StatusCreated, map[string]string{"path": rel})
}

func (a *admin) fsRename(w http.ResponseWriter, r *http.Request) {
	root, ok := a.writable(w, r)
	if !ok {
		return
	}
	var in struct {
		Path, Name string
		Force      bool
	}
	if !readJSON(w, r, &in) || !a.guardLinks(w, root, in.Path, in.Force) {
		return
	}
	m, ok := a.manager(w, root)
	if !ok {
		return
	}
	defer m.Close()
	rel, err := m.Rename(in.Path, in.Name)
	if err != nil {
		fail(w, err)
		return
	}
	a.audit(r, 0, "file_rename", fmt.Sprintf("%s: %s → %s", root.Name, in.Path, in.Name), 0)
	writeJSON(w, http.StatusOK, map[string]string{"path": rel})
}

func (a *admin) fsMove(w http.ResponseWriter, r *http.Request) {
	root, ok := a.writable(w, r)
	if !ok {
		return
	}
	var in struct {
		Path, To string
		Force    bool
	}
	if !readJSON(w, r, &in) || !a.guardLinks(w, root, in.Path, in.Force) {
		return
	}
	m, ok := a.manager(w, root)
	if !ok {
		return
	}
	defer m.Close()
	rel, err := m.Move(in.Path, in.To)
	if err != nil {
		fail(w, err)
		return
	}
	a.audit(r, 0, "file_move", fmt.Sprintf("%s: %s → %s", root.Name, in.Path, rel), 0)
	writeJSON(w, http.StatusOK, map[string]string{"path": rel})
}

func (a *admin) fsDelete(w http.ResponseWriter, r *http.Request) {
	root, ok := a.writable(w, r)
	if !ok {
		return
	}
	var in struct {
		Path  string
		Force bool
	}
	if !readJSON(w, r, &in) || !a.guardLinks(w, root, in.Path, in.Force) {
		return
	}
	m, ok := a.manager(w, root)
	if !ok {
		return
	}
	defer m.Close()
	id := newID()
	it, err := m.Trash(in.Path, id)
	if err != nil {
		fail(w, err)
		return
	}
	clean, _ := files.CleanRel(in.Path)
	row := store.TrashRow{ID: id, RootPath: root.Path, OrigPath: clean, Name: it.Name, Dir: it.Dir, Size: it.Size, Actor: a.actor(r).ID, DeletedAt: a.Now().UTC()}
	if err := a.Store.AddTrash(row); err != nil {
		m.Restore(id, it.Name, clean) // do not leave something in the trash that nothing knows about
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	a.audit(r, 0, "file_delete", fmt.Sprintf("%s: %s (to the trash)", root.Name, clean), it.Size)
	writeJSON(w, http.StatusOK, map[string]any{"trash": row})
}

// ---- the trash ------------------------------------------------------------------------------------------

func (a *admin) trashList(w http.ResponseWriter, r *http.Request) {
	root, ok := a.share(w, r)
	if !ok {
		return
	}
	rows, err := a.Store.ListTrash(root.Path)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": rows, "keepDays": a.trashKeepDays()})
}

// trashItem finds a trash record that belongs to the share in the URL.
func (a *admin) trashItem(w http.ResponseWriter, r *http.Request, root store.Root) (store.TrashRow, bool) {
	tid := r.PathValue("tid")
	if !trashIDRE.MatchString(tid) {
		http.Error(w, "not in the trash", http.StatusNotFound)
		return store.TrashRow{}, false
	}
	row, err := a.Store.GetTrash(tid)
	if err != nil || row.RootPath != root.Path {
		http.Error(w, "not in the trash", http.StatusNotFound)
		return store.TrashRow{}, false
	}
	return row, true
}

func (a *admin) trashRestore(w http.ResponseWriter, r *http.Request) {
	root, ok := a.writable(w, r)
	if !ok {
		return
	}
	row, ok := a.trashItem(w, r, root)
	if !ok {
		return
	}
	var in struct{ To string }
	if !readJSON(w, r, &in) {
		return
	}
	dest := row.OrigPath
	if in.To != "" {
		dest = in.To
	}
	m, ok := a.manager(w, root)
	if !ok {
		return
	}
	defer m.Close()
	rel, err := m.Restore(row.ID, row.Name, dest)
	if errors.Is(err, files.ErrNotFound) {
		a.Store.DeleteTrash(row.ID) // the bytes are gone; the record would only mislead
		http.Error(w, "it is no longer in the trash", http.StatusNotFound)
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	a.Store.DeleteTrash(row.ID)
	a.audit(r, 0, "file_restore", root.Name+": "+rel, row.Size)
	writeJSON(w, http.StatusOK, map[string]string{"path": rel})
}

func (a *admin) trashPurge(w http.ResponseWriter, r *http.Request) {
	root, ok := a.writable(w, r)
	if !ok {
		return
	}
	row, ok := a.trashItem(w, r, root)
	if !ok {
		return
	}
	m, ok := a.manager(w, root)
	if !ok {
		return
	}
	defer m.Close()
	if err := m.Purge(row.ID); err != nil {
		fail(w, err)
		return
	}
	a.Store.DeleteTrash(row.ID)
	a.audit(r, 0, "file_purge", root.Name+": "+row.OrigPath, row.Size)
	w.WriteHeader(http.StatusNoContent)
}

// PurgeExpiredTrash deletes for good what was moved to a trash before the given time, including from shares that
// were removed from the list since. It reports the number of records dealt with.
func PurgeExpiredTrash(ctx context.Context, st *store.Store, before time.Time) (int, error) {
	rows, err := st.ExpiredTrash(before)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, row := range rows {
		if ctx.Err() != nil {
			break
		}
		m, err := files.OpenManager(row.RootPath)
		if err == nil {
			err = m.Purge(row.ID)
			m.Close()
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			continue // try again at the next sweep
		}
		st.DeleteTrash(row.ID)
		st.AddAudit(store.AuditEvent{Time: time.Now(), Event: "file_purge", Actor: "system", Detail: fmt.Sprintf("%s: %s (expired)", filepath.Base(row.RootPath), row.OrigPath), Bytes: row.Size})
		n++
	}
	return n, nil
}

// ---- the folder picker -------------------------------------------------------------------------------------

// pickerMkdir makes a folder under the directory the whole server may share from, so that a share can be created
// on an empty volume (the container image has no shell to do it with).
func (a *admin) pickerMkdir(w http.ResponseWriter, r *http.Request) {
	var in struct{ Path, Name string }
	if !readJSON(w, r, &in) {
		return
	}
	m, err := files.OpenManager(a.Parent)
	if err != nil {
		http.Error(w, "the shared parent is not available", http.StatusInternalServerError)
		return
	}
	defer m.Close()
	rel, err := m.Mkdir(in.Path, in.Name)
	if err != nil {
		fail(w, err)
		return
	}
	a.audit(r, 0, "file_mkdir", "(new folder to share): "+rel, 0)
	writeJSON(w, http.StatusCreated, map[string]string{"path": rel})
}
