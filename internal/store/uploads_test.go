package store

import (
	"errors"
	"testing"
	"time"
)

func setupLink(t *testing.T, s *Store) Link {
	t.Helper()
	r := mkRoot(t, s, "docs", false)
	l, err := s.CreateLink(NewLink{Token: "t", RootID: r.ID, Mode: ModeBoth})
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestUploadLifecycle(t *testing.T) {
	s := open(t)
	l := setupLink(t, s)
	u, err := s.CreateUpload(NewUpload{ID: "u1", LinkID: l.ID, ResumeKey: "k1", RelPath: "a/b.bin", Size: 100, ChunkSize: 30})
	if err != nil || u.NumChunks() != 4 {
		t.Fatalf("create: %+v %v", u, err)
	}
	if _, err := s.CreateUpload(NewUpload{ID: "u2", LinkID: l.ID, ResumeKey: "k1", RelPath: "a/b.bin", Size: 100, ChunkSize: 30}); !errors.Is(err, ErrExists) {
		t.Fatalf("same resume key must be ErrExists: %v", err)
	}
	for _, n := range []int{2, 0, 2} { // marking twice is harmless
		if err := s.MarkChunk(u.ID, n); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.UploadByKey(l.ID, "k1")
	if err != nil || got.ID != "u1" || !got.Has(0) || got.Has(1) || !got.Has(2) || got.Has(3) {
		t.Fatalf("by key: %+v %v", got, err)
	}
	if m := got.Missing(); len(m) != 2 || m[0] != 1 || m[1] != 3 {
		t.Fatalf("missing: %v", m)
	}
	if got.Complete() {
		t.Fatal("not complete yet")
	}
	s.MarkChunk(u.ID, 1)
	s.MarkChunk(u.ID, 3)
	got, _ = s.UploadByID(u.ID, l.ID)
	if !got.Complete() {
		t.Fatalf("should be complete: %v", got.Missing())
	}
	if err := s.MarkChunk(u.ID, 4); !errors.Is(err, ErrNotFound) { // out of range
		t.Fatalf("out of range chunk: %v", err)
	}
	if err := s.MarkChunk("nope", 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown upload: %v", err)
	}
	if err := s.DeleteUpload(u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UploadByID(u.ID, l.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted: %v", err)
	}
}

func TestUploadScopedToLink(t *testing.T) {
	s := open(t)
	l1 := setupLink(t, s)
	r, _ := s.AddRoot("other", "/data/other", false)
	l2, _ := s.CreateLink(NewLink{Token: "t2", RootID: r.ID, Mode: ModeBoth})
	s.CreateUpload(NewUpload{ID: "u1", LinkID: l1.ID, ResumeKey: "k", RelPath: "f", Size: 10, ChunkSize: 10})
	if _, err := s.UploadByID("u1", l2.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("another link must not see the upload: %v", err)
	}
	if _, err := s.UploadByKey(l2.ID, "k"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("another link must not match the key: %v", err)
	}
}

func TestZeroByteUploadIsImmediatelyComplete(t *testing.T) {
	s := open(t)
	l := setupLink(t, s)
	u, _ := s.CreateUpload(NewUpload{ID: "z", LinkID: l.ID, ResumeKey: "z", RelPath: "empty", Size: 0, ChunkSize: 10})
	if u.NumChunks() != 0 || !u.Complete() {
		t.Fatalf("%+v", u)
	}
}

func TestStaleUploads(t *testing.T) {
	s := open(t)
	l := setupLink(t, s)
	s.CreateUpload(NewUpload{ID: "old", LinkID: l.ID, ResumeKey: "o", RelPath: "o", Size: 10, ChunkSize: 10})
	s.CreateUpload(NewUpload{ID: "new", LinkID: l.ID, ResumeKey: "n", RelPath: "n", Size: 10, ChunkSize: 10})
	if _, err := s.db.Exec(`UPDATE uploads SET updated_at=updated_at-7200 WHERE id='old'`); err != nil {
		t.Fatal(err)
	}
	cutoff := time.Now().Add(-time.Hour)
	st, err := s.StaleUploads(cutoff)
	if err != nil || len(st) != 1 || st[0].ID != "old" {
		t.Fatalf("stale: %+v %v", st, err)
	}
	s.MarkChunk("old", 0) // activity refreshes updated_at
	if st, _ = s.StaleUploads(cutoff); len(st) != 0 {
		t.Fatalf("touched upload must not be stale: %+v", st)
	}
}

func TestDeletingLinkCascadesUploads(t *testing.T) {
	s := open(t)
	l := setupLink(t, s)
	s.CreateUpload(NewUpload{ID: "u", LinkID: l.ID, ResumeKey: "k", RelPath: "f", Size: 10, ChunkSize: 10})
	r, _, _ := s.LinkByToken("t")
	if err := s.DeleteRootAndLinks(r.RootID); err != nil {
		t.Fatal(err)
	}
	if all, _ := s.StaleUploads(time.Now().Add(time.Hour)); len(all) != 0 {
		t.Fatalf("uploads must cascade: %+v", all)
	}
}
