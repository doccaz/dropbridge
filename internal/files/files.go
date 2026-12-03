// Package files is the only code that touches customer-facing files. Every
// operation goes through os.Root, so symlinks and ".." cannot escape the
// shared folder (or the link's sub-path) even if they are swapped mid-request.
package files

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// StagingDir holds in-progress uploads, inside the link's folder so that the
// final step is a same-filesystem link/rename.
const StagingDir = ".dropbridge-partial"

var (
	ErrBadName   = errors.New("invalid file name")
	ErrChunkSize = errors.New("chunk length does not match")
	ErrNotFile   = errors.New("not a regular file")
)

var idRE = regexp.MustCompile(`^[a-f0-9]{16}$`)

// CleanRel validates a customer-supplied relative path ('/'-separated) and
// returns it cleaned. Names that are unsafe are rejected, never rewritten.
func CleanRel(rel string) (string, error) {
	if len(rel) > 1024 || !utf8.ValidString(rel) {
		return "", ErrBadName
	}
	if rel == "" || rel == "." {
		return "", nil
	}
	if strings.HasPrefix(rel, "/") {
		return "", ErrBadName
	}
	parts := strings.Split(rel, "/")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p == "" { // tolerate "a//b" and a trailing "/"
			continue
		}
		if p == "." {
			if len(parts) > 1 {
				return "", ErrBadName // "a/./b" is suspicious; refuse rather than guess
			}
			continue
		}
		if p == ".." || strings.HasPrefix(p, ".") || len(p) > 255 {
			return "", ErrBadName
		}
		for _, r := range p {
			if r < 0x20 || r == 0x7f || r == '\\' {
				return "", ErrBadName
			}
		}
		out = append(out, p)
	}
	return strings.Join(out, "/"), nil
}

type Space struct{ root *os.Root }

// Open confines access to rootPath/subpath. subpath must be an existing directory.
func Open(rootPath, subpath string) (*Space, error) {
	sub, err := CleanRel(subpath)
	if err != nil {
		return nil, err
	}
	top, err := os.OpenRoot(rootPath)
	if err != nil {
		return nil, err
	}
	if sub == "" {
		return &Space{top}, nil
	}
	defer top.Close()
	r, err := top.OpenRoot(sub) // confined: symlinks cannot leave sub
	if err != nil {
		return nil, err
	}
	return &Space{r}, nil
}

func (s *Space) Close() error { return s.root.Close() }

type Entry struct {
	Name    string
	Size    int64
	Dir     bool
	ModTime time.Time
}

func dot(rel string) string {
	if rel == "" {
		return "."
	}
	return rel
}

func (s *Space) List(rel string) ([]Entry, error) {
	rel, err := CleanRel(rel)
	if err != nil {
		return nil, err
	}
	d, err := s.root.Open(dot(rel))
	if err != nil {
		return nil, err
	}
	defer d.Close()
	if st, err := d.Stat(); err != nil || !st.IsDir() {
		return nil, ErrNotFile
	}
	ents, err := d.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	out := []Entry{}
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if rel == "" && e.Name() == "lost+found" {
			continue // the file system's own folder at the top of a fresh volume; never anyone's data
		}
		st, err := s.root.Stat(path.Join(dot(rel), e.Name())) // follows symlinks, but only inside the root
		if err != nil || (!st.IsDir() && !st.Mode().IsRegular()) {
			continue
		}
		out = append(out, Entry{Name: e.Name(), Size: st.Size(), Dir: st.IsDir(), ModTime: st.ModTime()})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Dir != out[j].Dir {
			return out[i].Dir
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

// OpenFile opens a regular file for download.
func (s *Space) OpenFile(rel string) (*os.File, os.FileInfo, error) {
	rel, err := CleanRel(rel)
	if err != nil || rel == "" {
		return nil, nil, ErrBadName
	}
	f, err := s.root.Open(rel)
	if err != nil {
		return nil, nil, err
	}
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		f.Close()
		return nil, nil, ErrNotFile
	}
	return f, st, nil
}

func stagePath(id string) (string, error) {
	if !idRE.MatchString(id) {
		return "", ErrBadName
	}
	return StagingDir + "/" + id, nil
}

// Stage creates a sparse staging file of the given size.
func (s *Space) Stage(id string, size int64) error {
	p, err := stagePath(id)
	if err != nil {
		return err
	}
	if err := s.root.MkdirAll(StagingDir, 0o700); err != nil {
		return err
	}
	f, err := s.root.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644) // the hidden staging dir is 0700; this becomes the final file mode
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Truncate(size)
}

