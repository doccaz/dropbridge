package server

import (
	"encoding/json"
	"testing"
	"time"
)

type limitsView struct {
	lv
	MaxDownloads  int64 `json:"maxDownloads"`
	UsedDownloads int64 `json:"usedDownloads"`
	UsedUp        bool  `json:"usedUp"`
}

func TestTheDownloadLimitIsSetEditedAndShown(t *testing.T) {
	e := newEnv(t)
	root := addRoot(t, e, "Up", "up", false)
	w := e.do("POST", "/api/links", `{"label":"once","rootId":`+itoa(root)+`,"mode":"download","maxDownloads":1}`, nil)
	if w.Code != 201 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	var l limitsView
	json.Unmarshal(w.Body.Bytes(), &l)
	if l.MaxDownloads != 1 || l.UsedDownloads != 0 || l.UsedUp {
		t.Fatalf("%+v", l)
	}
	if _, err := e.st.ClaimDownload(l.ID, "c", "a.txt", time.Now()); err != nil {
		t.Fatal(err)
	}
	list := e.do("GET", "/api/links", "", nil)
	var all []limitsView
	json.Unmarshal(list.Body.Bytes(), &all)
	if len(all) != 1 || all[0].UsedDownloads != 1 || !all[0].UsedUp {
		t.Fatalf("a link that has served its downloads says so: %+v", all)
	}
	// raising the limit reopens it and keeps the count
	w = e.do("PATCH", "/api/links/"+itoa(l.ID), `{"maxDownloads":3}`, nil)
	var u limitsView
	json.Unmarshal(w.Body.Bytes(), &u)
	if w.Code != 200 || u.MaxDownloads != 3 || u.UsedDownloads != 1 || u.UsedUp {
		t.Fatalf("%d %+v", w.Code, u)
	}
	// 0 removes the limit
	w = e.do("PATCH", "/api/links/"+itoa(l.ID), `{"maxDownloads":0}`, nil)
	json.Unmarshal(w.Body.Bytes(), &u)
	if w.Code != 200 || u.MaxDownloads != 0 || u.UsedUp {
		t.Fatalf("%d %+v", w.Code, u)
	}
}

func TestTheCountCanNeverBeSetThroughTheAPI(t *testing.T) {
	e := newEnv(t)
	root := addRoot(t, e, "Up", "up", false)
	if w := e.do("POST", "/api/links", `{"label":"x","rootId":`+itoa(root)+`,"mode":"download","maxDownloads":2,"usedDownloads":0}`, nil); w.Code != 400 {
		t.Fatalf("create: %d", w.Code)
	}
	l := mkLink(t, e, root, `,"maxDownloads":2`)
	for _, body := range []string{`{"usedDownloads":0}`, `{"maxDownloads":2,"usedDownloads":0}`, `{"usedUp":false}`} {
		if _, code, _ := patch(e, l.ID, body); code != 400 {
			t.Errorf("%s: %d", body, code)
		}
	}
	for _, bad := range []string{`{"maxDownloads":-1}`, `{"maxDownloads":1000001}`} {
		if _, code, _ := patch(e, l.ID, bad); code != 400 {
			t.Errorf("%s: %d", bad, code)
		}
	}
	if w := e.do("POST", "/api/links", `{"label":"x","rootId":`+itoa(root)+`,"mode":"download","maxDownloads":-5}`, nil); w.Code != 400 {
		t.Fatalf("negative on create: %d", w.Code)
	}
}
