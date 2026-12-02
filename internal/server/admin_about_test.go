package server

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/doccaz/dropbridge/internal/about"
)

func TestAboutReportsWhatIsRunning(t *testing.T) {
	e := newEnv(t)
	e.admin.About = AboutInfo{Version: "v1.2.3", Commit: "abc1234", Built: "2026-12-02T10:00:00Z"}
	w := e.do("GET", "/api/about", "", nil)
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	var got map[string]any
	json.Unmarshal(w.Body.Bytes(), &got)
	want := map[string]string{"name": "dropbridge", "version": "v1.2.3", "commit": "abc1234", "built": "2026-12-02T10:00:00Z", "license": "Apache-2.0", "repo": about.ProjectURL}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v, want %s", k, got[k], v)
		}
	}
	for _, k := range []string{"goVersion", "os", "arch", "startedAt"} {
		if s, _ := got[k].(string); s == "" {
			t.Errorf("%s is empty", k)
		}
	}
	if !strings.HasPrefix(got["goVersion"].(string), "go") {
		t.Errorf("goVersion = %v", got["goVersion"])
	}
}

func TestAboutWithoutBuildInformation(t *testing.T) {
	e := newEnv(t)
	var got map[string]any
	json.Unmarshal(e.do("GET", "/api/about", "", nil).Body.Bytes(), &got)
	if got["version"] != "dev" {
		t.Errorf("an unset version must read dev, got %v", got["version"])
	}
	if got["commit"] != "" || got["built"] != "" {
		t.Errorf("unknown commit and build time must be empty, not invented: %v %v", got["commit"], got["built"])
	}
}

func TestAboutStartTimeFollowsTheClock(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	e := newEnv(t)
	e.admin.startedAt = now
	var got map[string]any
	json.Unmarshal(e.do("GET", "/api/about", "", nil).Body.Bytes(), &got)
	if got["startedAt"] != "2026-12-02T12:00:00Z" {
		t.Errorf("startedAt = %v", got["startedAt"])
	}
}

func TestLicencesServedAsPlainTextToTheAdminOnly(t *testing.T) {
	e := newEnv(t)
	w := e.do("GET", "/api/about/licenses", "", nil)
	if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/plain") {
		t.Fatalf("%d %q", w.Code, w.Header().Get("Content-Type"))
	}
	body := w.Body.String()
	for _, want := range []string{about.ProjectURL, "Apache License", "modernc.org/sqlite", "golang.org/x/crypto"} {
		if !strings.Contains(body, want) {
			t.Errorf("licence text lacks %q", want)
		}
	}
	if w := e.do("GET", "/api/about/licenses", "", map[string]string{"Authorization": ""}); w.Code != 401 {
		t.Errorf("no token: %d", w.Code)
	}
	if w := e.do("GET", "/api/about", "", map[string]string{"Authorization": ""}); w.Code != 401 {
		t.Errorf("about without a token: %d", w.Code)
	}
}
