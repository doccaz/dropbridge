package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/doccaz/dropbridge/internal/auth"
	"github.com/doccaz/dropbridge/internal/notify"
	"github.com/doccaz/dropbridge/internal/store"
)

// hook is a webhook receiver that remembers what it was sent.
type hook struct {
	*httptest.Server
	mu     sync.Mutex
	events []map[string]any
	raw    []string
}

func newHook(t *testing.T) *hook {
	t.Helper()
	h := &hook{}
	h.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var m map[string]any
		json.Unmarshal(b, &m)
		h.mu.Lock()
		h.events = append(h.events, m)
		h.raw = append(h.raw, string(b))
		h.mu.Unlock()
	}))
	t.Cleanup(h.Close)
	return h
}

func (h *hook) kinds() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var k []string
	for _, e := range h.events {
		k = append(k, e["event"].(string))
	}
	return k
}

func (h *hook) waitFor(t *testing.T, n int) {
	t.Helper()
	for i := 0; i < 300; i++ {
		if len(h.kinds()) >= n {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("wanted %d notifications, got %v", n, h.kinds())
}

func (h *hook) settle() { time.Sleep(150 * time.Millisecond) }

// waitKind waits (up to a few seconds) until at least n notifications of a kind have arrived, then lingers a moment
// so an extra one that should not exist has the chance to show up. A fixed sleep alone is a race on a slow machine.
func (h *hook) waitKind(kind string, n int) {
	count := func() int {
		c := 0
		for _, k := range h.kinds() {
			if k == kind {
				c++
			}
		}
		return c
	}
	for i := 0; i < 400 && count() < n; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	h.settle()
}

func (h *hook) snapshot() []map[string]any {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]map[string]any(nil), h.events...)
}

func (h *hook) raws() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.raw...)
}

func (h *hook) notifier(t *testing.T) *notify.Notifier {
	return h.notifierWindow(t, 20*time.Millisecond)
}

