package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/doccaz/dropbridge/internal/store"
)

func putFile(t *testing.T, e *penv, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(e.dir, "in", name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPreviewServesSafeTypesInlineWithFixedType(t *testing.T) {
	e := newPenv(t, nil)
	e.link("tok-p", store.ModeBoth, nil)
	c := e.client()
	c.login("tok-p", "")
	cases := map[string]string{
		"pic.png": "image/png", "PHOTO.JPG": "image/jpeg", "a.jpeg": "image/jpeg", "g.gif": "image/gif", "w.webp": "image/webp",
		"doc.pdf": "application/pdf", "v.mp4": "video/mp4", "v.webm": "video/webm", "s.mp3": "audio/mpeg", "s.ogg": "audio/ogg", "s.wav": "audio/wav",
		"notes.txt": "text/plain; charset=utf-8", "run.log": "text/plain; charset=utf-8", "d.json": "text/plain; charset=utf-8", "r.md": "text/plain; charset=utf-8",
	}
	for name, want := range cases {
		putFile(t, e, name, "x")
		w := c.do("GET", "/api/preview?path="+name, nil, nil)
		if w.Code != 200 {
			t.Errorf("%s: status %d", name, w.Code)
			continue
		}
		if got := w.Header().Get("Content-Type"); got != want {
			t.Errorf("%s: Content-Type %q want %q", name, got, want)
		}
		if cd := w.Header().Get("Content-Disposition"); !strings.HasPrefix(cd, "inline") {
			t.Errorf("%s: Content-Disposition %q", name, cd)
		}
		if w.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: missing nosniff", name)
		}
		// the preview dialog frames PDFs from our own origin; nobody else may frame anything
		if w.Header().Get("X-Frame-Options") != "SAMEORIGIN" || !strings.Contains(w.Header().Get("Content-Security-Policy"), "frame-ancestors 'self'") {
			t.Errorf("%s: framing headers %q / %q", name, w.Header().Get("X-Frame-Options"), w.Header().Get("Content-Security-Policy"))
		}
		if w.Header().Get("Cache-Control") != "private, no-store" {
			t.Errorf("%s: Cache-Control %q", name, w.Header().Get("Cache-Control"))
		}
		if csp := w.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") {
			t.Errorf("%s: CSP %q must lock the document down", name, csp)
		} else if sandboxed := strings.Contains(csp, "sandbox"); sandboxed == (want == "application/pdf") {
			t.Errorf("%s: sandbox=%v in CSP %q (every type except PDF is sandboxed; the PDF viewer cannot run in one)", name, sandboxed, csp)
		}
	}
}

func TestPreviewRefusesActiveContentAndUnknownTypes(t *testing.T) {
	// Anything a browser could execute or render as a page must never be served inline from our origin.
	e := newPenv(t, nil)
	e.link("tok-p", store.ModeBoth, nil)
	c := e.client()
	c.login("tok-p", "")
	for _, name := range []string{"page.html", "page.htm", "x.svg", "x.xml", "x.js", "x.mjs", "x.xhtml", "x.exe", "noext", "evil.png.html", "x.SVG", "x.svgz", "x.swf", "x.hta"} {
		putFile(t, e, name, "<script>alert(1)</script>")
		w := c.do("GET", "/api/preview?path="+name, nil, nil)
		if w.Code != 415 {
			t.Errorf("%s: status %d, want 415", name, w.Code)
		}
		if strings.Contains(w.Body.String(), "<script>") {
			t.Errorf("%s: body leaked into the response", name)
		}
	}
}

func TestPreviewConfinementAndModes(t *testing.T) {
	e := newPenv(t, nil)
	e.link("tok-ok", store.ModeBoth, nil)
	e.link("tok-up", store.ModeUpload, nil)
	putFile(t, e, "pic.png", "png")
	os.Symlink(filepath.Join(e.outside, "out.txt"), filepath.Join(e.dir, "in", "leak.txt"))
	c := e.client()
	if w := c.do("GET", "/api/preview?path=pic.png", nil, nil); w.Code != 401 {
		t.Errorf("no session: %d", w.Code)
	}
	c.login("tok-ok", "")
	for _, p := range []string{"../other/o.txt", "missing.png", "leak.txt", "escape/out.txt", "sibling/o.txt", ".secret", "/etc/passwd", "deep"} {
		if w := c.do("GET", "/api/preview?path="+p, nil, nil); w.Code != 404 && w.Code != 400 && w.Code != 415 {
			t.Errorf("%q: got %d", p, w.Code)
		} else if strings.Contains(w.Body.String(), "outside") || strings.Contains(w.Body.String(), "other") {
			t.Errorf("%q leaked content", p)
		}
	}
	up := e.client()
	up.login("tok-up", "")
	if w := up.do("GET", "/api/preview?path=pic.png", nil, nil); w.Code != 403 {
		t.Errorf("upload-only link: %d, want 403", w.Code)
	}
}

func TestPreviewSupportsRangesForMedia(t *testing.T) {
	e := newPenv(t, nil)
	e.link("tok-p", store.ModeBoth, nil)
	c := e.client()
	c.login("tok-p", "")
	putFile(t, e, "clip.mp4", "0123456789")
	w := c.do("GET", "/api/preview?path=clip.mp4", nil, map[string]string{"Range": "bytes=2-5"})
	if w.Code != 206 || w.Body.String() != "2345" || w.Header().Get("Accept-Ranges") != "bytes" {
		t.Fatalf("range: %d %q %q", w.Code, w.Body.String(), w.Header().Get("Accept-Ranges"))
	}
}

func TestPreviewIsAuditedOncePerViewing(t *testing.T) {
	e := newPenv(t, nil)
	l := e.link("tok-p", store.ModeBoth, nil)
	c := e.client()
	c.login("tok-p", "")
	putFile(t, e, "clip.mp4", "0123456789")
	c.do("GET", "/api/preview?path=clip.mp4", nil, map[string]string{"Range": "bytes=0-"})
	c.do("GET", "/api/preview?path=clip.mp4", nil, map[string]string{"Range": "bytes=4-"}) // seeking
	c.do("GET", "/api/preview?path=clip.mp4", nil, map[string]string{"Range": "bytes=6-"})
	a := auditOf(t, e, "preview")
	if len(a) != 1 || a[0].LinkID != l.ID || a[0].Detail != "clip.mp4" || a[0].Bytes != 10 {
		t.Fatalf("want one preview record, got %+v", a)
	}
	if d := auditOf(t, e, "download"); len(d) != 0 {
		t.Fatalf("a preview must not be recorded as a download: %+v", d)
	}
	c.do("GET", "/api/preview?path=page.html", nil, nil)
	c.do("GET", "/api/preview?path=missing.png", nil, nil)
	if a := auditOf(t, e, "preview"); len(a) != 1 {
		t.Fatalf("refused or missing previews must not be recorded: %+v", a)
	}
}

func TestOtherResponsesStillForbidFraming(t *testing.T) {
	e := newPenv(t, nil)
	e.link("tok-p", store.ModeBoth, nil)
	c := e.client()
	c.login("tok-p", "")
	for _, p := range []string{"/api/files", "/api/download?path=a.txt", "/api/me"} {
		if got := c.do("GET", p, nil, nil).Header().Get("X-Frame-Options"); got != "DENY" {
			t.Errorf("%s: X-Frame-Options %q, want DENY", p, got)
		}
	}
}
