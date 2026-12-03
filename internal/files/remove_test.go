package files

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestInspectAndRemoveARegularFile(t *testing.T) {
	f := setup(t, "in")
	st, err := f.sp.StatRegular("a.txt")
	if err != nil || st.Size() != 5 {
		t.Fatalf("%v %v", st, err)
	}
	if err := f.sp.RemoveRegular("a.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(f.dir, "in", "a.txt")); !os.IsNotExist(err) {
		t.Fatalf("still there: %v", err)
	}
	if err := f.sp.RemoveRegular("a.txt"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a missing file is its own error, not a failure: %v", err)
	}
	if _, err := f.sp.StatRegular("a.txt"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("%v", err)
	}
}

func TestOnlyARegularFileInsideTheSpaceIsRemoved(t *testing.T) {
	f := setup(t, "in")
	outside := filepath.Join(f.outside, "out.txt")
	os.WriteFile(outside, []byte("precious"), 0o644)
	os.Symlink(outside, filepath.Join(f.dir, "in", "link-out.txt")) // swapped in for an upload
	os.Symlink("a.txt", filepath.Join(f.dir, "in", "link-in.txt"))

	for name, rel := range map[string]string{
		"symlink to outside":      "link-out.txt",
		"symlink inside":          "link-in.txt",
		"a folder":                "deep",
		"traversal":               "../other/o.txt",
		"leading slash":           "/etc/passwd",
		"hidden name":             ".secret",
		"the space itself":        "",
		"through a symlinked dir": "escape/out.txt",
	} {
		if err := f.sp.RemoveRegular(rel); err == nil {
			t.Errorf("%s (%q) must be refused", name, rel)
		}
		if _, err := f.sp.StatRegular(rel); err == nil {
			t.Errorf("%s (%q): StatRegular must refuse too", name, rel)
		}
	}
	if b, err := os.ReadFile(outside); err != nil || string(b) != "precious" {
		t.Fatalf("the file outside the share was touched: %q %v", b, err)
	}
	if _, err := os.Lstat(filepath.Join(f.dir, "in", "a.txt")); err != nil {
		t.Fatalf("a.txt, which a symlink pointed at, must be untouched: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(f.dir, "in", "deep")); err != nil {
		t.Fatalf("the folder must still be there: %v", err)
	}
}
