package server

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/doccaz/dropbridge/internal/store"
	"github.com/doccaz/dropbridge/internal/ui"
)

func limited(e *penv, tok string, max int64, mode store.Mode) store.Link {
	return e.link(tok, mode, func(n *store.NewLink) { n.MaxDownloads = max; n.Label = "L" })
}

func used(t *testing.T, e *penv, id int64) int64 {
	t.Helper()
	l, _, err := e.st.LinkByID(id)
	if err != nil {
		t.Fatal(err)
	}
	return l.UsedDownloads
}

const limitWords = "download limit"

func TestAOneTimeLinkServesOneSessionOneFileEvenInManyParts(t *testing.T) {
	e := directEnv(t, time.Hour, nil)
	l := limited(e, "once", 1, store.ModeBoth)
	c := e.client()
	c.login("once", "")
	if w := c.do("GET", "/api/download?path=a.txt", nil, nil); w.Code != 200 || w.Body.String() != "hello world" {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	// the counter is now at its limit; the same session's parallel and resumed requests for that file still finish
	var wg sync.WaitGroup
	var bad atomic.Int32
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w := c.do("GET", "/api/download?path=a.txt", nil, map[string]string{"Range": fmt.Sprintf("bytes=%d-", i%8)})
			if w.Code != 206 {
				bad.Add(1)
			}
		}()
	}
	wg.Wait()
	if bad.Load() != 0 || used(t, e, l.ID) != 1 {
		t.Fatalf("%d refused, used=%d: the last allowed download must be able to finish", bad.Load(), used(t, e, l.ID))
	}
	// another file in the same session is another download: none left
	if w := c.do("GET", "/api/download?path=deep/b.txt", nil, nil); w.Code != 403 || !strings.Contains(w.Body.String(), limitWords) {
		t.Fatalf("a second file: %d %s", w.Code, w.Body)
	}
	// another session is another download: none left
	other := e.client()
	other.login("once", "")
	if w := other.do("GET", "/api/download?path=a.txt", nil, nil); w.Code != 403 || !strings.Contains(w.Body.String(), limitWords) {
		t.Fatalf("a second session: %d %s", w.Code, w.Body)
	}
	if used(t, e, l.ID) != 1 {
		t.Fatalf("refusals count nothing: %d", used(t, e, l.ID))
	}
}

func TestStartingAtALaterByteIsNoWayAroundTheCount(t *testing.T) {
	e := directEnv(t, time.Hour, nil)
	l := limited(e, "two", 2, store.ModeBoth)
	c := e.client()
	c.login("two", "")
	if w := c.do("GET", "/api/download?path=a.txt", nil, map[string]string{"Range": "bytes=6-"}); w.Code != 206 {
		t.Fatalf("%d", w.Code)
	}
	if used(t, e, l.ID) != 1 {
		t.Fatalf("a range that starts late still takes a claim when none is held: %d", used(t, e, l.ID))
	}
	// the claim is held now, so later parts of the same file are free
	c.do("GET", "/api/download?path=a.txt", nil, map[string]string{"Range": "bytes=0-3"})
	if used(t, e, l.ID) != 1 {
		t.Fatalf("%d", used(t, e, l.ID))
	}
}

func TestOnlyAFileThatOpensAndIsFetchedForRealIsCounted(t *testing.T) {
	e := directEnv(t, time.Hour, nil)
	l := limited(e, "n", 3, store.ModeBoth)
	c := e.client()
	c.login("n", "")
	if w := c.do("HEAD", "/api/download?path=a.txt", nil, nil); w.Code != 200 {
		t.Fatalf("head %d", w.Code)
	}
	if w := c.do("GET", "/api/download?path=nope.txt", nil, nil); w.Code != 404 {
		t.Fatalf("missing %d", w.Code)
	}
	if w := c.do("GET", "/api/download?path=deep", nil, nil); w.Code == 200 {
		t.Fatalf("a folder %d", w.Code)
	}
	if used(t, e, l.ID) != 0 {
		t.Fatalf("a HEAD, a missing file and a folder spend nothing: %d", used(t, e, l.ID))
	}
	// the same file spelled differently is still one download
	c.do("GET", "/api/download?path=a.txt", nil, nil)
	c.do("GET", "/api/download?path=./a.txt", nil, nil)
	c.do("GET", "/api/download?path=deep/../a.txt", nil, nil)
	if used(t, e, l.ID) != 1 {
		t.Fatalf("one file under three spellings: %d", used(t, e, l.ID))
	}
}

func TestEveryOtherWayToFetchContentIsRefusedOnALimitedLink(t *testing.T) {
	e := directEnv(t, time.Hour, nil)
	l := limited(e, "lim", 5, store.ModeBoth)
	c := e.client()
	c.login("lim", "")
	if w := c.do("GET", "/api/preview?path=a.txt", nil, nil); w.Code != 403 {
		t.Errorf("preview serves the whole file: %d", w.Code)
	}
	if w := c.do("GET", "/api/zip?path=deep", nil, nil); w.Code != 403 {
		t.Errorf("a ZIP serves many files: %d", w.Code)
	}
	if w := c.json("POST", "/api/direct", map[string]any{"path": "a.txt"}); w.Code != 403 {
		t.Errorf("a direct link can be fetched by a link scanner and would spend the download: %d", w.Code)
	}
	if used(t, e, l.ID) != 0 {
		t.Fatalf("%d", used(t, e, l.ID))
	}
	// a direct link made before the link became limited stops working at use time
	free := e.link("free", store.ModeBoth, nil)
	d, _, _ := makeDirect(t, e, "free", "a.txt", 10)
	if w := e.fetch("GET", d.Path, nil); w.Code != 200 {
		t.Fatalf("%d", w.Code)
	}
	max := int64(1)
	e.st.UpdateLink(free.ID, store.LinkUpdate{MaxDownloads: &max})
	if w := e.fetch("GET", d.Path, nil); w.Code != 404 {
		t.Fatalf("a direct link on a link that has since become limited must fail closed: %d", w.Code)
	}
}

