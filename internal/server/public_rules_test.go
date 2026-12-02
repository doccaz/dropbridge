package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/doccaz/dropbridge/internal/store"
)

func rulesLink(e *penv, tok string, mut func(*store.NewLink)) store.Link {
	return e.link(tok, store.ModeBoth, func(n *store.NewLink) {
		n.Label = "R"
		if mut != nil {
			mut(n)
		}
	})
}

func TestMeCarriesTheRulesAndTheMessage(t *testing.T) {
	e := newPenv(t, nil)
	rulesLink(e, "tr", func(n *store.NewLink) {
		n.Message = "Upload the logs\nnamed by date"
		n.AllowedTypes = ".log,.zip"
		n.MaxFileBytes = 5 << 20
	})
	c := e.client()
	w := c.login("tr", "")
	var me struct {
		Message      string   `json:"message"`
		AllowedTypes []string `json:"allowedTypes"`
		MaxFileBytes int64    `json:"maxFileBytes"`
	}
	me = decode[struct {
		Message      string   `json:"message"`
		AllowedTypes []string `json:"allowedTypes"`
		MaxFileBytes int64    `json:"maxFileBytes"`
	}](t, w)
	if me.Message != "Upload the logs\nnamed by date" || strings.Join(me.AllowedTypes, ",") != ".log,.zip" || me.MaxFileBytes != 5<<20 {
		t.Fatalf("%+v", me)
	}
	// a link without rules says so with an empty list, not null
	rulesLink(e, "plain", nil)
	w = e.client().login("plain", "")
	if !strings.Contains(w.Body.String(), `"allowedTypes":[]`) {
		t.Fatalf("an empty list is easier on the page than null: %s", w.Body)
	}
}

func TestTheMessageIsNotShownBeforeLoggingIn(t *testing.T) {
	e := newPenv(t, nil)
	rulesLink(e, "tr", func(n *store.NewLink) { n.Message = "SECRET INSTRUCTIONS"; n.PasswordHash = hashPW(t, "pw") })
	c := e.client()
	if w := c.login("tr", "wrong"); strings.Contains(w.Body.String(), "SECRET") {
		t.Fatalf("the message reached someone without the password: %s", w.Body)
	}
	if w := c.do("GET", "/api/me", nil, nil); strings.Contains(w.Body.String(), "SECRET") {
		t.Fatalf("%s", w.Body)
	}
}

