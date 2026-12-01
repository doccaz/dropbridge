// Package safefs confines filesystem access to a parent directory.
package safefs

import (
	"errors"
	"path/filepath"
	"strings"
)

// ErrOutside is returned when a path resolves outside the parent directory.
var ErrOutside = errors.New("path is outside the allowed directory")

// Inside reports whether path is parent or lies beneath it. Both must be
// absolute, symlink-free paths (see Resolve).
func Inside(parent, path string) bool {
	rel, err := filepath.Rel(parent, path)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// Resolve joins rel onto parent, follows symlinks, and returns the real
// absolute path. It fails if the target does not exist or escapes parent
// (via "..", an absolute rel, or a symlink).
func Resolve(parent, rel string) (string, error) {
	realParent, err := filepath.EvalSymlinks(parent)
	if err != nil {
		return "", err
	}
	realParent, err = filepath.Abs(realParent)
	if err != nil {
		return "", err
	}
	if filepath.IsAbs(rel) {
		return "", ErrOutside
	}
	real, err := filepath.EvalSymlinks(filepath.Join(realParent, rel))
	if err != nil {
		return "", err
	}
	if !Inside(realParent, real) {
		return "", ErrOutside
	}
	return real, nil
}
