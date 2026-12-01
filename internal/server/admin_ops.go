package server

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"
)

func (a *admin) listAudit(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var before int64
	if v := q.Get("before"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			http.Error(w, "bad before", http.StatusBadRequest)
			return
		}
		before = n
	}
	limit := 100
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			http.Error(w, "bad limit", http.StatusBadRequest)
			return
		}
		limit = n
	}
	evs, err := a.Store.ListAudit(before, limit)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, evs)
}

type closingView struct {
	ClosesAt time.Time `json:"closesAt"` // zero value: never
	Closed   bool      `json:"closed"`
	Now      time.Time `json:"now"`
}

func (a *admin) closingView() closingView {
	now := a.Now().UTC()
	return closingView{ClosesAt: a.Gate.ClosesAt().UTC(), Closed: a.Gate.Closed(now), Now: now}
}

func (a *admin) getClosing(w http.ResponseWriter, r *http.Request) {
	if a.Gate == nil {
		http.Error(w, "closing time is not enabled", http.StatusNotImplemented)
		return
	}
	writeJSON(w, http.StatusOK, a.closingView())
}

const maxClosingMinutes = 60 * 24 * 365

// postClosing changes when the public side stops serving.
// set: now+minutes; extend: current deadline+minutes (from now if none or already passed);
// close: right now; never: no deadline (also reopens).
func (a *admin) postClosing(w http.ResponseWriter, r *http.Request) {
	if a.Gate == nil {
		http.Error(w, "closing time is not enabled", http.StatusNotImplemented)
		return
	}
	var in struct {
		Action  string `json:"action"`
		Minutes int    `json:"minutes"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	now := a.Now()
	var at time.Time
	switch in.Action {
	case "set", "extend":
		if in.Minutes < 1 || in.Minutes > maxClosingMinutes {
			http.Error(w, "minutes must be between 1 and "+strconv.Itoa(maxClosingMinutes), http.StatusBadRequest)
			return
		}
		base := now
		if in.Action == "extend" {
			if cur := a.Gate.ClosesAt(); cur.After(now) {
				base = cur
			}
		}
		at = base.Add(time.Duration(in.Minutes) * time.Minute)
	case "close":
		at = now
	case "never":
	default:
		http.Error(w, "action must be set, extend, close or never", http.StatusBadRequest)
		return
	}
	if err := a.Gate.Set(at); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	detail := in.Action
	if in.Action == "set" || in.Action == "extend" {
		detail += " " + strconv.Itoa(in.Minutes) + " min"
	}
	a.audit(r, 0, "closing", detail, 0)
	writeJSON(w, http.StatusOK, a.closingView())
}
