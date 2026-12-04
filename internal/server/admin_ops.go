package server

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"github.com/doccaz/dropbridge/internal/store"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// auditFilterFrom reads the filters of the activity log from a query string. Dates are whole days (YYYY-MM-DD, UTC), both
// ends included; the event is a name, not a pattern; the text is matched as plain text.
func auditFilterFrom(q url.Values) (store.AuditFilter, error) {
	var f store.AuditFilter
	if v := q.Get("link"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			return f, errors.New("bad link")
		}
		f.LinkID = n
	}
	if v := q.Get("event"); v != "" {
		if !eventName.MatchString(v) {
			return f, errors.New("bad event")
		}
		f.Event = v
	}
	if v := q.Get("from"); v != "" {
		t, err := time.Parse("2006-01-02", v)
		if err != nil {
			return f, errors.New("bad from date (use YYYY-MM-DD)")
		}
		f.From = t
	}
	if v := q.Get("to"); v != "" {
		t, err := time.Parse("2006-01-02", v)
		if err != nil {
			return f, errors.New("bad to date (use YYYY-MM-DD)")
		}
		f.To = t.Add(24*time.Hour - time.Second)
	}
	if !f.From.IsZero() && !f.To.IsZero() && f.To.Before(f.From) {
		return f, errors.New("the end date is before the start date")
	}
	if v := q.Get("q"); v != "" {
		if utf8.RuneCountInString(v) > 100 {
			return f, errors.New("search text is too long")
		}
		f.Text = v
	}
	return f, nil
}

var eventName = regexp.MustCompile(`^[a-z_]{1,40}$`)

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
	f, err := auditFilterFrom(q)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	evs, err := a.Store.QueryAudit(f, before, limit)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, evs)
}

// csvCell makes a value safe to open in a spreadsheet: one that starts with = + - @ or a tab or return is a formula to
// Excel and LibreOffice, so it gets a quote in front (customers choose file names, so this is not hypothetical).
func csvCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

const defaultMaxExportRows = 100000

// auditCSV exports the activity log (with the same filters as the list) as CSV, newest first, up to MaxExportRows.
func (a *admin) auditCSV(w http.ResponseWriter, r *http.Request) {
	f, err := auditFilterFrom(r.URL.Query())
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	max := a.MaxExportRows
	if max <= 0 {
		max = defaultMaxExportRows
	}
	labels := map[int64]string{}
	if links, err := a.Store.ListLinks(); err == nil {
		for _, l := range links {
			labels[l.ID] = l.Label
		}
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="dropbridge-activity.csv"`)
	w.Header().Set("Cache-Control", "no-store")
	// the count is not known before streaming: ask for one more than the limit to say whether it was cut
	var rows []store.AuditEvent
	var cursor int64
	for len(rows) < max+1 {
		page, err := a.Store.QueryAudit(f, cursor, 1000)
		if err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		if len(page) == 0 {
			break
		}
		rows = append(rows, page...)
		cursor = page[len(page)-1].ID
	}
	if len(rows) > max {
		rows = rows[:max]
		w.Header().Set("X-Dropbridge-Truncated", "1")
	}
	cw := csv.NewWriter(w)
	cw.Write([]string{"time", "event", "link_id", "link", "ip", "detail", "bytes", "actor"})
	for _, e := range rows {
		cw.Write([]string{e.Time.UTC().Format(time.RFC3339), csvCell(e.Event), strconv.FormatInt(e.LinkID, 10), csvCell(labels[e.LinkID]), csvCell(e.IP), csvCell(e.Detail), strconv.FormatInt(e.Bytes, 10), csvCell(e.Actor)})
	}
	cw.Flush()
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
