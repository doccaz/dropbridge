package server

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/doccaz/dropbridge/internal/store"
)

func readZip(t *testing.T, body []byte) map[string]string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatalf("not a valid zip: %v", err)
	}
	out := map[string]string{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(rc)
		rc.Close()
		out[f.Name] = string(b)
	}
	return out
}

func keys(m map[string]string) string {
	k := []string{}
	for n := range m {
		k = append(k, n)
	}
	sort.Strings(k)
	return strings.Join(k, ",")
}

func TestZipWholeLinkAndSubfolder(t *testing.T) {
	e := newPenv(t, nil)
	l := e.link("tok-z", store.ModeBoth, nil)
	c := e.client()
	c.login("tok-z", "")

	w := c.do("GET", "/api/zip", nil, nil)
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/zip" {
		t.Fatalf("zip: %d %q", w.Code, w.Header().Get("Content-Type"))
	}
	if cd := w.Header().Get("Content-Disposition"); !strings.Contains(cd, "attachment") || !strings.Contains(cd, ".zip") {
		t.Fatalf("disposition: %q", cd)
	}
	got := readZip(t, w.Body.Bytes())
	// dot files, the escaping symlinks and the sibling symlink must never be packed
	if keys(got) != "a.txt,deep/b.txt" || got["a.txt"] != "hello world" || got["deep/b.txt"] != "deep file" {
		t.Fatalf("contents: %v (%v)", keys(got), got)
	}
	got = readZip(t, c.do("GET", "/api/zip?path=deep", nil, nil).Body.Bytes())
	if keys(got) != "b.txt" {
		t.Fatalf("subfolder zip must be relative to the folder: %v", keys(got))
	}
	a := auditOf(t, e, "download_zip")
	if len(a) != 2 || a[1].LinkID != l.ID || a[0].Detail != "deep" || a[0].Bytes <= 0 {
		t.Fatalf("audit: %+v", a)
	}
}

func TestZipConfinementAndModes(t *testing.T) {
	e := newPenv(t, nil)
	e.link("tok-ok", store.ModeBoth, nil)
	e.link("tok-up", store.ModeUpload, nil)
	c := e.client()
	c.login("tok-ok", "")
	for _, p := range []string{"..", "../other", "sibling", "escape", ".secret", "a.txt", "missing", "/etc"} {
		if w := c.do("GET", "/api/zip?path="+p, nil, nil); w.Code != 404 && w.Code != 400 {
			t.Errorf("zip %q: got %d want 404/400", p, w.Code)
		}
	}
	u := e.client()
	u.login("tok-up", "")
	if w := u.do("GET", "/api/zip", nil, nil); w.Code != 403 {
		t.Fatalf("upload-only link must not get zips: %d", w.Code)
	}
	if w := e.client().do("GET", "/api/zip", nil, nil); w.Code != 401 {
		t.Fatalf("no session: %d", w.Code)
	}
}

func TestZipIsStreamedWithoutContentLength(t *testing.T) {
	e := newPenv(t, nil)
	e.link("tok-s", store.ModeBoth, nil)
	c := e.client()
	c.login("tok-s", "")
	big := bytes.Repeat([]byte("abcdefgh"), 1<<16) // 512 KiB, compressible
	os.WriteFile(filepath.Join(e.dir, "in", "big.txt"), big, 0o644)
	w := c.do("GET", "/api/zip", nil, nil)
	if w.Header().Get("Content-Length") != "" {
		t.Fatal("a streamed zip cannot announce its length up front")
	}
	if got := readZip(t, w.Body.Bytes()); got["big.txt"] != string(big) {
		t.Fatal("big file corrupted")
	}
}

func TestZipEntryLimit(t *testing.T) {
	e := newPenv(t, func(c *PublicConfig) { c.MaxZipEntries = 2 })
	e.link("tok-l", store.ModeBoth, nil)
	c := e.client()
	c.login("tok-l", "")
	if w := c.do("GET", "/api/zip", nil, nil); w.Code != 200 { // a.txt + deep/b.txt: exactly at the limit is fine
		t.Fatalf("2 files with a limit of 2: %d", w.Code)
	}
	os.WriteFile(filepath.Join(e.dir, "in", "c.txt"), []byte("c"), 0o644)
	if w := c.do("GET", "/api/zip", nil, nil); w.Code != 413 {
		t.Fatalf("3 files over a limit of 2 must be refused before streaming: %d", w.Code)
	}
}
