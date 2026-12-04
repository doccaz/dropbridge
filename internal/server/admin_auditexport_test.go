package server

import (
	"encoding/csv"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/doccaz/dropbridge/internal/store"
)

func seedLog(t *testing.T, e *env) (a, b lv) {
	t.Helper()
	root := addRoot(t, e, "Up", "up", false)
	a = mkLinkNamed(t, e, root, `Alpha, "one"`)
	b = mkLinkNamed(t, e, root, "Beta")
	base := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	add := func(day int, link int64, ev, detail string, bytes int64) {
		e.st.AddAudit(store.AuditEvent{Time: base.Add(time.Duration(day) * 24 * time.Hour), LinkID: link, IP: "203.0.113.9", Event: ev, Detail: detail, Bytes: bytes})
	}
	add(0, a.ID, "upload_complete", "report.pdf", 100)
	add(1, b.ID, "upload_complete", "=HYPERLINK(\"http://evil\",\"x\")", 5)
	add(2, a.ID, "download", "+SUM(1+1)", 7)
	add(3, a.ID, "upload_complete", "@cmd", 8)
	add(4, 0, "root_add", "-2+3", 0)
	add(5, a.ID, "upload_complete", "name, with \"quotes\" and, commas", 9)
	return a, b
}

func mkLinkNamed(t *testing.T, e *env, root int64, label string) lv {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"label": label, "rootId": root, "mode": "both"})
	w := e.do("POST", "/api/links", string(b), nil)
	if w.Code != 201 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	var l lv
	json.Unmarshal(w.Body.Bytes(), &l)
	return l
}

func TestTheActivityLogCanBeFiltered(t *testing.T) {
	e := newEnv(t)
	a, _ := seedLog(t, e)
	get := func(qs string) []store.AuditEvent {
		t.Helper()
		w := e.do("GET", "/api/audit?"+qs, "", nil)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", qs, w.Code, w.Body)
		}
		var out []store.AuditEvent
		json.Unmarshal(w.Body.Bytes(), &out)
		return out
	}
	if n := len(get("link=" + itoa(a.ID))); n < 4 {
		t.Fatalf("link filter: %d", n)
	}
	for _, ev := range get("event=upload_complete") {
		if ev.Event != "upload_complete" {
			t.Fatalf("%+v", ev)
		}
	}
	if got := get("event=upload_complete&from=2026-12-02&to=2026-12-04"); len(got) != 2 {
		t.Fatalf("whole days, both ends included: %d", len(got))
	}
	if got := get("q=REPORT"); len(got) != 1 || got[0].Detail != "report.pdf" {
		t.Fatalf("%+v", got)
	}
	for _, bad := range []string{"link=abc", "event=Not Valid!", "from=yesterday", "to=2026-13-45", "from=2026-12-05&to=2026-12-01", "q=" + strings.Repeat("x", 101)} {
		if w := e.do("GET", "/api/audit?"+strings.ReplaceAll(bad, " ", "%20"), "", nil); w.Code != 400 {
			t.Errorf("%s: %d", bad, w.Code)
		}
	}
}

func TestTheCSVExportIsCompleteAndCannotRunAFormula(t *testing.T) {
	e := newEnv(t)
	a, _ := seedLog(t, e)
	w := e.do("GET", "/api/audit.csv", "", nil)
	if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/csv") || !strings.Contains(w.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("%d %v", w.Code, w.Header())
	}
	rows, err := csv.NewReader(strings.NewReader(w.Body.String())).ReadAll()
	if err != nil {
		t.Fatalf("it must be valid CSV, however nasty the contents: %v\n%s", err, w.Body)
	}
	head := strings.Join(rows[0], ",")
	if head != "time,event,link_id,link,ip,detail,bytes,actor" {
		t.Fatalf("header %q", head)
	}
	if len(rows) < 7 {
		t.Fatalf("every event is a row: %d", len(rows))
	}
	for _, r := range rows[1:] {
		for _, cell := range r {
			if cell != "" && strings.ContainsAny(cell[:1], "=+-@\t\r") {
				t.Fatalf("a cell that starts with %q is a formula to a spreadsheet: %q", cell[:1], cell)
			}
		}
	}
	by := map[string][]string{}
	for _, r := range rows[1:] {
		by[r[5]] = r
	}
	if r := by["'=HYPERLINK(\"http://evil\",\"x\")"]; r == nil {
		t.Fatalf("the dangerous cell is kept, with a quote in front: %v", by)
	}
	if by["'+SUM(1+1)"] == nil || by["'@cmd"] == nil || by["'-2+3"] == nil {
		t.Fatalf("%v", by)
	}
	if r := by[`name, with "quotes" and, commas`]; r == nil || r[3] != `Alpha, "one"` || r[2] != itoa(a.ID) {
		t.Fatalf("commas and quotes survive a round trip, and the link's name is there: %v", r)
	}
	if r := by["report.pdf"]; r == nil || r[0] != "2026-12-01T12:00:00Z" || r[1] != "upload_complete" || r[4] != "203.0.113.9" || r[6] != "100" {
		t.Fatalf("%v", r)
	}
}

func TestTheCSVFollowsTheFiltersAndNeedsTheAdmin(t *testing.T) {
	e := newEnv(t)
	seedLog(t, e)
	w := e.do("GET", "/api/audit.csv?event=download", "", nil)
	rows, _ := csv.NewReader(strings.NewReader(w.Body.String())).ReadAll()
	if len(rows) != 2 {
		t.Fatalf("one download plus the header: %d\n%s", len(rows), w.Body)
	}
	if w := e.do("GET", "/api/audit.csv?from=nope", "", nil); w.Code != 400 {
		t.Fatalf("%d", w.Code)
	}
	if w := e.do("GET", "/api/audit.csv", "", map[string]string{"Authorization": ""}); w.Code != 401 {
		t.Fatalf("%d", w.Code)
	}
}

func TestTheCSVHasALimitSoItCannotRunAwayWithMemoryOrTime(t *testing.T) {
	e := newEnv(t)
	for i := 0; i < 30; i++ {
		e.st.AddAudit(store.AuditEvent{Time: time.Now(), Event: "download", Detail: "x"})
	}
	e.admin.MaxExportRows = 10
	w := e.do("GET", "/api/audit.csv", "", nil)
	rows, _ := csv.NewReader(strings.NewReader(w.Body.String())).ReadAll()
	if len(rows) != 11 {
		t.Fatalf("10 rows and the header: %d", len(rows))
	}
	if w.Header().Get("X-Dropbridge-Truncated") != "1" {
		t.Fatalf("the cut is announced: %v", w.Header())
	}
}
