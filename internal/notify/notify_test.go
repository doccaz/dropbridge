package notify

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type hit struct {
	path string
	hdr  http.Header
	body string
}

type sink struct {
	*httptest.Server
	mu   sync.Mutex
	hits []hit
}

func newSink(t *testing.T) *sink {
	t.Helper()
	s := &sink{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		s.hits = append(s.hits, hit{r.URL.Path, r.Header.Clone(), string(b)})
		s.mu.Unlock()
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *sink) got() []hit {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]hit(nil), s.hits...)
}

func (s *sink) wait(t *testing.T, n int) []hit {
	t.Helper()
	for i := 0; i < 200; i++ {
		if h := s.got(); len(h) >= n {
			return h
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("expected %d requests, got %d", n, len(s.got()))
	return nil
}

func mk(t *testing.T, url, format string, mut func(*Config)) *Notifier {
	t.Helper()
	c := Config{URL: url, Format: format, Window: 30 * time.Millisecond, Timeout: time.Second, Queue: 16, Logf: func(string, ...any) {}}
	if mut != nil {
		mut(&c)
	}
	n, err := New(c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { n.Close(time.Second) })
	return n
}

func TestNoURLMeansNoNotifier(t *testing.T) {
	n, err := New(Config{})
	if err != nil || n != nil {
		t.Fatalf("%v %v", n, err)
	}
	n.Notify(Event{Kind: FirstOpen}) // a nil notifier is safe to call
	n.Close(time.Millisecond)
	if n.Describe() != "" {
		t.Fatal("nothing configured")
	}
	for _, bad := range []string{"ftp://x/y", "file:///etc/passwd", "javascript:alert(1)", "://nope", "hooks.slack.com/x"} {
		if _, err := New(Config{URL: bad}); err == nil {
			t.Errorf("%q should be refused", bad)
		}
	}
	if _, err := New(Config{URL: "https://x.example/y", Format: "carrier-pigeon"}); err == nil {
		t.Error("an unknown format is an error, not a silent default")
	}
}

func TestFormatIsDetectedFromTheAddress(t *testing.T) {
	for url, want := range map[string]string{
		"https://hooks.slack.com/services/T0/B0/xyz":      "slack",
		"https://discord.com/api/webhooks/1/abc":          "discord",
		"https://discordapp.com/api/webhooks/1/abc":       "discord",
		"https://ntfy.sh/my-topic":                        "ntfy",
		"https://example.org/hook":                        "json",
		"https://hooks.slack.com.evil.example/services/x": "json", // a look-alike host is not Slack
	} {
		n, err := New(Config{URL: url})
		if err != nil || n.Describe() != want {
			t.Errorf("%s: %v %q want %q", url, err, n.Describe(), want)
		}
	}
}

func TestDescribeNeverContainsTheAddress(t *testing.T) {
	n, _ := New(Config{URL: "https://hooks.slack.com/services/T0/B0/SECRETSECRET"})
	if d := n.Describe(); strings.Contains(d, "SECRET") || strings.Contains(d, "hooks.slack.com") {
		t.Fatal(d)
	}
}

func TestSlackTextIsEscapedSoAFileNameCannotPing(t *testing.T) {
	s := newSink(t)
	n := mk(t, s.URL+"/hook", "slack", func(c *Config) { c.Window = time.Millisecond })
	n.Notify(Event{Kind: Upload, LinkID: 1, Link: "ACME <!here>", Names: []string{"<!channel> & <@U123> <https://evil|click>.txt"}, Count: 1, Bytes: 10})
	h := s.wait(t, 1)[0]
	var p struct{ Text string }
	if err := json.Unmarshal([]byte(h.body), &p); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"<!channel>", "<!here>", "<@U123>", "<https://"} {
		if strings.Contains(p.Text, bad) {
			t.Errorf("%q survived: %s", bad, p.Text)
		}
	}
	if !strings.Contains(p.Text, "&lt;!channel&gt; &amp;") {
		t.Errorf("escaped form missing: %s", p.Text)
	}
}

func TestDiscordDisablesMentions(t *testing.T) {
	s := newSink(t)
	n := mk(t, s.URL+"/hook", "discord", func(c *Config) { c.Window = time.Millisecond })
	n.Notify(Event{Kind: Upload, LinkID: 1, Link: "ACME", Names: []string{"@everyone <@&123>.txt"}, Count: 1})
	var p struct {
		Content         string `json:"content"`
		AllowedMentions struct {
			Parse []string `json:"parse"`
		} `json:"allowed_mentions"`
	}
	if err := json.Unmarshal([]byte(s.wait(t, 1)[0].body), &p); err != nil {
		t.Fatal(err)
	}
	if p.AllowedMentions.Parse == nil || len(p.AllowedMentions.Parse) != 0 {
		t.Fatalf("allowed_mentions.parse must be present and empty: %s", s.got()[0].body)
	}
	if len(p.Content) == 0 || len(p.Content) > 2000 {
		t.Fatalf("content %d", len(p.Content))
	}
}

func TestNtfyHeadersCannotBeInjected(t *testing.T) {
	s := newSink(t)
	n := mk(t, s.URL+"/topic", "ntfy", func(c *Config) { c.Window = time.Millisecond })
	n.Notify(Event{Kind: Upload, LinkID: 1, Link: "ACME\r\nX-Evil: 1", Names: []string{"a\r\nActions: view, x, http://evil\n.txt"}, Count: 1})
	h := s.wait(t, 1)[0]
	if h.hdr.Get("X-Evil") != "" || h.hdr.Get("Actions") != "" {
		t.Fatalf("a header was injected: %v", h.hdr)
	}
	if strings.ContainsAny(h.hdr.Get("Title"), "\r\n") || h.hdr.Get("Title") == "" {
		t.Fatalf("title %q", h.hdr.Get("Title"))
	}
	if h.hdr.Get("Content-Type") == "" || strings.Contains(h.hdr.Get("Content-Type"), "json") {
		t.Fatalf("ntfy takes plain text: %q", h.hdr.Get("Content-Type"))
	}
}

func TestGenericJSONCarriesNoCredentials(t *testing.T) {
	s := newSink(t)
	n := mk(t, s.URL+"/hook", "json", func(c *Config) { c.Window = time.Millisecond })
	n.Notify(Event{Kind: Upload, LinkID: 7, Link: "ACME", Names: []string{"a.txt"}, Count: 1, Bytes: 5})
	var m map[string]any
	if err := json.Unmarshal([]byte(s.wait(t, 1)[0].body), &m); err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"event": true, "link": true, "linkId": true, "files": true, "count": true, "bytes": true, "time": true, "text": true}
	for k := range m {
		if !want[k] {
			t.Errorf("unexpected field %q: a payload must not grow credentials by accident", k)
		}
	}
	if m["event"] != "upload" || m["link"] != "ACME" || m["linkId"].(float64) != 7 {
		t.Fatalf("%v", m)
	}
}