// WriteChunk writes exactly want bytes from r at offset off of the staging file.
func (s *Space) WriteChunk(id string, off int64, r io.Reader, want int64) error {
	p, err := stagePath(id)
	if err != nil {
		return err
	}
	f, err := s.root.OpenFile(p, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	n, err := io.Copy(io.NewOffsetWriter(f, off), io.LimitReader(r, want))
	if err != nil {
		return err
	}
	if n != want {
		return ErrChunkSize
	}
	// The body must now be exhausted. Extra bytes, or any error other than EOF
	// (http.MaxBytesReader reports overflow as an error), mean the chunk was longer
	// than declared.
	var probe [1]byte
	if k, err := r.Read(probe[:]); k > 0 || (err != nil && !errors.Is(err, io.EOF)) {
		return ErrChunkSize
	}
	return nil
}

// Finalize moves the staging file to rel (creating parent directories) without
// ever overwriting: an existing name gets " (1)", " (2)", ... before the
// extension. It returns the final relative path.
func (s *Space) Finalize(id, rel string) (string, error) {
	p, err := stagePath(id)
	if err != nil {
		return "", err
	}
	rel, err = CleanRel(rel)
	if err != nil || rel == "" {
		return "", ErrBadName
	}
	dir, base := path.Split(rel)
	dir = strings.TrimSuffix(dir, "/")
	if dir != "" {
		if err := s.root.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
	}
	ext := path.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	for i := 0; i < 10000; i++ {
		name := base
		if i > 0 {
			name = fmt.Sprintf("%s (%d)%s", stem, i, ext)
		}
		dest := path.Join(dir, name)
		err := s.root.Link(p, dest) // atomic "create only if absent"
		switch {
		case err == nil:
			s.root.Remove(p)
			return dest, nil
		case errors.Is(err, fs.ErrExist):
			continue
		default:
			// Hard links unsupported here (e.g. some network filesystems): fall back
			// to check-then-rename.
			if _, serr := s.root.Lstat(dest); serr == nil {
				continue
			} else if !errors.Is(serr, fs.ErrNotExist) {
				return "", err
			}
			if rerr := s.root.Rename(p, dest); rerr != nil {
				return "", rerr
			}
			return dest, nil
		}
	}
	return "", errors.New("too many name collisions")
}

// Discard removes a staging file; it is not an error if it is already gone.
func (s *Space) Discard(id string) error {
	p, err := stagePath(id)
	if err != nil {
		return err
	}
	if err := s.root.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// Sweep deletes staging files older than olderThan whose id keep() does not claim.
func (s *Space) Sweep(keep func(id string) bool, olderThan time.Time) (int, error) {
	d, err := s.root.Open(StagingDir)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	} else if err != nil {
		return 0, err
	}
	ents, err := d.ReadDir(-1)
	d.Close()
	if err != nil {
		return 0, err
	}
	n := 0
	for _, e := range ents {
		if !idRE.MatchString(e.Name()) || keep(e.Name()) {
			continue
		}
		if st, err := e.Info(); err != nil || st.ModTime().After(olderThan) {
			continue
		}
		if s.root.Remove(StagingDir+"/"+e.Name()) == nil {
			n++
		}
	}
	return n, nil
}

// OpenStaged opens the staging file of an upload for reading. The descriptor stays valid after Finalize,
// which lets the server hash exactly the uploaded bytes in the background.
func (s *Space) OpenStaged(id string) (*os.File, error) {
	p, err := stagePath(id)
	if err != nil {
		return nil, err
	}
	return s.root.Open(p)
}

// ErrNotRegular means the name is there but is not a plain file (a folder, a link, a device).
var ErrNotRegular = errors.New("not a regular file")

// StatRegular describes a plain file inside the space without following a link at its end: a link, a folder or
// anything else is refused, so the answer is about the thing at that name and not about where it might point.
func (s *Space) StatRegular(rel string) (os.FileInfo, error) {
	rel, err := CleanRel(rel)
	if err != nil || rel == "" {
		return nil, ErrBadName
	}
	st, err := s.root.Lstat(rel)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, ErrNotRegular
	}
	return st, nil
}

// RemoveRegular deletes a plain file inside the space for good (retention uses it: there is no trash). It removes the
// name it was given, never what a link might point at, and leaves folders alone.
func (s *Space) RemoveRegular(rel string) error {
	if _, err := s.StatRegular(rel); err != nil {
		return err
	}
	rel, _ = CleanRel(rel)
	err := s.root.Remove(rel)
	if errors.Is(err, fs.ErrNotExist) {
		return ErrNotFound
	}
	return err
}
