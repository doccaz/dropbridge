package server

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/doccaz/dropbridge/internal/store"
	"github.com/doccaz/dropbridge/internal/ui"
)

type directReply struct {
	Path      string    `json:"path"`
	ExpiresAt time.Time `json:"expiresAt"`
	Name      string    `json:"name"`
}

func directEnv(t *testing.T, max time.Duration, mut func(*PublicConfig)) *penv {
	return newPenv(t, func(c *PublicConfig) {
		c.DirectMax = max
		if mut != nil {
			mut(c)
		}
	})
}

// makeDirect signs in and asks for a direct link to path.
func makeDirect(t *testing.T, e *penv, tok, path string, minutes int) (directReply, int, string) {
	t.Helper()
	c := e.client()
	if w := c.login(tok, ""); w.Code != 200 {
		t.Fatalf("login: %d", w.Code)
	}
	w := c.json("POST", "/api/direct", map[string]any{"path": path, "minutes": minutes})
	var r directReply
	json.Unmarshal(w.Body.Bytes(), &r)
	return r, w.Code, w.Body.String()
}

// fetch is a request with no cookie at all: a script on a server.
func (e *penv) fetch(method, target string, hdr map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, nil)
	r.RemoteAddr = "203.0.113.9:5555"
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	e.h.ServeHTTP(w, r)
	return w
}

func TestADirectLinkDownloadsWithoutAnyCookie(t *testing.T) {
	e := directEnv(t, 24*time.Hour, nil)
	e.link("tok-d", store.ModeBoth, nil)
	d, code, body := makeDirect(t, e, "tok-d", "a.txt", 60)
	if code != 200 || !strings.HasPrefix(d.Path, "/d/") || !strings.HasSuffix(d.Path, "/a.txt") || d.Name != "a.txt" {
		t.Fatalf("%d %s", code, body)
	}
	if got := d.ExpiresAt.Sub(e.now); got < 50*time.Minute || got > 70*time.Minute {
		t.Fatalf("an hour was asked for: %v", d.ExpiresAt)
	}
	w := e.fetch("GET", d.Path, nil)
	if w.Code != 200 || w.Body.String() != "hello world" {
		t.Fatalf("%d %q", w.Code, w.Body)
	}
	if cd := w.Header().Get("Content-Disposition"); !strings.Contains(cd, "a.txt") {
		t.Fatalf("the name for the saved file: %q", cd)
	}
	for _, h := range []string{"Cache-Control"} {
		if !strings.Contains(w.Header().Get(h), "no-store") {
			t.Fatalf("%s must say no-store so nothing keeps a copy: %q", h, w.Header().Get(h))
		}
	}
	// a resumed download (curl -C -) is a range request
	w = e.fetch("GET", d.Path, map[string]string{"Range": "bytes=6-"})
	if w.Code != 206 || w.Body.String() != "world" {
		t.Fatalf("range: %d %q", w.Code, w.Body)
	}
	// HEAD answers the size without sending the file
	w = e.fetch("HEAD", d.Path, nil)
	if w.Code != 200 || w.Header().Get("Content-Length") != "11" || w.Body.Len() != 0 {
		t.Fatalf("head: %d %v", w.Code, w.Header())
	}
}

func TestTheNameInTheAddressIsOnlyForShow(t *testing.T) {
	e := directEnv(t, time.Hour, nil)
	e.link("tok-d", store.ModeBoth, nil)
	d, _, _ := makeDirect(t, e, "tok-d", "a.txt", 10)
	token := strings.Split(d.Path, "/")[2]
	for _, tail := range []string{"", "/", "/other.bin", "/deep/er/name.exe"} {
		w := e.fetch("GET", "/d/"+token+tail, nil)
		if w.Code != 200 || w.Body.String() != "hello world" {
			t.Errorf("tail %q: %d %q", tail, w.Code, w.Body)
		}
		if !strings.Contains(w.Header().Get("Content-Disposition"), "a.txt") {
			t.Errorf("tail %q: the saved name comes from the file the link is for: %q", tail, w.Header().Get("Content-Disposition"))
		}
	}
}