func TestAFolderOfFilesIsOneMessage(t *testing.T) {
	s := newSink(t)
	n := mk(t, s.URL+"/hook", "json", func(c *Config) { c.Window = 80 * time.Millisecond })
	for i := 0; i < 500; i++ {
		n.Notify(Event{Kind: Upload, LinkID: 1, Link: "ACME", Names: []string{"f.txt"}, Count: 1, Bytes: 2})
	}
	n.Notify(Event{Kind: Upload, LinkID: 2, Link: "Other", Names: []string{"x"}, Count: 1, Bytes: 1})
	hits := s.wait(t, 2)
	time.Sleep(200 * time.Millisecond)
	hits = s.got()
	if len(hits) != 2 {
		t.Fatalf("%d messages for 501 uploads on two links", len(hits))
	}
	var counts []float64
	for _, h := range hits {
		var m map[string]any
		json.Unmarshal([]byte(h.body), &m)
		counts = append(counts, m["count"].(float64))
		if l := len(m["files"].([]any)); l > 3 {
			t.Errorf("%d names listed", l)
		}
	}
	if !(counts[0] == 500 && counts[1] == 1 || counts[0] == 1 && counts[1] == 500) {
		t.Fatalf("counts %v", counts)
	}
}

func TestOtherEventsAreNotDelayed(t *testing.T) {
	s := newSink(t)
	n := mk(t, s.URL+"/hook", "json", func(c *Config) { c.Window = time.Hour })
	n.Notify(Event{Kind: FirstOpen, LinkID: 1, Link: "ACME"})
	n.Notify(Event{Kind: QuotaFull, LinkID: 1, Link: "ACME"})
	n.Notify(Event{Kind: LowDisk, Detail: "share"})
	s.wait(t, 3)
}

