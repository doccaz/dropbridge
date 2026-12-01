package server

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/doccaz/dropbridge/internal/auth"
	"github.com/doccaz/dropbridge/internal/store"
)

type lv struct {
	ID          int64           `json:"id"`
	Token       string          `json:"token"`
	Mode        string          `json:"mode"`
	State       store.LinkState `json:"state"`
	RootName    string          `json:"rootName"`
	Path        string          `json:"path"`
	HasPassword bool            `json:"hasPassword"`
	RateKbps    int64           `json:"rateKbps"`
	MaxBytes    int64           `json:"maxBytes"`
	ExpiresAt   time.Time       `json:"expiresAt"`
}

func addRoot(t *testing.T, e *env, name, path string, ro bool) int64 {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"name": name, "path": path, "readOnly": ro})
	w := e.do("POST", "/api/roots", string(b), nil)
	if w.Code != 201 {
		t.Fatalf("add root: %d %s", w.Code, w.Body)
	}
	var r store.Root
	json.Unmarshal(w.Body.Bytes(), &r)
	return r.ID
}

func TestCreateLink(t *testing.T) {
	e := newEnv(t)
	id := addRoot(t, e, "Up", "up", false)
	body := `{"label":"ACME","rootId":` + itoa(id) + `,"subpath":"deep","mode":"both","password":"pw123","expiresHours":24,"maxMiB":10,"rateKbps":512}`
	w := e.do("POST", "/api/links", body, nil)
	if w.Code != 201 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), "argon2") || strings.Contains(w.Body.String(), "pw123") {
		t.Fatalf("response leaks password material: %s", w.Body)
	}
	var l lv
	json.Unmarshal(w.Body.Bytes(), &l)
	if len(l.Token) < 22 || l.Path != "/s/"+l.Token || !l.HasPassword || l.State != store.StateActive || l.RootName != "Up" ||
		l.MaxBytes != 10<<20 || l.RateKbps != 512 || time.Until(l.ExpiresAt) < 23*time.Hour {
		t.Fatalf("%+v", l)
	}
	stored, _, _ := e.st.LinkByToken(l.Token)
	if !auth.VerifyPassword(stored.PasswordHash, "pw123") || auth.VerifyPassword(stored.PasswordHash, "nope") {
		t.Fatal("stored hash must verify only the right password")
	}
	if stored.Subpath != "deep" {
		t.Fatalf("subpath %q", stored.Subpath)
	}
}

func TestCreateLinkValidation(t *testing.T) {
	e := newEnv(t)
	rw := itoa(addRoot(t, e, "Up", "up", false))
	ro := itoa(addRoot(t, e, "Docs", "docs", true))
	cases := []struct {
		name, body string
		want       int
	}{
		{"readonly root + both", `{"rootId":` + ro + `,"mode":"both"}`, 400},
		{"readonly root + upload", `{"rootId":` + ro + `,"mode":"upload"}`, 400},
		{"readonly root + download ok", `{"rootId":` + ro + `,"mode":"download"}`, 201},
		{"bad mode", `{"rootId":` + rw + `,"mode":"write"}`, 400},
		{"missing mode", `{"rootId":` + rw + `}`, 400},
		{"unknown root", `{"rootId":999,"mode":"both"}`, 400},
		{"subpath traversal", `{"rootId":` + rw + `,"mode":"both","subpath":"../docs"}`, 400},
		{"subpath missing", `{"rootId":` + rw + `,"mode":"both","subpath":"nope"}`, 400},
		{"subpath dotfile", `{"rootId":` + rw + `,"mode":"both","subpath":".hidden"}`, 400},
		{"rate too low", `{"rootId":` + rw + `,"mode":"both","rateKbps":1}`, 400},
		{"negative rate", `{"rootId":` + rw + `,"mode":"both","rateKbps":-5}`, 400},
		{"negative expiry", `{"rootId":` + rw + `,"mode":"both","expiresHours":-1}`, 400},
		{"absurd expiry", `{"rootId":` + rw + `,"mode":"both","expiresHours":99999}`, 400},
		{"negative quota", `{"rootId":` + rw + `,"mode":"both","maxMiB":-1}`, 400},
		{"long label", `{"rootId":` + rw + `,"mode":"both","label":"` + strings.Repeat("x", 101) + `"}`, 400},
		{"unknown field", `{"rootId":` + rw + `,"mode":"both","admin":true}`, 400},
		{"minimum rate ok", `{"rootId":` + rw + `,"mode":"both","rateKbps":3}`, 201},
		{"unlimited ok", `{"rootId":` + rw + `,"mode":"both"}`, 201},
	}
	for _, c := range cases {
		if w := e.do("POST", "/api/links", c.body, nil); w.Code != c.want {
			t.Errorf("%s: got %d want %d (%s)", c.name, w.Code, c.want, strings.TrimSpace(w.Body.String()))
		}
	}
	if w := e.do("POST", "/api/links", `{"rootId":`+rw+`,"mode":"both"}`, map[string]string{"Authorization": ""}); w.Code != 401 {
		t.Fatalf("unauthenticated create: %d", w.Code)
	}
}

func TestListAndRevokeLinks(t *testing.T) {
	e := newEnv(t)
	rw := itoa(addRoot(t, e, "Up", "up", false))
	w := e.do("POST", "/api/links", `{"rootId":`+rw+`,"mode":"both","label":"one"}`, nil)
	var l lv
	json.Unmarshal(w.Body.Bytes(), &l)
	var revoked []int64
	e.admin.OnRevoke = func(id int64) { revoked = append(revoked, id) }

	w = e.do("GET", "/api/links", "", nil)
	var ls []lv
	json.Unmarshal(w.Body.Bytes(), &ls)
	if w.Code != 200 || len(ls) != 1 || ls[0].Token != l.Token || ls[0].RootName != "Up" {
		t.Fatalf("list: %d %s", w.Code, w.Body)
	}
	if w := e.do("DELETE", "/api/links/"+itoa(l.ID), "", nil); w.Code != 204 {
		t.Fatalf("revoke: %d", w.Code)
	}
	if len(revoked) != 1 || revoked[0] != l.ID {
		t.Fatalf("OnRevoke not called: %v", revoked)
	}
	w = e.do("GET", "/api/links", "", nil)
	json.Unmarshal(w.Body.Bytes(), &ls)
	if ls[0].State != store.StateRevoked {
		t.Fatalf("state %s", ls[0].State)
	}
	if w := e.do("DELETE", "/api/links/999", "", nil); w.Code != 404 {
		t.Fatalf("revoke missing: %d", w.Code)
	}
	if w := e.do("DELETE", "/api/links/"+itoa(l.ID), "", map[string]string{"Authorization": ""}); w.Code != 401 {
		t.Fatalf("unauth revoke: %d", w.Code)
	}
}

func TestDeleteRootWithLinks(t *testing.T) {
	e := newEnv(t)
	rid := addRoot(t, e, "Up", "up", false)
	e.do("POST", "/api/links", `{"rootId":`+itoa(rid)+`,"mode":"both"}`, nil)
	if w := e.do("DELETE", "/api/roots/"+itoa(rid), "", nil); w.Code != 409 {
		t.Fatalf("root with links must conflict, got %d", w.Code)
	}
	if w := e.do("DELETE", "/api/roots/"+itoa(rid)+"?withLinks=1", "", nil); w.Code != 204 {
		t.Fatalf("withLinks: %d", w.Code)
	}
	if ls, _ := e.st.ListLinks(); len(ls) != 0 {
		t.Fatal("links must be removed")
	}
}
