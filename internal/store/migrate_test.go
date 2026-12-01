package store

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func userVersion(t *testing.T, path string) int {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var v int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestFreshDBIsLatestSchema(t *testing.T) {
	p := filepath.Join(t.TempDir(), "db.sqlite")
	s, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	if v := userVersion(t, p); v != len(migrations) {
		t.Fatalf("user_version=%d want %d", v, len(migrations))
	}
}

// A database written by the step-1 release (settings+roots, user_version 0)
// must upgrade in place and keep its data.
func TestUpgradeFromStep1Database(t *testing.T) {
	p := filepath.Join(t.TempDir(), "db.sqlite")
	db, err := sql.Open("sqlite", "file:"+p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(migrations[0] + `
		INSERT INTO settings VALUES('admin_token_hash','abc');
		INSERT INTO roots(name,path,read_only,created_at) VALUES('docs','/data/docs',1,1700000000);`); err != nil {
		t.Fatal(err)
	}
	db.Close()

	s, err := Open(p)
	if err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	defer s.Close()
	if v, ok, _ := s.Setting("admin_token_hash"); !ok || v != "abc" {
		t.Fatalf("setting lost: %q %v", v, ok)
	}
	roots, _ := s.ListRoots()
	if len(roots) != 1 || roots[0].Name != "docs" || !roots[0].ReadOnly {
		t.Fatalf("roots lost: %+v", roots)
	}
	if _, err := s.db.Exec(`SELECT count(*) FROM links`); err != nil {
		t.Fatalf("links table missing: %v", err)
	}
}

func TestRefusesNewerSchema(t *testing.T) {
	p := filepath.Join(t.TempDir(), "db.sqlite")
	db, _ := sql.Open("sqlite", "file:"+p)
	if _, err := db.Exec(`PRAGMA user_version = 999`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if s, err := Open(p); err == nil {
		s.Close()
		t.Fatal("opening a newer schema must fail")
	}
}

func TestOpenIsIdempotent(t *testing.T) {
	p := filepath.Join(t.TempDir(), "db.sqlite")
	for i := 0; i < 3; i++ {
		s, err := Open(p)
		if err != nil {
			t.Fatalf("open #%d: %v", i, err)
		}
		s.Close()
	}
}
