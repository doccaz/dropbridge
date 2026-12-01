package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/doccaz/dropbridge/internal/auth"
	"github.com/doccaz/dropbridge/internal/files"
	"github.com/doccaz/dropbridge/internal/store"
	"github.com/doccaz/dropbridge/internal/transfer"
)

type linkView struct {
	store.Link
	State    store.LinkState `json:"state"`
	RootName string          `json:"rootName"`
	Path     string          `json:"path"` // public URL path to hand to the customer
}

func (a *admin) viewOf(l store.Link, rootName string) linkView {
	return linkView{Link: l, State: l.State(time.Now()), RootName: rootName, Path: "/s/" + l.Token}
}

func (a *admin) listLinks(w http.ResponseWriter, r *http.Request) {
	links, err := a.Store.ListLinks()
	roots, err2 := a.Store.ListRoots()
	if err != nil || err2 != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	names := map[int64]string{}
	for _, ro := range roots {
		names[ro.ID] = ro.Name
	}
	out := make([]linkView, 0, len(links))
	for _, l := range links {
		out = append(out, a.viewOf(l, names[l.RootID]))
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *admin) createLink(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Label        string `json:"label"`
		RootID       int64  `json:"rootId"`
		Subpath      string `json:"subpath"`
		Mode         string `json:"mode"`
		Password     string `json:"password"`
		ExpiresHours int    `json:"expiresHours"` // 0 = never
		MaxMiB       int64  `json:"maxMiB"`       // upload quota, 0 = unlimited
		RateKbps     int64  `json:"rateKbps"`     // 0 = unlimited
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	switch {
	case utf8.RuneCountInString(in.Label) > 100,
		len(in.Password) > 200,
		in.ExpiresHours < 0 || in.ExpiresHours > 24*365,
		in.MaxMiB < 0 || in.MaxMiB > 1<<24,
		!transfer.ValidRate(in.RateKbps):
		http.Error(w, "invalid label, password, expiry, quota or rate", http.StatusBadRequest)
		return
	}
	sub, err := files.CleanRel(in.Subpath)
	if err != nil {
		http.Error(w, "invalid subpath", http.StatusBadRequest)
		return
	}
	roots, err := a.Store.ListRoots()
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	var root *store.Root
	for i := range roots {
		if roots[i].ID == in.RootID {
			root = &roots[i]
		}
	}
	if root == nil {
		http.Error(w, "unknown folder", http.StatusBadRequest)
		return
	}
	sp, err := files.Open(root.Path, sub) // proves the subpath exists and stays inside the root
	if err != nil {
		http.Error(w, "subpath not found in folder", http.StatusBadRequest)
		return
	}
	sp.Close()

	n := store.NewLink{Label: in.Label, RootID: root.ID, Subpath: sub, Mode: store.Mode(in.Mode), MaxBytes: in.MaxMiB << 20, RateKbps: in.RateKbps}
	if in.ExpiresHours > 0 {
		n.ExpiresAt = time.Now().Add(time.Duration(in.ExpiresHours) * time.Hour).UTC().Truncate(time.Second)
	}
	if in.Password != "" {
		if n.PasswordHash, err = auth.HashPassword(in.Password); err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
	}
	if n.Token, err = auth.NewToken(); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	l, err := a.Store.CreateLink(n)
	switch {
	case errors.Is(err, store.ErrBadMode):
		http.Error(w, "mode must be download, upload or both", http.StatusBadRequest)
	case errors.Is(err, store.ErrModeNotAllowed):
		http.Error(w, "this folder is read-only: only download links are allowed", http.StatusBadRequest)
	case err != nil:
		http.Error(w, "internal error", http.StatusInternalServerError)
	default:
		a.audit(r, l.ID, "link_create", l.Label+" ("+string(l.Mode)+" on "+root.Name+")", 0)
		writeJSON(w, http.StatusCreated, a.viewOf(l, root.Name))
	}
}

func (a *admin) revokeLink(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.Error(w, "bad id", http.StatusBadRequest)
		return
	}
	switch err := a.Store.RevokeLink(id); {
	case errors.Is(err, store.ErrNotFound):
		http.Error(w, "not found", http.StatusNotFound)
	case err != nil:
		http.Error(w, "internal error", http.StatusInternalServerError)
	default:
		a.audit(r, id, "link_revoke", "", 0)
		if a.OnRevoke != nil {
			a.OnRevoke(id)
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
