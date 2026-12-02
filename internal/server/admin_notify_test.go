package server

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/doccaz/dropbridge/internal/notify"
)

func TestAdminNotifyStatusNeverShowsTheAddress(t *testing.T) {
	e := newEnv(t)
	w := e.do("GET", "/api/notify", "", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"enabled":false`) {
		t.Fatalf("off: %d %s", w.Code, w.Body)
	}
	h := newHook(t)
	n, _ := notify.New(notify.Config{URL: h.URL + "/hooks/SECRET-TOKEN-xyz", Format: "slack", Logf: func(string, ...any) {}})
	t.Cleanup(func() { n.Close(time.Second) })
	e.admin.Notify = n
	w = e.do("GET", "/api/notify", "", nil)
	var v struct {
		Enabled bool
		Format  string
	}
	json.Unmarshal(w.Body.Bytes(), &v)
	if !v.Enabled || v.Format != "slack" {
		t.Fatalf("%s", w.Body)
	}
	for _, leak := range []string{"SECRET", h.URL, "127.0.0.1", "hooks"} {
		if strings.Contains(w.Body.String(), leak) {
			t.Errorf("the status leaks %q: %s", leak, w.Body)
		}
	}
	if w := e.do("GET", "/api/notify", "", map[string]string{"Authorization": ""}); w.Code != 401 {
		t.Fatalf("needs the admin token: %d", w.Code)
	}
}

func TestAdminNotifyTestSendsAndReportsFailuresWithoutTheAddress(t *testing.T) {
	e := newEnv(t)
	if w := e.do("POST", "/api/notify/test", "", nil); w.Code != 409 {
		t.Fatalf("nothing configured: %d", w.Code)
	}
	h := newHook(t)
	n, _ := notify.New(notify.Config{URL: h.URL + "/hooks/SECRET-TOKEN-xyz", Format: "json", Logf: func(string, ...any) {}})
	t.Cleanup(func() { n.Close(time.Second) })
	e.admin.Notify = n
	if w := e.do("POST", "/api/notify/test", "", nil); w.Code != 204 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	h.waitFor(t, 1)
	if k := h.kinds(); k[0] != "test" {
		t.Fatalf("%v", k)
	}
	h.Close() // the receiver goes away
	w := e.do("POST", "/api/notify/test", "", nil)
	if w.Code != 502 || strings.Contains(w.Body.String(), "SECRET") || strings.Contains(w.Body.String(), "hooks") {
		t.Fatalf("a failure is a 502 that does not repeat the token or path: %d %s", w.Code, w.Body)
	}
	if w := e.do("POST", "/api/notify/test", "", map[string]string{"Authorization": ""}); w.Code != 401 {
		t.Fatalf("%d", w.Code)
	}
}
