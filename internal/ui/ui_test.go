package ui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func testFS() fstest.MapFS {
	return fstest.MapFS{
		"dist/index.html":     {Data: []byte("PUBLIC")},
		"dist/admin.html":     {Data: []byte("ADMIN")},
		"dist/assets/app.js":  {Data: []byte("js")},
		"dist/.gitkeep":       {Data: nil},
		"dist/sub/inner.html": {Data: []byte("x")},
	}
}

func get(h http.Handler, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
	return w
}

func TestEntryPerListener(t *testing.T) {
	pub := handler(testFS(), "dist", "index.html")
	adm := handler(testFS(), "dist", "admin.html")
	if w := get(pub, "/"); w.Code != 200 || w.Body.String() != "PUBLIC" {
		t.Fatalf("public /: %d %q", w.Code, w.Body)
	}
	if w := get(adm, "/"); w.Code != 200 || w.Body.String() != "ADMIN" {
		t.Fatalf("admin /: %d %q", w.Code, w.Body)
	}
}

func TestAssetsAndHeaders(t *testing.T) {
	w := get(handler(testFS(), "dist", "index.html"), "/assets/app.js")
	if w.Code != 200 || !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("asset: %d %v", w.Code, w.Header())
	}
	if w.Header().Get("Content-Security-Policy") == "" || w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("missing security headers: %v", w.Header())
	}
}

func TestNotFoundAndHidden(t *testing.T) {
	h := handler(testFS(), "dist", "index.html")
	for _, p := range []string{"/nope", "/.gitkeep", "/sub", "/sub/", "/../index.html/../../x", "/assets"} {
		if w := get(h, p); w.Code != 404 {
			t.Errorf("%s: got %d want 404", p, w.Code)
		}
	}
}

func TestUnbuiltUI(t *testing.T) {
	empty := fstest.MapFS{"dist/.gitkeep": {}}
	if w := get(handler(empty, "dist", "index.html"), "/"); w.Code != 503 || !strings.Contains(w.Body.String(), "make ui") {
		t.Fatalf("unbuilt: %d %q", w.Code, w.Body)
	}
}

func TestOtherListenersEntryNotServed(t *testing.T) {
	pub := handler(testFS(), "dist", "index.html")
	adm := handler(testFS(), "dist", "admin.html")
	if w := get(pub, "/admin.html"); w.Code != 404 {
		t.Errorf("public listener must not serve admin.html, got %d", w.Code)
	}
	if w := get(adm, "/index.html"); w.Code != 404 {
		t.Errorf("admin listener must not serve index.html, got %d", w.Code)
	}
	if w := get(adm, "/admin.html"); w.Code != 200 {
		t.Errorf("own entry by name should work, got %d", w.Code)
	}
}

func TestWorkerScriptIsServedFreshAndAsScript(t *testing.T) {
	fsys := testFS()
	fsys["dist/sw.js"] = &fstest.MapFile{Data: []byte("self.x=1")}
	w := get(HandlerFS(fsys, "index.html"), "/sw.js")
	if w.Code != 200 {
		t.Fatalf("status %d", w.Code)
	}
	// A worker script that is cached for a year could never be replaced after a release.
	if cc := w.Header().Get("Cache-Control"); cc != "no-cache" {
		t.Fatalf("Cache-Control = %q, want no-cache", cc)
	}
	if ct := w.Header().Get("Content-Type"); !strings.Contains(ct, "javascript") {
		t.Fatalf("Content-Type = %q, worker scripts must be served as JavaScript", ct)
	}
}
