package server

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/doccaz/dropbridge/internal/auth"
	"github.com/doccaz/dropbridge/internal/store"
)

// source sets up an instance with a share, a protected upload link with every kind of rule, a plain link, a revoked one
// and an expired one, and returns it with the export it produces.
func source(t *testing.T) (*env, string) {
	t.Helper()
	e := newEnv(t)
	root := addRoot(t, e, "Up", "up", false)
	mk := func(body string) lv {
		w := e.do("POST", "/api/links", body, nil)
		if w.Code != 201 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		var l lv
		json.Unmarshal(w.Body.Bytes(), &l)
		return l
	}
	mk(`{"label":"ACME logs","rootId":` + itoa(root) + `,"mode":"both","password":"s3cret","expiresHours":48,"maxMiB":20,"rateKbps":512,"message":"Name files by date","allowedTypes":"log, zip","maxFileMiB":5,"maxDownloads":3,"subpath":"deep"}`)
	mk(`{"label":"plain","rootId":` + itoa(root) + `,"mode":"download"}`)
	gone := mk(`{"label":"revoked","rootId":` + itoa(root) + `,"mode":"download"}`)
	e.do("DELETE", "/api/links/"+itoa(gone.ID), "", nil)
	old := mk(`{"label":"old","rootId":` + itoa(root) + `,"mode":"download"}`)
	past := time.Now().Add(-time.Hour)
	e.st.UpdateLink(old.ID, store.LinkUpdate{ExpiresAt: &past})
	e.do("PUT", "/api/public-url", `{"url":"https://files.example.org"}`, nil)
	w := e.do("GET", "/api/config/export", "", nil)
	if w.Code != 200 {
		t.Fatalf("export: %d %s", w.Code, w.Body)
	}
	return e, w.Body.String()
}

func TestTheExportHasWhatIsNeededToRebuildAnInstance(t *testing.T) {
	_, out := source(t)
	var cf map[string]any
	if err := json.Unmarshal([]byte(out), &cf); err != nil {
		t.Fatal(err)
	}
	if cf["dropbridge"] != "config" || cf["version"].(float64) != 1 {
		t.Fatalf("%v", cf)
	}
	roots := cf["roots"].([]any)
	if len(roots) != 1 || roots[0].(map[string]any)["path"] != "up" {
		t.Fatalf("a share is saved with its path relative to the parent, so it moves to another machine: %v", roots)
	}
	links := cf["links"].([]any)
	if len(links) != 2 {
		t.Fatalf("only links that still work are exported (not the revoked one or the expired one): %d", len(links))
	}
	if strings.Contains(out, "s3cret") {
		t.Fatal("the password itself must never be in the file")
	}
	if !strings.Contains(out, "$argon2id$") {
		t.Fatal("its hash is, so the link still asks for the same password")
	}
	first := links[0].(map[string]any)
	if first["label"] != "ACME logs" || first["message"] != "Name files by date" || first["allowedTypes"] != ".log,.zip" || first["maxDownloads"].(float64) != 3 || first["subpath"] != "deep" || first["root"] != "Up" {
		t.Fatalf("%v", first)
	}
	if cf["settings"].(map[string]any)["publicUrl"] != "https://files.example.org" {
		t.Fatalf("%v", cf["settings"])
	}
	for _, banned := range []string{"usedBytes", "usedDownloads", "revoked"} {
		if strings.Contains(out, banned) {
			t.Errorf("a counter or a state is not configuration: %s", banned)
		}
	}
}

func TestTheExportCanLeaveTheLinksOut(t *testing.T) {
	e, _ := source(t)
	w := e.do("GET", "/api/config/export?links=0", "", nil)
	var cf struct {
		Roots []any `json:"roots"`
		Links []any `json:"links"`
	}
	json.Unmarshal(w.Body.Bytes(), &cf)
	if len(cf.Roots) != 1 || len(cf.Links) != 0 || strings.Contains(w.Body.String(), "token") || strings.Contains(w.Body.String(), "argon2") {
		t.Fatalf("no addresses and no hashes without the links: %s", w.Body)
	}
	if w.Header().Get("Cache-Control") != "no-store" || !strings.Contains(w.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("%v", w.Header())
	}
}

