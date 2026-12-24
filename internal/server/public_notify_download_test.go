package server

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/doccaz/dropbridge/internal/store"
)

func downloads(h *hook) []map[string]any {
	var out []map[string]any
	for _, ev := range h.snapshot() {
		if ev["event"] == "download" {
			out = append(out, ev)
		}
	}
	return out
}

func auditCount(t *testing.T, st *store.Store, event string) int {
	t.Helper()
	es, err := st.ListAudit(0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range es {
		if e.Event == event {
			n++
		}
	}
	return n
}

// Every way a customer can take a file is in the activity log and announced, gathered into one message per link.
func TestDownloadsAreLoggedAndAnnouncedAsOneMessage(t *testing.T) {
	h := newHook(t)
	n := h.notifierWindow(t, time.Hour) // nothing is sent until Close
	e := newPenv(t, func(c *PublicConfig) { c.Notify = n; c.DirectMax = time.Hour })
	e.link("tok-dl", store.ModeBoth, func(n *store.NewLink) { n.Label = "ACME" })
	c := e.client()
	c.login("tok-dl", "")
	u, _ := upload(t, c, "one.txt", []byte("hello"), "k1", nil)
	if w := c.do("POST", "/api/uploads/"+u.ID+"/complete", nil, nil); w.Code != 200 {
		t.Fatal(w.Code)
	}

	get := func(method, url string, hdr map[string]string) *httptest.ResponseRecorder {
		t.Helper()
		w := c.do(method, url, nil, hdr)
		if w.Code != 200 && w.Code != 206 {
			t.Fatal(method, url, w.Code, w.Body.String())
		}
		return w
	}
	get("HEAD", "/api/download?path=one.txt", nil)                                   // asks, takes nothing
	get("GET", "/api/download?path=one.txt", map[string]string{"Range": "bytes=2-"}) // a later part of a download
	get("GET", "/api/preview?path=one.txt", nil)                                     // looking is not downloading
	if got := auditCount(t, e.st, "download"); got != 0 {
		t.Fatalf("none of those is a download: %d", got)
	}
	get("GET", "/api/download?path=one.txt", nil)
	var d struct{ Path string }
	w := c.json("POST", "/api/direct", map[string]any{"path": "one.txt"})
	if err := json.Unmarshal(w.Body.Bytes(), &d); err != nil || d.Path == "" {
		t.Fatal(w.Code, w.Body.String())
	}
	get("HEAD", d.Path, nil)
	get("GET", d.Path, nil)
	zipped := get("GET", "/api/zip", nil)
	for _, ev := range []string{"download", "download_direct", "download_zip"} {
		if got := auditCount(t, e.st, ev); got != 1 {
			t.Errorf("activity log: %d %q entries, want 1", got, ev)
		}
	}

	n.Close(5 * time.Second)
	h.waitKind("download", 1)
	got := downloads(h)
	if len(got) != 1 {
		t.Fatalf("three downloads, one message: %v", h.kinds())
	}
	ev := got[0]
	if ev["link"] != "ACME" || ev["count"].(float64) != 3 || ev["bytes"].(float64) != float64(10+zipped.Body.Len()) {
		t.Fatalf("%v", ev)
	}
}