func TestAClaimSurvivesARestart(t *testing.T) {
	e := directEnv(t, time.Hour, nil)
	l := limited(e, "r", 1, store.ModeBoth)
	c := e.client()
	c.login("r", "")
	c.do("GET", "/api/download?path=a.txt", nil, nil)
	// a new handler on the same store and key: the same cookie, the same claim
	h2 := NewPublic(PublicConfig{Store: e.st, SessionKey: []byte("test-session-key-test-session-key"), Now: func() time.Time { return e.now }, UI: ui.Handler("index.html")})
	req := httptest.NewRequest("GET", "/api/download?path=a.txt", nil)
	req.AddCookie(c.cookie)
	req.Header.Set("Range", "bytes=4-")
	w := httptest.NewRecorder()
	h2.ServeHTTP(w, req)
	if w.Code != 206 {
		t.Fatalf("the claim is in the database, not in memory: %d", w.Code)
	}
	if used(t, e, l.ID) != 1 {
		t.Fatalf("%d", used(t, e, l.ID))
	}
}

func TestAUsedUpDownloadOnlyLinkShowsNothingToNewVisitors(t *testing.T) {
	e := directEnv(t, time.Hour, nil)
	l := limited(e, "d", 1, store.ModeDownload)
	c := e.client()
	c.login("d", "")
	c.do("GET", "/api/download?path=a.txt", nil, nil)
	if !mustLink(t, e, l.ID).Exhausted() {
		t.Fatal("not exhausted")
	}
	late := e.client()
	w := late.login("d", "")
	if w.Code != 410 || strings.Contains(w.Body.String(), "a.txt") || !strings.Contains(w.Body.String(), "not available") {
		t.Fatalf("a used-up download-only link must look like an expired one, so file names and the message do not leak: %d %s", w.Code, w.Body)
	}
	// the session that holds the claim can still finish its download
	if w := c.do("GET", "/api/download?path=a.txt", nil, map[string]string{"Range": "bytes=2-"}); w.Code != 206 {
		t.Fatalf("%d", w.Code)
	}
}

func mustLink(t *testing.T, e *penv, id int64) store.Link {
	l, _, err := e.st.LinkByID(id)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestAUsedUpUploadAndDownloadLinkStillTakesUploads(t *testing.T) {
	e := directEnv(t, time.Hour, nil)
	limited(e, "b", 1, store.ModeBoth)
	c := e.client()
	c.login("b", "")
	c.do("GET", "/api/download?path=a.txt", nil, nil)
	late := e.client()
	if w := late.login("b", ""); w.Code != 200 {
		t.Fatalf("it can still be opened to upload: %d", w.Code)
	}
	if w := late.do("GET", "/api/download?path=a.txt", nil, nil); w.Code != 403 {
		t.Fatalf("downloads stop: %d", w.Code)
	}
	if w := late.json("POST", "/api/uploads", map[string]any{"path": "new.bin", "size": 5, "resumeKey": "k"}); w.Code != 201 {
		t.Fatalf("uploads carry on: %d %s", w.Code, w.Body)
	}
}

func TestTheLimitIsToldToThePageAndTheLastDownloadIsAnnounced(t *testing.T) {
	h := newHook(t)
	e := directEnv(t, time.Hour, func(c *PublicConfig) { c.Notify = h.notifier(t) })
	limited(e, "n", 2, store.ModeBoth)
	c := e.client()
	w := c.login("n", "")
	if !strings.Contains(w.Body.String(), `"maxDownloads":2`) || !strings.Contains(w.Body.String(), `"usedDownloads":0`) {
		t.Fatalf("%s", w.Body)
	}
	c.do("GET", "/api/download?path=a.txt", nil, nil)
	c.do("GET", "/api/download?path=deep/b.txt", nil, nil) // the last one
	c.do("GET", "/api/download?path=deep/b.txt", nil, map[string]string{"Range": "bytes=1-"})
	h.waitKind("used_up", 1)
	n := 0
	for _, k := range h.kinds() {
		if k == "used_up" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("the link being used up is announced once: %d (%v)", n, h.kinds())
	}
}

func TestEachLoginIsItsOwnCredential(t *testing.T) {
	e := directEnv(t, time.Hour, nil)
	l := limited(e, "n", 5, store.ModeBoth)
	a, b := e.client(), e.client()
	a.login("n", "")
	b.login("n", "")
	a.do("GET", "/api/download?path=a.txt", nil, nil)
	b.do("GET", "/api/download?path=a.txt", nil, nil)
	if used(t, e, l.ID) != 2 {
		t.Fatalf("two sessions are two downloads: %d", used(t, e, l.ID))
	}
}
