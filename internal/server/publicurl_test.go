package server

import (
	"encoding/json"
	"testing"
)

func TestNormalizePublicURL(t *testing.T) {
	ok := map[string]string{
		"https://files.example.org":       "https://files.example.org",
		"https://files.example.org/":      "https://files.example.org",
		"  https://files.example.org//  ": "https://files.example.org",
		"http://10.0.0.5:8080":            "http://10.0.0.5:8080",
		"HTTPS://Files.Example.ORG":       "https://files.example.org",
		"":                                "",
		"   ":                             "",
	}
	for in, want := range ok {
		got, err := NormalizePublicURL(in)
		if err != nil || got != want {
			t.Errorf("%q: got %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{
		"files.example.org", "ftp://files.example.org", "javascript:alert(1)", "//files.example.org", "https://",
		"https://user:pw@files.example.org", "https://files.example.org/sub", "https://files.example.org/?a=1", "https://files.example.org/#x",
		"https://exa mple.org", "https://" + string(make([]byte, 300)),
	} {
		if got, err := NormalizePublicURL(in); err == nil {
			t.Errorf("%q must be rejected, got %q", in, got)
		}
	}
}

func TestPublicURLEndpointPersistsAndAudits(t *testing.T) {
	e := newEnv(t)
	get := func() string {
		w := e.do("GET", "/api/public-url", "", nil)
		if w.Code != 200 {
			t.Fatalf("GET: %d %s", w.Code, w.Body)
		}
		var v struct{ URL string }
		json.Unmarshal(w.Body.Bytes(), &v)
		return v.URL
	}
	if got := get(); got != "" {
		t.Fatalf("default must be empty, got %q", got)
	}
	if w := e.do("PUT", "/api/public-url", `{"url":"https://files.example.org/"}`, nil); w.Code != 200 {
		t.Fatalf("PUT: %d %s", w.Code, w.Body)
	}
	if got := get(); got != "https://files.example.org" {
		t.Fatalf("stored %q", got)
	}
	for _, bad := range []string{`{"url":"files.example.org"}`, `{"url":"https://a.b/path"}`, `{"url":1}`, `{"url":"https://a.b","x":1}`, `nope`} {
		if w := e.do("PUT", "/api/public-url", bad, nil); w.Code != 400 {
			t.Errorf("%s: got %d want 400", bad, w.Code)
		}
	}
	if got := get(); got != "https://files.example.org" {
		t.Fatalf("a rejected update must leave the old value, got %q", got)
	}
	if w := e.do("PUT", "/api/public-url", `{"url":""}`, nil); w.Code != 200 || get() != "" {
		t.Fatalf("clearing failed: %d %q", w.Code, get())
	}
	var detail []string
	for _, a := range e.events(t) {
		if a.Event == "public_url" {
			detail = append(detail, a.Detail)
		}
	}
	if len(detail) != 2 {
		t.Fatalf("want a set and a clear audited, got %v", detail)
	}
	// unauthenticated requests are refused like every other admin route
	if w := e.do("GET", "/api/public-url", "", map[string]string{"Authorization": ""}); w.Code != 401 {
		t.Errorf("no token: %d", w.Code)
	}
}

func TestSeedPublicURLOnlyFillsAnUnsetValue(t *testing.T) {
	e := newEnv(t)
	st := e.admin.Store
	if err := SeedPublicURL(st, "https://files.example.org/"); err != nil {
		t.Fatal(err)
	}
	if v, _, _ := st.Setting(SettingPublicURL); v != "https://files.example.org" {
		t.Fatalf("seeded %q", v)
	}
	// the admin changes it in the UI; a later restart with the old flag must not undo that
	st.SetSetting(SettingPublicURL, "https://other.example.org")
	if err := SeedPublicURL(st, "https://files.example.org"); err != nil {
		t.Fatal(err)
	}
	if v, _, _ := st.Setting(SettingPublicURL); v != "https://other.example.org" {
		t.Fatalf("seed overwrote the admin's choice: %q", v)
	}
	// ...including an explicit clear
	st.SetSetting(SettingPublicURL, "")
	SeedPublicURL(st, "https://files.example.org")
	if v, ok, _ := st.Setting(SettingPublicURL); !ok || v != "" {
		t.Fatalf("seed overwrote an explicit clear: %q %v", v, ok)
	}
	if err := SeedPublicURL(st, "not a url"); err == nil {
		t.Fatal("an invalid flag value must be an error at startup")
	}
	if err := SeedPublicURL(st, ""); err != nil {
		t.Fatal(err)
	}
}