func TestAnExportRebuildsAnotherInstanceExactly(t *testing.T) {
	src, out := source(t)
	dst := newEnv(t)
	w := dst.do("POST", "/api/config/import", out, nil)
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	var rep struct {
		DryRun  bool `json:"dryRun"`
		Created struct{ Roots, Links int }
	}
	json.Unmarshal(w.Body.Bytes(), &rep)
	if rep.DryRun || rep.Created.Roots != 1 || rep.Created.Links != 2 {
		t.Fatalf("%s", w.Body)
	}
	// the customer's address and password work on the new instance
	orig, _, _ := src.st.LinkByToken(tokenOf(t, src, "ACME logs"))
	got, root, err := dst.st.LinkByToken(orig.Token)
	if err != nil {
		t.Fatalf("the same address must work: %v", err)
	}
	if got.Message != orig.Message || got.AllowedTypes != ".log,.zip" || got.MaxFileBytes != 5<<20 || got.MaxBytes != 20<<20 || got.RateKbps != 512 || got.MaxDownloads != 3 || got.Subpath != "deep" || got.Mode != store.ModeBoth || root.Name != "Up" {
		t.Fatalf("%+v", got)
	}
	if !auth.VerifyPassword(got.PasswordHash, "s3cret") || auth.VerifyPassword(got.PasswordHash, "nope") {
		t.Fatal("the password carries over")
	}
	if got.UsedBytes != 0 || got.UsedDownloads != 0 || got.State(time.Now()) != store.StateActive || time.Until(got.ExpiresAt) < 47*time.Hour {
		t.Fatalf("counters start again and the end date is kept: %+v", got)
	}
	if st, _, _ := dst.st.Setting(SettingPublicURL); st != "https://files.example.org" {
		t.Fatalf("the public address: %q", st)
	}
	// importing it again changes nothing: everything exists
	w = dst.do("POST", "/api/config/import", out, nil)
	var again struct {
		Roots   []struct{ Action string }
		Links   []struct{ Action string }
		Created struct{ Roots, Links int }
	}
	json.Unmarshal(w.Body.Bytes(), &again)
	if w.Code != 200 || again.Created.Roots != 0 || again.Created.Links != 0 {
		t.Fatalf("a second import is a no-op: %d %s", w.Code, w.Body)
	}
	for _, it := range append(append([]struct{ Action string }{}, again.Roots...), again.Links...) {
		if it.Action != "exists" {
			t.Fatalf("and it says so: everything already exists: %s", w.Body)
		}
	}
	if links, _ := dst.st.ListLinks(); len(links) != 2 {
		t.Fatalf("%d", len(links))
	}
}

func tokenOf(t *testing.T, e *env, label string) string {
	t.Helper()
	links, _ := e.st.ListLinks()
	for _, l := range links {
		if l.Label == label {
			return l.Token
		}
	}
	t.Fatalf("no link %q", label)
	return ""
}

