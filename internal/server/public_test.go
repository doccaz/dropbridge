package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/doccaz/dropbridge/internal/auth"
	"github.com/doccaz/dropbridge/internal/store"
	"github.com/doccaz/dropbridge/internal/throttle"
	"github.com/doccaz/dropbridge/internal/ui"
)

type penv struct {
	t       *testing.T
	h       http.Handler
	st      *store.Store
	dir     string // root path
	outside string
	now     time.Time
	root    store.Root
	grp     *throttle.Group
}

func newPenv(t *testing.T, cfg func(*PublicConfig)) *penv {
	t.Helper()
	base := t.TempDir()
	e := &penv{t: t, dir: filepath.Join(base, "share"), outside: filepath.Join(base, "outside"), now: time.Unix(1_700_000_000, 0)}
	for _, d := range []string{filepath.Join(e.dir, "in", "deep"), filepath.Join(e.dir, "other"), e.outside} {
		os.MkdirAll(d, 0o755)
	}
	wr := func(p, c string) { os.WriteFile(p, []byte(c), 0o644) }
	wr(filepath.Join(e.dir, "in", "a.txt"), "hello world")
	wr(filepath.Join(e.dir, "in", ".secret"), "s")
	wr(filepath.Join(e.dir, "in", "deep", "b.txt"), "deep file")
	wr(filepath.Join(e.dir, "other", "o.txt"), "other")
	wr(filepath.Join(e.outside, "out.txt"), "outside")
	os.Symlink("../other", filepath.Join(e.dir, "in", "sibling"))
	os.Symlink(e.outside, filepath.Join(e.dir, "in", "escape"))
	var err error
	if e.st, err = store.Open(filepath.Join(base, "db.sqlite")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.st.Close() })
	if e.root, err = e.st.AddRoot("share", e.dir, false); err != nil {
		t.Fatal(err)
	}
	e.grp = throttle.NewGroup()
	c := PublicConfig{Store: e.st, Throttle: e.grp, SessionKey: []byte("test-session-key-test-session-key"), Now: func() time.Time { return e.now },
		ChunkCap: 64, UI: ui.Handler("index.html")}
	if cfg != nil {
		cfg(&c)
	}
	e.h = NewPublic(c)
	return e
}

func (e *penv) link(tok string, mode store.Mode, mut func(*store.NewLink)) store.Link {
	e.t.Helper()
	n := store.NewLink{Token: tok, RootID: e.root.ID, Subpath: "in", Mode: mode}
	if mut != nil {
		mut(&n)
	}
	l, err := e.st.CreateLink(n)
	if err != nil {
		e.t.Fatal(err)
	}
	return l
}

// client is a tiny cookie-keeping HTTP client over the handler.
type client struct {
	e      *penv
	cookie *http.Cookie
	ip     string
}

func (e *penv) client() *client { return &client{e: e, ip: "198.51.100.7:1234"} }

func (c *client) do(method, target string, body io.Reader, hdr map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, body)
	r.RemoteAddr = c.ip
	if method != "GET" {
		r.Header.Set(xhrHeader, "1")
	}
	if c.cookie != nil {
		r.AddCookie(c.cookie)
	}
	for k, v := range hdr {
		if v == "" {
			r.Header.Del(k)
		} else {
			r.Header.Set(k, v)
		}
	}
	w := httptest.NewRecorder()
	c.e.h.ServeHTTP(w, r)
	return w
}

func (c *client) login(token, password string) *httptest.ResponseRecorder {
	b, _ := json.Marshal(map[string]string{"token": token, "password": password})
	w := c.do("POST", "/api/session", bytes.NewReader(b), nil)
	for _, ck := range w.Result().Cookies() {
		if ck.Name == cookieName {
			c.cookie = ck
		}
	}
	return w
}

func (c *client) json(method, target string, v any) *httptest.ResponseRecorder {
	b, _ := json.Marshal(v)
	return c.do(method, target, bytes.NewReader(b), nil)
}

func decode[T any](t *testing.T, w *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %q: %v", w.Body.String(), err)
	}
	return v
}

