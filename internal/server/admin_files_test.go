package server

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/doccaz/dropbridge/internal/files"
	"github.com/doccaz/dropbridge/internal/store"
)

// fsEnv is an admin environment with one shared folder ("Up", writable) that has a few files in it.
type fsEnv struct {
	*env
	root   int64
	dir    string // the share's folder on disk
	rootID string
}

func newFsEnv(t *testing.T) *fsEnv {
	t.Helper()
	e := newEnv(t)
	id := addRoot(t, e, "Up", "up", false)
	f := &fsEnv{env: e, root: id, dir: filepath.Join(e.parent, "up"), rootID: itoa(id)}
	os.WriteFile(filepath.Join(f.dir, "a.txt"), []byte("AAA"), 0o644)
	os.WriteFile(filepath.Join(f.dir, "b.txt"), []byte("BBB"), 0o644)
	os.WriteFile(filepath.Join(f.dir, "deep", "d.txt"), []byte("ddd"), 0o644)
	os.MkdirAll(filepath.Join(f.dir, "deep", "inner"), 0o755)
	return f
}

func (f *fsEnv) url(tail string) string { return "/api/roots/" + f.rootID + tail }
func (f *fsEnv) post(t *testing.T, tail, body string) (int, map[string]any) {
	t.Helper()
	w := f.do("POST", f.url(tail), body, nil)
	var out map[string]any
	json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}
func (f *fsEnv) has(rel string) bool {
	_, err := os.Lstat(filepath.Join(f.dir, rel))
	return err == nil
}
func (f *fsEnv) text(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(f.dir, rel))
	if err != nil {
		t.Fatalf("%s: %v", rel, err)
	}
	return string(b)
}

func TestAdminFileOperationsEndToEnd(t *testing.T) {
	f := newFsEnv(t)
	// list
	w := f.do("GET", f.url("/files"), "", nil)
	if w.Code != 200 {
		t.Fatalf("list: %d %s", w.Code, w.Body)
	}
	var ls struct {
		Path    string
		Entries []struct {
			Name string
			Dir  bool
			Size int64
		}
		TrashCount int
		ReadOnly   bool
	}
	json.Unmarshal(w.Body.Bytes(), &ls)
	var names []string
	for _, e := range ls.Entries {
		names = append(names, e.Name)
	}
	if strings.Join(names, ",") != "deep,a.txt,b.txt" || ls.ReadOnly || ls.TrashCount != 0 {
		t.Fatalf("list: %+v", ls)
	}
	// mkdir, rename, move
	if code, out := f.post(t, "/files/mkdir", `{"path":"","name":"new"}`); code != 201 || out["path"] != "new" || !f.has("new") {
		t.Fatalf("mkdir: %d %v", code, out)
	}
	if code, out := f.post(t, "/files/rename", `{"path":"new","name":"renamed"}`); code != 200 || out["path"] != "renamed" || f.has("new") || !f.has("renamed") {
		t.Fatalf("rename: %d %v", code, out)
	}
	if code, out := f.post(t, "/files/move", `{"path":"a.txt","to":"renamed"}`); code != 200 || out["path"] != "renamed/a.txt" || f.text(t, "renamed/a.txt") != "AAA" {
		t.Fatalf("move: %d %v", code, out)
	}
	// delete goes to the trash, with an id to undo it by
	code, out := f.post(t, "/files/delete", `{"path":"renamed/a.txt"}`)
	if code != 200 {
		t.Fatalf("delete: %d %v", code, out)
	}
	item := out["trash"].(map[string]any)
	tid := item["id"].(string)
	if f.has("renamed/a.txt") || len(tid) != 16 || item["name"] != "a.txt" || item["origPath"] != "renamed/a.txt" {
		t.Fatalf("delete result: %v", out)
	}
	if f.text(t, files.TrashDir+"/"+tid+"/a.txt") != "AAA" {
		t.Fatal("the bytes are not in the trash")
	}
	var tl struct {
		Items    []map[string]any
		KeepDays int
	}
	json.Unmarshal(f.do("GET", f.url("/trash"), "", nil).Body.Bytes(), &tl)
	if len(tl.Items) != 1 || tl.Items[0]["id"] != tid || tl.KeepDays <= 0 {
		t.Fatalf("trash list: %+v", tl)
	}
	if code, out := f.post(t, "/trash/"+tid+"/restore", `{}`); code != 200 || out["path"] != "renamed/a.txt" || f.text(t, "renamed/a.txt") != "AAA" {
		t.Fatalf("restore: %d %v", code, out)
	}
	if rows, _ := f.st.ListTrash(filepath.Join(f.parent, "up")); len(rows) != 0 {
		t.Fatalf("restoring must drop the record: %+v", rows)
	}
	// delete again, then purge for good
	_, out = f.post(t, "/files/delete", `{"path":"renamed/a.txt"}`)
	tid = out["trash"].(map[string]any)["id"].(string)
	if w := f.do("DELETE", f.url("/trash/"+tid), "", nil); w.Code != 204 || f.has(files.TrashDir+"/"+tid) {
		t.Fatalf("purge: %d", w.Code)
	}
	if w := f.do("DELETE", f.url("/trash/"+tid), "", nil); w.Code != 404 {
		t.Fatalf("purging twice: %d, want 404", w.Code)
	}
}