func TestADirectLinkCannotBeForgedOrBorrowed(t *testing.T) {
	e := directEnv(t, time.Hour, nil)
	la := e.link("tok-a", store.ModeBoth, nil)
	e.link("tok-b", store.ModeBoth, nil)
	d, _, _ := makeDirect(t, e, "tok-a", "a.txt", 10)
	token := strings.Split(d.Path, "/")[2]
	parts := strings.Split(token, ".")
	if len(parts) != 5 {
		t.Fatalf("unexpected token shape: %s", token)
	}
	bad := map[string]string{
		"flipped signature": strings.Join(append(append([]string{}, parts[:4]...), flip(parts[4])), "."),
		"other link id":     strings.Join(append([]string{"9999"}, parts[1:]...), "."),
		"other expiry":      strings.Join([]string{parts[0], "99999999999", parts[2], parts[3], parts[4]}, "."),
		"other path":        strings.Join([]string{parts[0], parts[1], parts[2], "ZGVlcC9iLnR4dA", parts[4]}, "."),
		"no signature":      strings.Join(parts[:4], "."),
		"empty":             "x",
		"garbage":           "!!!!",
	}
	for name, tk := range bad {
		if w := e.fetch("GET", "/d/"+tk+"/a.txt", nil); w.Code != 404 {
			t.Errorf("%s: %d", name, w.Code)
		}
	}
	_ = la
	// a session cookie is signed with the same key but is not a direct link, and the other way round
	c := e.client()
	w := c.login("tok-a", "")
	var cookie string
	for _, ck := range w.Result().Cookies() {
		cookie = ck.Value
	}
	if r := e.fetch("GET", "/d/"+cookie+"/a.txt", nil); r.Code != 404 {
		t.Errorf("a session cookie must not open a direct link: %d", r.Code)
	}
	if r := e.fetch("GET", "/api/me", map[string]string{"Cookie": cookieName + "=" + token}); r.Code != 401 {
		t.Errorf("a direct link must not be a session: %d", r.Code)
	}
}

func flip(s string) string {
	b := []byte(s)
	if b[0] == '0' {
		b[0] = '1'
	} else {
		b[0] = '0'
	}
	return string(b)
}

func TestADirectLinkStopsWhenTheLinkOrTheShareChanges(t *testing.T) {
	e := directEnv(t, 24*time.Hour, nil)
	l := e.link("tok-d", store.ModeBoth, nil)
	d, _, _ := makeDirect(t, e, "tok-d", "a.txt", 60)
	ok := func(when string, want int) {
		t.Helper()
		if w := e.fetch("GET", d.Path, nil); w.Code != want {
			t.Fatalf("%s: %d (want %d)", when, w.Code, want)
		}
	}
	ok("fresh", 200)
	// a different download mode is still a download mode ...
	upload := store.ModeUpload
	e.st.UpdateLink(l.ID, store.LinkUpdate{Mode: &upload})
	ok("the link became upload-only", 404)
	both := store.ModeBoth
	e.st.UpdateLink(l.ID, store.LinkUpdate{Mode: &both})
	ok("and back", 200)
	// a password set after the link was handed out ends it (the same rule as a session)
	h := hashPW(t, "new")
	e.st.UpdateLink(l.ID, store.LinkUpdate{PasswordHash: &h})
	ok("password set", 404)
	none := ""
	e.st.UpdateLink(l.ID, store.LinkUpdate{PasswordHash: &none})
	// the fingerprint is a function of the password state, as for a session: taking the password off again
	// restores the state the link was handed out in. To end direct links for good, revoke the link.
	ok("password removed again (same state as when it was handed out)", 200)
	other := hashPW(t, "another")
	e.st.UpdateLink(l.ID, store.LinkUpdate{PasswordHash: &other})
	ok("a different password", 404)
}

func TestADirectLinkEndsWithItsLinkAndItsTime(t *testing.T) {
	e := directEnv(t, 24*time.Hour, nil)
	l := e.link("tok-d", store.ModeBoth, nil)
	d, _, _ := makeDirect(t, e, "tok-d", "a.txt", 30)
	e.now = e.now.Add(29 * time.Minute)
	if w := e.fetch("GET", d.Path, nil); w.Code != 200 {
		t.Fatalf("still valid: %d", w.Code)
	}
	e.now = e.now.Add(2 * time.Minute)
	if w := e.fetch("GET", d.Path, nil); w.Code != 404 {
		t.Fatalf("after its time: %d", w.Code)
	}
	e.now = time.Unix(1_700_000_000, 0)
	if w := e.fetch("GET", d.Path, nil); w.Code != 200 {
		t.Fatalf("clock back: %d", w.Code)
	}
	if err := e.st.RevokeLink(l.ID); err != nil {
		t.Fatal(err)
	}
	if w := e.fetch("GET", d.Path, nil); w.Code != 404 {
		t.Fatalf("revoked link: %d", w.Code)
	}
}

