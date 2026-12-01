package store

import (
	"errors"
	"testing"
)

func TestHashLifecycle(t *testing.T) {
	s := open(t)
	r, _ := s.AddRoot("r", "/data/r", false)
	l1, _ := s.CreateLink(NewLink{Token: "t1", RootID: r.ID, Mode: ModeBoth})
	l2, _ := s.CreateLink(NewLink{Token: "t2", RootID: r.ID, Mode: ModeBoth})
	if _, err := s.HashFor(l1.ID, "a.bin"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown file: %v", err)
	}
	if err := s.AddPendingHash(l1.ID, "a.bin", 42); err != nil {
		t.Fatal(err)
	}
	h, err := s.HashFor(l1.ID, "a.bin")
	if err != nil || h.SHA256 != "" || h.Size != 42 {
		t.Fatalf("pending: %+v %v", h, err)
	}
	if p, _ := s.PendingHashes(); len(p) != 1 || p[0].RelPath != "a.bin" || p[0].LinkID != l1.ID {
		t.Fatalf("pending list: %+v", p)
	}
	sum := "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	if err := s.SetHash(l1.ID, "a.bin", sum); err != nil {
		t.Fatal(err)
	}
	if h, _ := s.HashFor(l1.ID, "a.bin"); h.SHA256 != sum {
		t.Fatalf("stored: %+v", h)
	}
	if p, _ := s.PendingHashes(); len(p) != 0 {
		t.Fatalf("done hashes must not be pending: %+v", p)
	}
	// hashes are per link: another link cannot read them
	if _, err := s.HashFor(l2.ID, "a.bin"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("hash leaked across links: %v", err)
	}
	// the same name stored again (after the old file was removed) starts over as pending
	s.AddPendingHash(l1.ID, "a.bin", 7)
	if h, _ := s.HashFor(l1.ID, "a.bin"); h.SHA256 != "" || h.Size != 7 {
		t.Fatalf("re-add must reset: %+v", h)
	}
	if err := s.DeleteHash(l1.ID, "a.bin"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.HashFor(l1.ID, "a.bin"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete: %v", err)
	}
}