func TestAdminFileOperationsRefuseBadRequests(t *testing.T) {
	f := newFsEnv(t)
	outside := filepath.Join(f.outside, "secret.txt")
	os.WriteFile(outside, []byte("TOP SECRET"), 0o644)
	cases := []struct {
		name, tail, body string
		want             int
	}{
		{"mkdir over an existing folder", "/files/mkdir", `{"path":"","name":"deep"}`, 409},
		{"mkdir with a dot name", "/files/mkdir", `{"path":"","name":".hidden"}`, 400},
		{"mkdir trash look-alike", "/files/mkdir", `{"path":"","name":".dropbridge-trash"}`, 400},
		{"mkdir with a slash", "/files/mkdir", `{"path":"","name":"a/b"}`, 400},
		{"mkdir in a missing folder", "/files/mkdir", `{"path":"nope","name":"x"}`, 404},
		{"mkdir outside the share", "/files/mkdir", `{"path":"../..","name":"x"}`, 400},
		{"rename onto an existing file", "/files/rename", `{"path":"a.txt","name":"b.txt"}`, 409},
		{"rename the top folder", "/files/rename", `{"path":"","name":"x"}`, 400},
		{"rename a missing file", "/files/rename", `{"path":"nope","name":"x"}`, 404},
		{"rename with a path", "/files/rename", `{"path":"a.txt","name":"deep/x"}`, 400},
		{"rename outside the share", "/files/rename", `{"path":"../secret.txt","name":"x"}`, 400},
		{"move onto an existing file", "/files/move", `{"path":"a.txt","to":"deep"}`, 200}, // free: fine, then:
		{"move a folder into itself", "/files/move", `{"path":"deep","to":"deep/inner"}`, 400},
		{"move into a missing folder", "/files/move", `{"path":"b.txt","to":"nope"}`, 404},
		{"move into a file", "/files/move", `{"path":"b.txt","to":"deep/a.txt"}`, 400},
		{"delete the top folder", "/files/delete", `{"path":""}`, 400},
		{"delete a missing file", "/files/delete", `{"path":"nope"}`, 404},
		{"delete the trash folder", "/files/delete", `{"path":".dropbridge-trash"}`, 400},
		{"delete outside the share", "/files/delete", `{"path":"../secret.txt"}`, 400},
		{"unknown field", "/files/rename", `{"path":"b.txt","name":"c","x":1}`, 400},
		{"not json", "/files/rename", `nope`, 400},
		{"restore an unknown item", "/trash/ffffffffffffffff/restore", `{}`, 404},
		{"restore a malformed id", "/trash/..%2F..%2Fx/restore", `{}`, 404},
	}
	for _, c := range cases {
		w := f.do("POST", f.url(c.tail), c.body, nil)
		if w.Code != c.want {
			t.Errorf("%s: got %d (%s), want %d", c.name, w.Code, strings.TrimSpace(w.Body.String()), c.want)
		}
	}
	if b, _ := os.ReadFile(outside); string(b) != "TOP SECRET" {
		t.Fatal("something outside the share changed")
	}
	// moving onto an existing name is a conflict, never an overwrite
	os.WriteFile(filepath.Join(f.dir, "deep", "b.txt"), []byte("EXISTING"), 0o644)
	if code, _ := f.post(t, "/files/move", `{"path":"b.txt","to":"deep"}`); code != 409 || f.text(t, "deep/b.txt") != "EXISTING" || f.text(t, "b.txt") != "BBB" {
		t.Fatalf("move onto an existing name: %d", code)
	}
	if w := f.do("POST", "/api/roots/9999/files/delete", `{"path":"a.txt"}`, nil); w.Code != 404 {
		t.Errorf("unknown share: %d", w.Code)
	}
	if w := f.do("POST", "/api/roots/abc/files/delete", `{"path":"a.txt"}`, nil); w.Code != 400 && w.Code != 404 {
		t.Errorf("malformed share id: %d", w.Code)
	}
}