func TestADirectLinkNeverOutlivesItsLinkOrTheServerLimit(t *testing.T) {
	e := directEnv(t, 2*time.Hour, nil)
	e.link("tok-long", store.ModeBoth, nil)
	d, code, _ := makeDirect(t, e, "tok-long", "a.txt", 100000)
	if got := d.ExpiresAt.Sub(e.now); code != 200 || got > 2*time.Hour+time.Minute || got < time.Hour {
		t.Fatalf("capped at the server limit: %d %v", code, got)
	}
	e.link("tok-short", store.ModeBoth, func(n *store.NewLink) { n.ExpiresAt = e.now.Add(20 * time.Minute) })
	d, _, _ = makeDirect(t, e, "tok-short", "a.txt", 120)
	if got := d.ExpiresAt.Sub(e.now); got > 21*time.Minute {
		t.Fatalf("capped at the link's own end: %v", got)
	}
	d, _, _ = makeDirect(t, e, "tok-long", "a.txt", 0)
	if got := d.ExpiresAt.Sub(e.now); got < 50*time.Minute || got > 61*time.Minute {
		t.Fatalf("an hour by default: %v", got)
	}
}

func TestDirectLinksCanBeSwitchedOffAndThenStopWorking(t *testing.T) {
	e := directEnv(t, time.Hour, nil)
	e.link("tok-d", store.ModeBoth, nil)
	d, _, _ := makeDirect(t, e, "tok-d", "a.txt", 10)
	off := NewPublic(PublicConfig{Store: e.st, SessionKey: []byte("test-session-key-test-session-key"), Now: func() time.Time { return e.now }, UI: ui.Handler("index.html"), DirectMax: 0})
	r := httptest.NewRequest("GET", d.Path, nil)
	w := httptest.NewRecorder()
	off.ServeHTTP(w, r)
	if w.Code != 404 {
		t.Fatalf("links already handed out die when the feature is turned off: %d", w.Code)
	}
	e2 := directEnv(t, 0, nil)
	e2.link("tok-d", store.ModeBoth, nil)
	c := e2.client()
	c.login("tok-d", "")
	if w := c.json("POST", "/api/direct", map[string]any{"path": "a.txt"}); w.Code != 404 {
		t.Fatalf("creating while off: %d", w.Code)
	}
	if w := e2.client().login("tok-d", ""); strings.Contains(w.Body.String(), `"directMaxMinutes":60`) || !strings.Contains(w.Body.String(), `"directMaxMinutes":0`) {
		t.Fatalf("the page is told, so it can hide the button: %s", w.Body)
	}
}

func TestOnlyADownloadableFileGetsADirectLink(t *testing.T) {
	e := directEnv(t, time.Hour, nil)
	e.link("tok-up", store.ModeUpload, nil)
	if _, code, _ := makeDirect(t, e, "tok-up", "a.txt", 10); code != 403 {
		t.Fatalf("upload-only: %d", code)
	}
	e.link("tok-d", store.ModeBoth, nil)
	for name, path := range map[string]string{"folder": "deep", "missing": "nope.txt", "escape": "../other/o.txt", "symlink out": "escape/out.txt", "hidden": ".secret", "empty": ""} {
		if _, code, _ := makeDirect(t, e, "tok-d", path, 10); code == 200 {
			t.Errorf("%s (%q) must not get a link", name, path)
		}
	}
	// a file in a folder works, and its name is the file's own
	d, code, _ := makeDirect(t, e, "tok-d", "deep/b.txt", 10)
	if code != 200 || d.Name != "b.txt" {
		t.Fatalf("%d %+v", code, d)
	}
	if w := e.fetch("GET", d.Path, nil); w.Body.String() != "deep file" {
		t.Fatalf("%q", w.Body)
	}
}

