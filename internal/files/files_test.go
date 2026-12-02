package files

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func TestCleanRel(t *testing.T) {
	ok := map[string]string{"": "", ".": "", "a": "a", "a/b/c.txt": "a/b/c.txt", "a//b": "a/b", "a/b/": "a/b", "Relatório final.pdf": "Relatório final.pdf", "a b/(1).txt": "a b/(1).txt"}
	for in, want := range ok {
		if got, err := CleanRel(in); err != nil || got != want {
			t.Errorf("CleanRel(%q)=%q,%v want %q", in, got, err, want)
		}
	}
	bad := []string{"..", "../x", "a/../b", "a/..", "/etc/passwd", ".hidden", "a/.hidden", ".dropbridge-partial/x", "a\\b", "a\x00b", "a\nb", "a\tb", "a\x7fb",
		strings.Repeat("x", 256), strings.Repeat("a/", 600), "\xff\xfe", "a/./b/../c"}
	for _, in := range bad {
		if got, err := CleanRel(in); !errors.Is(err, ErrBadName) {
			t.Errorf("CleanRel(%q)=%q,%v want ErrBadName", in, got, err)
		}
	}
}

type fixture struct {
	dir     string // share root
	outside string
	sp      *Space
}

func setup(t *testing.T, sub string) *fixture {
	t.Helper()
	base := t.TempDir()
	f := &fixture{dir: filepath.Join(base, "share"), outside: filepath.Join(base, "outside")}
	for _, d := range []string{filepath.Join(f.dir, "in", "deep"), filepath.Join(f.dir, "other"), f.outside} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(p, c string) {
		if err := os.WriteFile(p, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(f.dir, "in", "a.txt"), "hello")
	write(filepath.Join(f.dir, "in", ".secret"), "x")
	write(filepath.Join(f.dir, "in", "deep", "b.txt"), "deep")
	write(filepath.Join(f.dir, "other", "o.txt"), "other")
	write(filepath.Join(f.outside, "out.txt"), "outside")
	os.Symlink(f.outside, filepath.Join(f.dir, "in", "escape-dir"))
	os.Symlink(filepath.Join(f.outside, "out.txt"), filepath.Join(f.dir, "in", "escape-file"))
	os.Symlink("../other", filepath.Join(f.dir, "in", "sibling"))                            // inside the root, outside the link's prefix
	os.Symlink("a.txt", filepath.Join(f.dir, "in", "alias"))                                 // relative, stays inside: allowed
	os.Symlink(filepath.Join(f.dir, "in", "a.txt"), filepath.Join(f.dir, "in", "abs-alias")) // absolute targets are never followed
	sp, err := Open(f.dir, sub)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sp.Close() })
	f.sp = sp
	return f
}

func names(es []Entry) string {
	n := []string{}
	for _, e := range es {
		n = append(n, e.Name)
	}
	sort.Strings(n)
	return strings.Join(n, ",")
}

func TestListHidesDotfilesAndEscapes(t *testing.T) {
	f := setup(t, "in")
	es, err := f.sp.List("")
	if err != nil {
		t.Fatal(err)
	}
	if got := names(es); got != "a.txt,alias,deep" { // no .secret, no escape-*, no sibling
		t.Fatalf("got %q", got)
	}
	es, _ = f.sp.List("deep")
	if names(es) != "b.txt" {
		t.Fatalf("deep: %q", names(es))
	}
	for _, rel := range []string{"escape-dir", "sibling", "..", "nope", ".secret"} {
		if _, err := f.sp.List(rel); err == nil {
			t.Errorf("List(%q) must fail", rel)
		}
	}
}

func TestOpenFileConfinement(t *testing.T) {
	f := setup(t, "in")
	read := func(rel string) (string, error) {
		fh, _, err := f.sp.OpenFile(rel)
		if err != nil {
			return "", err
		}
		defer fh.Close()
		b, _ := io.ReadAll(fh)
		return string(b), nil
	}
	if s, err := read("a.txt"); err != nil || s != "hello" {
		t.Fatalf("a.txt: %q %v", s, err)
	}
	if s, err := read("alias"); err != nil || s != "hello" { // symlink inside the prefix is fine
		t.Fatalf("alias: %q %v", s, err)
	}
	if s, err := read("deep/b.txt"); err != nil || s != "deep" {
		t.Fatalf("deep: %q %v", s, err)
	}
	for _, rel := range []string{"escape-file", "abs-alias", "escape-dir/out.txt", "sibling/o.txt", "../other/o.txt", ".secret", "deep", "", "nope", "/etc/passwd"} {
		if s, err := read(rel); err == nil {
			t.Errorf("OpenFile(%q) must fail, read %q", rel, s)
		}
	}
}