func TestReadOnlySharesRefuseEveryChange(t *testing.T) {
	e := newEnv(t)
	ro := addRoot(t, e, "Docs", "docs", true)
	os.WriteFile(filepath.Join(e.parent, "docs", "keep.txt"), []byte("keep"), 0o644)
	f := &fsEnv{env: e, root: ro, dir: filepath.Join(e.parent, "docs"), rootID: itoa(ro)}
	for _, c := range []struct{ tail, body string }{
		{"/files/mkdir", `{"path":"","name":"x"}`},
		{"/files/rename", `{"path":"keep.txt","name":"y"}`},
		{"/files/move", `{"path":"keep.txt","to":""}`},
		{"/files/delete", `{"path":"keep.txt"}`},
		{"/trash/0123456789abcdef/restore", `{}`},
	} {
		if code, _ := f.post(t, c.tail, c.body); code != 403 {
			t.Errorf("%s on a read-only share: %d, want 403", c.tail, code)
		}
	}
	if w := f.do("DELETE", f.url("/trash/0123456789abcdef"), "", nil); w.Code != 403 {
		t.Errorf("purge on a read-only share: %d", w.Code)
	}
	if !f.has("keep.txt") || f.has("x") {
		t.Fatal("a read-only share was changed")
	}
	if w := f.do("GET", f.url("/files"), "", nil); w.Code != 200 {
		t.Errorf("browsing a read-only share must still work: %d", w.Code)
	}
}

func TestFoldersBehindALinkNeedAnExplicitYes(t *testing.T) {
	f := newFsEnv(t)
	l := mkLink(t, f.env, f.root, `,"subpath":"deep/inner"`)
	// a revoked link does not count
	dead := mkLink(t, f.env, f.root, `,"subpath":"deep"`)
	f.do("DELETE", "/api/links/"+itoa(dead.ID), "", nil)

	for _, c := range []struct{ name, tail, body string }{
		{"rename the linked folder", "/files/rename", `{"path":"deep/inner","name":"renamed"}`},
		{"delete a folder that contains it", "/files/delete", `{"path":"deep"}`},
		{"rename a folder that contains it", "/files/rename", `{"path":"deep","name":"deeper"}`},
	} {
		code, out := f.post(t, c.tail, c.body)
		if code != 409 {
			t.Fatalf("%s: %d %v", c.name, code, out)
		}
		links, _ := out["links"].([]any)
		if len(links) != 1 || links[0].(map[string]any)["id"].(float64) != float64(l.ID) {
			t.Fatalf("%s: the answer must name the affected link: %v", c.name, out)
		}
	}
	if !f.has("deep/inner") || !f.has("deep/d.txt") {
		t.Fatal("a refused change touched the folder")
	}
	// a file inside the folder, and an unrelated folder, are not behind the link
	os.MkdirAll(filepath.Join(f.dir, "free"), 0o755)
	if code, _ := f.post(t, "/files/rename", `{"path":"free","name":"free2"}`); code != 200 {
		t.Errorf("an unrelated folder: %d", code)
	}
	if code, _ := f.post(t, "/files/delete", `{"path":"deep/d.txt"}`); code != 200 {
		t.Errorf("a file next to the linked folder: %d", code)
	}
	// with an explicit yes it goes ahead, and the link then points at nothing
	if code, _ := f.post(t, "/files/rename", `{"path":"deep/inner","name":"renamed","force":true}`); code != 200 || !f.has("deep/renamed") {
		t.Fatalf("forced rename: %d", code)
	}
}

