package server

import (
	"strings"
	"testing"

	"github.com/doccaz/dropbridge/internal/auth"
	"github.com/doccaz/dropbridge/internal/store"
)

func TestEditingALinkTakesEffectForPeopleAlreadyInside(t *testing.T) {
	e := newPenv(t, nil)
	l := e.link("tok-edit", store.ModeBoth, nil)
	c := e.client()
	c.login("tok-edit", "")
	if me := decode[meView](t, c.do("GET", "/api/me", nil, nil)); !me.CanUpload || !me.CanDownload {
		t.Fatalf("before: %+v", me)
	}
	// the admin turns the share into a download-only one
	m := store.ModeDownload
	if _, err := e.st.UpdateLink(l.ID, store.LinkUpdate{Mode: &m}); err != nil {
		t.Fatal(err)
	}
	me := decode[meView](t, c.do("GET", "/api/me", nil, nil))
	if me.CanUpload || !me.CanDownload {
		t.Fatalf("a mode change must apply to open sessions at once: %+v", me)
	}
	if w := c.json("POST", "/api/uploads", map[string]any{"path": "x.bin", "size": 10, "resumeKey": "k"}); w.Code != 403 {
		t.Fatalf("upload after the change: %d, want 403", w.Code)
	}
	if w := c.do("GET", "/api/download?path=a.txt", nil, nil); w.Code != 200 {
		t.Fatalf("download still allowed: %d", w.Code)
	}
}

func TestPuttingAPasswordOnALinkEndsSessionsThatDidNotHaveOne(t *testing.T) {
	e := newPenv(t, nil)
	l := e.link("tok-pw", store.ModeBoth, nil)
	inside := e.client()
	if w := inside.login("tok-pw", ""); w.Code != 200 {
		t.Fatal(w.Code)
	}
	if w := inside.do("GET", "/api/files", nil, nil); w.Code != 200 {
		t.Fatalf("before: %d", w.Code)
	}
	hash, _ := auth.HashPassword("s3cret")
	if _, err := e.st.UpdateLink(l.ID, store.LinkUpdate{PasswordHash: &hash}); err != nil {
		t.Fatal(err)
	}
	// "restricted" must mean restricted: the person who got in without a password is out
	if w := inside.do("GET", "/api/files", nil, nil); w.Code != 401 {
		t.Fatalf("an old session must not survive a new password: %d", w.Code)
	}
	if w := e.client().login("tok-pw", ""); w.Code == 200 {
		t.Fatalf("a new session without the password: %d", w.Code)
	}
	fresh := e.client()
	if w := fresh.login("tok-pw", "s3cret"); w.Code != 200 {
		t.Fatalf("with the password: %d %s", w.Code, w.Body)
	}
	if w := fresh.do("GET", "/api/files", nil, nil); w.Code != 200 {
		t.Fatalf("after logging in again: %d", w.Code)
	}
	// changing the password ends that session too; removing it does as well (sessions are tied to the password)
	other, _ := auth.HashPassword("different")
	e.st.UpdateLink(l.ID, store.LinkUpdate{PasswordHash: &other})
	if w := fresh.do("GET", "/api/files", nil, nil); w.Code != 401 {
		t.Fatalf("a changed password must end the session: %d", w.Code)
	}
}

func TestOtherEditsDoNotLogAnyoneOut(t *testing.T) {
	e := newPenv(t, nil)
	l := e.link("tok-keep", store.ModeBoth, nil)
	c := e.client()
	c.login("tok-keep", "")
	label, rate, quota := "New name", int64(64), int64(1<<20)
	if _, err := e.st.UpdateLink(l.ID, store.LinkUpdate{Label: &label, RateKbps: &rate, MaxBytes: &quota}); err != nil {
		t.Fatal(err)
	}
	w := c.do("GET", "/api/me", nil, nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "New name") {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}