func TestADryRunSaysWhatWouldHappenAndChangesNothing(t *testing.T) {
	_, out := source(t)
	dst := newEnv(t)
	w := dst.do("POST", "/api/config/import?dry=1", out, nil)
	var rep struct {
		DryRun bool `json:"dryRun"`
		Roots  []struct{ Name, Action string }
		Links  []struct{ Label, Action string }
	}
	json.Unmarshal(w.Body.Bytes(), &rep)
	if w.Code != 200 || !rep.DryRun || len(rep.Roots) != 1 || rep.Roots[0].Action != "create" || len(rep.Links) != 2 || rep.Links[0].Action != "create" {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if roots, _ := dst.st.ListRoots(); len(roots) != 0 {
		t.Fatal("a dry run created a share")
	}
	if links, _ := dst.st.ListLinks(); len(links) != 0 {
		t.Fatal("a dry run created a link")
	}
	if strings.Contains(w.Body.String(), "argon2") || strings.Contains(w.Body.String(), tokenOf(t, mustEnvWithLinks(t, out), "ACME logs")) {
		t.Fatal("the report must not echo tokens or hashes")
	}
}

func mustEnvWithLinks(t *testing.T, out string) *env {
	e := newEnv(t)
	if w := e.do("POST", "/api/config/import", out, nil); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	return e
}

func TestAnExpiredLinkInAFileIsSkippedNotRevived(t *testing.T) {
	_, out := source(t)
	var cf map[string]any
	json.Unmarshal([]byte(out), &cf)
	links := cf["links"].([]any)
	links[1].(map[string]any)["expiresAt"] = time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	b, _ := json.Marshal(cf)
	dst := newEnv(t)
	w := dst.do("POST", "/api/config/import", string(b), nil)
	var rep struct{ Created struct{ Roots, Links int } }
	json.Unmarshal(w.Body.Bytes(), &rep)
	if w.Code != 200 || rep.Created.Links != 1 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}

func TestNothingInvalidIsImportedAndNothingIsHalfDone(t *testing.T) {
	_, good := source(t)
	mutate := func(f func(cf map[string]any)) string {
		var cf map[string]any
		json.Unmarshal([]byte(good), &cf)
		f(cf)
		b, _ := json.Marshal(cf)
		return string(b)
	}
	link := func(cf map[string]any, k string, v any) {
		cf["links"].([]any)[0].(map[string]any)[k] = v
	}
	root := func(cf map[string]any, k string, v any) {
		cf["roots"].([]any)[0].(map[string]any)[k] = v
	}
	cases := map[string]string{
		"not json":               "{nope",
		"wrong kind":             mutate(func(cf map[string]any) { cf["dropbridge"] = "other" }),
		"newer version":          mutate(func(cf map[string]any) { cf["version"] = 2 }),
		"path leaves the share":  mutate(func(cf map[string]any) { root(cf, "path", "../outside") }),
		"absolute path":          mutate(func(cf map[string]any) { root(cf, "path", "/etc") }),
		"missing folder":         mutate(func(cf map[string]any) { root(cf, "path", "no/such/folder") }),
		"bad share name":         mutate(func(cf map[string]any) { root(cf, "name", "../x") }),
		"unknown root":           mutate(func(cf map[string]any) { link(cf, "root", "Nowhere") }),
		"token with slash":       mutate(func(cf map[string]any) { link(cf, "token", "a/b/c/d/e/f/g/h/i/j/k") }),
		"short token":            mutate(func(cf map[string]any) { link(cf, "token", "abc") }),
		"bad mode":               mutate(func(cf map[string]any) { link(cf, "mode", "admin") }),
		"password is not a hash": mutate(func(cf map[string]any) { link(cf, "passwordHash", "plaintext") }),
		"subpath escapes":        mutate(func(cf map[string]any) { link(cf, "subpath", "../..") }),
		"missing subpath":        mutate(func(cf map[string]any) { link(cf, "subpath", "nothing-here") }),
		"control chars":          mutate(func(cf map[string]any) { link(cf, "message", "a\u0000b") }),
		"bad type":               mutate(func(cf map[string]any) { link(cf, "allowedTypes", "../x;rm") }),
		"negative size":          mutate(func(cf map[string]any) { link(cf, "maxFileBytes", -1) }),
		"absurd limit":           mutate(func(cf map[string]any) { link(cf, "maxDownloads", 99999999) }),
		"bad public address":     mutate(func(cf map[string]any) { cf["settings"].(map[string]any)["publicUrl"] = "javascript:alert(1)" }),
		"bad date":               mutate(func(cf map[string]any) { link(cf, "expiresAt", "tomorrow") }),
	}
	for name, body := range cases {
		dst := newEnv(t)
		w := dst.do("POST", "/api/config/import", body, nil)
		if w.Code != 400 && w.Code != 422 {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
		if roots, _ := dst.st.ListRoots(); len(roots) != 0 {
			t.Errorf("%s: a share was created although the file is refused", name)
		}
		if links, _ := dst.st.ListLinks(); len(links) != 0 {
			t.Errorf("%s: a link was created although the file is refused", name)
		}
	}
}

func TestAReadOnlyShareKeepsItsDownloadOnlyLinks(t *testing.T) {
	_, good := source(t)
	var cf map[string]any
	json.Unmarshal([]byte(good), &cf)
	cf["roots"].([]any)[0].(map[string]any)["readOnly"] = true
	b, _ := json.Marshal(cf)
	dst := newEnv(t)
	if w := dst.do("POST", "/api/config/import", string(b), nil); w.Code != 422 {
		t.Fatalf("the both-ways link cannot live on a read-only share: %d %s", w.Code, w.Body)
	}
}

func TestExistingSettingsAreNotOverwrittenByAnImport(t *testing.T) {
	_, out := source(t)
	dst := newEnv(t)
	dst.do("PUT", "/api/public-url", `{"url":"https://mine.example.net"}`, nil)
	dst.do("POST", "/api/config/import", out, nil)
	if got, _, _ := dst.st.Setting(SettingPublicURL); got != "https://mine.example.net" {
		t.Fatalf("an address that is already set is kept: %q", got)
	}
}

func TestConfigNeedsTheAdminAndIsAudited(t *testing.T) {
	e, out := source(t)
	for _, c := range [][2]string{{"GET", "/api/config/export"}, {"POST", "/api/config/import"}} {
		if w := e.do(c[0], c[1], out, map[string]string{"Authorization": ""}); w.Code != 401 {
			t.Errorf("%s %s: %d", c[0], c[1], w.Code)
		}
	}
	if w := e.do("POST", "/api/config/import", strings.Repeat("x", 3<<20), nil); w.Code != 400 && w.Code != 413 {
		t.Errorf("a huge body: %d", w.Code)
	}
	dst := newEnv(t)
	dst.do("POST", "/api/config/import", out, nil)
	all, _ := dst.st.ListAudit(0, 50)
	var imp bool
	for _, a := range all {
		if a.Event == "config_import" {
			imp = true
			if strings.Contains(a.Detail, "argon2") {
				t.Fatalf("a hash in the log: %+v", a)
			}
		}
	}
	if !imp {
		t.Fatal("an import is an audited admin action")
	}
}