func TestEveryFileRouteChecksItsPermission(t *testing.T) {
	// the routes are registered from one table that applies the permission check itself; this proves it, route by route
	f := newFsEnv(t)
	routes := f.admin.fileRoutes()
	if len(routes) < 9 {
		t.Fatalf("only %d file routes: did one go missing?", len(routes))
	}
	bodies := map[string]string{
		"POST /api/roots/{id}/files/mkdir":         `{"path":"","name":"x"}`,
		"POST /api/roots/{id}/files/rename":        `{"path":"a.txt","name":"z.txt"}`,
		"POST /api/roots/{id}/files/move":          `{"path":"a.txt","to":"deep"}`,
		"POST /api/roots/{id}/files/delete":        `{"path":"a.txt"}`,
		"POST /api/roots/{id}/trash/{tid}/restore": `{}`,
		"DELETE /api/roots/{id}/trash/{tid}":       ``,
		"POST /api/browse/mkdir":                   `{"path":"","name":"picked"}`,
		"GET /api/roots/{id}/files":                ``,
		"GET /api/roots/{id}/trash":                ``,
	}
	seen := map[Permission]bool{}
	for _, rt := range routes {
		seen[rt.Perm] = true
		body, ok := bodies[rt.Pattern]
		if !ok {
			t.Fatalf("route %q has no test body: add it here so its permission is proven", rt.Pattern)
		}
		method, pat, _ := strings.Cut(rt.Pattern, " ")
		// each route gets its own fresh share, so one allowed request cannot disturb the next case
		run := func(allow func(Permission) bool) (int, string, string) {
			g := newFsEnv(t)
			url := strings.NewReplacer("{id}", g.rootID, "{tid}", "0123456789abcdef").Replace(pat)
			before := snapshot(t, g.parent)
			g.admin.Authorizer = AuthorizerFunc(func(a Actor, p Permission) bool { return allow(p) })
			w := g.do(method, url, body, nil)
			return w.Code, w.Body.String(), before + "\n--\n" + snapshot(t, g.parent)
		}
		// only this route's permission is granted: allowed
		if code, msg, _ := run(func(p Permission) bool { return p == rt.Perm }); code == 403 {
			t.Errorf("%s: refused although its permission %q is granted: %s", rt.Pattern, rt.Perm, msg)
		}
		// everything but this route's permission is granted: forbidden, and the disk is untouched
		code, _, snaps := run(func(p Permission) bool { return p != rt.Perm })
		if code != 403 {
			t.Errorf("%s: with %q denied it answered %d, want 403", rt.Pattern, rt.Perm, code)
		}
		if parts := strings.SplitN(snaps, "\n--\n", 2); parts[0] != parts[1] {
			t.Errorf("%s: a denied request changed the disk", rt.Pattern)
		}
	}
	for _, p := range []Permission{PermFilesBrowse, PermFilesCreate, PermFilesRename, PermFilesMove, PermFilesDelete, PermFilesRestore, PermFilesPurge} {
		if !seen[p] {
			t.Errorf("no route uses %q", p)
		}
	}
	// the default is today's single administrator: everything allowed
	f2 := newFsEnv(t)
	if w := f2.do("GET", f2.url("/files"), "", nil); w.Code != 200 {
		t.Errorf("default authorizer: %d", w.Code)
	}
}

// snapshot lists every path and size below dir, so a test can tell whether the disk changed.
func snapshot(t *testing.T, dir string) string {
	t.Helper()
	var out []string
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil {
			if info, e := d.Info(); e == nil {
				out = append(out, strings.TrimPrefix(p, dir)+"|"+info.Mode().String()+"|"+itoa(info.Size()))
			}
		}
		return nil
	})
	return strings.Join(out, "\n")
}

