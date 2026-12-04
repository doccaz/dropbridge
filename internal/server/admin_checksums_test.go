package server

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

var sumLine = regexp.MustCompile(`^[0-9a-f]{64}  [^\n]+$`)

func linkWithUploads(t *testing.T, label string, files map[string]string) (*env, lv) {
	t.Helper()
	e := newEnv(t)
	root := addRoot(t, e, "Up", "up", false)
	w := e.do("POST", "/api/links", `{"label":`+jsonStr(label)+`,"rootId":`+itoa(root)+`,"mode":"both"}`, nil)
	if w.Code != 201 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	var l lv
	jsonDecode(w.Body.Bytes(), &l)
	for name, content := range files {
		p := filepath.Join(e.parent, "up", name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(content), 0o644)
		if err := e.st.AddPendingHash(l.ID, name, int64(len(content))); err != nil {
			t.Fatal(err)
		}
		e.st.SetHash(l.ID, name, sha256hex(content))
	}
	return e, l
}

func TestTheChecksumListIsSomethingSha256sumAccepts(t *testing.T) {
	if _, err := exec.LookPath("sha256sum"); err != nil {
		t.Skip("sha256sum is not installed")
	}
	e, l := linkWithUploads(t, "ACME logs", map[string]string{"a.txt": "hello", "sub/b.bin": "second file", "with space.txt": "x y z"})
	w := e.do("GET", "/api/links/"+itoa(l.ID)+"/checksums", "", nil)
	if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/plain") {
		t.Fatalf("%d %v", w.Code, w.Header())
	}
	body := w.Body.String()
	n := 0
	for _, line := range strings.Split(strings.TrimRight(body, "\n"), "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		if !sumLine.MatchString(line) {
			t.Fatalf("not a checksum line: %q", line)
		}
		n++
	}
	if n != 3 {
		t.Fatalf("%d lines in\n%s", n, body)
	}
	// the real tool, run against the real files, agrees
	dir := filepath.Join(e.parent, "up")
	os.WriteFile(filepath.Join(dir, "SUMS"), []byte(body), 0o644)
	run := func() (string, error) {
		cmd := exec.Command("sha256sum", "-c", "SUMS")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "LC_ALL=C") // the tool's words are translated otherwise
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	if out, err := run(); err != nil || strings.Count(out, ": OK") != 3 {
		t.Fatalf("sha256sum -c must accept all three files: %v\n%s", err, out)
	}
	// ... and it notices a file that changed
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("tampered"), 0o644)
	if out, err := run(); err == nil || strings.Count(out, ": FAILED") != 1 || strings.Count(out, ": OK") != 2 {
		t.Fatalf("a changed file must fail the check, and only that one: %v\n%s", err, out)
	}
}

func TestALabelCannotInjectALineIntoTheChecksumList(t *testing.T) {
	evil := "ACME\n" + strings.Repeat("0", 64) + "  evil.bin\n# and more"
	e, l := linkWithUploads(t, evil, map[string]string{"a.txt": "hello"})
	body := e.do("GET", "/api/links/"+itoa(l.ID)+"/checksums", "", nil).Body.String()
	if strings.Contains(body, "evil.bin") && !strings.Contains(body, "# ") {
		t.Fatal("unexpected")
	}
	for _, line := range strings.Split(strings.TrimRight(body, "\n"), "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		if strings.Contains(line, "evil.bin") {
			t.Fatalf("a link's label became a line of the list: %q\n%s", line, body)
		}
		if !strings.HasSuffix(line, "  a.txt") {
			t.Fatalf("only real uploads are lines: %q", line)
		}
	}
}

func TestAFileStillBeingChecksummedIsSaidNotListed(t *testing.T) {
	e, l := linkWithUploads(t, "L", map[string]string{"done.txt": "x"})
	e.st.AddPendingHash(l.ID, "pending.bin", 99)
	body := e.do("GET", "/api/links/"+itoa(l.ID)+"/checksums", "", nil).Body.String()
	if strings.Contains(body, "pending.bin  ") || strings.Contains(strings.ReplaceAll(body, "# ", ""), "  pending.bin") {
		t.Fatalf("a file with no checksum yet must not get a line:\n%s", body)
	}
	if !strings.Contains(body, "1 file") {
		t.Fatalf("the list says one is not ready yet:\n%s", body)
	}
}

func TestChecksumsNeedTheAdminAndARealLink(t *testing.T) {
	e, l := linkWithUploads(t, "L", nil)
	if w := e.do("GET", "/api/links/"+itoa(l.ID)+"/checksums", "", map[string]string{"Authorization": ""}); w.Code != 401 {
		t.Fatalf("%d", w.Code)
	}
	if w := e.do("GET", "/api/links/99999/checksums", "", nil); w.Code != 404 {
		t.Fatalf("%d", w.Code)
	}
	if w := e.do("GET", "/api/links/abc/checksums", "", nil); w.Code != 400 {
		t.Fatalf("%d", w.Code)
	}
	w := e.do("GET", "/api/links/"+itoa(l.ID)+"/checksums", "", nil)
	if w.Code != 200 || strings.TrimSpace(strings.Join(nonComment(w.Body.String()), "")) != "" {
		t.Fatalf("a link with no uploads gives a list with no lines: %d %q", w.Code, w.Body)
	}
	_ = time.Now
}

func nonComment(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if l != "" && !strings.HasPrefix(l, "#") {
			out = append(out, l)
		}
	}
	return out
}
