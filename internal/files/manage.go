package files

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"strings"
)

// The administrator's side of a shared folder: make folders, rename, move, and delete into a trash that can
// be undone. Everything goes through an os.Root opened at the share root, so no path, symlink or ".." can leave
// it, and nothing here ever replaces an existing file. Customers never reach this code, and they cannot name
// anything in the trash: CleanRel refuses names that start with a dot.

// TrashDir lives at the top of a share root, so that moving something into it is one atomic rename on the same
// file system.
const TrashDir = ".dropbridge-trash"

var (
	ErrExists     = errors.New("something with that name already exists")
	ErrSame       = errors.New("it is already there")
	ErrIntoSelf   = errors.New("a folder cannot be moved into itself")
	ErrParentGone = errors.New("the folder it came from no longer exists")
	ErrNotFound   = errors.New("not found")
	ErrNotDir     = errors.New("that is not a folder")
	ErrRoot       = errors.New("the top folder itself cannot be changed")
)

type Manager struct{ root *os.Root }

func OpenManager(rootPath string) (*Manager, error) {
	r, err := os.OpenRoot(rootPath)
	if err != nil {
		return nil, err
	}
	return &Manager{r}, nil
}

func (m *Manager) Close() error { return m.root.Close() }

// TrashItem describes something that was moved to the trash.
type TrashItem struct {
	ID   string // 16 hex digits, chosen by the caller
	Name string // the item's own name inside the trash slot
	Dir  bool
	Size int64 // bytes of regular files inside (best effort for huge trees)
}

// validName accepts one path component an administrator may create: what customers may upload, without a slash.
func validName(name string) error {
	if name == "" || strings.Contains(name, "/") {
		return ErrBadName
	}
	if c, err := CleanRel(name); err != nil || c != name {
		return ErrBadName
	}
	return nil
}

// existing cleans the path of something that must already exist; the share root itself is never a target.
func (m *Manager) existing(rel string) (string, fs.FileInfo, error) {
	rel, err := CleanRel(rel)
	if err != nil {
		return "", nil, err
	}
	if rel == "" {
		return "", nil, ErrRoot
	}
	st, err := m.root.Lstat(rel)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil, ErrNotFound
	} else if err != nil {
		return "", nil, err
	}
	return rel, st, nil
}

// free reports ErrExists when anything (even a dangling link) is at rel. rename(2) would silently replace a file or
// an empty directory, so every operation checks first.
func (m *Manager) free(rel string) error {
	_, err := m.root.Lstat(rel)
	switch {
	case err == nil:
		return ErrExists
	case errors.Is(err, fs.ErrNotExist):
		return nil
	default:
		return err
	}
}

func join(dir, name string) string {
	if dir == "" || dir == "." {
		return name
	}
	return dir + "/" + name
}

// List shows what the administrator can manage in a folder: the same entries a customer would see.
func (m *Manager) List(rel string) ([]Entry, error) { return (&Space{m.root}).List(rel) }

// Mkdir makes a folder called name inside parent ("" is the top) and returns its path.
func (m *Manager) Mkdir(parent, name string) (string, error) {
	if err := validName(name); err != nil {
		return "", err
	}
	parent, err := CleanRel(parent)
	if err != nil {
		return "", err
	}
	if st, err := m.root.Stat(dotOf(parent)); errors.Is(err, fs.ErrNotExist) {
		return "", ErrNotFound
	} else if err != nil {
		return "", err
	} else if !st.IsDir() {
		return "", ErrNotDir
	}
	rel := join(parent, name)
	if err := m.free(rel); err != nil {
		return "", err
	}
	if err := m.root.Mkdir(rel, 0o755); err != nil {
		return "", err
	}
	return rel, nil
}

func dotOf(rel string) string {
	if rel == "" {
		return "."
	}
	return rel
}

// Rename gives rel a new name in the same folder and returns the new path.
func (m *Manager) Rename(rel, newName string) (string, error) {
	rel, _, err := m.existing(rel)
	if err != nil {
		return "", err
	}
	if err := validName(newName); err != nil {
		return "", err
	}
	dest := join(path.Dir(rel), newName)
	if path.Dir(rel) == "." {
		dest = newName
	}
	if dest == rel {
		return "", ErrSame
	}
	if err := m.free(dest); err != nil {
		return "", err
	}
	if err := m.root.Rename(rel, dest); err != nil {
		return "", err
	}
	return dest, nil
}