func TestFileOperationsAreAuditedWithTheActor(t *testing.T) {
	f := newFsEnv(t)
	f.post(t, "/files/mkdir", `{"path":"","name":"new"}`)
	f.post(t, "/files/rename", `{"path":"new","name":"renamed"}`)
	f.post(t, "/files/move", `{"path":"a.txt","to":"renamed"}`)
	_, out := f.post(t, "/files/delete", `{"path":"renamed/a.txt"}`)
	tid := out["trash"].(map[string]any)["id"].(string)
	f.post(t, "/trash/"+tid+"/restore", `{}`)
	f.post(t, "/files/delete", `{"path":"renamed/a.txt"}`)
	rows, _ := f.st.ListTrash(filepath.Join(f.parent, "up"))
	f.do("DELETE", f.url("/trash/"+rows[0].ID), "", nil)
	mkLink(t, f.env, f.root, "") // an event that existed before: it records the actor too

	got := map[string]store.AuditEvent{}
	for _, a := range f.events(t) {
		got[a.Event] = a
		if a.Event != "" && a.Actor != "admin" {
			t.Errorf("%s has actor %q, want admin", a.Event, a.Actor)
		}
	}
	for ev, want := range map[string][]string{
		"file_mkdir": {"Up", "new"}, "file_rename": {"Up", "new", "renamed"}, "file_move": {"Up", "a.txt", "renamed"},
		"file_delete": {"Up", "a.txt"}, "file_restore": {"Up", "a.txt"}, "file_purge": {"Up", "a.txt"}, "link_create": {"ACME"},
	} {
		a, ok := got[ev]
		if !ok {
			t.Errorf("no %s event", ev)
			continue
		}
		for _, w := range want {
			if !strings.Contains(a.Detail, w) {
				t.Errorf("%s detail %q lacks %q", ev, a.Detail, w)
			}
		}
	}
}

func TestExpiredTrashIsPurgedEvenForARemovedShare(t *testing.T) {
	f := newFsEnv(t)
	share := filepath.Join(f.parent, "up")
	slot := func(id string) string { return filepath.Join(share, files.TrashDir, id) }
	mk := func(id string, age time.Duration) {
		os.MkdirAll(slot(id), 0o700)
		os.WriteFile(filepath.Join(slot(id), "f.txt"), []byte("x"), 0o644)
		if err := f.st.AddTrash(store.TrashRow{ID: id, RootPath: share, OrigPath: "f.txt", Name: "f.txt", Actor: "admin", DeletedAt: time.Now().Add(-age)}); err != nil {
			t.Fatal(err)
		}
	}
	mk("1111111111111111", 10*24*time.Hour)
	mk("2222222222222222", 8*24*time.Hour)
	mk("3333333333333333", time.Hour)
	// a share that was removed from the list since: its trash still expires
	gone := filepath.Join(f.parent, "gonebeyond")
	os.MkdirAll(filepath.Join(gone, files.TrashDir, "4444444444444444"), 0o700)
	f.st.AddTrash(store.TrashRow{ID: "4444444444444444", RootPath: gone, Name: "x", DeletedAt: time.Now().Add(-30 * 24 * time.Hour)})
	// a share whose folder vanished: the stale record is dropped, no error
	f.st.AddTrash(store.TrashRow{ID: "5555555555555555", RootPath: filepath.Join(f.parent, "missing"), Name: "x", DeletedAt: time.Now().Add(-30 * 24 * time.Hour)})

	n, err := PurgeExpiredTrash(context.Background(), f.st, time.Now().Add(-7*24*time.Hour))
	if err != nil || n != 4 {
		t.Fatalf("purged %d, %v", n, err)
	}
	for _, id := range []string{"1111111111111111", "2222222222222222"} {
		if _, err := os.Stat(slot(id)); err == nil {
			t.Errorf("%s is still on disk", id)
		}
	}
	if _, err := os.Stat(slot("3333333333333333")); err != nil {
		t.Error("a recent item was purged")
	}
	if _, err := os.Stat(filepath.Join(gone, files.TrashDir, "4444444444444444")); err == nil {
		t.Error("the removed share's expired trash was left behind")
	}
	if rows, _ := f.st.ListTrash(share); len(rows) != 1 || rows[0].ID != "3333333333333333" {
		t.Fatalf("rows left: %+v", rows)
	}
	var purges int
	for _, a := range f.events(t) {
		if a.Event == "file_purge" {
			purges++
			if a.Actor != "system" {
				t.Errorf("an automatic purge is done by the system, not %q", a.Actor)
			}
		}
	}
	if purges != 4 {
		t.Errorf("%d purge events, want 4", purges)
	}
}

