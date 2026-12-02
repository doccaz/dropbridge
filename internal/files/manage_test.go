package files

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// mfix is a share root with a few files, plus a directory outside it that nothing may touch.
type mfix struct {
	dir, outside string
	m            *Manager
}

func msetup(t *testing.T) *mfix {
	t.Helper()
	base := t.TempDir()
	f := &mfix{dir: filepath.Join(base, "share"), outside: filepath.Join(base, "outside")}
	for _, d := range []string{filepath.Join(f.dir, "docs", "sub"), filepath.Join(f.dir, "empty"), filepath.Join(f.dir, "other"), f.outside} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	w := func(p, c string) {
		if err := os.WriteFile(p, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	w(filepath.Join(f.dir, "a.txt"), "AAA")
	w(filepath.Join(f.dir, "b.txt"), "BBB")
	w(filepath.Join(f.dir, "docs", "d.txt"), "ddd")
	w(filepath.Join(f.dir, "docs", "sub", "s.txt"), "sss")
	w(filepath.Join(f.dir, "other", "o.txt"), "ooo")
	w(filepath.Join(f.outside, "secret.txt"), "TOP SECRET")
	os.Symlink(f.outside, filepath.Join(f.dir, "escape"))
	m, err := OpenManager(f.dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close() })
	f.m = m
	return f
}

func (f *mfix) read(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(f.dir, rel))
	if err != nil {
		t.Fatalf("%s: %v", rel, err)
	}
	return string(b)
}
func (f *mfix) exists(rel string) bool {
	_, err := os.Lstat(filepath.Join(f.dir, rel))
	return err == nil
}
func (f *mfix) outsideIntact(t *testing.T) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(f.outside, "secret.txt"))
	if err != nil || string(b) != "TOP SECRET" {
		t.Fatalf("a file OUTSIDE the share was damaged: %q %v", b, err)
	}
}

func TestManagerListShowsWhatCanBeManaged(t *testing.T) {
	f := msetup(t)
	os.Mkdir(filepath.Join(f.dir, ".dropbridge-trash"), 0o700)
	os.Mkdir(filepath.Join(f.dir, ".dropbridge-partial"), 0o700)
	os.WriteFile(filepath.Join(f.dir, ".hidden"), []byte("x"), 0o644)
	os.Symlink("a.txt", filepath.Join(f.dir, "alias"))
	es, err := f.m.List("")
	if err != nil {
		t.Fatal(err)
	}
	got := names(es)
	if got != "a.txt,alias,b.txt,docs,empty,other" { // no dot names, no symlink that leaves the share
		t.Fatalf("got %q", got)
	}
	for _, e := range es {
		if e.Name == "docs" && !e.Dir {
			t.Error("docs should be a directory")
		}
		if e.Name == "a.txt" && e.Size != 3 {
			t.Errorf("size %d", e.Size)
		}
	}
	if _, err := f.m.List(".dropbridge-trash"); err == nil {
		t.Error("the trash must not be addressable")
	}
	if _, err := f.m.List("escape"); err == nil {
		t.Error("a symlink out of the share must not be listable")
	}
}

func TestMkdir(t *testing.T) {
	f := msetup(t)
	rel, err := f.m.Mkdir("docs", "new")
	if err != nil || rel != "docs/new" || !f.exists("docs/new") {
		t.Fatalf("%q %v", rel, err)
	}
	if rel, err = f.m.Mkdir("", "top"); err != nil || rel != "top" {
		t.Fatalf("%q %v", rel, err)
	}
	for name, run := range map[string]func() error{
		"exists":                    func() error { _, e := f.m.Mkdir("", "docs"); return e },
		"exists as file":            func() error { _, e := f.m.Mkdir("", "a.txt"); return e },
		"dot name":                  func() error { _, e := f.m.Mkdir("", ".git"); return e },
		"trash name":                func() error { _, e := f.m.Mkdir("", ".dropbridge-trash"); return e },
		"slash":                     func() error { _, e := f.m.Mkdir("", "docs/inside"); return e }, // docs exists: a slash must not be a way to nest
		"dotdot":                    func() error { _, e := f.m.Mkdir("", ".."); return e },
		"empty":                     func() error { _, e := f.m.Mkdir("", ""); return e },
		"too long":                  func() error { _, e := f.m.Mkdir("", strings.Repeat("x", 256)); return e },
		"control char":              func() error { _, e := f.m.Mkdir("", "a\x01b"); return e },
		"backslash":                 func() error { _, e := f.m.Mkdir("", `a\b`); return e },
		"parent missing":            func() error { _, e := f.m.Mkdir("nope", "x"); return e },
		"parent a file":             func() error { _, e := f.m.Mkdir("a.txt", "x"); return e },
		"parent escapes":            func() error { _, e := f.m.Mkdir("../outside", "x"); return e },
		"through the escaping link": func() error { _, e := f.m.Mkdir("escape", "x"); return e },
	} {
		if err := run(); err == nil {
			t.Errorf("%s: must be refused", name)
		}
	}
	if f.exists("../outside/x") {
		t.Fatal("something was created outside the share")
	}
	if _, err := f.m.Mkdir("", "docs"); !errors.Is(err, ErrExists) {
		t.Errorf("an existing name must say so, got %v", err)
	}
}

