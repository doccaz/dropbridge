package server

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/doccaz/dropbridge/internal/store"
)

const day = 24 * time.Hour

// retEnv is a share with an upload link and a helper that records a file as having arrived through it.
type retEnv struct {
	*penv
	link store.Link
}

func newRetEnv(t *testing.T) *retEnv {
	e := newPenv(t, nil)
	return &retEnv{penv: e, link: e.link("ret", store.ModeBoth, nil)} // the link's folder is <share>/in
}

// arrive writes a file and records it the way a completed upload does (the record's time is now).
func (e *retEnv) arrive(t *testing.T, rel, content string) string {
	t.Helper()
	p := filepath.Join(e.dir, "in", filepath.FromSlash(rel))
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := e.st.AddPendingHash(e.link.ID, rel, int64(len(content))); err != nil {
		t.Fatal(err)
	}
	return p
}

func (e *retEnv) sweep(t *testing.T, after time.Duration, plus time.Duration, dry bool) RetentionResult {
	t.Helper()
	r, err := SweepRetention(context.Background(), e.st, RetentionConfig{UploadsAfter: after, DryRun: dry, Now: time.Now().Add(plus)})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func (e *retEnv) records(t *testing.T) int {
	t.Helper()
	l, _ := e.st.UploadedBefore(time.Now().Add(1000*day), 1000)
	return len(l)
}

func exists(p string) bool { _, err := os.Lstat(p); return err == nil }

func TestAnOldUploadIsDeletedAndARecentOneKept(t *testing.T) {
	e := newRetEnv(t)
	p := e.arrive(t, "report.pdf", "twelve bytes")
	if r := e.sweep(t, 30*day, 10*day, false); r.Deleted != 0 || !exists(p) {
		t.Fatalf("10 days old with 30 allowed: %+v", r)
	}
	r := e.sweep(t, 30*day, 31*day, false)
	if r.Deleted != 1 || r.Bytes != 12 || exists(p) || e.records(t) != 0 {
		t.Fatalf("31 days old: %+v exists=%v records=%d", r, exists(p), e.records(t))
	}
	all, _ := e.st.ListAudit(0, 50)
	var found bool
	for _, a := range all {
		if a.Event == "retention_delete" {
			found = true
			if a.IP != "" || a.Actor != "retention" || a.LinkID != e.link.ID || a.Bytes != 12 || a.Detail != "report.pdf" {
				t.Fatalf("each deletion is its own event, with an actor and no address: %+v", a)
			}
		}
	}
	if !found {
		t.Fatal("no audit event for the deletion")
	}
}

func TestAFileAnAdministratorPlacedIsNeverTouched(t *testing.T) {
	e := newRetEnv(t)
	mine := filepath.Join(e.dir, "in", "admin-file.txt") // no record: nobody uploaded it
	os.WriteFile(mine, []byte("keep"), 0o644)
	e.arrive(t, "uploaded.bin", "x")
	e.sweep(t, 1*day, 400*day, false)
	if !exists(mine) {
		t.Fatal("a file with no upload record was deleted")
	}
	if !exists(filepath.Join(e.dir, "in", "a.txt")) {
		t.Fatal("the share's own content was deleted")
	}
}

func TestAChangedFileIsKeptAndItsRecordDropped(t *testing.T) {
	e := newRetEnv(t)
	bigger := e.arrive(t, "grew.bin", "abc")
	os.WriteFile(bigger, []byte("abcdef"), 0o644) // replaced by the administrator with a different size
	touched := e.arrive(t, "same-size.bin", "abc")
	future := time.Now().Add(5 * day)
	os.Chtimes(touched, future, future) // same size, but written long after the upload completed
	r := e.sweep(t, 1*day, 30*day, false)
	if r.Deleted != 0 || r.Modified != 2 || !exists(bigger) || !exists(touched) || e.records(t) != 0 {
		t.Fatalf("%+v", r)
	}
}

func TestAMissingFileOnlyDropsItsRecord(t *testing.T) {
	e := newRetEnv(t)
	p := e.arrive(t, "gone.bin", "x")
	os.Remove(p)
	r := e.sweep(t, 1*day, 30*day, false)
	if r.Deleted != 0 || r.Missing != 1 || e.records(t) != 0 {
		t.Fatalf("%+v", r)
	}
}

func TestASymlinkSwappedInForAnUploadLeavesTheTargetAlone(t *testing.T) {
	e := newRetEnv(t)
	p := e.arrive(t, "swapped.bin", "abc")
	os.Remove(p)
	target := filepath.Join(e.outside, "out.txt")
	os.Symlink(target, p)
	e.arrive(t, "swapped2.bin", "abc")
	p2 := filepath.Join(e.dir, "in", "swapped2.bin")
	os.Remove(p2)
	os.Symlink("a.txt", p2) // a link inside the share, at the name of an upload
	r := e.sweep(t, 1*day, 30*day, false)
	if r.Deleted != 0 || !exists(target) || !exists(filepath.Join(e.dir, "in", "a.txt")) || e.records(t) != 0 {
		t.Fatalf("%+v target=%v a.txt=%v records=%d", r, exists(target), exists(filepath.Join(e.dir, "in", "a.txt")), e.records(t))
	}
	if !exists(p) {
		t.Fatal("the link itself is not ours to remove either: whatever is there now is not what arrived")
	}
}

func TestAReadOnlyShareIsSkippedAndItsRecordsKept(t *testing.T) {
	e := newPenv(t, nil)
	ro, err := e.st.AddRoot("ro", filepath.Join(filepath.Dir(e.dir), "ro"), true)
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(ro.Path, 0o755)
	l, _ := e.st.CreateLink(store.NewLink{Token: "r", RootID: ro.ID, Mode: store.ModeDownload})
	f := filepath.Join(ro.Path, "x.bin")
	os.WriteFile(f, []byte("x"), 0o644)
	e.st.AddPendingHash(l.ID, "x.bin", 1)
	r, _ := SweepRetention(context.Background(), e.st, RetentionConfig{UploadsAfter: day, Now: time.Now().Add(30 * day)})
	got, _ := e.st.UploadedBefore(time.Now().Add(1000*day), 10)
	if r.Deleted != 0 || r.Skipped != 1 || !exists(f) || len(got) != 1 {
		t.Fatalf("%+v exists=%v records=%d: kept, so it still works if the share is made writable again", r, exists(f), len(got))
	}
}

func TestAShareThatCannotBeOpenedKeepsEverything(t *testing.T) {
	e := newRetEnv(t)
	e.arrive(t, "x.bin", "x")
	os.Rename(filepath.Join(e.dir, "in"), filepath.Join(e.dir, "in-away")) // a network share that is not mounted
	r := e.sweep(t, 1*day, 30*day, false)
	if r.Deleted != 0 || r.Errors+r.Skipped != 1 || e.records(t) != 1 {
		t.Fatalf("an unavailable share must not lose its records: %+v", r)
	}
}

func TestADryRunDeletesNothingAndKeepsEveryRecord(t *testing.T) {
	e := newRetEnv(t)
	a := e.arrive(t, "a.bin", "1234")
	b := e.arrive(t, "sub/b.bin", "12345678")
	r := e.sweep(t, 1*day, 30*day, true)
	if r.Deleted != 0 || r.WouldDelete != 2 || r.Bytes != 12 || !exists(a) || !exists(b) || e.records(t) != 2 {
		t.Fatalf("%+v", r)
	}
	all, _ := e.st.ListAudit(0, 50)
	for _, ev := range all {
		if ev.Event == "retention_delete" {
			t.Fatal("a dry run records nothing as deleted")
		}
	}
	// and the real run afterwards does the same work
	if r := e.sweep(t, 1*day, 30*day, false); r.Deleted != 2 || exists(a) || exists(b) {
		t.Fatalf("%+v", r)
	}
}

func TestEmptiedFoldersAreLeftAlone(t *testing.T) {
	e := newRetEnv(t)
	e.arrive(t, "logs/only.bin", "x")
	e.sweep(t, 1*day, 30*day, false)
	if st, err := os.Stat(filepath.Join(e.dir, "in", "logs")); err != nil || !st.IsDir() {
		t.Fatalf("another link may point at that folder, and the administrator may have made it: %v", err)
	}
}

func TestNothingHappensWhenRetentionIsOff(t *testing.T) {
	e := newRetEnv(t)
	p := e.arrive(t, "x.bin", "x")
	r, err := SweepRetention(context.Background(), e.st, RetentionConfig{UploadsAfter: 0, Now: time.Now().Add(1000 * day)})
	if err != nil || r.Deleted != 0 || !exists(p) {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestACancelledSweepStopsEarly(t *testing.T) {
	e := newRetEnv(t)
	for i := 0; i < 5; i++ {
		e.arrive(t, "f"+string(rune('a'+i))+".bin", "x")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r, _ := SweepRetention(ctx, e.st, RetentionConfig{UploadsAfter: day, Now: time.Now().Add(30 * day)})
	if r.Deleted != 0 {
		t.Fatalf("%+v", r)
	}
}
