package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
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
	Path     string          `json:"path"`   // public URL path to hand to the customer
	UsedUp   bool            `json:"usedUp"` // a limited link that has served all its downloads
}

func (a *admin) viewOf(l store.Link, rootName string) linkView {
	return linkView{Link: l, State: l.State(time.Now()), RootName: rootName, Path: "/s/" + l.Token, UsedUp: l.Exhausted()}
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
		Message      string `json:"message"`      // shown to the customer on the page
		AllowedTypes string `json:"allowedTypes"` // "pdf, .zip": the kinds of file an upload may be; empty = any
		MaxFileMiB   int64  `json:"maxFileMiB"`   // largest single upload, 0 = no limit
		MaxDownloads int64  `json:"maxDownloads"` // files the link may serve in all, 0 = no limit, 1 = a one-time link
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
		in.MaxDownloads < 0 || in.MaxDownloads > maxDownloadsCap,
		!transfer.ValidRate(in.RateKbps):
		http.Error(w, "invalid label, password, expiry, quota or rate", http.StatusBadRequest)
		return
	}
	message, types, rulesErr := checkRules(in.Message, in.AllowedTypes, in.MaxFileMiB)
	if rulesErr != "" {
		http.Error(w, rulesErr, http.StatusBadRequest)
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

	n := store.NewLink{Label: in.Label, RootID: root.ID, Subpath: sub, Mode: store.Mode(in.Mode), MaxBytes: in.MaxMiB << 20, RateKbps: in.RateKbps, Message: message, AllowedTypes: types, MaxFileBytes: in.MaxFileMiB << 20, MaxDownloads: in.MaxDownloads}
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

// updateLink edits a link after it was made: label, mode, password, expiry, quota and bandwidth. Only the
// fields present in the body change. A new, changed or removed password also ends the sessions that are
// open (see sessionFingerprint), so making a public share restricted really does shut the door.
func (a *admin) updateLink(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.Error(w, "bad id", http.StatusBadRequest)
		return
	}
	var in struct {
		Label         *string `json:"label"`
		Mode          *string `json:"mode"`
		Password      *string `json:"password"`      // set or change
		ClearPassword bool    `json:"clearPassword"` // remove
		ExpiresHours  *int    `json:"expiresHours"`  // from now; 0 = never
		MaxMiB        *int64  `json:"maxMiB"`        // 0 = unlimited
		RateKbps      *int64  `json:"rateKbps"`      // 0 = unlimited
		Message       *string `json:"message"`
		AllowedTypes  *string `json:"allowedTypes"`
		MaxFileMiB    *int64  `json:"maxFileMiB"`
		MaxDownloads  *int64  `json:"maxDownloads"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	bad := func(msg string) { http.Error(w, msg, http.StatusBadRequest) }
	var u store.LinkUpdate
	var changed []string
	if in.Label != nil {
		if utf8.RuneCountInString(*in.Label) > 100 {
			bad("label is too long")
			return
		}
		u.Label = in.Label
		changed = append(changed, "label")
	}
	if in.Mode != nil {
		m := store.Mode(*in.Mode)
		u.Mode = &m
		changed = append(changed, "mode")
	}
	switch {
	case in.Password != nil && in.ClearPassword:
		bad("set or remove the password, not both")
		return
	case in.Password != nil:
		if *in.Password == "" || len(*in.Password) > 200 {
			bad("password must be 1 to 200 characters (use clearPassword to remove it)")
			return
		}
		h, err := auth.HashPassword(*in.Password)
		if err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		u.PasswordHash = &h
		changed = append(changed, "password changed")
	case in.ClearPassword:
		empty := ""
		u.PasswordHash = &empty
		changed = append(changed, "password removed")
	}
	if in.MaxDownloads != nil {
		if *in.MaxDownloads < 0 || *in.MaxDownloads > maxDownloadsCap {
			bad("invalid download limit")
			return
		}
		u.MaxDownloads = in.MaxDownloads
		changed = append(changed, "download limit")
	}
	if in.Message != nil || in.AllowedTypes != nil || in.MaxFileMiB != nil {
		var msg, ty string
		var mib int64
		if in.Message != nil {
			msg = *in.Message
		}
		if in.AllowedTypes != nil {
			ty = *in.AllowedTypes
		}
		if in.MaxFileMiB != nil {
			mib = *in.MaxFileMiB
		}
		message, types, rulesErr := checkRules(msg, ty, mib)
		if rulesErr != "" {
			bad(rulesErr)
			return
		}
		if in.Message != nil {
			u.Message = &message
			changed = append(changed, "message")
		}
		if in.AllowedTypes != nil {
			u.AllowedTypes = &types
			changed = append(changed, "file types")
		}
		if in.MaxFileMiB != nil {
			b := mib << 20
			u.MaxFileBytes = &b
			changed = append(changed, "file size limit")
		}
	}
	if in.ExpiresHours != nil {
		if *in.ExpiresHours < 0 || *in.ExpiresHours > 24*365 {
			bad("invalid expiry")
			return
		}
		var t time.Time
		if *in.ExpiresHours > 0 {
			t = time.Now().Add(time.Duration(*in.ExpiresHours) * time.Hour).UTC().Truncate(time.Second)
		}
		u.ExpiresAt = &t
		changed = append(changed, "expiry")
	}
	if in.MaxMiB != nil {
		if *in.MaxMiB < 0 || *in.MaxMiB > 1<<24 {
			bad("invalid quota")
			return
		}
		b := *in.MaxMiB << 20
		u.MaxBytes = &b
		changed = append(changed, "quota")
	}
	if in.RateKbps != nil {
		if !transfer.ValidRate(*in.RateKbps) {
			bad("invalid rate")
			return
		}
		u.RateKbps = in.RateKbps
		changed = append(changed, "rate")
	}
	if len(changed) == 0 {
		bad("nothing to change")
		return
	}
	switch _, err := a.Store.UpdateLink(id, u); {
	case errors.Is(err, store.ErrNotFound):
		http.Error(w, "not found", http.StatusNotFound)
		return
	case errors.Is(err, store.ErrRevoked):
		http.Error(w, "this link is revoked; make a new one", http.StatusConflict)
		return
	case errors.Is(err, store.ErrBadMode):
		bad("mode must be download, upload or both")
		return
	case errors.Is(err, store.ErrModeNotAllowed):
		bad("this folder is read-only: only download links are allowed")
		return
	case err != nil:
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	l, root, err := a.Store.LinkByID(id)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	a.audit(r, id, "link_update", strings.Join(changed, ", "), 0)
	writeJSON(w, http.StatusOK, a.viewOf(l, root.Name))
}

const (
	maxMessageRunes = 2000
	maxDownloadsCap = 1_000_000
)

// checkRules validates what a link tells and asks of its customer and returns the stored forms. The message is
// shown as plain text, but control characters (other than line breaks and tabs) are refused anyway so they can
// never reach a terminal, a log or a screen reader.
func checkRules(message, types string, maxFileMiB int64) (msg, normTypes, problem string) {
	msg = strings.ReplaceAll(message, "\r\n", "\n")
	if utf8.RuneCountInString(msg) > maxMessageRunes {
		return "", "", "the message can be at most 2000 characters"
	}
	for _, r := range msg {
		if r == '\n' || r == '\t' {
			continue
		}
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			return "", "", "the message cannot contain control characters"
		}
	}
	norm, err := store.NormalizeTypes(types)
	if err != nil {
		return "", "", err.Error()
	}
	if maxFileMiB < 0 || maxFileMiB > 1<<23 {
		return "", "", "invalid file size limit"
	}
	return msg, norm, ""
}