func TestAnUploadOfTheWrongTypeIsRefusedBeforeAnythingIsReserved(t *testing.T) {
	h := newHook(t)
	e := newPenv(t, func(c *PublicConfig) { c.Notify = h.notifier(t) })
	l := rulesLink(e, "tt", func(n *store.NewLink) { n.AllowedTypes = ".log,.zip"; n.MaxBytes = 1000 })
	c := e.client()
	c.login("tt", "")
	for _, name := range []string{"virus.exe", "noextension", "report.log.exe", "dir.log/readme.txt"} {
		w := c.json("POST", "/api/uploads", map[string]any{"path": name, "size": 10, "resumeKey": "k" + name})
		if w.Code != 415 || !strings.Contains(w.Body.String(), "kind of file") {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	for _, name := range []string{"a.log", "B.ZIP", "sub/c.Log"} {
		w := c.json("POST", "/api/uploads", map[string]any{"path": name, "size": 10, "resumeKey": "k" + name})
		if w.Code != 201 {
			t.Errorf("%s should be accepted: %d %s", name, w.Code, w.Body)
		}
	}
	got, _, _ := e.st.LinkByID(l.ID)
	if got.UsedBytes != 30 {
		t.Fatalf("only the three accepted files use quota: %d", got.UsedBytes)
	}
	left, _ := os.ReadDir(filepath.Join(e.dir, "in", ".dropbridge-partial"))
	if len(left) != 3 {
		t.Fatalf("a refused file must not leave a staging file: %d", len(left))
	}
	// a refusal is not a full quota: nobody gets paged about it
	for i := 0; i < 5; i++ {
		c.json("POST", "/api/uploads", map[string]any{"path": "x.exe", "size": 5000, "resumeKey": "z" + string(rune('a'+i))})
	}
	h.settle()
	for _, k := range h.kinds() {
		if k == "quota_full" || k == "low_disk" {
			t.Fatalf("a rule refusal raised %s", k)
		}
	}
}

func TestTheSizeLimitIsPerFileAndExact(t *testing.T) {
	e := newPenv(t, nil)
	l := rulesLink(e, "ts", func(n *store.NewLink) { n.MaxFileBytes = 100 })
	c := e.client()
	c.login("ts", "")
	if w := c.json("POST", "/api/uploads", map[string]any{"path": "exact.bin", "size": 100, "resumeKey": "a"}); w.Code != 201 {
		t.Fatalf("exactly the limit is accepted: %d %s", w.Code, w.Body)
	}
	w := c.json("POST", "/api/uploads", map[string]any{"path": "over.bin", "size": 101, "resumeKey": "b"})
	if w.Code != 413 || !strings.Contains(w.Body.String(), "larger than") {
		t.Fatalf("one byte over: %d %s", w.Code, w.Body)
	}
	// ... and the quota refusal is a different 413 with different words, so the page can tell them apart
	l2 := rulesLink(e, "tq", func(n *store.NewLink) { n.MaxBytes = 50 })
	c2 := e.client()
	c2.login("tq", "")
	w = c2.json("POST", "/api/uploads", map[string]any{"path": "q.bin", "size": 60, "resumeKey": "c"})
	if w.Code != 413 || strings.Contains(w.Body.String(), "larger than") || !strings.Contains(w.Body.String(), "quota") {
		t.Fatalf("quota: %d %s", w.Code, w.Body)
	}
	_ = l2
	got, _, _ := e.st.LinkByID(l.ID)
	if got.UsedBytes != 100 {
		t.Fatalf("a refused file uses no quota: %d", got.UsedBytes)
	}
	// 0 means no limit
	rulesLink(e, "tn", nil)
	c3 := e.client()
	c3.login("tn", "")
	if w := c3.json("POST", "/api/uploads", map[string]any{"path": "big.bin", "size": 1 << 30, "resumeKey": "d"}); w.Code != 201 {
		t.Fatalf("no limit: %d", w.Code)
	}
}

func TestTightenedRulesEndAResumedUploadAndGiveItsQuotaBack(t *testing.T) {
	e := newPenv(t, nil)
	l := rulesLink(e, "tr", func(n *store.NewLink) { n.MaxBytes = 1000 })
	c := e.client()
	c.login("tr", "")
	if w := c.json("POST", "/api/uploads", map[string]any{"path": "data.exe", "size": 400, "resumeKey": "k"}); w.Code != 201 {
		t.Fatal(w.Code)
	}
	if got, _, _ := e.st.LinkByID(l.ID); got.UsedBytes != 400 {
		t.Fatalf("%d", got.UsedBytes)
	}
	pdf := ".pdf"
	if _, err := e.st.UpdateLink(l.ID, store.LinkUpdate{AllowedTypes: &pdf}); err != nil {
		t.Fatal(err)
	}
	w := c.json("POST", "/api/uploads", map[string]any{"path": "data.exe", "size": 400, "resumeKey": "k"})
	if w.Code != 415 {
		t.Fatalf("resuming under the new rules: %d %s", w.Code, w.Body)
	}
	if got, _, _ := e.st.LinkByID(l.ID); got.UsedBytes != 0 {
		t.Fatalf("the stale session must give its quota back now, not after the sweep: %d", got.UsedBytes)
	}
	if _, err := e.st.UploadByKey(l.ID, "k"); err == nil {
		t.Fatal("the stale session is still stored")
	}
	if left, _ := os.ReadDir(filepath.Join(e.dir, "in", ".dropbridge-partial")); len(left) != 0 {
		t.Fatalf("its staging file is still there: %d", len(left))
	}
}

func TestDownloadOnlyLinksAreUnaffected(t *testing.T) {
	e := newPenv(t, nil)
	e.link("td", store.ModeDownload, func(n *store.NewLink) { n.AllowedTypes = ".pdf" })
	c := e.client()
	c.login("td", "")
	if w := c.do("GET", "/api/download?path=a.txt", nil, nil); w.Code != 200 {
		t.Fatalf("the file type rule is for uploads: %d", w.Code)
	}
	_ = time.Now
}
