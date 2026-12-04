package server

import (
	"bytes"
	"compress/gzip"
	"strings"
	"testing"
	"time"

	"github.com/doccaz/dropbridge/internal/store"
)

func TestTheSpeedTestSendsExactlyTheBytesAskedForAndTheyCannotBeCompressed(t *testing.T) {
	e := newPenv(t, nil)
	e.link("st", store.ModeBoth, nil)
	c := e.client()
	c.login("st", "")
	for _, n := range []int{1, 1000, 1 << 20} {
		w := c.do("GET", "/api/speedtest?bytes="+itoaInt(n), nil, nil)
		if w.Code != 200 || w.Body.Len() != n {
			t.Fatalf("%d bytes: %d, got %d", n, w.Code, w.Body.Len())
		}
	}
	w := c.do("GET", "/api/speedtest?bytes=1048576", nil, nil)
	var z bytes.Buffer
	gz := gzip.NewWriter(&z)
	gz.Write(w.Body.Bytes())
	gz.Close()
	if z.Len() < w.Body.Len()*95/100 {
		t.Fatalf("a proxy that compresses would make the test measure the wrong thing: %d of %d", z.Len(), w.Body.Len())
	}
	if w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Content-Type") != "application/octet-stream" {
		t.Fatalf("%v", w.Header())
	}
	if bytes.Equal(c.do("GET", "/api/speedtest?bytes=4096", nil, nil).Body.Bytes(), c.do("GET", "/api/speedtest?bytes=4096", nil, nil).Body.Bytes()) {
		t.Fatal("each test sends different bytes")
	}
}

func TestTheSpeedTestIsBoundedAndNeedsASession(t *testing.T) {
	e := newPenv(t, nil)
	e.link("st", store.ModeBoth, nil)
	c := e.client()
	c.login("st", "")
	for _, bad := range []string{"0", "-5", "abc", "", "33554433", "99999999999"} {
		if w := c.do("GET", "/api/speedtest?bytes="+bad, nil, nil); w.Code != 400 {
			t.Errorf("bytes=%q: %d", bad, w.Code)
		}
	}
	if w := c.do("GET", "/api/speedtest?bytes=33554432", nil, nil); w.Code != 200 || w.Body.Len() != 32<<20 {
		t.Fatalf("exactly the cap is fine: %d %d", w.Code, w.Body.Len())
	}
	anon := e.client()
	if w := anon.do("GET", "/api/speedtest?bytes=10", nil, nil); w.Code != 401 {
		t.Fatalf("%d", w.Code)
	}
	if w := anon.do("POST", "/api/speedtest", strings.NewReader("x"), nil); w.Code != 401 {
		t.Fatalf("%d", w.Code)
	}
}

func TestTheUploadSideReadsAndThrowsAwayWhatItIsSent(t *testing.T) {
	e := newPenv(t, nil)
	l := e.link("st", store.ModeUpload, func(n *store.NewLink) { n.MaxBytes = 10 })
	c := e.client()
	c.login("st", "")
	body := strings.Repeat("x", 1<<20)
	w := c.do("POST", "/api/speedtest", strings.NewReader(body), nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"bytes":1048576`) {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if got, _, _ := e.st.LinkByID(l.ID); got.UsedBytes != 0 {
		t.Fatalf("a test must not use the customer's upload quota (it is only 10 bytes here): %d", got.UsedBytes)
	}
	if left, _ := readDirNames(e.dir + "/in"); containsPrefix(left, "speed") {
		t.Fatalf("nothing is written to the share: %v", left)
	}
	if w := c.do("POST", "/api/speedtest", strings.NewReader(strings.Repeat("x", 32<<20+1)), nil); w.Code != 413 {
		t.Fatalf("over the cap: %d", w.Code)
	}
}

func TestTheSpeedTestUsesNeitherADownloadNorTheQuotaButObeysTheSpeedLimit(t *testing.T) {
	e := newPenv(t, nil)
	l := e.link("lim", store.ModeBoth, func(n *store.NewLink) { n.MaxDownloads = 1; n.RateKbps = 256 })
	c := e.client()
	c.login("lim", "")
	start := time.Now()
	w := c.do("GET", "/api/speedtest?bytes=327680", nil, nil) // 320 KiB at 256 KiB/s with a 64 KiB burst: at least a second
	if w.Code != 200 || w.Body.Len() != 327680 {
		t.Fatalf("%d %d", w.Code, w.Body.Len())
	}
	if el := time.Since(start); el < 800*time.Millisecond {
		t.Fatalf("the link's speed limit is part of what is measured: %v", el)
	}
	if got, _, _ := e.st.LinkByID(l.ID); got.UsedDownloads != 0 {
		t.Fatalf("a test is not a download: %d", got.UsedDownloads)
	}
	// and the one real download is still there
	if w := c.do("GET", "/api/download?path=a.txt", nil, nil); w.Code != 200 {
		t.Fatalf("%d", w.Code)
	}
}

func TestTheReportReachesTheActivityLogAsNumbersOnly(t *testing.T) {
	e := newPenv(t, nil)
	l := e.link("st", store.ModeBoth, nil)
	c := e.client()
	c.login("st", "")
	w := c.json("POST", "/api/speedtest/report", map[string]any{"downMbit": 45.26, "upMbit": 8.1, "pingMs": 83})
	if w.Code != 204 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	got := auditOf(t, e, "speedtest")
	if len(got) != 1 || got[0].LinkID != l.ID || got[0].Detail != "down 45.3 Mbit/s, up 8.1 Mbit/s, ping 83 ms" {
		t.Fatalf("%+v", got)
	}
	// a client cannot put words, huge or negative numbers, or a flood in the log
	for name, body := range map[string]map[string]any{
		"text":      {"downMbit": "fast", "upMbit": 1, "pingMs": 1},
		"negative":  {"downMbit": -1, "upMbit": 1, "pingMs": 1},
		"huge":      {"downMbit": 1e12, "upMbit": 1, "pingMs": 1},
		"ping huge": {"downMbit": 1, "upMbit": 1, "pingMs": 1e9},
		"extra":     {"downMbit": 1, "upMbit": 1, "pingMs": 1, "detail": "<script>"},
	} {
		time.Sleep(0) // each is judged on its own content
		e2 := newPenv(t, nil)
		e2.link("st", store.ModeBoth, nil)
		c2 := e2.client()
		c2.login("st", "")
		if w := c2.json("POST", "/api/speedtest/report", body); w.Code != 400 {
			t.Errorf("%s: %d", name, w.Code)
		}
		if n := len(auditOf(t, e2, "speedtest")); n != 0 {
			t.Errorf("%s: %d entries", name, n)
		}
	}
	if w := c.json("POST", "/api/speedtest/report", map[string]any{"downMbit": 1, "upMbit": 1, "pingMs": 1}); w.Code != 429 {
		t.Fatalf("a second report at once is a flood: %d", w.Code)
	}
	e.now = e.now.Add(time.Minute)
	if w := c.json("POST", "/api/speedtest/report", map[string]any{"downMbit": 1, "upMbit": 1, "pingMs": 1}); w.Code != 204 {
		t.Fatalf("a minute later is fine: %d", w.Code)
	}
}
