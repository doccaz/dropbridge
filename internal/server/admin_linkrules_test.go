package server

import (
	"encoding/json"
	"strings"
	"testing"
)

type rulesView struct {
	lv
	Message      string `json:"message"`
	AllowedTypes string `json:"allowedTypes"`
	MaxFileBytes int64  `json:"maxFileBytes"`
}

func TestLinkRulesAreSetOnCreateAndChangedOnEdit(t *testing.T) {
	e := newEnv(t)
	root := addRoot(t, e, "Up", "up", false)
	w := e.do("POST", "/api/links", `{"label":"ACME","rootId":`+itoa(root)+`,"mode":"upload","message":"Upload the logs,\r\nnamed by date","allowedTypes":"LOG, .Zip tar.gz","maxFileMiB":50}`, nil)
	if w.Code != 201 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	var l rulesView
	json.Unmarshal(w.Body.Bytes(), &l)
	if l.Message != "Upload the logs,\nnamed by date" || l.AllowedTypes != ".log,.zip,.tar.gz" || l.MaxFileBytes != 50<<20 {
		t.Fatalf("%+v", l)
	}
	w = e.do("PATCH", "/api/links/"+itoa(l.ID), `{"allowedTypes":"pdf"}`, nil)
	var u rulesView
	json.Unmarshal(w.Body.Bytes(), &u)
	if w.Code != 200 || u.AllowedTypes != ".pdf" || u.Message != l.Message || u.MaxFileBytes != 50<<20 {
		t.Fatalf("a partial edit changes only what it names: %d %+v", w.Code, u)
	}
	w = e.do("PATCH", "/api/links/"+itoa(l.ID), `{"message":"","allowedTypes":"","maxFileMiB":0}`, nil)
	json.Unmarshal(w.Body.Bytes(), &u)
	if w.Code != 200 || u.Message != "" || u.AllowedTypes != "" || u.MaxFileBytes != 0 {
		t.Fatalf("clearing: %d %+v", w.Code, u)
	}
	list := e.do("GET", "/api/links", "", nil)
	if !strings.Contains(list.Body.String(), `"allowedTypes"`) || !strings.Contains(list.Body.String(), `"maxFileBytes"`) {
		t.Fatalf("the list must carry the rules for the edit form: %s", list.Body)
	}
}

func TestLinkRulesAreValidated(t *testing.T) {
	e := newEnv(t)
	root := addRoot(t, e, "Up", "up", false)
	base := `"label":"A","rootId":` + itoa(root) + `,"mode":"upload"`
	for name, extra := range map[string]string{
		"long message":  `,"message":"` + strings.Repeat("x", 2001) + `"`,
		"control char":  `,"message":"a\u0000b"`,
		"escape char":   `,"message":"a\u001b[31mred"`,
		"bad type":      `,"allowedTypes":".exe;rm -rf"`,
		"path type":     `,"allowedTypes":"../x"`,
		"star":          `,"allowedTypes":"*"`,
		"negative size": `,"maxFileMiB":-1`,
		"absurd size":   `,"maxFileMiB":99999999999`,
	} {
		if w := e.do("POST", "/api/links", `{`+base+extra+`}`, nil); w.Code != 400 {
			t.Errorf("create with %s: %d", name, w.Code)
		}
	}
	l := mkLink(t, e, root, "")
	for name, body := range map[string]string{
		"long message": `{"message":"` + strings.Repeat("x", 2001) + `"}`,
		"bad type":     `{"allowedTypes":"a b!"}`,
		"neg size":     `{"maxFileMiB":-5}`,
	} {
		if _, code, _ := patch(e, l.ID, body); code != 400 {
			t.Errorf("patch with %s: %d", name, code)
		}
	}
	// exactly 2000 characters, newlines and tabs are fine
	if w := e.do("POST", "/api/links", `{`+base+`,"message":"`+strings.Repeat("é", 1998)+`\n\t"}`, nil); w.Code != 201 {
		t.Errorf("a message at the limit: %d %s", w.Code, w.Body)
	}
}