func TestASlowReceiverNeverBlocksTheCaller(t *testing.T) {
	release := make(chan struct{})
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); <-release }))
	defer srv.Close()
	defer close(release)
	n := mk(t, srv.URL, "json", func(c *Config) { c.Queue = 4; c.Timeout = 150 * time.Millisecond })
	start := time.Now()
	for i := 0; i < 5000; i++ {
		n.Notify(Event{Kind: FirstOpen, LinkID: int64(i), Link: "x"})
	}
	if d := time.Since(start); d > 500*time.Millisecond {
		t.Fatalf("the caller waited %v", d)
	}
	time.Sleep(400 * time.Millisecond)
	if c := calls.Load(); c > 5 {
		t.Fatalf("%d deliveries were attempted: the queue should have dropped the rest", c)
	}
}

func TestFailureLogsDoNotLeakTheAddress(t *testing.T) {
	var mu sync.Mutex
	var logged []string
	secret := "TOKEN-abc123-SECRET"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) }))
	addr := srv.URL
	n := mk(t, addr+"/services/"+secret+"?key="+secret, "json", func(c *Config) {
		c.Logf = func(f string, a ...any) { mu.Lock(); logged = append(logged, fmt.Sprintf(f, a...)); mu.Unlock() }
	})
	n.Notify(Event{Kind: FirstOpen, LinkID: 1, Link: "x"}) // answered with 500
	time.Sleep(150 * time.Millisecond)
	srv.Close()
	n.Notify(Event{Kind: FirstOpen, LinkID: 2, Link: "y"}) // connection refused: a *url.Error that prints the URL
	time.Sleep(300 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if len(logged) < 2 {
		t.Fatalf("failures should be logged: %v", logged)
	}
	for _, l := range logged {
		if strings.Contains(l, secret) {
			t.Errorf("the address leaked into the log: %s", l)
		}
	}
	if err := n.Send(context.Background(), Event{Kind: Test}); err == nil || strings.Contains(err.Error(), secret) {
		t.Fatalf("Send's error must not carry the address: %v", err)
	}
}

func TestCloseFlushesWhatIsWaiting(t *testing.T) {
	s := newSink(t)
	n, _ := New(Config{URL: s.URL + "/hook", Format: "json", Window: time.Hour, Timeout: time.Second, Queue: 8, Logf: func(string, ...any) {}})
	n.Notify(Event{Kind: Upload, LinkID: 1, Link: "ACME", Names: []string{"a"}, Count: 1})
	n.Close(2 * time.Second)
	if len(s.got()) != 1 {
		t.Fatalf("a restart should not lose the last batch: %d", len(s.got()))
	}
	n.Notify(Event{Kind: FirstOpen}) // after Close: ignored, no panic
	n.Close(time.Millisecond)
}

func TestNamesAreCleanedAndShortened(t *testing.T) {
	long := strings.Repeat("x", 500)
	for _, c := range []struct{ in, notIn string }{{"a\x00b\x1b[31mred", "\x1b"}, {"line1\nline2", "\n"}, {"a b", " "}, {long, long}} {
		out := clean(c.in)
		if strings.Contains(out, c.notIn) {
			t.Errorf("%q survived in %q", c.notIn, out)
		}
		if len([]rune(out)) > 81 {
			t.Errorf("%d runes", len([]rune(out)))
		}
	}
}

func TestDownloadsAndUploadsOfOneLinkAreSeparateMessages(t *testing.T) {
	var mu sync.Mutex
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		got = append(got, string(b))
		mu.Unlock()
	}))
	defer srv.Close()
	n, err := New(Config{URL: srv.URL, Format: "ntfy", Window: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	n.Notify(Event{Kind: Upload, LinkID: 1, Link: "ACME", Names: []string{"in.txt"}, Count: 1, Bytes: 5})
	n.Notify(Event{Kind: Download, LinkID: 1, Link: "ACME", Names: []string{"a.txt"}, Count: 1, Bytes: 1})
	n.Notify(Event{Kind: Download, LinkID: 1, Link: "ACME", Names: []string{"b.txt"}, Count: 1, Bytes: 2})
	n.Close(5 * time.Second)
	mu.Lock()
	defer mu.Unlock()
	sort.Strings(got)
	want := []string{`1 file (5 B) uploaded to "ACME": in.txt`, `2 files (3 B) downloaded from "ACME": a.txt, b.txt`}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q", got)
	}
}