func TestSessionLifecycle(t *testing.T) {
	e := newPenv(t, nil)
	l := e.link("tok-open", store.ModeBoth, nil)
	c := e.client()
	if w := c.do("GET", "/api/me", nil, nil); w.Code != 401 {
		t.Fatalf("no cookie: %d", w.Code)
	}
	b, _ := json.Marshal(map[string]string{"token": "tok-open"})
	if w := c.do("POST", "/api/session", bytes.NewReader(b), map[string]string{xhrHeader: ""}); w.Code != 403 {
		t.Fatalf("CSRF header missing must be 403, got %d", w.Code)
	}
	if w := c.login("nope", ""); w.Code != 404 {
		t.Fatalf("unknown token: %d", w.Code)
	}
	w := c.login("tok-open", "")
	if w.Code != 200 || c.cookie == nil {
		t.Fatalf("login: %d %s", w.Code, w.Body)
	}
	if !c.cookie.HttpOnly || c.cookie.SameSite != http.SameSiteStrictMode {
		t.Fatalf("cookie flags: %+v", c.cookie)
	}
	if strings.Contains(w.Body.String(), "tok-open") {
		t.Fatal("session response must not echo the token")
	}
	me := decode[meView](t, c.do("GET", "/api/me", nil, nil))
	if !me.CanUpload || !me.CanDownload || me.ChunkSize != 64 {
		t.Fatalf("%+v", me)
	}
	// tampering
	good := c.cookie.Value
	for _, v := range []string{good + "x", "x" + good, strings.Replace(good, fmt.Sprint(l.ID)+".", "99.", 1), "garbage", ""} {
		c2 := e.client()
		c2.cookie = &http.Cookie{Name: cookieName, Value: v}
		if w := c2.do("GET", "/api/me", nil, nil); w.Code != 401 {
			t.Errorf("tampered cookie %q accepted: %d", v, w.Code)
		}
	}
	// session expiry
	e.now = e.now.Add(13 * time.Hour)
	if w := c.do("GET", "/api/me", nil, nil); w.Code != 401 {
		t.Fatalf("expired session: %d", w.Code)
	}
}

func TestCookieSecureWhenBehindHTTPS(t *testing.T) {
	e := newPenv(t, nil)
	e.link("t", store.ModeBoth, nil)
	c := e.client()
	b, _ := json.Marshal(map[string]string{"token": "t"})
	w := c.do("POST", "/api/session", bytes.NewReader(b), map[string]string{"X-Forwarded-Proto": "https"})
	if ck := w.Result().Cookies(); len(ck) != 1 || !ck[0].Secure {
		t.Fatalf("cookie must be Secure behind https: %+v", ck)
	}
}

func TestPasswordAndRateLimit(t *testing.T) {
	e := newPenv(t, nil)
	h, _ := auth.HashPassword("s3cret")
	e.link("tok-pw", store.ModeBoth, func(n *store.NewLink) { n.PasswordHash = h })
	c := e.client()
	if w := c.login("tok-pw", ""); w.Code != 401 || c.cookie != nil {
		t.Fatalf("no password: %d", w.Code)
	}
	if w := c.login("tok-pw", "wrong"); w.Code != 401 {
		t.Fatalf("wrong: %d", w.Code)
	}
	if w := c.login("tok-pw", "s3cret"); w.Code != 200 {
		t.Fatalf("right: %d", w.Code)
	}
	// success reset the counter; now burn the budget from another address
	bad := &client{e: e, ip: "203.0.113.9:1"}
	for i := 0; i < 10; i++ {
		if w := bad.login("tok-pw", "guess"); w.Code != 401 {
			t.Fatalf("attempt %d: %d", i, w.Code)
		}
	}
	if w := bad.login("tok-pw", "s3cret"); w.Code != 429 {
		t.Fatalf("must be rate limited even with the right password, got %d", w.Code)
	}
	other := &client{e: e, ip: "203.0.113.10:1"}
	if w := other.login("tok-pw", "s3cret"); w.Code != 200 {
		t.Fatalf("other IP must be unaffected: %d", w.Code)
	}
	// unknown tokens count too (token guessing)
	scan := &client{e: e, ip: "203.0.113.11:1"}
	for i := 0; i < 10; i++ {
		scan.login(fmt.Sprintf("guess-%d", i), "")
	}
	if w := scan.login("guess-x", ""); w.Code != 429 {
		t.Fatalf("token scanning must be rate limited: %d", w.Code)
	}
}

