package server

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/doccaz/dropbridge/internal/store"
)

// diskEnv is a public server whose "disk" is a number the test controls.
type diskEnv struct {
	*penv
	free   int64
	known  bool
	device map[string]uint64
}

func newDiskEnv(t *testing.T, free, minFree int64) *diskEnv {
	t.Helper()
	d := &diskEnv{free: free, known: true, device: map[string]uint64{}}
	d.penv = newPenv(t, func(c *PublicConfig) {
		c.MinFree = minFree
		c.Space = func(path string) (int64, int64, bool) { return 1 << 40, d.free, d.known }
		c.Device = func(path string) uint64 { return d.device[path] }
	})
	return d
}

func (d *diskEnv) init(c *client, name string, size int64, key string) int {
	return c.json("POST", "/api/uploads", map[string]any{"path": name, "size": size, "resumeKey": key}).Code
}

func TestDiskGuardRefusesAnUploadThatWouldLeaveTooLittleRoom(t *testing.T) {
	d := newDiskEnv(t, 100, 50)
	l := d.link("tok-d", store.ModeBoth, nil)
	c := d.client()
	c.login("tok-d", "")
	w := c.json("POST", "/api/uploads", map[string]any{"path": "big.bin", "size": 60, "resumeKey": "k1"})
	if w.Code != http.StatusInsufficientStorage {
		t.Fatalf("100 free, 50 to keep, 60 wanted: %d %s", w.Code, w.Body)
	}
	msg := strings.ToLower(w.Body.String())
	if !strings.Contains(msg, "full") {
		t.Fatalf("the message should say the server is nearly full: %q", w.Body)
	}
	for _, leak := range []string{"100", "50", "60", "byte", "gib", "mib", "free"} { // customers learn nothing about the disk
		if strings.Contains(msg, leak) {
			t.Errorf("the message gives away %q: %s", leak, w.Body)
		}
	}
	got, _, _ := d.st.LinkByID(l.ID)
	if got.UsedBytes != 0 {
		t.Fatalf("a refused upload must not use quota: %d", got.UsedBytes)
	}
	entries, _ := os.ReadDir(filepath.Join(d.dir, "in", ".dropbridge-partial"))
	if len(entries) != 0 {
		t.Fatalf("a refused upload left %d staging files", len(entries))
	}
	if code := d.init(c, "small.bin", 50, "k2"); code != 201 {
		t.Fatalf("50 leaves exactly the 50 to keep, which is allowed: %d", code)
	}
}

func TestDiskGuardCountsUploadsThatAreStillComing(t *testing.T) {
	// staging files are sparse: the disk does not shrink until chunks arrive, so reservations must be counted
	d := newDiskEnv(t, 100, 1)
	d.link("tok-d", store.ModeBoth, nil)
	c := d.client()
	c.login("tok-d", "")
	if code := d.init(c, "a.bin", 60, "ka"); code != 201 {
		t.Fatalf("first: %d", code)
	}
	if code := d.init(c, "b.bin", 60, "kb"); code != http.StatusInsufficientStorage {
		t.Fatalf("each fits alone, both do not: %d", code)
	}
	// aborting the first gives the room back
	v := decode[uploadView](t, c.json("POST", "/api/uploads", map[string]any{"path": "a.bin", "size": 60, "resumeKey": "ka"}))
	if w := c.do("DELETE", "/api/uploads/"+v.ID, nil, nil); w.Code != 204 {
		t.Fatalf("abort: %d", w.Code)
	}
	if code := d.init(c, "b.bin", 60, "kb"); code != 201 {
		t.Fatalf("after the abort: %d", code)
	}
}

func TestDiskGuardCountsOnlyWhatIsStillMissing(t *testing.T) {
	d := newDiskEnv(t, 300, 1)
	d.link("tok-d", store.ModeBoth, nil)
	c := d.client()
	c.login("tok-d", "")
	w := c.json("POST", "/api/uploads", map[string]any{"path": "a.bin", "size": 200, "resumeKey": "ka"})
	if w.Code != 201 {
		t.Fatalf("%d", w.Code)
	}
	v := decode[uploadView](t, w)
	body := strings.Repeat("x", int(v.ChunkSize))
	if w := c.do("PUT", "/api/uploads/"+v.ID+"/0", strings.NewReader(body), nil); w.Code != 204 {
		t.Fatalf("chunk: %d", w.Code)
	}
	// 200 minus the 64 bytes already received is still coming: 300-136 leaves room for 150, 300-200 would not
	if code := d.init(c, "b.bin", 150, "kb"); code != 201 {
		t.Fatalf("the bytes already received no longer count as coming: %d (chunk %d)", code, v.ChunkSize)
	}
}