func TestRenameNeverOverwrites(t *testing.T) {
	f := msetup(t)
	if rel, err := f.m.Rename("a.txt", "renamed.txt"); err != nil || rel != "renamed.txt" || f.read(t, "renamed.txt") != "AAA" || f.exists("a.txt") {
		t.Fatalf("%q %v", rel, err)
	}
	if rel, err := f.m.Rename("docs/sub", "deeper"); err != nil || rel != "docs/deeper" || f.read(t, "docs/deeper/s.txt") != "sss" {
		t.Fatalf("%q %v", rel, err)
	}
	// rename(2) would silently replace the target; the manager must not
	if _, err := f.m.Rename("renamed.txt", "b.txt"); !errors.Is(err, ErrExists) {
		t.Fatalf("onto an existing file: %v", err)
	}
	if f.read(t, "b.txt") != "BBB" || f.read(t, "renamed.txt") != "AAA" {
		t.Fatal("a refused rename changed file contents")
	}
	if _, err := f.m.Rename("b.txt", "empty"); !errors.Is(err, ErrExists) { // an empty directory is replaceable by rename(2) too
		t.Fatalf("onto an empty directory: %v", err)
	}
	if !f.exists("empty") || f.read(t, "b.txt") != "BBB" {
		t.Fatal("a refused rename changed the tree")
	}
	if _, err := f.m.Rename("b.txt", "b.txt"); err == nil {
		t.Error("renaming to the same name must be refused or a no-op error, not silently accepted")
	}
	for name, run := range map[string]func() error{
		"to a path":                 func() error { _, e := f.m.Rename("b.txt", "docs/moved"); return e }, // a rename never moves
		"to a dot name":             func() error { _, e := f.m.Rename("b.txt", ".b"); return e },
		"to nothing":                func() error { _, e := f.m.Rename("b.txt", ""); return e },
		"the root":                  func() error { _, e := f.m.Rename("", "x"); return e },
		"missing":                   func() error { _, e := f.m.Rename("nope.txt", "x"); return e },
		"the trash":                 func() error { _, e := f.m.Rename(".dropbridge-trash", "x"); return e },
		"staging":                   func() error { _, e := f.m.Rename(".dropbridge-partial/abc", "x"); return e },
		"out of the share":          func() error { _, e := f.m.Rename("../outside/secret.txt", "x"); return e },
		"through the escaping link": func() error { _, e := f.m.Rename("escape/secret.txt", "x"); return e },
	} {
		if err := run(); err == nil {
			t.Errorf("%s: must be refused", name)
		}
	}
	f.outsideIntact(t)
	if f.exists("docs/moved") || f.exists("docs/inside") {
		t.Fatal("a slash in a name let it nest")
	}
	for name, run := range map[string]func() error{
		"rename": func() error { _, e := f.m.Rename("", "x"); return e },
		"move":   func() error { _, e := f.m.Move("", "docs"); return e },
		"trash":  func() error { _, e := f.m.Trash("", "5555555555555555"); return e },
	} {
		if err := run(); !errors.Is(err, ErrRoot) {
			t.Errorf("%s of the top folder: got %v, want ErrRoot", name, err)
		}
	}
	if _, err := f.m.Rename("nope.txt", "x"); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing source should say not found, got %v", err)
	}
}