func TestDirectLinksAreNotAnnouncedByTheUIAndCloseWithTheShare(t *testing.T) {
	var gate *Gate
	e := directEnv(t, time.Hour, func(c *PublicConfig) {
		var err error
		if gate, err = NewGate(c.Store); err != nil {
			t.Fatal(err)
		}
		c.Gate = gate
	})
	e.link("tok-d", store.ModeBoth, nil)
	d, _, _ := makeDirect(t, e, "tok-d", "a.txt", 10)
	for _, p := range []string{"/d/x", "/d/", "/d/x/y/z"} {
		w := e.fetch("GET", p, nil)
		if w.Code != 404 || strings.Contains(strings.ToLower(w.Body.String()), "<!doctype") {
			t.Errorf("%s: an unknown address under /d/ must be a plain 404, not the app: %d", p, w.Code)
		}
	}
	if w := e.fetch("POST", d.Path, nil); w.Code == 200 {
		t.Errorf("only GET and HEAD: %d", w.Code)
	}
	if err := gate.Set(e.now.Add(-time.Minute)); err != nil { // the share's closing time has passed
		t.Fatal(err)
	}
	if w := e.fetch("GET", d.Path, nil); w.Code == 200 || strings.Contains(w.Body.String(), "hello") {
		t.Fatalf("a closed share must not serve through a direct link: %d", w.Code)
	}
}

func TestADirectDownloadIsAuditedOnceWithoutItsAddress(t *testing.T) {
	e := directEnv(t, time.Hour, nil)
	l := e.link("tok-d", store.ModeBoth, nil)
	d, _, _ := makeDirect(t, e, "tok-d", "a.txt", 10)
	token := strings.Split(d.Path, "/")[2]
	e.fetch("HEAD", d.Path, nil)
	e.fetch("GET", d.Path, map[string]string{"Range": "bytes=6-"}) // a later part of a resumed download
	e.fetch("GET", d.Path, nil)
	e.fetch("GET", d.Path, map[string]string{"Range": "bytes=0-4"})
	got := auditOf(t, e, "download_direct")
	if len(got) != 2 || got[0].LinkID != l.ID || got[0].Detail != "a.txt" || got[0].Bytes != 11 || got[0].IP != "203.0.113.9" {
		t.Fatalf("a download that starts at byte 0 is one event, HEAD and later ranges are none: %+v", got)
	}
	all, _ := e.st.ListAudit(0, 100)
	for _, a := range all {
		if strings.Contains(a.Detail, token) || strings.Contains(a.Detail, "/d/") {
			t.Fatalf("a direct link's address is a credential and must never be logged: %+v", a)
		}
	}
}

func TestADirectDownloadIsThrottledLikeAnyOther(t *testing.T) {
	e := directEnv(t, time.Hour, nil)
	big := make([]byte, 320<<10)
	if err := os.WriteFile(filepath.Join(e.dir, "in", "big.bin"), big, 0o644); err != nil {
		t.Fatal(err)
	}
	e.link("tok-d", store.ModeBoth, func(n *store.NewLink) { n.RateKbps = 256 })
	d, _, _ := makeDirect(t, e, "tok-d", "big.bin", 10)
	start := time.Now()
	w := e.fetch("GET", d.Path, nil)
	if w.Code != 200 || w.Body.Len() != len(big) {
		t.Fatalf("%d %d", w.Code, w.Body.Len())
	}
	// 320 KiB at 256 KiB/s with a 64 KiB burst takes at least a second; unthrottled it is instant
	if el := time.Since(start); el < 800*time.Millisecond {
		t.Fatalf("the link's speed limit did not apply to a direct download: %v", el)
	}
}

// The same HMAC key signs session cookies and direct links, so they are separated by a prefix inside the signature.
// This builds a token that is correct in every way except that it is signed the way a cookie is.
func TestASignatureMadeForACookieDoesNotOpenADirectLink(t *testing.T) {
	e := directEnv(t, time.Hour, nil)
	l := e.link("tok-d", store.ModeBoth, nil)
	p := &public{PublicConfig: PublicConfig{SessionKey: []byte("test-session-key-test-session-key")}}
	payload := fmt.Sprintf("%d.%d.%s.%s", l.ID, e.now.Add(time.Hour).Unix(), p.sessionFingerprint(l), base64.RawURLEncoding.EncodeToString([]byte("a.txt")))
	if w := e.fetch("GET", "/d/"+payload+"."+p.sign(payload)+"/a.txt", nil); w.Code != 404 {
		t.Fatalf("signed as a cookie is signed: %d", w.Code)
	}
	if w := e.fetch("GET", "/d/"+payload+"."+p.signDirect(payload)+"/a.txt", nil); w.Code != 200 {
		t.Fatalf("the same payload signed as a direct link works (the test's own token is sound): %d", w.Code)
	}
}