func TestTrustedProxyHeaders(t *testing.T) {
	e := newPenv(t, func(c *PublicConfig) { c.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")} })
	e.link("tok", store.ModeBoth, nil)
	spoof := map[string]string{"CF-Connecting-IP": "9.9.9.9"}
	b, _ := json.Marshal(map[string]string{"token": "nope"})
	hit := func(remote string, hdr map[string]string) int {
		c := &client{e: e, ip: remote}
		return c.do("POST", "/api/session", bytes.NewReader(b), hdr).Code
	}
	// An untrusted peer cannot choose its own identity: 10 fails from 198.51.100.1 with
	// rotating spoofed headers still lock out that peer.
	for i := 0; i < 10; i++ {
		hit("198.51.100.1:1", map[string]string{"CF-Connecting-IP": fmt.Sprintf("10.0.0.%d", i)})
	}
	if c := hit("198.51.100.1:1", spoof); c != 429 {
		t.Fatalf("spoofed header from untrusted peer must be ignored, got %d", c)
	}
	// Through the trusted proxy (127.0.0.1) each real client is separate.
	for i := 0; i < 10; i++ {
		hit("127.0.0.1:5", map[string]string{"CF-Connecting-IP": "1.1.1.1"})
	}
	if c := hit("127.0.0.1:5", map[string]string{"CF-Connecting-IP": "1.1.1.1"}); c != 429 {
		t.Fatalf("client behind proxy should be limited, got %d", c)
	}
	if c := hit("127.0.0.1:5", map[string]string{"CF-Connecting-IP": "2.2.2.2"}); c != 404 {
		t.Fatalf("a different client behind the proxy must be unaffected, got %d", c)
	}
}

func TestRevokedAndExpiredLinksStopWorkingMidSession(t *testing.T) {
	e := newPenv(t, nil)
	l := e.link("tok", store.ModeBoth, func(n *store.NewLink) { n.ExpiresAt = e.now.Add(time.Hour) })
	c := e.client()
	if w := c.login("tok", ""); w.Code != 200 {
		t.Fatal(w.Code)
	}
	if c.cookie.Expires.After(e.now.Add(time.Hour + time.Second)) {
		t.Fatalf("session must not outlive the link: %v", c.cookie.Expires)
	}
	if w := c.do("GET", "/api/files", nil, nil); w.Code != 200 {
		t.Fatalf("active: %d", w.Code)
	}
	e.st.RevokeLink(l.ID)
	if w := c.do("GET", "/api/files", nil, nil); w.Code != 410 {
		t.Fatalf("revoked mid-session: %d", w.Code)
	}
	if w := e.client().login("tok", ""); w.Code != 410 {
		t.Fatalf("login to revoked link: %d", w.Code)
	}

	l2 := e.link("tok2", store.ModeBoth, func(n *store.NewLink) { n.ExpiresAt = e.now.Add(time.Hour) })
	_ = l2
	c2 := e.client()
	c2.login("tok2", "")
	e.now = e.now.Add(2 * time.Hour)
	if w := c2.do("GET", "/api/files", nil, nil); w.Code != 401 && w.Code != 410 {
		t.Fatalf("expired: %d", w.Code)
	}
	if w := e.client().login("tok2", ""); w.Code != 410 {
		t.Fatalf("login to expired link: %d", w.Code)
	}
}

func TestModeEnforcement(t *testing.T) {
	e := newPenv(t, nil)
	e.link("dl", store.ModeDownload, nil)
	e.link("up", store.ModeUpload, nil)
	e.link("both", store.ModeBoth, nil)
	init := map[string]any{"path": "x.bin", "size": 3, "resumeKey": "k"}

	dl := e.client()
	dl.login("dl", "")
	if w := dl.do("GET", "/api/files", nil, nil); w.Code != 200 {
		t.Fatalf("dl list: %d", w.Code)
	}
	if w := dl.json("POST", "/api/uploads", init); w.Code != 403 {
		t.Fatalf("download-only link must not upload: %d", w.Code)
	}
	if w := dl.do("PUT", "/api/uploads/aaaaaaaaaaaaaaaa/0", strings.NewReader("abc"), nil); w.Code != 403 {
		t.Fatalf("download-only chunk: %d", w.Code)
	}

	up := e.client()
	up.login("up", "")
	if w := up.do("GET", "/api/files", nil, nil); w.Code != 403 {
		t.Fatalf("upload-only must not list: %d", w.Code)
	}
	if w := up.do("GET", "/api/download?path=a.txt", nil, nil); w.Code != 403 {
		t.Fatalf("upload-only must not download: %d", w.Code)
	}
	if w := up.json("POST", "/api/uploads", init); w.Code != 201 {
		t.Fatalf("upload-only init: %d %s", w.Code, w.Body)
	}

	// the folder turns read-only after the link was created
	both := e.client()
	both.login("both", "")
	if _, err := e.st.DB().Exec(`UPDATE roots SET read_only=1`); err != nil {
		t.Fatal(err)
	}
	if w := both.json("POST", "/api/uploads", map[string]any{"path": "y.bin", "size": 3, "resumeKey": "k2"}); w.Code != 403 {
		t.Fatalf("read-only root must block uploads for existing links: %d", w.Code)
	}
	if w := both.do("GET", "/api/download?path=a.txt", nil, nil); w.Code != 200 {
		t.Fatalf("download still allowed: %d", w.Code)
	}
	if me := decode[meView](t, both.do("GET", "/api/me", nil, nil)); me.CanUpload {
		t.Fatal("me must report no upload on a read-only folder")
	}
}

func TestListAndDownload(t *testing.T) {
	e := newPenv(t, nil)
	e.link("tok", store.ModeBoth, nil)
	c := e.client()
	c.login("tok", "")
	type ent struct {
		Name string
		Dir  bool
	}
	es := decode[[]ent](t, c.do("GET", "/api/files", nil, nil))
	got := []string{}
	for _, x := range es {
		got = append(got, x.Name)
	}
	if strings.Join(got, ",") != "deep,a.txt" { // dirs first; no .secret, escape, sibling
		t.Fatalf("listing: %v", got)
	}
	if es := decode[[]ent](t, c.do("GET", "/api/files?path=deep", nil, nil)); len(es) != 1 || es[0].Name != "b.txt" {
		t.Fatalf("deep: %v", es)
	}
	w := c.do("GET", "/api/download?path=a.txt", nil, nil)
	if w.Code != 200 || w.Body.String() != "hello world" ||
		w.Header().Get("Content-Type") != "application/octet-stream" || !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment;") ||
		w.Header().Get("X-Content-Type-Options") != "nosniff" || w.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("download: %d %q %v", w.Code, w.Body, w.Header())
	}
	w = c.do("GET", "/api/download?path=a.txt", nil, map[string]string{"Range": "bytes=6-10"})
	if w.Code != 206 || w.Body.String() != "world" || w.Header().Get("Content-Range") != "bytes 6-10/11" {
		t.Fatalf("range: %d %q %v", w.Code, w.Body, w.Header())
	}
	for _, p := range []string{"../other/o.txt", "sibling/o.txt", "escape/out.txt", ".secret", "nope", "deep", "", "/etc/passwd", "a.txt/../../x"} {
		if w := c.do("GET", "/api/download?path="+p, nil, nil); w.Code != 404 {
			t.Errorf("download %q: got %d want 404 (%q)", p, w.Code, w.Body.String())
		}
	}
	for _, p := range []string{"..", "sibling", "escape", ".secret"} {
		if w := c.do("GET", "/api/files?path="+p, nil, nil); w.Code != 404 {
			t.Errorf("list %q: got %d want 404", p, w.Code)
		}
	}
}

func upload(t *testing.T, c *client, name string, data []byte, key string, order []int) (uploadView, string) {
	t.Helper()
	w := c.json("POST", "/api/uploads", map[string]any{"path": name, "size": len(data), "resumeKey": key})
	if w.Code != 201 && w.Code != 200 {
		t.Fatalf("init: %d %s", w.Code, w.Body)
	}
	u := decode[uploadView](t, w)
	if order == nil {
		for i := 0; i < (len(data)+int(u.ChunkSize)-1)/int(u.ChunkSize); i++ {
			order = append(order, i)
		}
	}
	var wg sync.WaitGroup
	for _, n := range order {
		wg.Add(1)
		go func() {
			defer wg.Done()
			off := n * int(u.ChunkSize)
			end := min(len(data), off+int(u.ChunkSize))
			if w := c.do("PUT", fmt.Sprintf("/api/uploads/%s/%d", u.ID, n), bytes.NewReader(data[off:end]), nil); w.Code != 204 {
				t.Errorf("chunk %d: %d %s", n, w.Code, w.Body)
			}
		}()
	}
	wg.Wait()
	return u, ""
}

func TestUploadParallelOutOfOrderAndCollision(t *testing.T) {
	e := newPenv(t, nil)
	e.link("tok", store.ModeBoth, nil)
	c := e.client()
	c.login("tok", "")
	data := bytes.Repeat([]byte("0123456789abcdef"), 40) // 640 bytes -> 10 chunks of 64
	u, _ := upload(t, c, "new/dir/file.bin", data, "k1", []int{9, 3, 0, 7, 1, 5, 2, 8, 4, 6})
	w := c.do("POST", "/api/uploads/"+u.ID+"/complete", nil, nil)
	if w.Code != 200 {
		t.Fatalf("complete: %d %s", w.Code, w.Body)
	}
	got, _ := os.ReadFile(filepath.Join(e.dir, "in", "new", "dir", "file.bin"))
	if !bytes.Equal(got, data) {
		t.Fatal("assembled file differs")
	}
	// uploading the same name again never overwrites
	u2, _ := upload(t, c, "new/dir/file.bin", []byte("second"), "k2", nil)
	w = c.do("POST", "/api/uploads/"+u2.ID+"/complete", nil, nil)
	if res := decode[map[string]any](t, w); res["name"] != "new/dir/file (1).bin" {
		t.Fatalf("collision: %v", res)
	}
	if b, _ := os.ReadFile(filepath.Join(e.dir, "in", "new", "dir", "file.bin")); !bytes.Equal(b, data) {
		t.Fatal("original overwritten")
	}
	// the completed upload session is gone and cannot be replayed
	if w := c.do("POST", "/api/uploads/"+u.ID+"/complete", nil, nil); w.Code != 404 {
		t.Fatalf("replayed complete: %d", w.Code)
	}
	if left, _ := os.ReadDir(filepath.Join(e.dir, "in", ".dropbridge-partial")); len(left) != 0 {
		t.Fatalf("staging leftovers: %v", left)
	}
}

func TestUploadResumeAfterInterruption(t *testing.T) {
	e := newPenv(t, nil)
	e.link("tok", store.ModeBoth, nil)
	c := e.client()
	c.login("tok", "")
	data := bytes.Repeat([]byte("Z"), 200) // 4 chunks
	u, _ := upload(t, c, "r.bin", data, "resume-key", []int{0, 2})
	// "page refresh": a fresh client with a new session asks again with the same key
	c2 := e.client()
	c2.login("tok", "")
	w := c2.json("POST", "/api/uploads", map[string]any{"path": "r.bin", "size": 200, "resumeKey": "resume-key"})
	r := decode[uploadView](t, w)
	if w.Code != 200 || r.ID != u.ID || fmt.Sprint(r.Received) != "[0 2]" {
		t.Fatalf("resume: %d %+v", w.Code, r)
	}
	if w := c2.do("POST", "/api/uploads/"+u.ID+"/complete", nil, nil); w.Code != 409 {
		t.Fatalf("incomplete must be 409: %d", w.Code)
	}
	for _, n := range []int{1, 3} {
		end := min(200, (n+1)*64)
		if w := c2.do("PUT", fmt.Sprintf("/api/uploads/%s/%d", u.ID, n), bytes.NewReader(data[n*64:end]), nil); w.Code != 204 {
			t.Fatalf("chunk %d: %d", n, w.Code)
		}
	}
	if w := c2.do("POST", "/api/uploads/"+u.ID+"/complete", nil, nil); w.Code != 200 {
		t.Fatalf("complete: %d %s", w.Code, w.Body)
	}
	if w := c2.json("POST", "/api/uploads", map[string]any{"path": "r.bin", "size": 999, "resumeKey": "other"}); w.Code != 201 {
		t.Fatal(w.Code)
	}
}

func TestUploadResumeKeyMismatchAndBadChunks(t *testing.T) {
	e := newPenv(t, nil)
	e.link("a", store.ModeBoth, nil)
	e.link("b", store.ModeBoth, nil)
	ca, cb := e.client(), e.client()
	ca.login("a", "")
	cb.login("b", "")
	u, _ := upload(t, ca, "f.bin", bytes.Repeat([]byte("x"), 100), "k", []int{0})
	if w := ca.json("POST", "/api/uploads", map[string]any{"path": "f.bin", "size": 101, "resumeKey": "k"}); w.Code != 409 {
		t.Fatalf("size mismatch: %d", w.Code)
	}
	if w := ca.json("POST", "/api/uploads", map[string]any{"path": "g.bin", "size": 100, "resumeKey": "k"}); w.Code != 409 {
		t.Fatalf("path mismatch: %d", w.Code)
	}
	for name, n := range map[string]string{"short": "/api/uploads/" + u.ID + "/1", "unknown id": "/api/uploads/ffffffffffffffff/0", "bad n": "/api/uploads/" + u.ID + "/x", "n out of range": "/api/uploads/" + u.ID + "/2", "negative": "/api/uploads/" + u.ID + "/-1"} {
		code := ca.do("PUT", n, strings.NewReader("tiny"), nil).Code
		want := 404
		if name == "short" {
			want = 400
		}
		if code != want {
			t.Errorf("%s: got %d want %d", name, code, want)
		}
	}
	if w := ca.do("PUT", "/api/uploads/"+u.ID+"/1", strings.NewReader(strings.Repeat("y", 100)), nil); w.Code != 400 {
		t.Fatalf("oversized chunk: %d", w.Code)
	}
	// another link must not touch this upload
	if w := cb.do("PUT", "/api/uploads/"+u.ID+"/1", strings.NewReader(strings.Repeat("y", 36)), nil); w.Code != 404 {
		t.Fatalf("cross-link chunk: %d", w.Code)
	}
	if w := cb.do("POST", "/api/uploads/"+u.ID+"/complete", nil, nil); w.Code != 404 {
		t.Fatalf("cross-link complete: %d", w.Code)
	}
	if w := cb.do("DELETE", "/api/uploads/"+u.ID, nil, nil); w.Code != 404 {
		t.Fatalf("cross-link abort: %d", w.Code)
	}
	for _, bad := range []string{"../evil", ".hidden", "a/../../x", "", "/abs"} {
		if w := ca.json("POST", "/api/uploads", map[string]any{"path": bad, "size": 1, "resumeKey": "bk" + bad}); w.Code != 400 {
			t.Errorf("bad name %q accepted: %d", bad, w.Code)
		}
	}
	if w := ca.json("POST", "/api/uploads", map[string]any{"path": "ok", "size": -1, "resumeKey": "n"}); w.Code != 400 {
		t.Fatalf("negative size: %d", w.Code)
	}
	if w := ca.json("POST", "/api/uploads", map[string]any{"path": "ok", "size": 1}); w.Code != 400 {
		t.Fatalf("missing key: %d", w.Code)
	}
}

func TestUploadQuotaAndAbort(t *testing.T) {
	e := newPenv(t, nil)
	l := e.link("q", store.ModeBoth, func(n *store.NewLink) { n.MaxBytes = 150 })
	c := e.client()
	c.login("q", "")
	w := c.json("POST", "/api/uploads", map[string]any{"path": "a.bin", "size": 100, "resumeKey": "1"})
	if w.Code != 201 {
		t.Fatal(w.Code)
	}
	u := decode[uploadView](t, w)
	if w := c.json("POST", "/api/uploads", map[string]any{"path": "b.bin", "size": 60, "resumeKey": "2"}); w.Code != 413 {
		t.Fatalf("over quota: %d", w.Code)
	}
	if w := c.do("DELETE", "/api/uploads/"+u.ID, nil, nil); w.Code != 204 {
		t.Fatalf("abort: %d", w.Code)
	}
	if got, _, _ := e.st.LinkByToken("q"); got.UsedBytes != 0 || got.ID != l.ID {
		t.Fatalf("abort must release quota, used=%d", got.UsedBytes)
	}
	if left, _ := os.ReadDir(filepath.Join(e.dir, "in", ".dropbridge-partial")); len(left) != 0 {
		t.Fatalf("staging not removed: %v", left)
	}
	if w := c.json("POST", "/api/uploads", map[string]any{"path": "b.bin", "size": 60, "resumeKey": "2"}); w.Code != 201 {
		t.Fatalf("after abort: %d", w.Code)
	}
}

func TestUploadSubpathConfinement(t *testing.T) {
	e := newPenv(t, nil)
	e.link("tok", store.ModeBoth, nil)
	c := e.client()
	c.login("tok", "")
	for _, name := range []string{"sibling/pwn.txt", "escape/pwn.txt"} {
		u, _ := upload(t, c, name, []byte("x"), "k-"+name, nil)
		if w := c.do("POST", "/api/uploads/"+u.ID+"/complete", nil, nil); w.Code == 200 {
			t.Errorf("upload through symlink %q must fail", name)
		}
	}
	for _, p := range []string{filepath.Join(e.dir, "other", "pwn.txt"), filepath.Join(e.outside, "pwn.txt")} {
		if _, err := os.Stat(p); err == nil {
			t.Fatalf("file escaped to %s", p)
		}
	}
}

func TestChunkPlanFitsCloudflareTimeout(t *testing.T) {
	e := newPenv(t, func(c *PublicConfig) { c.ChunkCap = 0 })
	e.link("slow", store.ModeBoth, func(n *store.NewLink) { n.RateKbps = 512 })
	e.link("fast", store.ModeBoth, nil)
	slow, fast := e.client(), e.client()
	slow.login("slow", "")
	fast.login("fast", "")
	m := decode[meView](t, slow.do("GET", "/api/me", nil, nil))
	if secs := float64(m.ChunkSize) * float64(m.Parallel) / (512 * 1024); secs > 30.5 {
		t.Fatalf("512 KiB/s: chunk %d x%d takes %.0fs, want about 30s", m.ChunkSize, m.Parallel, secs)
	}
	if m := decode[meView](t, fast.do("GET", "/api/me", nil, nil)); m.ChunkSize != 16<<20 || m.Parallel != 4 {
		t.Fatalf("unlimited: %+v", m)
	}
	// a lower global limit tightens the plan for unlimited links as well
	e.grp.SetGlobal(256)
	m = decode[meView](t, fast.do("GET", "/api/me", nil, nil))
	if secs := float64(m.ChunkSize) * float64(m.Parallel) / (256 * 1024); secs > 30.5 {
		t.Fatalf("global 256 KiB/s: chunk %d x%d takes %.0fs, want about 30s", m.ChunkSize, m.Parallel, secs)
	}
}

func TestPageAndStaticHeaders(t *testing.T) {
	e := newPenv(t, func(c *PublicConfig) {
		c.UI = ui.HandlerFS(fstest.MapFS{"dist/index.html": {Data: []byte("SPA")}}, "index.html")
	})
	c := e.client()
	w := c.do("GET", "/s/anything-at-all", nil, nil)
	if w.Code != 200 || w.Body.String() != "SPA" || w.Header().Get("Referrer-Policy") != "no-referrer" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%d %q %v", w.Code, w.Body, w.Header())
	}
	if w := c.do("GET", "/healthz", nil, nil); w.Code != 200 {
		t.Fatal(w.Code)
	}
}

