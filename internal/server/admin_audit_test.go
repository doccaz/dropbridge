package server

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/doccaz/dropbridge/internal/store"
	"github.com/doccaz/dropbridge/internal/throttle"
)

func (e *env) events(t *testing.T) []store.AuditEvent {
	t.Helper()
	w := e.do("GET", "/api/audit", "", nil)
	if w.Code != 200 {
		t.Fatalf("GET /api/audit: %d %s", w.Code, w.Body)
	}
	var out []store.AuditEvent
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestAdminActionsAreAudited(t *testing.T) {
	e := newEnv(t)
	if w := e.do("POST", "/api/roots", `{"name":"docs","path":"docs","readOnly":false}`, nil); w.Code != 201 {
		t.Fatal(w.Code, w.Body)
	}
	w := e.do("POST", "/api/links", `{"label":"ACME","rootId":1,"mode":"both"}`, nil)
	if w.Code != 201 {
		t.Fatal(w.Code, w.Body)
	}
	var l struct {
		ID    int64
		Token string
	}
	json.Unmarshal(w.Body.Bytes(), &l)
	e.admin.Throttle = throttle.NewGroup()
	if w := e.do("PUT", "/api/settings", `{"globalKbps":512}`, nil); w.Code != 200 {
		t.Fatal("settings", w.Code, w.Body)
	}
	if w := e.do("DELETE", "/api/links/1", "", nil); w.Code != 204 {
		t.Fatal("revoke", w.Code, w.Body)
	}
	if w := e.do("DELETE", "/api/roots/1?withLinks=1", "", nil); w.Code != 204 {
		t.Fatal("remove root", w.Code, w.Body)
	}

	got := map[string]store.AuditEvent{}
	for _, a := range e.events(t) {
		got[a.Event] = a
		if l.Token != "" && strings.Contains(a.Detail, l.Token) {
			t.Fatalf("the link token must not be stored in the audit log: %+v", a)
		}
	}
	for _, ev := range []string{"root_add", "link_create", "bandwidth", "link_revoke", "root_remove"} {
		if _, ok := got[ev]; !ok {
			t.Errorf("missing %s event; have %v", ev, got)
		}
	}
	if got["link_create"].LinkID != l.ID || !strings.Contains(got["link_create"].Detail, "ACME") {
		t.Errorf("link_create: %+v", got["link_create"])
	}
	if got["link_revoke"].LinkID != 1 {
		t.Errorf("link_revoke: %+v", got["link_revoke"])
	}
	if !strings.Contains(got["bandwidth"].Detail, "512") {
		t.Errorf("bandwidth: %+v", got["bandwidth"])
	}
}

func TestAuditEndpointNeedsAuthAndPages(t *testing.T) {
	e := newEnv(t)
	if w := e.do("GET", "/api/audit", "", map[string]string{"Authorization": ""}); w.Code != 401 {
		t.Fatalf("audit must need the admin token: %d", w.Code)
	}
	for i := 0; i < 5; i++ {
		e.st.AddAudit(store.AuditEvent{Time: time.Now(), Event: "x", Detail: string(rune('a' + i))})
	}
	w := e.do("GET", "/api/audit?limit=2", "", nil)
	var first []store.AuditEvent
	json.Unmarshal(w.Body.Bytes(), &first)
	if len(first) != 2 || first[0].Detail != "e" {
		t.Fatalf("first page: %+v", first)
	}
	w = e.do("GET", "/api/audit?limit=2&before="+jsonInt(first[1].ID), "", nil)
	var second []store.AuditEvent
	json.Unmarshal(w.Body.Bytes(), &second)
	if len(second) != 2 || second[0].Detail != "c" {
		t.Fatalf("second page: %+v", second)
	}
	if w := e.do("GET", "/api/audit?before=abc", "", nil); w.Code != 400 {
		t.Fatalf("bad before: %d", w.Code)
	}
}

func jsonInt(n int64) string { b, _ := json.Marshal(n); return string(b) }

type closing struct {
	ClosesAt time.Time `json:"closesAt"`
	Closed   bool      `json:"closed"`
}

func TestClosingControls(t *testing.T) {
	e := newEnv(t)
	now := time.Unix(1_700_000_000, 0).UTC()
	g, err := NewGate(e.st)
	if err != nil {
		t.Fatal(err)
	}
	e.admin.Gate = g
	e.admin.Now = func() time.Time { return now }

	get := func() closing {
		w := e.do("GET", "/api/closing", "", nil)
		if w.Code != 200 {
			t.Fatalf("get: %d %s", w.Code, w.Body)
		}
		var c closing
		json.Unmarshal(w.Body.Bytes(), &c)
		return c
	}
	if c := get(); !c.ClosesAt.IsZero() || c.Closed {
		t.Fatalf("default: %+v", c)
	}
	post := func(body string) int { return e.do("POST", "/api/closing", body, nil).Code }

	if post(`{"action":"set","minutes":60}`) != 200 || !get().ClosesAt.Equal(now.Add(time.Hour)) {
		t.Fatalf("set: %+v", get())
	}
	if post(`{"action":"extend","minutes":30}`) != 200 || !get().ClosesAt.Equal(now.Add(90*time.Minute)) {
		t.Fatalf("extend must add to the current deadline: %+v", get())
	}
	if post(`{"action":"close"}`) != 200 || !get().Closed {
		t.Fatalf("close: %+v", get())
	}
	// extending an already-closed server reopens it for N minutes from now, not from the old deadline
	if post(`{"action":"extend","minutes":10}`) != 200 || !get().ClosesAt.Equal(now.Add(10*time.Minute)) || get().Closed {
		t.Fatalf("extend after close: %+v", get())
	}
	if post(`{"action":"never"}`) != 200 || !get().ClosesAt.IsZero() {
		t.Fatalf("never: %+v", get())
	}
	for _, bad := range []string{`{"action":"set","minutes":0}`, `{"action":"set","minutes":-5}`, `{"action":"set"}`, `{"action":"explode"}`, `{"action":"set","minutes":99999999}`, `nonsense`} {
		if c := post(bad); c != 400 {
			t.Errorf("%s: got %d want 400", bad, c)
		}
	}
	if w := e.do("POST", "/api/closing", `{"action":"never"}`, map[string]string{"Authorization": ""}); w.Code != 401 {
		t.Fatalf("closing must need the admin token: %d", w.Code)
	}
	evs := e.events(t)
	n := 0
	for _, a := range evs {
		if a.Event == "closing" {
			n++
		}
	}
	if n != 5 {
		t.Fatalf("every successful closing change must be audited, got %d", n)
	}
}

func TestClosingNotConfigured(t *testing.T) {
	e := newEnv(t) // no gate
	if w := e.do("POST", "/api/closing", `{"action":"close"}`, nil); w.Code != 501 {
		t.Fatalf("got %d want 501", w.Code)
	}
}
