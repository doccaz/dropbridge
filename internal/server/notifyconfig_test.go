package server

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/doccaz/dropbridge/internal/notify"
)

const secretPath = "/hooks/TOP-SECRET-token-123"

func newSwitch() *notify.Switch {
	return notify.NewSwitch(notify.Config{Window: 20 * time.Millisecond, Timeout: time.Second, Logf: func(string, ...any) {}})
}

// envWithSwitch is an admin whose Notify is a real switch, as in main.go.
func envWithSwitch(t *testing.T) (*env, *notify.Switch) {
	t.Helper()
	e := newEnv(t)
	sw := newSwitch()
	t.Cleanup(func() { sw.Close(time.Second) })
	e.admin.Notify = sw
	return e, sw
}

func put(e *env, body string) (int, string) {
	w := e.do("PUT", "/api/notify", body, nil)
	return w.Code, w.Body.String()
}

func TestPutNotifySetsItTurnsNotificationsOnAndTheTestGoesToTheNewAddress(t *testing.T) {
	e, sw := envWithSwitch(t)
	h := newHook(t)
	if code, body := put(e, `{"url":"`+h.URL+secretPath+`","format":"json"}`); code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	if !sw.Enabled() {
		t.Fatal("the switch must be on right away, without a restart")
	}
	if w := e.do("POST", "/api/notify/test", "", nil); w.Code != 204 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	h.waitFor(t, 1)
	if k := h.kinds(); k[0] != "test" {
		t.Fatalf("%v", k)
	}
}

func TestNotifyAddressIsNeverReturnedLoggedOrExported(t *testing.T) {
	e, _ := envWithSwitch(t)
	h := newHook(t)
	put(e, `{"url":"`+h.URL+secretPath+`","format":"slack"}`)
	hidden := []string{"TOP-SECRET", "hooks", h.URL, "127.0.0.1"}
	check := func(what, body string) {
		t.Helper()
		for _, leak := range hidden {
			if strings.Contains(body, leak) {
				t.Errorf("%s leaks %q: %s", what, leak, body)
			}
		}
	}
	w := e.do("GET", "/api/notify", "", nil)
	check("GET /api/notify", w.Body.String())
	var v struct {
		Enabled bool
		Format  string
	}
	json.Unmarshal(w.Body.Bytes(), &v)
	if !v.Enabled || v.Format != "slack" {
		t.Fatalf("%s", w.Body)
	}
	_, body := put(e, `{"url":"`+h.URL+secretPath+`","format":"slack"}`)
	check("the PUT response", body)
	for _, path := range []string{"/api/config/export", "/api/config/export?links=0", "/api/audit", "/api/audit.csv", "/api/about"} {
		check(path, e.do("GET", path, "", nil).Body.String())
	}
	evs, err := e.st.ListAudit(0, 50)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, ev := range evs {
		check("audit row "+ev.Event, ev.Detail+ev.Event)
		if ev.Event == "notify" {
			found = true
		}
	}
	if !found {
		t.Error("changing the address must be audited")
	}
}

func TestPutNotifyRejectsBadInputWithoutEchoingItAndKeepsTheOldAddress(t *testing.T) {
	e, sw := envWithSwitch(t)
	h := newHook(t)
	put(e, `{"url":"`+h.URL+`","format":"json"}`)
	for _, bad := range []string{
		`{"url":"ftp://example.org/SECRET-xyz"}`, `{"url":"not a url SECRET-xyz"}`, `{"url":"https://a.example/SECRET-xyz","format":"pigeon"}`,
		`{"url":1}`, `{"url":"https://a.example","extra":1}`, `nope`,
	} {
		code, body := put(e, bad)
		if code != 400 {
			t.Errorf("%s: got %d want 400", bad, code)
		}
		if strings.Contains(body, "SECRET") {
			t.Errorf("%s: the error repeats the input: %s", bad, body)
		}
	}
	if !sw.Enabled() {
		t.Fatal("a rejected change must keep the old address")
	}
	if v, _, _ := e.st.Setting(SettingNotifyURL); v != h.URL {
		t.Fatal("a rejected change must not be stored")
	}
}

func TestPutNotifyNeedsTheAdminToken(t *testing.T) {
	e, sw := envWithSwitch(t)
	w := e.do("PUT", "/api/notify", `{"url":"https://a.example/x"}`, map[string]string{"Authorization": ""})
	if w.Code != 401 || sw.Enabled() {
		t.Fatalf("%d enabled=%v", w.Code, sw.Enabled())
	}
}

func TestClearingTheAddressTurnsItOffAndIsRemembered(t *testing.T) {
	e, sw := envWithSwitch(t)
	h := newHook(t)
	put(e, `{"url":"`+h.URL+`","format":"json"}`)
	if code, body := put(e, `{"url":""}`); code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	if sw.Enabled() {
		t.Fatal("still on")
	}
	if v, ok, _ := e.st.Setting(SettingNotifyURL); !ok || v != "" {
		t.Fatalf("a cleared address is stored as empty so a restart does not bring the env value back: %q %v", v, ok)
	}
	if w := e.do("POST", "/api/notify/test", "", nil); w.Code != 409 {
		t.Fatalf("off: %d", w.Code)
	}
}

func TestLoadNotifySeedsFromTheFlagOnlyWhenTheAdminNeverSetOne(t *testing.T) {
	e := newEnv(t)
	h1, h2 := newHook(t), newHook(t)

	// first start: the flag/env value becomes the setting
	sw := newSwitch()
	if err := LoadNotify(e.st, sw, h1.URL+"/one", "json"); err != nil {
		t.Fatal(err)
	}
	if !sw.Enabled() {
		t.Fatal("the env value must switch it on")
	}
	sw.Close(time.Second)

	// the admin changes it in the UI; a restart with the old env value must not undo that
	e.admin.Notify = newSwitch()
	put(e, `{"url":"`+h2.URL+`/two","format":"json"}`)
	e.admin.Notify.Close(time.Second)
	sw = newSwitch()
	if err := LoadNotify(e.st, sw, h1.URL+"/one", "json"); err != nil {
		t.Fatal(err)
	}
	sw.Notify(notify.Event{Kind: notify.FirstOpen, LinkID: 1})
	h2.waitFor(t, 1)
	if len(h1.kinds()) != 0 {
		t.Fatal("the env value overrode what the admin set")
	}
	sw.Close(time.Second)

	// the admin clears it; a restart keeps it cleared
	e.admin.Notify = newSwitch()
	put(e, `{"url":""}`)
	e.admin.Notify.Close(time.Second)
	sw = newSwitch()
	t.Cleanup(func() { sw.Close(time.Second) })
	if err := LoadNotify(e.st, sw, h1.URL+"/one", "json"); err != nil {
		t.Fatal(err)
	}
	if sw.Enabled() {
		t.Fatal("a cleared address came back from the env on restart")
	}
}

func TestLoadNotifyRejectsABadFlagButNotABadStoredValue(t *testing.T) {
	e := newEnv(t)
	if err := LoadNotify(e.st, newSwitch(), "ftp://x.example/SECRET", "json"); err == nil || strings.Contains(err.Error(), "SECRET") {
		t.Fatalf("a bad flag must fail startup without printing it: %v", err)
	}
	e.st.SetSetting(SettingNotifyURL, "garbage SECRET")
	sw := newSwitch()
	if err := LoadNotify(e.st, sw, "", "auto"); err != nil || sw.Enabled() {
		t.Fatalf("a bad stored value must leave notifications off, not stop the server: %v %v", err, sw.Enabled())
	}
}
