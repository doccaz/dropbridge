package server

import (
	"path/filepath"
	"testing"

	"github.com/doccaz/dropbridge/internal/store"
)

func TestEnsureAdminToken(t *testing.T) {
	p := filepath.Join(t.TempDir(), "db.sqlite")
	st, err := store.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	h1, tok1, err := EnsureAdminToken(st, false)
	if err != nil || tok1 == "" || len(tok1) < 30 || h1 != HashToken(tok1) {
		t.Fatalf("first: hash=%q tok=%q err=%v", h1, tok1, err)
	}
	h2, tok2, _ := EnsureAdminToken(st, false)
	if tok2 != "" || h2 != h1 {
		t.Fatalf("second call must reuse hash and not reveal a token: %q %q", h2, tok2)
	}
	st.Close()
	st, _ = store.Open(p) // survives restart
	defer st.Close()
	if h3, tok3, _ := EnsureAdminToken(st, false); tok3 != "" || h3 != h1 {
		t.Fatalf("after reopen: %q %q", h3, tok3)
	}
	h4, tok4, _ := EnsureAdminToken(st, true)
	if tok4 == "" || h4 == h1 || h4 != HashToken(tok4) {
		t.Fatalf("reset must rotate: %q %q", h4, tok4)
	}
	if h5, _, _ := EnsureAdminToken(st, false); h5 != h4 {
		t.Fatal("rotated hash must persist")
	}
}

func TestEnsureSessionKey(t *testing.T) {
	p := filepath.Join(t.TempDir(), "db.sqlite")
	st, _ := store.Open(p)
	k1, err := EnsureSessionKey(st)
	if err != nil || len(k1) != 32 {
		t.Fatalf("%x %v", k1, err)
	}
	st.Close()
	st, _ = store.Open(p)
	defer st.Close()
	k2, _ := EnsureSessionKey(st)
	if string(k1) != string(k2) {
		t.Fatal("key must persist across restarts so sessions survive")
	}
	st.SetSetting("session_key", "not-hex")
	if k3, _ := EnsureSessionKey(st); len(k3) != 32 || string(k3) == string(k1) {
		t.Fatal("a corrupt key must be replaced with a fresh one")
	}
}
