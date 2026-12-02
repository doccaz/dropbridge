package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/doccaz/dropbridge/internal/files"
	"github.com/doccaz/dropbridge/internal/store"
)

func TestCustomersCannotReachTheTrashThroughAnyEndpoint(t *testing.T) {
	e := newPenv(t, nil)
	slot := filepath.Join(e.dir, files.TrashDir, "0123456789abcdef")
	os.MkdirAll(slot, 0o700)
	os.WriteFile(filepath.Join(slot, "secret.txt"), []byte("DELETED BUT RECOVERABLE"), 0o644)
	os.WriteFile(filepath.Join(slot, "pic.png"), []byte("png"), 0o644)
	e.link("tok-root", store.ModeBoth, func(n *store.NewLink) { n.Subpath = "" }) // a link to the whole share
	c := e.client()
	c.login("tok-root", "")
	for _, p := range []string{files.TrashDir, files.TrashDir + "/0123456789abcdef", files.TrashDir + "/0123456789abcdef/secret.txt", files.TrashDir + "/0123456789abcdef/pic.png"} {
		for _, ep := range []string{"/api/download?path=", "/api/preview?path=", "/api/files?path=", "/api/zip?path=", "/api/hash?path="} {
			w := c.do("GET", ep+p, nil, nil)
			if w.Code < 400 || strings.Contains(w.Body.String(), "DELETED BUT RECOVERABLE") {
				t.Errorf("GET %s%s: %d", ep, p, w.Code)
			}
		}
	}
	// the share listing and a zip of the whole share do not include it either
	if w := c.do("GET", "/api/files", nil, nil); strings.Contains(w.Body.String(), "dropbridge") {
		t.Errorf("the listing shows the trash: %s", w.Body)
	}
	z := c.do("GET", "/api/zip", nil, nil)
	if z.Code != 200 {
		t.Fatalf("zip: %d", z.Code)
	}
	for name := range readZip(t, z.Body.Bytes()) {
		if strings.Contains(name, "dropbridge") || strings.Contains(name, "secret") {
			t.Errorf("the zip of the whole share contains %q", name)
		}
	}
	// and an upload cannot be placed into it
	if w := c.json("POST", "/api/uploads", map[string]any{"path": files.TrashDir + "/x.bin", "size": 3, "resumeKey": "k"}); w.Code < 400 {
		t.Errorf("an upload into the trash was accepted: %d", w.Code)
	}
}
