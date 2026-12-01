package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/doccaz/dropbridge/internal/store"
	"github.com/doccaz/dropbridge/internal/throttle"
)

const tok = "s3cret-admin-token"

type env struct {
	h       http.Handler
	admin   *admin
	parent  string
	outside string
	st      *store.Store
}

func newEnv(t *testing.T, hosts ...string) *env {
	t.Helper()
	base := t.TempDir()
	e := &env{parent: filepath.Join(base, "data"), outside: filepath.Join(base, "outside")}
	for _, d := range []string{filepath.Join(e.parent, "docs"), filepath.Join(e.parent, "up", "deep"), e.outside} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(e.parent, "file.txt"), []byte("x"), 0o644)
	if err := os.Symlink(e.outside, filepath.Join(e.parent, "escape")); err != nil {
		t.Fatal(err)
	}
	var err error
	if e.st, err = store.Open(filepath.Join(base, "db.sqlite")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.st.Close() })
	e.admin = newAdmin(AdminConfig{Store: e.st, Parent: e.parent, TokenHash: HashToken(tok), AllowedHosts: hosts})
	e.h = e.admin.handler()
	return e
}

func (e *env) do(method, target, body string, hdr map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	r.Host = "localhost:8081"
	r.Header.Set("Authorization", "Bearer "+tok)
	for k, v := range hdr {
		if v == "" {
			r.Header.Del(k)
		} else {
			r.Header.Set(k, v)
		}
	}
	if strings.HasPrefix(body, "{") {
		r.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	e.h.ServeHTTP(w, r)
	return w
}

func TestAuthRequired(t *testing.T) {
	e := newEnv(t)
	for name, h := range map[string]map[string]string{
		"missing": {"Authorization": ""},
		"wrong":   {"Authorization": "Bearer nope"},
		"empty":   {"Authorization": "Bearer "},
		"scheme":  {"Authorization": "Basic " + tok},
	} {
		if w := e.do("GET", "/api/roots", "", h); w.Code != 401 {
			t.Errorf("%s: got %d want 401", name, w.Code)
		}
	}
	if w := e.do("GET", "/api/roots", "", nil); w.Code != 200 {
		t.Fatalf("valid token: got %d", w.Code)
	}
	if w := e.do("GET", "/healthz", "", map[string]string{"Authorization": ""}); w.Code != 200 {
		t.Fatalf("healthz must be open, got %d", w.Code)
	}
}

func TestHostCheck(t *testing.T) {
	e := newEnv(t, "admin.tailnet.example")
	try := func(host string) int {
		r := httptest.NewRequest("GET", "/healthz", nil)
		r.Host = host
		w := httptest.NewRecorder()
		e.h.ServeHTTP(w, r)
		return w.Code
	}
	for _, h := range []string{"localhost", "localhost:8081", "127.0.0.1:8081", "[::1]:8081", "admin.tailnet.example"} {
		if c := try(h); c != 200 {
			t.Errorf("host %q: got %d want 200", h, c)
		}
	}
	for _, h := range []string{"evil.example", "evil.example:8081", "127.0.0.1.evil.example", "files.example.org"} {
		if c := try(h); c != 403 {
			t.Errorf("host %q: got %d want 403 (DNS rebinding)", h, c)
		}
	}
}

func TestAddRoot(t *testing.T) {
	e := newEnv(t)
	w := e.do("POST", "/api/roots", `{"name":"Docs","path":"docs","readOnly":true}`, nil)
	if w.Code != 201 {
		t.Fatalf("add: %d %s", w.Code, w.Body)
	}
	var r store.Root
	json.Unmarshal(w.Body.Bytes(), &r)
	realDocs, _ := filepath.EvalSymlinks(filepath.Join(e.parent, "docs"))
	if r.Path != realDocs || !r.ReadOnly {
		t.Fatalf("stored %+v want path %s", r, realDocs)
	}
	cases := []struct {
		name, body string
		want       int
	}{
		{"duplicate name", `{"name":"Docs","path":"up"}`, 409},
		{"duplicate path", `{"name":"Other","path":"docs"}`, 409},
		{"dotdot", `{"name":"x","path":"../outside"}`, 403},
		{"absolute", `{"name":"x","path":"/etc"}`, 403},
		{"symlink escape", `{"name":"x","path":"escape"}`, 403},
		{"file not dir", `{"name":"x","path":"file.txt"}`, 400},
		{"missing", `{"name":"x","path":"nope"}`, 400},
		{"bad name", `{"name":"../x","path":"up"}`, 400},
		{"empty name", `{"name":"","path":"up"}`, 400},
		{"unknown field", `{"name":"x","path":"up","admin":true}`, 400},
		{"not json", `{nope`, 400},
	}
	for _, c := range cases {
		if w := e.do("POST", "/api/roots", c.body, nil); w.Code != c.want {
			t.Errorf("%s: got %d want %d (%s)", c.name, w.Code, c.want, strings.TrimSpace(w.Body.String()))
		}
	}
	if roots, _ := e.st.ListRoots(); len(roots) != 1 {
		t.Fatalf("rejected requests must not create roots, have %d", len(roots))
	}
}

func TestDeleteRoot(t *testing.T) {
	e := newEnv(t)
	e.do("POST", "/api/roots", `{"name":"a","path":"docs"}`, nil)
	roots, _ := e.st.ListRoots()
	id := "/api/roots/" + itoa(roots[0].ID)
	if w := e.do("DELETE", id, "", nil); w.Code != 204 {
		t.Fatalf("delete: %d", w.Code)
	}
	if w := e.do("DELETE", id, "", nil); w.Code != 404 {
		t.Fatalf("second delete: %d", w.Code)
	}
	if w := e.do("DELETE", "/api/roots/abc", "", nil); w.Code != 400 {
		t.Fatalf("bad id: %d", w.Code)
	}
	if w := e.do("DELETE", id, "", map[string]string{"Authorization": ""}); w.Code != 401 {
		t.Fatalf("unauth delete: %d", w.Code)
	}
}

func TestBrowse(t *testing.T) {
	e := newEnv(t)
	var got []struct{ Name, Path string }
	w := e.do("GET", "/api/browse", "", nil)
	if w.Code != 200 {
		t.Fatalf("browse: %d %s", w.Code, w.Body)
	}
	json.Unmarshal(w.Body.Bytes(), &got)
	names := []string{}
	for _, g := range got {
		names = append(names, g.Name)
	}
	if strings.Join(names, ",") != "docs,up" { // no file.txt, no escaping symlink
		t.Fatalf("got %v want [docs up]", names)
	}
	w = e.do("GET", "/api/browse?path=up", "", nil)
	json.Unmarshal(w.Body.Bytes(), &got)
	if w.Code != 200 || len(got) != 1 || got[0].Path != filepath.Join("up", "deep") {
		t.Fatalf("nested: %d %s", w.Code, w.Body)
	}
	for _, p := range []string{"..", "../outside", "escape", "/etc"} {
		if w := e.do("GET", "/api/browse?path="+p, "", nil); w.Code != 403 {
			t.Errorf("browse %q: got %d want 403", p, w.Code)
		}
	}
}

func itoa(i int64) string { return strconv.FormatInt(i, 10) }

func TestGlobalThrottleSetting(t *testing.T) {
	e := newEnv(t)
	g := throttle.NewGroup()
	e.admin.Throttle = g
	if w := e.do("PUT", "/api/settings", `{"globalKbps":2048}`, nil); w.Code != 200 || g.GlobalKbps() != 2048 {
		t.Fatalf("set: %d %s kbps=%d", w.Code, w.Body, g.GlobalKbps())
	}
	if v, ok, _ := e.st.Setting(SettingGlobalKbps); !ok || v != "2048" {
		t.Fatalf("not persisted: %q %v", v, ok)
	}
	var got struct{ GlobalKbps int64 }
	w := e.do("GET", "/api/settings", "", nil)
	json.Unmarshal(w.Body.Bytes(), &got)
	if got.GlobalKbps != 2048 {
		t.Fatalf("get: %s", w.Body)
	}
	for _, bad := range []string{`{"globalKbps":-1}`, `{"globalKbps":1}`, `{"nope":1}`, `{`} {
		if w := e.do("PUT", "/api/settings", bad, nil); w.Code != 400 {
			t.Errorf("%s: got %d want 400", bad, w.Code)
		}
	}
	if g.GlobalKbps() != 2048 {
		t.Fatal("rejected requests must not change the limit")
	}
	if w := e.do("PUT", "/api/settings", `{"globalKbps":0}`, nil); w.Code != 200 || g.GlobalKbps() != 0 {
		t.Fatalf("unlimited: %d", w.Code)
	}
	if w := e.do("PUT", "/api/settings", `{"globalKbps":10}`, map[string]string{"Authorization": ""}); w.Code != 401 {
		t.Fatalf("unauth: %d", w.Code)
	}
}
