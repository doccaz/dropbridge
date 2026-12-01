package store

import (
	"errors"
	"path/filepath"
	"testing"
)

func open(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestRootsCRUD(t *testing.T) {
	s := open(t)
	r, err := s.AddRoot("docs", "/data/docs", true)
	if err != nil || r.ID == 0 || !r.ReadOnly {
		t.Fatalf("AddRoot: %+v %v", r, err)
	}
	if _, err := s.AddRoot("docs", "/data/other", false); !errors.Is(err, ErrExists) {
		t.Fatalf("duplicate name must be ErrExists, got %v", err)
	}
	if _, err := s.AddRoot("a", "/data/docs", false); !errors.Is(err, ErrExists) {
		t.Fatalf("duplicate path must be ErrExists, got %v", err)
	}
	if _, err := s.AddRoot("up", "/data/up", false); err != nil {
		t.Fatal(err)
	}
	roots, err := s.ListRoots()
	if err != nil || len(roots) != 2 || roots[0].Name != "docs" || roots[1].Name != "up" {
		t.Fatalf("ListRoots: %+v %v", roots, err)
	}
	if err := s.DeleteRoot(r.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteRoot(r.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete must be ErrNotFound, got %v", err)
	}
	if roots, _ := s.ListRoots(); len(roots) != 1 {
		t.Fatalf("want 1 root left, got %d", len(roots))
	}
}

func TestSettingsPersistAcrossReopen(t *testing.T) {
	p := filepath.Join(t.TempDir(), "db.sqlite")
	s, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.Setting("admin_token_hash"); ok {
		t.Fatal("setting must start unset")
	}
	if err := s.SetSetting("admin_token_hash", "abc"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSetting("admin_token_hash", "def"); err != nil { // upsert
		t.Fatal(err)
	}
	s.Close()
	s, err = Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if v, ok, _ := s.Setting("admin_token_hash"); !ok || v != "def" {
		t.Fatalf("got %q ok=%v", v, ok)
	}
}