func TestStageChunksAssembleOutOfOrder(t *testing.T) {
	f := setup(t, "in")
	const id = "0123456789abcdef"
	data := bytes.Repeat([]byte("0123456789"), 10) // 100 bytes, chunk 30
	if err := f.sp.Stage(id, int64(len(data))); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for _, c := range []int{3, 1, 0, 2} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			off := int64(c * 30)
			end := min(int64(len(data)), off+30)
			if err := f.sp.WriteChunk(id, off, bytes.NewReader(data[off:end]), end-off); err != nil {
				t.Errorf("chunk %d: %v", c, err)
			}
		}()
	}
	wg.Wait()
	final, err := f.sp.Finalize(id, "up/x.bin")
	if err != nil || final != "up/x.bin" {
		t.Fatalf("finalize: %q %v", final, err)
	}
	got, _ := os.ReadFile(filepath.Join(f.dir, "in", "up", "x.bin"))
	if !bytes.Equal(got, data) {
		t.Fatal("assembled content differs")
	}
	if _, err := os.Stat(filepath.Join(f.dir, "in", StagingDir, id)); !os.IsNotExist(err) {
		t.Fatalf("staging file must be gone: %v", err)
	}
}

func TestWriteChunkValidatesLength(t *testing.T) {
	f := setup(t, "in")
	const id = "aaaaaaaaaaaaaaaa"
	f.sp.Stage(id, 100)
	if err := f.sp.WriteChunk(id, 0, strings.NewReader("short"), 30); !errors.Is(err, ErrChunkSize) {
		t.Fatalf("short: %v", err)
	}
	if err := f.sp.WriteChunk(id, 0, strings.NewReader(strings.Repeat("x", 31)), 30); !errors.Is(err, ErrChunkSize) {
		t.Fatalf("long: %v", err)
	}
	if err := f.sp.WriteChunk(id, 0, strings.NewReader(strings.Repeat("x", 30)), 30); err != nil {
		t.Fatalf("exact: %v", err)
	}
	if err := f.sp.WriteChunk("bad id/../x", 0, strings.NewReader(""), 0); !errors.Is(err, ErrBadName) {
		t.Fatalf("bad id: %v", err)
	}
	if err := f.sp.WriteChunk("bbbbbbbbbbbbbbbb", 0, strings.NewReader("x"), 1); err == nil {
		t.Fatal("unknown staging file must fail")
	}
}

func TestFinalizeNeverOverwrites(t *testing.T) {
	f := setup(t, "in")
	for i, id := range []string{"1111111111111111", "2222222222222222", "3333333333333333"} {
		f.sp.Stage(id, 1)
		f.sp.WriteChunk(id, 0, strings.NewReader(string(rune('A'+i))), 1)
	}
	got := []string{}
	for _, id := range []string{"1111111111111111", "2222222222222222", "3333333333333333"} {
		fin, err := f.sp.Finalize(id, "a.txt") // a.txt already exists
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, fin)
	}
	if strings.Join(got, "|") != "a (1).txt|a (2).txt|a (3).txt" {
		t.Fatalf("got %v", got)
	}
	if b, _ := os.ReadFile(filepath.Join(f.dir, "in", "a.txt")); string(b) != "hello" {
		t.Fatal("original was overwritten")
	}
	if b, _ := os.ReadFile(filepath.Join(f.dir, "in", "a (2).txt")); string(b) != "B" {
		t.Fatalf("content mismatch: %q", b)
	}
}

func TestFinalizeRejectsBadDestination(t *testing.T) {
	f := setup(t, "in")
	const id = "4444444444444444"
	f.sp.Stage(id, 1)
	f.sp.WriteChunk(id, 0, strings.NewReader("x"), 1)
	for _, rel := range []string{"../escape.txt", ".hidden", "escape-dir/pwn.txt", "sibling/pwn.txt", "/abs", ""} {
		if _, err := f.sp.Finalize(id, rel); err == nil {
			t.Errorf("Finalize to %q must fail", rel)
		}
	}
	if _, err := os.Stat(filepath.Join(f.outside, "pwn.txt")); err == nil {
		t.Fatal("file escaped via symlinked directory")
	}
	if _, err := os.Stat(filepath.Join(f.dir, "other", "pwn.txt")); err == nil {
		t.Fatal("file escaped the link's subpath via sibling symlink")
	}
}

func TestDiscardAndSweep(t *testing.T) {
	f := setup(t, "in")
	for _, id := range []string{"aaaa000000000001", "aaaa000000000002", "aaaa000000000003"} {
		f.sp.Stage(id, 1)
	}
	old := time.Now().Add(-48 * time.Hour)
	for _, id := range []string{"aaaa000000000001", "aaaa000000000002"} {
		os.Chtimes(filepath.Join(f.dir, "in", StagingDir, id), old, old)
	}
	keep := func(id string) bool { return id == "aaaa000000000002" }
	n, err := f.sp.Sweep(keep, time.Now().Add(-24*time.Hour))
	if err != nil || n != 1 {
		t.Fatalf("sweep removed %d: %v", n, err)
	}
	left, _ := os.ReadDir(filepath.Join(f.dir, "in", StagingDir))
	if len(left) != 2 { // kept-old + fresh
		t.Fatalf("left %d", len(left))
	}
	if err := f.sp.Discard("aaaa000000000003"); err != nil {
		t.Fatal(err)
	}
	if err := f.sp.Discard("aaaa000000000003"); err != nil { // idempotent
		t.Fatalf("second discard: %v", err)
	}
}