func (h *hook) notifierWindow(t *testing.T, window time.Duration) *notify.Notifier {
	n, err := notify.New(notify.Config{URL: h.URL + "/secret-path-TOKEN", Format: "json", Window: window, Timeout: time.Second, Logf: func(string, ...any) {}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { n.Close(time.Second) })
	return n
}

func TestFirstOpenIsAnnouncedOnceAndOnlyAfterALogin(t *testing.T) {
	h := newHook(t)
	e := newPenv(t, func(c *PublicConfig) { c.Notify = h.notifier(t) })
	e.link("tok-open", store.ModeBoth, func(n *store.NewLink) { n.Label = "ACME"; n.PasswordHash = hashPW(t, "pw") })
	c := e.client()
	if w := c.login("tok-open", "wrong"); w.Code != 401 {
		t.Fatal(w.Code)
	}
	if w := e.client().login("nope-unknown", ""); w.Code != 404 {
		t.Fatal(w.Code)
	}
	h.settle()
	if len(h.kinds()) != 0 {
		t.Fatalf("a failed login is not an opening: %v", h.kinds())
	}
	for i := 0; i < 3; i++ {
		if w := e.client().login("tok-open", "pw"); w.Code != 200 {
			t.Fatal(w.Code)
		}
	}
	h.waitFor(t, 1)
	h.settle()
	if k := h.kinds(); len(k) != 1 || k[0] != "first_open" {
		t.Fatalf("three visits, one announcement: %v", k)
	}
	if ev := h.snapshot()[0]; ev["link"] != "ACME" {
		t.Fatalf("%v", ev)
	}
}

func TestUploadsAreAnnouncedAsOneMessageWithoutTheLinkAddress(t *testing.T) {
	h := newHook(t)
	// an hour-long window: nothing is sent until the notifier is closed, so the test does not depend on how fast the machine is
	n := h.notifierWindow(t, time.Hour)
	e := newPenv(t, func(c *PublicConfig) { c.Notify = n })
	e.link("tok-up", store.ModeBoth, func(n *store.NewLink) { n.Label = "ACME" })
	c := e.client()
	c.login("tok-up", "")
	for i, name := range []string{"one.txt", "two.txt", "three.txt"} {
		u, _ := upload(t, c, name, []byte("hello"), "k"+name, nil)
		if w := c.do("POST", "/api/uploads/"+u.ID+"/complete", nil, nil); w.Code != 200 {
			t.Fatalf("%d: %d", i, w.Code)
		}
	}
	n.Close(5 * time.Second) // sends the one batch that is waiting and waits for the delivery
	h.waitFor(t, 2)          // first_open and one batched upload message
	var up map[string]any
	for _, ev := range h.snapshot() {
		if ev["event"] == "upload" {
			if up != nil {
				t.Fatal("three files, one message")
			}
			up = ev
		}
	}
	if up == nil || up["count"].(float64) != 3 || up["bytes"].(float64) != 15 || up["link"] != "ACME" {
		t.Fatalf("%v", up)
	}
	for _, raw := range h.raws() {
		for _, secret := range []string{"tok-up", "/s/"} {
			if strings.Contains(raw, secret) {
				t.Errorf("%q must never be in a notification: %s", secret, raw)
			}
		}
	}
}

func TestQuotaFullIsAnnouncedOncePerCrossing(t *testing.T) {
	h := newHook(t)
	e := newPenv(t, func(c *PublicConfig) { c.Notify = h.notifier(t) })
	e.link("tok-q", store.ModeBoth, func(n *store.NewLink) { n.MaxBytes = 150; n.Label = "Q" })
	c := e.client()
	c.login("tok-q", "")
	count := func(want int) int {
		h.waitKind("quota_full", want)
		n := 0
		for _, k := range h.kinds() {
			if k == "quota_full" {
				n++
			}
		}
		return n
	}
	w := c.json("POST", "/api/uploads", map[string]any{"path": "a.bin", "size": 100, "resumeKey": "1"})
	u := decode[uploadView](t, w)
	for i := 0; i < 4; i++ { // four refused requests
		if w := c.json("POST", "/api/uploads", map[string]any{"path": "b.bin", "size": 60, "resumeKey": "2"}); w.Code != 413 {
			t.Fatal(w.Code)
		}
	}
	if n := count(1); n != 1 {
		t.Fatalf("four refusals, %d announcements", n)
	}
	c.do("DELETE", "/api/uploads/"+u.ID, nil, nil) // room again
	if w := c.json("POST", "/api/uploads", map[string]any{"path": "b.bin", "size": 60, "resumeKey": "2"}); w.Code != 201 {
		t.Fatal(w.Code)
	}
	if w := c.json("POST", "/api/uploads", map[string]any{"path": "c.bin", "size": 100, "resumeKey": "3"}); w.Code != 413 {
		t.Fatal(w.Code)
	}
	if n := count(2); n != 2 {
		t.Fatalf("a second crossing is a second announcement: %d", n)
	}
}

func TestLowDiskIsAnnouncedOncePerCrossing(t *testing.T) {
	h := newHook(t)
	d := newDiskEnv(t, 100, 50)
	d.h = NewPublic(PublicConfig{Store: d.st, SessionKey: []byte("test-session-key-test-session-key"), Now: func() time.Time { return d.now }, ChunkCap: 64,
		MinFree: 50, Notify: h.notifier(t), Space: func(string) (int64, int64, bool) { return 1 << 40, d.free, true }, Device: func(string) uint64 { return 1 }})
	d.link("tok-d", store.ModeBoth, nil)
	c := d.client()
	c.login("tok-d", "")
	lows := func(want int) int {
		h.waitKind("low_disk", want)
		n := 0
		for _, k := range h.kinds() {
			if k == "low_disk" {
				n++
			}
		}
		return n
	}
	for i := 0; i < 3; i++ {
		if code := d.init(c, "big.bin", 90, "k"+string(rune('a'+i))); code != 507 {
			t.Fatal(code)
		}
	}
	if n := lows(1); n != 1 {
		t.Fatalf("three refusals, %d announcements", n)
	}
	d.free = 1000 // room again
	if code := d.init(c, "ok.bin", 10, "kok"); code != 201 {
		t.Fatal(code)
	}
	d.free = 100
	if code := d.init(c, "big2.bin", 90, "kz"); code != 507 {
		t.Fatal(code)
	}
	if n := lows(2); n != 2 {
		t.Fatalf("a second crossing is a second announcement: %d", n)
	}
}

func hashPW(t *testing.T, pw string) string {
	t.Helper()
	h, err := auth.HashPassword(pw)
	if err != nil {
		t.Fatal(err)
	}
	return h
}