func TestMove(t *testing.T) {
	f := msetup(t)
	if rel, err := f.m.Move("a.txt", "docs"); err != nil || rel != "docs/a.txt" || f.read(t, "docs/a.txt") != "AAA" || f.exists("a.txt") {
		t.Fatalf("%q %v", rel, err)
	}
	if rel, err := f.m.Move("docs/sub", ""); err != nil || rel != "sub" || f.read(t, "sub/s.txt") != "sss" { // to the top
		t.Fatalf("%q %v", rel, err)
	}
	// collisions never overwrite
	os.WriteFile(filepath.Join(f.dir, "other", "b.txt"), []byte("OTHER-B"), 0o644)
	if _, err := f.m.Move("b.txt", "other"); !errors.Is(err, ErrExists) || f.read(t, "other/b.txt") != "OTHER-B" || f.read(t, "b.txt") != "BBB" {
		t.Fatalf("collision: %v", err)
	}
	// into itself or below itself
	if _, err := f.m.Move("docs", "docs"); !errors.Is(err, ErrIntoSelf) {
		t.Errorf("into itself: %v", err)
	}
	os.MkdirAll(filepath.Join(f.dir, "docs", "x", "y"), 0o755)
	if _, err := f.m.Move("docs", "docs/x/y"); !errors.Is(err, ErrIntoSelf) {
		t.Errorf("into a descendant: %v", err)
	}
	if !f.exists("docs/x/y") || f.read(t, "docs/d.txt") != "ddd" {
		t.Fatal("a refused move changed the tree")
	}
	// a sibling whose name merely starts the same is fine
	os.Mkdir(filepath.Join(f.dir, "docs2"), 0o755)
	if _, err := f.m.Move("docs", "docs2"); err != nil {
		t.Errorf("docs into docs2 is legitimate: %v", err)
	}
	for name, run := range map[string]func() error{
		"destination is a file":     func() error { _, e := f.m.Move("b.txt", "other/o.txt"); return e },
		"destination missing":       func() error { _, e := f.m.Move("b.txt", "nope"); return e },
		"destination escapes":       func() error { _, e := f.m.Move("b.txt", "../outside"); return e },
		"through the escaping link": func() error { _, e := f.m.Move("b.txt", "escape"); return e },
		"into the trash":            func() error { _, e := f.m.Move("b.txt", ".dropbridge-trash"); return e },
		"the root":                  func() error { _, e := f.m.Move("", "other"); return e },
		"source missing":            func() error { _, e := f.m.Move("nope", "other"); return e },
		"source in the trash":       func() error { _, e := f.m.Move(".dropbridge-trash/x", "other"); return e },
		"same folder":               func() error { _, e := f.m.Move("b.txt", ""); return e },
	} {
		if err := run(); err == nil {
			t.Errorf("%s: must be refused", name)
		}
	}
	if f.exists("../outside/b.txt") || f.read(t, "b.txt") != "BBB" {
		t.Fatal("a refused move changed something")
	}
	f.outsideIntact(t)
}

func TestTrashRestoreAndPurge(t *testing.T) {
	f := msetup(t)
	id := "0123456789abcdef"
	it, err := f.m.Trash("docs", id)
	if err != nil {
		t.Fatal(err)
	}
	if it.ID != id || it.Name != "docs" || !it.Dir || it.Size != 6 { // d.txt + s.txt
		t.Fatalf("%+v", it)
	}
	if f.exists("docs") || f.read(t, TrashDir+"/"+id+"/docs/sub/s.txt") != "sss" {
		t.Fatal("not moved into the trash")
	}
	if es, _ := f.m.List(""); strings.Contains(names(es), "docs") || strings.Contains(names(es), ".dropbridge") {
		t.Fatalf("listing after trash: %s", names(es))
	}
	// restore puts it back where it was
	if rel, err := f.m.Restore(id, "docs", "docs"); err != nil || rel != "docs" || f.read(t, "docs/d.txt") != "ddd" {
		t.Fatalf("%q %v", rel, err)
	}
	if f.exists(TrashDir + "/" + id) {
		t.Error("the empty trash slot should be gone after a restore")
	}
	// restore refuses when the name is taken again, and when the parent is gone; the item stays in the trash
	it, _ = f.m.Trash("b.txt", "aaaaaaaaaaaaaaaa")
	os.WriteFile(filepath.Join(f.dir, "b.txt"), []byte("NEW B"), 0o644)
	if _, err := f.m.Restore(it.ID, it.Name, "b.txt"); !errors.Is(err, ErrExists) || f.read(t, "b.txt") != "NEW B" {
		t.Fatalf("name taken: %v", err)
	}
	if _, err := f.m.Restore(it.ID, it.Name, "gone/dir/b.txt"); !errors.Is(err, ErrParentGone) {
		t.Fatalf("parent gone: %v", err)
	}
	if f.read(t, TrashDir+"/"+it.ID+"/b.txt") != "BBB" {
		t.Fatal("a refused restore must leave the item in the trash")
	}
	if _, err := f.m.Restore("ffffffffffffffff", "x", "x"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown trash item: %v", err)
	}
	// two items with the same name coexist
	a, _ := f.m.Trash("other/o.txt", "1111111111111111")
	os.WriteFile(filepath.Join(f.dir, "other", "o.txt"), []byte("second"), 0o644)
	b, err := f.m.Trash("other/o.txt", "2222222222222222")
	if err != nil || a.Name != b.Name {
		t.Fatal(err)
	}
	if f.read(t, TrashDir+"/"+a.ID+"/o.txt") != "ooo" || f.read(t, TrashDir+"/"+b.ID+"/o.txt") != "second" {
		t.Fatal("trashed items overwrote each other")
	}
	if err := f.m.Purge(a.ID); err != nil || f.exists(TrashDir+"/"+a.ID) || !f.exists(TrashDir+"/"+b.ID) {
		t.Fatalf("purge: %v", err)
	}
	if err := f.m.Purge(a.ID); err != nil {
		t.Errorf("purging something already gone must not fail: %v", err)
	}
	for _, bad := range []string{"", "..", "../x", "short", "ZZZZZZZZZZZZZZZZ", "0123456789abcdef/../.."} {
		if _, err := f.m.Trash("a.txt", bad); err == nil {
			t.Errorf("Trash id %q must be refused", bad)
		}
		if err := f.m.Purge(bad); err == nil {
			t.Errorf("Purge id %q must be refused", bad)
		}
	}
	f.outsideIntact(t)
}