func TestOpenRejectsBadSubpath(t *testing.T) {
	f := setup(t, "")
	for _, sub := range []string{"..", "../outside", "nope", "in/a.txt", ".hidden"} {
		if sp, err := Open(f.dir, sub); err == nil {
			sp.Close()
			t.Errorf("Open(%q) must fail", sub)
		}
	}
	if _, err := os.Stat(filepath.Join(f.dir, StagingDir)); err == nil {
		t.Fatal("opening must not create the staging dir")
	}
}

// http.MaxBytesReader reports an oversized body as (0, error), not as extra bytes.
type overflowReader struct {
	data []byte
	done bool
}

func (o *overflowReader) Read(p []byte) (int, error) {
	if !o.done {
		o.done = true
		n := copy(p, o.data)
		return n, nil
	}
	return 0, errors.New("http: request body too large")
}

func TestWriteChunkRejectsOverflowSignalledByError(t *testing.T) {
	f := setup(t, "in")
	const id = "cccccccccccccccc"
	f.sp.Stage(id, 30)
	err := f.sp.WriteChunk(id, 0, &overflowReader{data: bytes.Repeat([]byte("x"), 30)}, 30)
	if !errors.Is(err, ErrChunkSize) {
		t.Fatalf("overflow reported via read error must be ErrChunkSize, got %v", err)
	}
}

// A descriptor opened before Finalize keeps reading the uploaded bytes even though the staging name is gone,
// so a background hash cannot be confused by later renames or by a new file taking the name.
func TestOpenStagedSurvivesFinalize(t *testing.T) {
	f := setup(t, "in")
	const id = "fedcba9876543210"
	data := []byte("some uploaded bytes")
	f.sp.Stage(id, int64(len(data)))
	f.sp.WriteChunk(id, 0, bytes.NewReader(data), int64(len(data)))
	h, err := f.sp.OpenStaged(id)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	if _, err := f.sp.Finalize(id, "y.bin"); err != nil {
		t.Fatal(err)
	}
	os.Remove(filepath.Join(f.dir, "in", "y.bin")) // even deleted afterwards, the open descriptor reads the bytes
	got, err := io.ReadAll(h)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("read %q, %v", got, err)
	}
	if _, err := f.sp.OpenStaged("../../etc/passwd"); err == nil {
		t.Fatal("staged ids must be validated")
	}
	if _, err := f.sp.OpenStaged("0000000000000000"); err == nil {
		t.Fatal("a missing staging file must be an error")
	}
}

// Finished uploads must be readable like any normal file (0644 subject to the umask), not the private
// mode used for the hidden partial file. The staging directory itself stays private.
func TestFinalizedFileModeFollowsUmask(t *testing.T) {
	f := setup(t, "in")
	const id = "0f0f0f0f0f0f0f0f"
	f.sp.Stage(id, 3)
	f.sp.WriteChunk(id, 0, strings.NewReader("abc"), 3)
	if _, err := f.sp.Finalize(id, "mode.bin"); err != nil {
		t.Fatal(err)
	}
	um := syscall.Umask(0)
	syscall.Umask(um)
	st, err := os.Stat(filepath.Join(f.dir, "in", "mode.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if want := os.FileMode(0o644) &^ os.FileMode(um); st.Mode().Perm() != want {
		t.Fatalf("mode %v want %v (umask %04o)", st.Mode().Perm(), want, um)
	}
	f.sp.Stage("1f1f1f1f1f1f1f1f", 1)
	d, err := os.Stat(filepath.Join(f.dir, "in", StagingDir))
	if err != nil || d.Mode().Perm()&0o077 != 0 {
		t.Fatalf("staging dir must stay private: %v %v", d.Mode(), err)
	}
}

func TestListHidesTheFilesystemsLostAndFoundAtTheTopOnly(t *testing.T) {
	// a freshly formatted volume (a Kubernetes PVC, a new disk) has a lost+found at its root; it is never
	// anyone's data and a customer should not see it. A folder with that name deeper down is the owner's own.
	f := setup(t, "in")
	for _, d := range []string{"lost+found", "deep/lost+found"} {
		if err := os.MkdirAll(filepath.Join(f.dir, "in", d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	es, err := f.sp.List("")
	if err != nil {
		t.Fatal(err)
	}
	if got := names(es); strings.Contains(got, "lost+found") {
		t.Fatalf("top level shows lost+found: %q", got)
	}
	es, _ = f.sp.List("deep")
	if got := names(es); !strings.Contains(got, "lost+found") {
		t.Fatalf("a nested folder with that name must stay visible: %q", got)
	}
}