func TestSweepUploads(t *testing.T) {
	e := newPenv(t, nil)
	l := e.link("tok", store.ModeBoth, func(n *store.NewLink) { n.MaxBytes = 1000 })
	c := e.client()
	c.login("tok", "")
	for _, k := range []string{"old", "fresh"} {
		if w := c.json("POST", "/api/uploads", map[string]any{"path": k + ".bin", "size": 100, "resumeKey": k}); w.Code != 201 {
			t.Fatal(w.Code)
		}
	}
	if _, err := e.st.DB().Exec(`UPDATE uploads SET updated_at=updated_at-100000 WHERE resume_key='old'`); err != nil {
		t.Fatal(err)
	}
	n, err := SweepUploads(t.Context(), e.st, time.Now().Add(-24*time.Hour))
	if err != nil || n != 1 {
		t.Fatalf("swept %d: %v", n, err)
	}
	if got, _, _ := e.st.LinkByToken("tok"); got.UsedBytes != 100 || got.ID != l.ID {
		t.Fatalf("quota after sweep: %d", got.UsedBytes)
	}
	if left, _ := os.ReadDir(filepath.Join(e.dir, "in", ".dropbridge-partial")); len(left) != 1 {
		t.Fatalf("staging files left: %d, want only the fresh one", len(left))
	}
}