func TestThePickerCanMakeAFolderToShare(t *testing.T) {
	// an empty volume and an image without a shell leave no other way to get a folder to share
	e := newEnv(t)
	w := e.do("POST", "/api/browse/mkdir", `{"path":"","name":"fresh"}`, nil)
	if w.Code != 201 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if st, err := os.Stat(filepath.Join(e.parent, "fresh")); err != nil || !st.IsDir() {
		t.Fatal("not created under the parent")
	}
	for name, body := range map[string]string{
		"existing": `{"path":"","name":"docs"}`, "dot": `{"path":"","name":".x"}`, "slash": `{"path":"","name":"a/b"}`,
		"outside": `{"path":"../outside","name":"x"}`, "through the escaping link": `{"path":"escape","name":"x"}`, "missing parent": `{"path":"nope","name":"x"}`,
	} {
		if w := e.do("POST", "/api/browse/mkdir", body, nil); w.Code < 400 {
			t.Errorf("%s: %d", name, w.Code)
		}
	}
	if _, err := os.Stat(filepath.Join(e.outside, "x")); err == nil {
		t.Fatal("created outside the allowed parent")
	}
}

func TestTrashItemsBelongToTheirOwnShare(t *testing.T) {
	f := newFsEnv(t)
	other := addRoot(t, f.env, "Other", "docs", false)
	_, out := f.post(t, "/files/delete", `{"path":"a.txt"}`)
	tid := out["trash"].(map[string]any)["id"].(string)
	for _, w := range []struct{ method, tail, body string }{
		{"POST", "/trash/" + tid + "/restore", `{}`},
		{"DELETE", "/trash/" + tid, ""},
	} {
		if r := f.do(w.method, "/api/roots/"+itoa(other)+w.tail, w.body, nil); r.Code != 404 {
			t.Errorf("%s %s through another share: %d, want 404", w.method, w.tail, r.Code)
		}
	}
	if _, err := os.Stat(filepath.Join(f.dir, files.TrashDir, tid, "a.txt")); err != nil {
		t.Fatal("another share's request touched the item")
	}
	if rows, _ := f.st.ListTrash(filepath.Join(f.parent, "up")); len(rows) != 1 || rows[0].ID != tid {
		t.Fatalf("a request through another share must not touch the record: %+v", rows)
	}
	var tl struct{ Items []map[string]any }
	json.Unmarshal(f.do("GET", "/api/roots/"+itoa(other)+"/trash", "", nil).Body.Bytes(), &tl)
	if len(tl.Items) != 0 {
		t.Fatalf("another share's trash is listed: %+v", tl)
	}
}

func TestRestoreConflictsKeepTheItemInTheTrash(t *testing.T) {
	f := newFsEnv(t)
	_, out := f.post(t, "/files/delete", `{"path":"a.txt"}`)
	tid := out["trash"].(map[string]any)["id"].(string)
	os.WriteFile(filepath.Join(f.dir, "a.txt"), []byte("NEW"), 0o644)
	if code, _ := f.post(t, "/trash/"+tid+"/restore", `{}`); code != 409 || f.text(t, "a.txt") != "NEW" {
		t.Fatalf("name taken: %d", code)
	}
	// ...but it can be restored somewhere else
	if code, out := f.post(t, "/trash/"+tid+"/restore", `{"to":"deep/a-back.txt"}`); code != 200 || out["path"] != "deep/a-back.txt" || f.text(t, "deep/a-back.txt") != "AAA" {
		t.Fatalf("restore elsewhere: %d %v", code, out)
	}
	// a record whose bytes are gone is dropped rather than left to mislead
	_, out = f.post(t, "/files/delete", `{"path":"b.txt"}`)
	tid = out["trash"].(map[string]any)["id"].(string)
	os.RemoveAll(filepath.Join(f.dir, files.TrashDir, tid))
	if code, _ := f.post(t, "/trash/"+tid+"/restore", `{}`); code != 404 {
		t.Fatalf("bytes gone: %d", code)
	}
	if rows, _ := f.st.ListTrash(filepath.Join(f.parent, "up")); len(rows) != 0 {
		t.Fatalf("stale record kept: %+v", rows)
	}
}
