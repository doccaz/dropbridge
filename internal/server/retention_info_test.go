package server

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/doccaz/dropbridge/internal/store"
)

func TestTheCustomerIsToldHowLongUploadsAreKept(t *testing.T) {
	e := newPenv(t, func(c *PublicConfig) { c.DeleteUploadsAfter = 30*24*time.Hour + time.Hour })
	e.link("up", store.ModeBoth, nil)
	e.link("down", store.ModeDownload, nil)
	e.link("only-up", store.ModeUpload, nil)
	if w := e.client().login("up", ""); !strings.Contains(w.Body.String(), `"deleteAfterDays":31`) {
		t.Fatalf("a part of a day counts as a whole day, so the customer is never promised more than they get: %s", w.Body)
	}
	if w := e.client().login("only-up", ""); !strings.Contains(w.Body.String(), `"deleteAfterDays":31`) {
		t.Fatalf("%s", w.Body)
	}
	if w := e.client().login("down", ""); !strings.Contains(w.Body.String(), `"deleteAfterDays":0`) {
		t.Fatalf("a download-only link takes no uploads, so there is nothing to tell: %s", w.Body)
	}
	off := newPenv(t, nil)
	off.link("up", store.ModeBoth, nil)
	if w := off.client().login("up", ""); !strings.Contains(w.Body.String(), `"deleteAfterDays":0`) {
		t.Fatalf("%s", w.Body)
	}
}

func TestTheAdminSeesWhatRetentionIsSetTo(t *testing.T) {
	e := newEnv(t)
	get := func() map[string]any {
		w := e.do("GET", "/api/retention", "", nil)
		if w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		var m map[string]any
		json.Unmarshal(w.Body.Bytes(), &m)
		return m
	}
	m := get()
	if m["uploadsAfterHours"].(float64) != 0 || m["ipsAfterHours"].(float64) != 0 || m["dryRun"].(bool) {
		t.Fatalf("off: %v", m)
	}
	e.admin.DeleteUploadsAfter, e.admin.ForgetIPsAfter, e.admin.RetentionDryRun = 720*time.Hour, 168*time.Hour, true
	m = get()
	if m["uploadsAfterHours"].(float64) != 720 || m["ipsAfterHours"].(float64) != 168 || !m["dryRun"].(bool) {
		t.Fatalf("%v", m)
	}
	e.admin.DeleteUploadsAfter, e.admin.ForgetIPsAfter = 90*time.Second, 61*time.Minute
	if m = get(); m["uploadsAfterHours"].(float64) != 1 || m["ipsAfterHours"].(float64) != 2 {
		t.Fatalf("a setting that is on must never read as off: %v", m)
	}
	if w := e.do("GET", "/api/retention", "", map[string]string{"Authorization": ""}); w.Code != 401 {
		t.Fatalf("needs the admin token: %d", w.Code)
	}
}