func TestDiskGuardLeavesAResumedUploadAlone(t *testing.T) {
	d := newDiskEnv(t, 100, 1)
	d.link("tok-d", store.ModeBoth, nil)
	c := d.client()
	c.login("tok-d", "")
	if code := d.init(c, "a.bin", 80, "ka"); code != 201 {
		t.Fatal(code)
	}
	d.free = 5 // the disk is almost full now
	if code := d.init(c, "a.bin", 80, "ka"); code != 200 {
		t.Fatalf("re-opening the same upload is not a new one: %d", code)
	}
}

func TestDiskGuardCanBeSwitchedOffAndFailsOpen(t *testing.T) {
	d := newDiskEnv(t, 10, 0) // minimum 0 means off
	d.link("tok-d", store.ModeBoth, nil)
	c := d.client()
	c.login("tok-d", "")
	if code := d.init(c, "a.bin", 500, "ka"); code != 201 {
		t.Fatalf("off: %d", code)
	}
	d2 := newDiskEnv(t, 0, 1000)
	d2.known = false // the disk cannot be read (a stuck mount): do not block everyone because of that
	d2.link("tok-d", store.ModeBoth, nil)
	c2 := d2.client()
	c2.login("tok-d", "")
	if code := d2.init(c2, "a.bin", 500, "ka"); code != 201 {
		t.Fatalf("unknown space must not refuse: %d", code)
	}
}

func TestDiskGuardKeepsSeparateDisksSeparate(t *testing.T) {
	d := newDiskEnv(t, 100, 1)
	other := filepath.Join(filepath.Dir(d.dir), "other-disk")
	os.MkdirAll(filepath.Join(other, "in"), 0o755)
	r2, err := d.st.AddRoot("second", other, false)
	if err != nil {
		t.Fatal(err)
	}
	in1, in2 := filepath.Join(d.dir, "in"), filepath.Join(other, "in")
	d.device[in1], d.device[in2] = 1, 2
	d.link("tok-a", store.ModeBoth, nil)
	if _, err := d.st.CreateLink(store.NewLink{Token: "tok-b", RootID: r2.ID, Subpath: "in", Mode: store.ModeBoth}); err != nil {
		t.Fatal(err)
	}
	ca, cb := d.client(), d.client()
	ca.login("tok-a", "")
	cb.login("tok-b", "")
	if code := d.init(ca, "a.bin", 90, "ka"); code != 201 {
		t.Fatal(code)
	}
	if code := d.init(cb, "b.bin", 90, "kb"); code != 201 {
		t.Fatalf("a reservation on one disk must not count against another: %d", code)
	}
	// the same disk under two names does share
	d.device[in2] = 1
	if code := d.init(cb, "c.bin", 30, "kc"); code != http.StatusInsufficientStorage {
		t.Fatalf("one disk, two shares: %d", code)
	}
}

func TestDownloadsIgnoreTheDiskGuard(t *testing.T) {
	d := newDiskEnv(t, 0, 1<<40)
	d.link("tok-d", store.ModeBoth, nil)
	c := d.client()
	c.login("tok-d", "")
	if w := c.do("GET", "/api/download?path=a.txt", nil, nil); w.Code != 200 {
		t.Fatalf("a full disk must not stop downloads: %d", w.Code)
	}
}

func TestOutOfSpaceDuringAChunkIsAnInsufficientStorageAnswer(t *testing.T) {
	for _, err := range []error{syscall.ENOSPC, &os.PathError{Op: "write", Path: "x", Err: syscall.ENOSPC}, errors.Join(errors.New("x"), syscall.ENOSPC), syscall.EDQUOT} {
		if !isNoSpace(err) {
			t.Errorf("%v should count as out of space", err)
		}
	}
	for _, err := range []error{nil, errors.New("other"), syscall.EPERM, &os.PathError{Op: "write", Err: syscall.EIO}} {
		if isNoSpace(err) {
			t.Errorf("%v is not out of space", err)
		}
	}
}
