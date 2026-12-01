package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/doccaz/dropbridge/internal/store"
)

type hashView struct {
	SHA256  string `json:"sha256"`
	Pending bool   `json:"pending"`
	Size    int64  `json:"size"`
}

func waitHash(t *testing.T, c *client, path string) hashView {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		w := c.do("GET", "/api/hash?path="+path, nil, nil)
		if w.Code != 200 {
			t.Fatalf("hash: %d %s", w.Code, w.Body)
		}
		if h := decode[hashView](t, w); !h.Pending {
			return h
		}
		if time.Now().After(deadline) {
			t.Fatal("hash never completed")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestUploadHashComputedInBackground(t *testing.T) {
	e := newPenv(t, nil)
	l := e.link("tok-h", store.ModeBoth, nil)
	c := e.client()
	c.login("tok-h", "")
	data := bytes.Repeat([]byte("0123456789abcdef"), 40)
	u, _ := upload(t, c, "big.bin", data, "k1", nil)
	w := c.json("POST", "/api/uploads/"+u.ID+"/complete", nil)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	sum := sha256.Sum256(data)
	want := hex.EncodeToString(sum[:])
	if h := waitHash(t, c, "big.bin"); h.SHA256 != want || h.Size != int64(len(data)) {
		t.Fatalf("hash %+v want %s", h, want)
	}
	a := auditOf(t, e, "file_hash")
	if len(a) != 1 || a[0].LinkID != l.ID || a[0].Detail != "big.bin sha256:"+want {
		t.Fatalf("audit: %+v", a)
	}
	// a second upload of the same name is stored as "(1)" and hashed under its own name
	u2, _ := upload(t, c, "big.bin", []byte("other"), "k2", nil)
	c.json("POST", "/api/uploads/"+u2.ID+"/complete", nil)
	s2 := sha256.Sum256([]byte("other"))
	if h := waitHash(t, c, "big%20(1).bin"); h.SHA256 != hex.EncodeToString(s2[:]) {
		t.Fatalf("collision hash: %+v", h)
	}
}

func TestHashEndpointScopedToLink(t *testing.T) {
	e := newPenv(t, nil)
	e.link("tok-1", store.ModeBoth, nil)
	e.link("tok-2", store.ModeBoth, nil)
	c1, c2 := e.client(), e.client()
	c1.login("tok-1", "")
	c2.login("tok-2", "")
	u, _ := upload(t, c1, "mine.bin", []byte("data"), "k", nil)
	c1.json("POST", "/api/uploads/"+u.ID+"/complete", nil)
	waitHash(t, c1, "mine.bin")
	if w := c2.do("GET", "/api/hash?path=mine.bin", nil, nil); w.Code != 404 {
		t.Fatalf("another link must not see the hash: %d", w.Code)
	}
	if w := c1.do("GET", "/api/hash?path=../x", nil, nil); w.Code != 400 && w.Code != 404 {
		t.Fatalf("bad path: %d", w.Code)
	}
	if w := c1.do("GET", "/api/hash?path=nothing.bin", nil, nil); w.Code != 404 {
		t.Fatalf("unknown: %d", w.Code)
	}
}

// A restart while hashing must not lose the hash: pending rows are finished from the stored file.
func TestResumeHashes(t *testing.T) {
	e := newPenv(t, nil)
	l := e.link("tok-r", store.ModeBoth, nil)
	os.WriteFile(filepath.Join(e.dir, "in", "left.bin"), []byte("left over"), 0o644)
	e.st.AddPendingHash(l.ID, "left.bin", 9)
	e.st.AddPendingHash(l.ID, "gone.bin", 5)     // file vanished: row dropped
	e.st.AddPendingHash(l.ID, "changed.bin", 99) // size differs from what was uploaded: row dropped
	os.WriteFile(filepath.Join(e.dir, "in", "changed.bin"), []byte("x"), 0o644)
	if err := ResumeHashes(context.Background(), e.st); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("left over"))
	if h, err := e.st.HashFor(l.ID, "left.bin"); err != nil || h.SHA256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("left.bin: %+v %v", h, err)
	}
	for _, n := range []string{"gone.bin", "changed.bin"} {
		if _, err := e.st.HashFor(l.ID, n); err == nil {
			t.Fatalf("%s must be dropped", n)
		}
	}
}
