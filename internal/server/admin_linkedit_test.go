package server

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/doccaz/dropbridge/internal/auth"
	"github.com/doccaz/dropbridge/internal/store"
)

func mkLink(t *testing.T, e *env, root int64, extra string) lv {
	return mkLinkMode(t, e, root, "both", extra)
}

func mkLinkMode(t *testing.T, e *env, root int64, mode, extra string) lv {
	t.Helper()
	w := e.do("POST", "/api/links", `{"label":"ACME","rootId":`+itoa(root)+`,"mode":"`+mode+`"`+extra+`}`, nil)
	if w.Code != 201 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	var l lv
	json.Unmarshal(w.Body.Bytes(), &l)
	return l
}

func patch(e *env, id int64, body string) (lv, int, string) {
	w := e.do("PATCH", "/api/links/"+itoa(id), body, nil)
	var l lv
	json.Unmarshal(w.Body.Bytes(), &l)
	return l, w.Code, w.Body.String()
}

func TestEditLinkMakesAPublicShareRestrictedAndSlower(t *testing.T) {
	e := newEnv(t)
	root := addRoot(t, e, "Up", "up", false)
	l := mkLink(t, e, root, "")

	got, code, body := patch(e, l.ID, `{"mode":"download","password":"s3cret","rateKbps":128,"label":"ACME logs","expiresHours":2,"maxMiB":5}`)
	if code != 200 {
		t.Fatalf("patch: %d %s", code, body)
	}
	if strings.Contains(body, "s3cret") || strings.Contains(body, "argon2") {
		t.Fatalf("response leaks password material: %s", body)
	}
	if got.Mode != "download" || !got.HasPassword || got.RateKbps != 128 || got.MaxBytes != 5<<20 || time.Until(got.ExpiresAt) < time.Hour+50*time.Minute || got.Token != l.Token || got.Path != l.Path {
		t.Fatalf("view: %+v", got)
	}
	stored, _, _ := e.st.LinkByID(l.ID)
	if stored.Label != "ACME logs" || !auth.VerifyPassword(stored.PasswordHash, "s3cret") || auth.VerifyPassword(stored.PasswordHash, "nope") {
		t.Fatalf("stored: %+v", stored)
	}

	// untouched fields stay: only the quota changes here
	got, code, _ = patch(e, l.ID, `{"maxMiB":0}`)
	if code != 200 || got.MaxBytes != 0 || got.Mode != "download" || got.RateKbps != 128 || !got.HasPassword {
		t.Fatalf("partial: %d %+v", code, got)
	}

	// back to public, no expiry, no limit
	got, code, _ = patch(e, l.ID, `{"mode":"both","clearPassword":true,"expiresHours":0,"rateKbps":0}`)
	if code != 200 || got.HasPassword || !got.ExpiresAt.IsZero() || got.RateKbps != 0 || got.Mode != "both" {
		t.Fatalf("restore: %d %+v", code, got)
	}
}

func TestEditLinkValidation(t *testing.T) {
	e := newEnv(t)
	rw := addRoot(t, e, "Up", "up", false)
	ro := addRoot(t, e, "Docs", "docs", true)
	l := mkLink(t, e, rw, "")
	lro := mkLinkMode(t, e, ro, "download", "")
	cases := []struct {
		name, body string
		id         int64
		want       int
	}{
		{"empty body", `{}`, l.ID, 400},
		{"unknown field", `{"rootId":2}`, l.ID, 400},
		{"not json", `nope`, l.ID, 400},
		{"bad mode", `{"mode":"write"}`, l.ID, 400},
		{"negative expiry", `{"expiresHours":-1}`, l.ID, 400},
		{"absurd expiry", `{"expiresHours":999999}`, l.ID, 400},
		{"negative rate", `{"rateKbps":-5}`, l.ID, 400},
		{"negative quota", `{"maxMiB":-1}`, l.ID, 400},
		{"long label", `{"label":"` + strings.Repeat("x", 101) + `"}`, l.ID, 400},
		{"long password", `{"password":"` + strings.Repeat("x", 201) + `"}`, l.ID, 400},
		{"set and clear the password", `{"password":"a","clearPassword":true}`, l.ID, 400},
		{"empty password is not 'remove'", `{"password":""}`, l.ID, 400},
		{"read-only folder stays download-only", `{"mode":"both"}`, lro.ID, 400},
		{"unknown link", `{"label":"x"}`, 9999, 404},
	}
	for _, c := range cases {
		if _, code, body := patch(e, c.id, c.body); code != c.want {
			t.Errorf("%s: got %d (%s), want %d", c.name, code, strings.TrimSpace(body), c.want)
		}
	}
	if w := e.do("PATCH", "/api/links/abc", `{"label":"x"}`, nil); w.Code != 400 {
		t.Errorf("bad id: %d", w.Code)
	}
	if w := e.do("PATCH", "/api/links/"+itoa(l.ID), `{"label":"x"}`, map[string]string{"Authorization": ""}); w.Code != 401 {
		t.Errorf("no token: %d", w.Code)
	}
	stored, _, _ := e.st.LinkByID(l.ID)
	if stored.Label != "ACME" || stored.Mode != store.ModeBoth || stored.HasPassword {
		t.Fatalf("a rejected edit must change nothing: %+v", stored)
	}
	// revoked links stay revoked
	e.do("DELETE", "/api/links/"+itoa(l.ID), "", nil)
	if _, code, _ := patch(e, l.ID, `{"label":"x"}`); code != 409 {
		t.Errorf("revoked: %d, want 409", code)
	}
}

func TestEditLinkIsAuditedWithoutSecrets(t *testing.T) {
	e := newEnv(t)
	root := addRoot(t, e, "Up", "up", false)
	l := mkLink(t, e, root, "")
	patch(e, l.ID, `{"mode":"download","password":"s3cret","rateKbps":64}`)
	var found store.AuditEvent
	for _, a := range e.events(t) {
		if a.Event == "link_update" {
			found = a
		}
		if strings.Contains(a.Detail, "s3cret") || strings.Contains(a.Detail, l.Token) {
			t.Fatalf("audit leaks a secret: %+v", a)
		}
	}
	if found.LinkID != l.ID {
		t.Fatalf("no link_update event for the link: %+v", found)
	}
	for _, want := range []string{"mode", "password", "rate"} {
		if !strings.Contains(found.Detail, want) {
			t.Errorf("detail %q does not say what changed (%s)", found.Detail, want)
		}
	}
	if strings.Contains(found.Detail, "quota") {
		t.Errorf("detail lists a field that was not changed: %q", found.Detail)
	}
}
