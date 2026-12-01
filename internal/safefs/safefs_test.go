package safefs

import (
	"os"
	"path/filepath"
	"testing"
)

func setup(t *testing.T) (parent, outside string) {
	t.Helper()
	base := t.TempDir()
	parent = filepath.Join(base, "parent")
	outside = filepath.Join(base, "outside")
	for _, d := range []string{filepath.Join(parent, "a", "b"), outside} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(outside, "secret"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	return
}

func TestResolveInside(t *testing.T) {
	parent, _ := setup(t)
	got, err := Resolve(parent, "a/b")
	if err != nil {
		t.Fatal(err)
	}
	want, _ := filepath.EvalSymlinks(filepath.Join(parent, "a", "b"))
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	if _, err := Resolve(parent, ""); err != nil {
		t.Fatalf("parent itself must resolve: %v", err)
	}
}

func TestResolveRejectsEscapes(t *testing.T) {
	parent, outside := setup(t)
	if err := os.Symlink(outside, filepath.Join(parent, "link")); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"..", "../outside", "a/../../outside", "/etc", "link", "link/secret", "a/b/../../../outside"} {
		if got, err := Resolve(parent, rel); err == nil {
			t.Errorf("Resolve(%q) = %q, want error", rel, got)
		}
	}
}

func TestResolveMissing(t *testing.T) {
	parent, _ := setup(t)
	if _, err := Resolve(parent, "nope"); err == nil {
		t.Fatal("missing path must error")
	}
}

func TestSiblingPrefixNotInside(t *testing.T) {
	// /x/parent vs /x/parent-evil must not count as inside.
	parent, _ := setup(t)
	evil := parent + "-evil"
	if err := os.MkdirAll(evil, 0o755); err != nil {
		t.Fatal(err)
	}
	if !Inside(parent, parent) || Inside(parent, evil) {
		t.Fatalf("prefix confusion: Inside(parent,parent)=%v Inside(parent,evil)=%v", Inside(parent, parent), Inside(parent, evil))
	}
}
