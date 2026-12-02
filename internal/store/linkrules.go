package store

import (
	"errors"
	"path"
	"regexp"
	"strings"
	"unicode"
)

const (
	maxTypeEntries = 30
	maxTypeLen     = 16
)

var typeRe = regexp.MustCompile(`^\.[a-z0-9]+(\.[a-z0-9]+){0,2}$`)

// NormalizeTypes turns what an administrator typed ("PDF, .zip; tar.gz") into the stored form: lowercase,
// a leading dot, comma-separated, no duplicates. Only ASCII letters and digits are allowed, with up to two inner
// dots for compound types such as .tar.gz, so a type can never be anything but a file ending. Empty means "any".
func NormalizeTypes(in string) (string, error) {
	fields := strings.FieldsFunc(in, func(r rune) bool { return r == ',' || r == ';' || unicode.IsSpace(r) })
	var out []string
	seen := map[string]bool{}
	for _, f := range fields {
		f = strings.ToLower(f)
		if !strings.HasPrefix(f, ".") {
			f = "." + f
		}
		if len(f) > maxTypeLen || !typeRe.MatchString(f) {
			return "", errors.New("a file type is a few letters or digits, such as pdf or .zip")
		}
		if !seen[f] {
			seen[f] = true
			out = append(out, f)
		}
	}
	if len(out) > maxTypeEntries {
		return "", errors.New("too many file types")
	}
	return strings.Join(out, ","), nil
}

// AllowsFile reports whether a file name is acceptable for a link with these (normalised) types. The file's own
// name decides, not the folders in front of it; a name that is only an extension, or has none, is refused when a
// list is set.
func AllowsFile(types, name string) bool {
	if types == "" {
		return true
	}
	base := strings.ToLower(path.Base(strings.ReplaceAll(name, "\\", "/")))
	for _, t := range strings.Split(types, ",") {
		if len(base) > len(t) && strings.HasSuffix(base, t) {
			return true
		}
	}
	return false
}