// State-changing requests must carry the custom header: a cross-site form post
// cannot add it, which backs up SameSite=Strict.
func TestStateChangingRequestsNeedXHRHeader(t *testing.T) {
	e := newPenv(t, nil)
	e.link("tok", store.ModeBoth, nil)
	c := e.client()
	c.login("tok", "")
	none := map[string]string{xhrHeader: ""}
	for name, req := range map[string][3]string{
		"init":     {"POST", "/api/uploads", `{"path":"a","size":1,"resumeKey":"k"}`},
		"chunk":    {"PUT", "/api/uploads/aaaaaaaaaaaaaaaa/0", "x"},
		"complete": {"POST", "/api/uploads/aaaaaaaaaaaaaaaa/complete", ""},
		"abort":    {"DELETE", "/api/uploads/aaaaaaaaaaaaaaaa", ""},
	} {
		if w := c.do(req[0], req[1], strings.NewReader(req[2]), none); w.Code != 403 {
			t.Errorf("%s without %s header: got %d want 403", name, xhrHeader, w.Code)
		}
	}
	if w := c.do("GET", "/api/files", nil, none); w.Code != 200 {
		t.Fatalf("GET needs no header: %d", w.Code)
	}
}

// Unknown, revoked and expired links must read identically (statuses stay 404/410), so the page cannot be
// used to learn whether a given token ever existed.
func TestUnavailableLinksAreIndistinguishable(t *testing.T) {
	e := newPenv(t, nil)
	revoked := e.link("tok-revoked", store.ModeBoth, nil)
	e.link("tok-expired", store.ModeBoth, func(n *store.NewLink) { n.ExpiresAt = e.now.Add(-time.Hour).Add(2 * time.Hour) })
	if err := e.st.RevokeLink(revoked.ID); err != nil {
		t.Fatal(err)
	}
	e.now = e.now.Add(3 * time.Hour) // the second link is now past its expiry

	c := e.client()
	unknown := c.login("tok-unknown", "")
	rev := c.login("tok-revoked", "")
	exp := c.login("tok-expired", "")
	if unknown.Code != 404 || rev.Code != 410 || exp.Code != 410 {
		t.Fatalf("status codes must stay 404/410/410, got %d/%d/%d", unknown.Code, rev.Code, exp.Code)
	}
	if unknown.Body.String() != rev.Body.String() || rev.Body.String() != exp.Body.String() {
		t.Fatalf("bodies differ: %q / %q / %q", unknown.Body, rev.Body, exp.Body)
	}
}

func TestMidSessionUnavailableMessageIsNeutral(t *testing.T) {
	e := newPenv(t, nil)
	l := e.link("tok-m", store.ModeBoth, nil)
	c := e.client()
	c.login("tok-m", "")
	e.st.RevokeLink(l.ID)
	w := c.do("GET", "/api/me", nil, nil)
	if w.Code != 410 || strings.Contains(strings.ToLower(w.Body.String()), "revoked") || strings.Contains(strings.ToLower(w.Body.String()), "expired") {
		t.Fatalf("%d %q", w.Code, w.Body)
	}
}

func TestMeIncludesTheLinkPathForCopying(t *testing.T) {
	e := newPenv(t, nil)
	e.link("tok-share", store.ModeBoth, nil)
	c := e.client()
	c.login("tok-share", "")
	me := decode[map[string]any](t, c.do("GET", "/api/me", nil, nil))
	if me["linkPath"] != "/s/tok-share" {
		t.Fatalf("linkPath = %v", me["linkPath"])
	}
}
