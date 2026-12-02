package server

import (
	"bytes"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/doccaz/dropbridge/internal/auth"
	"github.com/doccaz/dropbridge/internal/store"
)

func auditOf(t *testing.T, e *penv, event string) []store.AuditEvent {
	t.Helper()
	all, err := e.st.ListAudit(0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	var out []store.AuditEvent
	for _, a := range all {
		if a.Event == event {
			out = append(out, a)
		}
	}
	return out
}

func TestAuditSessionEvents(t *testing.T) {
	e := newPenv(t, nil)
	hash, _ := auth.HashPassword("pw")
	l := e.link("tok-a", store.ModeBoth, func(n *store.NewLink) { n.PasswordHash = hash })
	c := e.client()
	c.login("nope-token", "")
	c.login("tok-a", "wrong")
	c.login("tok-a", "pw")

	if a := auditOf(t, e, "unknown_token"); len(a) != 1 || a[0].IP != "198.51.100.7" || a[0].LinkID != 0 {
		t.Fatalf("unknown_token: %+v", a)
	}
	if a := auditOf(t, e, "password_fail"); len(a) != 1 || a[0].LinkID != l.ID {
		t.Fatalf("password_fail: %+v", a)
	}
	if a := auditOf(t, e, "session_start"); len(a) != 1 || a[0].LinkID != l.ID {
		t.Fatalf("session_start: %+v", a)
	}
	all, _ := e.st.ListAudit(0, 100)
	for _, a := range all {
		if strings.Contains(a.Detail, "nope-token") || strings.Contains(a.Detail, "tok-a") || strings.Contains(a.Detail, "pw") {
			t.Fatalf("link tokens and passwords must never reach the audit log: %+v", a)
		}
	}
}

// Parallel ranged downloads must produce ONE record per file, not one per Range request.
func TestAuditDownloadOncePerFile(t *testing.T) {
	e := newPenv(t, nil)
	e.link("tok-d", store.ModeBoth, nil)
	c := e.client()
	c.login("tok-d", "")
	c.do("GET", "/api/download?path=a.txt", nil, map[string]string{"Range": "bytes=0-4"})
	c.do("GET", "/api/download?path=a.txt", nil, map[string]string{"Range": "bytes=5-"})
	c.do("GET", "/api/download?path=a.txt", nil, map[string]string{"Range": "bytes=8-9"})
	if a := auditOf(t, e, "download"); len(a) != 1 || a[0].Detail != "a.txt" || a[0].Bytes != int64(len("hello world")) {
		t.Fatalf("want exactly one download record with the file size, got %+v", a)
	}
	c.do("GET", "/api/download?path=a.txt", nil, nil) // a second, whole-file fetch is a second download
	if a := auditOf(t, e, "download"); len(a) != 2 {
		t.Fatalf("second full download not recorded: %+v", a)
	}
	c.do("GET", "/api/download?path=missing.txt", nil, nil)
	if a := auditOf(t, e, "download"); len(a) != 2 {
		t.Fatalf("a failed download must not be recorded as a download: %+v", a)
	}
}

func TestAuditUploadComplete(t *testing.T) {
	e := newPenv(t, nil)
	l := e.link("tok-u", store.ModeBoth, nil)
	c := e.client()
	c.login("tok-u", "")
	u, _ := upload(t, c, "report.bin", bytes.Repeat([]byte("x"), 300), "k1", nil)
	if a := auditOf(t, e, "upload_complete"); len(a) != 0 {
		t.Fatalf("chunks alone must not be logged: %+v", a)
	}
	if w := c.json("POST", "/api/uploads/"+u.ID+"/complete", nil); w.Code != 200 {
		t.Fatalf("complete: %d %s", w.Code, w.Body)
	}
	a := auditOf(t, e, "upload_complete")
	if len(a) != 1 || a[0].Detail != "report.bin" || a[0].Bytes != 300 || a[0].LinkID != l.ID {
		t.Fatalf("upload_complete: %+v", a)
	}
	// same name again: the record must carry the final stored name, not the requested one
	u2, _ := upload(t, c, "report.bin", []byte("yy"), "k2", nil)
	c.json("POST", "/api/uploads/"+u2.ID+"/complete", nil)
	a = auditOf(t, e, "upload_complete")
	if len(a) != 2 || a[0].Detail != "report (1).bin" {
		t.Fatalf("collision must log the stored name: %+v", a)
	}
}

func TestAuditUploadAbort(t *testing.T) {
	e := newPenv(t, nil)
	e.link("tok-x", store.ModeBoth, nil)
	c := e.client()
	c.login("tok-x", "")
	w := c.json("POST", "/api/uploads", map[string]any{"path": "a.bin", "size": 10, "resumeKey": "1"})
	u := decode[uploadView](t, w)
	c.do("DELETE", "/api/uploads/"+u.ID, nil, nil)
	if a := auditOf(t, e, "upload_abort"); len(a) != 1 || a[0].Detail != "a.bin" {
		t.Fatalf("upload_abort: %+v", a)
	}
}

// A scanner hammering unknown tokens must not grow the table without bound.
func TestAuditStopsLoggingBlockedIP(t *testing.T) {
	e := newPenv(t, nil)
	c := e.client()
	for i := 0; i < 50; i++ {
		c.login("guess", "")
	}
	if a := auditOf(t, e, "unknown_token"); len(a) > 10 {
		t.Fatalf("a rate-limited IP must stop producing audit rows, got %d", len(a))
	}
}

// ---- close gate ---------------------------------------------------------------------

func TestClosedGateBlocksPublicButNotHealth(t *testing.T) {
	var g *Gate
	e := newPenv(t, func(c *PublicConfig) {
		var err error
		if g, err = NewGate(c.Store); err != nil {
			t.Fatal(err)
		}
		c.Gate = g
		c.UI = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("<div id=app>THE APP</div>")) })
	})
	e.link("tok-g", store.ModeBoth, nil)
	c := e.client()
	if w := c.login("tok-g", ""); w.Code != 200 {
		t.Fatalf("open gate: %d", w.Code)
	}
	g.Set(e.now.Add(time.Hour))
	if w := c.do("GET", "/api/me", nil, nil); w.Code != 200 {
		t.Fatalf("before the deadline: %d", w.Code)
	}
	if me := decode[meView](t, c.do("GET", "/api/me", nil, nil)); !me.ClosesAt.Equal(e.now.Add(time.Hour)) {
		t.Fatalf("me must announce the closing time, got %v", me.ClosesAt)
	}
	e.now = e.now.Add(time.Hour) // deadline reached

	if w := c.do("GET", "/api/me", nil, nil); w.Code != 503 || !strings.Contains(w.Body.String(), `"closed"`) {
		t.Fatalf("an existing session must stop working: %d %s", w.Code, w.Body)
	}
	if w := c.login("tok-g", ""); w.Code != 503 {
		t.Fatalf("new sessions must be refused: %d", w.Code)
	}
	// the link page keeps its 410 for non-browser clients, but a person gets the app, which explains it in a card
	// (a bare line of text was the only unstyled page a customer could meet)
	if w := c.do("GET", "/s/tok-g", nil, nil); w.Code != 410 || !strings.Contains(w.Body.String(), "THE APP") {
		t.Fatalf("link page: %d %q", w.Code, w.Body)
	}
	if w := c.do("PUT", "/api/uploads/x/0", strings.NewReader("a"), nil); w.Code != 503 {
		t.Fatalf("uploads: %d", w.Code)
	}
	if w := c.do("GET", "/healthz", nil, nil); w.Code != 200 {
		t.Fatalf("/healthz must stay 200 while closed or probes restart the container, got %d", w.Code)
	}
	g.Set(e.now.Add(time.Hour)) // reopened from the admin
	if w := c.do("GET", "/api/me", nil, nil); w.Code != 200 {
		t.Fatalf("reopen must work without a new login: %d", w.Code)
	}
}