func TestPurgeDoesNotFollowSymlinksOutOfTheShare(t *testing.T) {
	// the most important property of deleting: a link inside a trashed folder that points outside must be removed
	// as a link, never followed
	f := msetup(t)
	victimDir := filepath.Join(f.outside, "victim")
	os.MkdirAll(filepath.Join(victimDir, "inner"), 0o755)
	os.WriteFile(filepath.Join(victimDir, "inner", "precious.txt"), []byte("PRECIOUS"), 0o644)
	os.MkdirAll(filepath.Join(f.dir, "docs", "links"), 0o755)
	os.Symlink(victimDir, filepath.Join(f.dir, "docs", "links", "to-dir")) // absolute, outside
	os.Symlink(filepath.Join(f.outside, "secret.txt"), filepath.Join(f.dir, "docs", "links", "to-file"))
	os.Symlink("../../../outside/victim", filepath.Join(f.dir, "docs", "links", "relative-out")) // relative, outside
	it, err := f.m.Trash("docs", "9999999999999999")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.m.Purge(it.ID); err != nil {
		t.Fatalf("purge: %v", err)
	}
	if f.exists(TrashDir + "/" + it.ID) {
		t.Fatal("the item is still there")
	}
	f.outsideIntact(t)
	if b, err := os.ReadFile(filepath.Join(victimDir, "inner", "precious.txt")); err != nil || string(b) != "PRECIOUS" {
		t.Fatalf("purge followed a symlink out of the share and deleted %q: %v", victimDir, err)
	}
	// trashing and restoring a symlink moves the link, not its target
	os.Symlink(f.outside, filepath.Join(f.dir, "other", "ln"))
	l, err := f.m.Trash("other/ln", "8888888888888888")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.m.Restore(l.ID, "ln", "other/ln"); err != nil {
		t.Fatal(err)
	}
	f.outsideIntact(t)
}

func TestTrashOfAnEscapingPathIsRefused(t *testing.T) {
	f := msetup(t)
	for _, rel := range []string{"escape/secret.txt", "../outside/secret.txt", ".dropbridge-trash", "", "nope", "a.txt/x"} {
		if _, err := f.m.Trash(rel, "7777777777777777"); err == nil {
			t.Errorf("Trash(%q) must be refused", rel)
		}
	}
	f.outsideIntact(t)
}

func TestCustomersCannotReachTheTrash(t *testing.T) {
	// a customer's Space, at the share root or below it, can neither name nor open anything in the trash
	f := msetup(t)
	it, _ := f.m.Trash("a.txt", "6666666666666666")
	sp, err := Open(f.dir, "")
	if err != nil {
		t.Fatal(err)
	}
	defer sp.Close()
	for _, rel := range []string{TrashDir, TrashDir + "/" + it.ID, TrashDir + "/" + it.ID + "/a.txt", StagingDir} {
		if _, _, err := sp.OpenFile(rel); err == nil {
			t.Errorf("OpenFile(%q) must fail", rel)
		}
		if _, err := sp.List(rel); err == nil {
			t.Errorf("List(%q) must fail", rel)
		}
	}
	if es, _ := sp.List(""); strings.Contains(names(es), "dropbridge") {
		t.Errorf("the trash is listed to customers: %s", names(es))
	}
}