// Move puts rel inside destDir ("" is the top) under its own name and returns the new path.
func (m *Manager) Move(rel, destDir string) (string, error) {
	rel, _, err := m.existing(rel)
	if err != nil {
		return "", err
	}
	destDir, err = CleanRel(destDir)
	if err != nil {
		return "", err
	}
	if st, err := m.root.Stat(dotOf(destDir)); errors.Is(err, fs.ErrNotExist) {
		return "", ErrNotFound
	} else if err != nil {
		return "", err
	} else if !st.IsDir() {
		return "", ErrNotDir
	}
	if destDir == rel || strings.HasPrefix(destDir, rel+"/") {
		return "", ErrIntoSelf
	}
	dest := join(destDir, path.Base(rel))
	if dest == rel {
		return "", ErrSame
	}
	if err := m.free(dest); err != nil {
		return "", err
	}
	if err := m.root.Rename(rel, dest); err != nil {
		return "", err // including a move across a mount point inside the share: never fall back to copy and delete
	}
	return dest, nil
}

func trashPath(id string) (string, error) {
	if !idRE.MatchString(id) {
		return "", ErrBadName
	}
	return TrashDir + "/" + id, nil
}

// Trash moves rel into the trash, in a slot called id, and describes it. Nothing is deleted.
func (m *Manager) Trash(rel, id string) (TrashItem, error) {
	slot, err := trashPath(id)
	if err != nil {
		return TrashItem{}, err
	}
	rel, st, err := m.existing(rel)
	if err != nil {
		return TrashItem{}, err
	}
	if err := m.root.Mkdir(TrashDir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return TrashItem{}, err
	}
	if ts, err := m.root.Lstat(TrashDir); err != nil || !ts.IsDir() {
		return TrashItem{}, errors.New("the trash folder is not a folder")
	}
	if err := m.root.Mkdir(slot, 0o700); err != nil {
		return TrashItem{}, err
	}
	name := path.Base(rel)
	if err := m.root.Rename(rel, slot+"/"+name); err != nil {
		m.root.Remove(slot) // the slot is empty again
		return TrashItem{}, err
	}
	return TrashItem{ID: id, Name: name, Dir: st.IsDir(), Size: m.sizeOf(slot + "/" + name)}, nil
}

// sizeOf adds up the regular files below rel without following symlinks, giving up on absurdly large trees.
func (m *Manager) sizeOf(rel string) int64 {
	var total int64
	n := 0
	fs.WalkDir(m.root.FS(), rel, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if n++; n > 200_000 {
			return fs.SkipAll
		}
		if d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total
}

// Restore moves a trashed item back to originalRel and returns that path. It refuses (leaving the item in the
// trash) when the name is taken again or the folder it lived in is gone.
func (m *Manager) Restore(id, name, originalRel string) (string, error) {
	slot, err := trashPath(id)
	if err != nil {
		return "", err
	}
	if err := validName(name); err != nil {
		return "", err
	}
	orig, err := CleanRel(originalRel)
	if err != nil || orig == "" {
		return "", ErrBadName
	}
	src := slot + "/" + name
	if _, err := m.root.Lstat(src); errors.Is(err, fs.ErrNotExist) {
		return "", ErrNotFound
	} else if err != nil {
		return "", err
	}
	if parent := path.Dir(orig); parent != "." {
		if st, err := m.root.Stat(parent); err != nil || !st.IsDir() {
			return "", ErrParentGone
		}
	}
	if err := m.free(orig); err != nil {
		return "", err
	}
	if err := m.root.Rename(src, orig); err != nil {
		return "", err
	}
	m.root.Remove(slot) // now empty
	return orig, nil
}

// Purge deletes a trash slot for good. Symlinks inside are removed as links; their targets are never touched.
// A slot that is already gone is not an error.
func (m *Manager) Purge(id string) error {
	slot, err := trashPath(id)
	if err != nil {
		return err
	}
	return m.root.RemoveAll(slot)
}
