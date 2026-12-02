package server

import (
	"encoding/json"
	"path/filepath"
	"testing"
)

func TestAdminDiskReportsFreeSpaceAndWarnsWhenLow(t *testing.T) {
	e := newEnv(t)
	e.admin.MinFree = 1000
	free := map[string]int64{}
	e.admin.Space = func(p string) (int64, int64) { return 10_000, free[p] }
	a, _ := e.st.AddRoot("a", filepath.Join(e.parent, "docs"), false)
	b, _ := e.st.AddRoot("b", filepath.Join(e.parent, "up"), false)
	free[a.Path], free[b.Path] = 5000, 1500 // b is within 1.5x of the margin: it still has room, so no warning yet
	type view struct {
		MinFreeBytes int64 `json:"minFreeBytes"`
		Roots        []struct {
			ID         int64 `json:"id"`
			TotalBytes int64 `json:"totalBytes"`
			FreeBytes  int64 `json:"freeBytes"`
			Low        bool  `json:"low"`
		} `json:"roots"`
	}
	get := func() view {
		w := e.do("GET", "/api/disk", "", nil)
		if w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		var v view
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	v := get()
	if v.MinFreeBytes != 1000 || len(v.Roots) != 2 || v.Roots[0].FreeBytes != 5000 || v.Roots[0].TotalBytes != 10_000 {
		t.Fatalf("%+v", v)
	}
	if v.Roots[0].Low || v.Roots[1].Low {
		t.Fatalf("both are above the margin: %+v", v)
	}
	free[b.Path] = 999 // at or under the margin: uploads are refused from here
	if v := get(); v.Roots[0].Low || !v.Roots[1].Low {
		t.Fatalf("only b is low: %+v", v)
	}
	e.admin.MinFree = 0 // guard off: nothing is "low"
	if v := get(); v.Roots[1].Low {
		t.Fatalf("with the guard off nothing is low: %+v", v)
	}
	if w := e.do("GET", "/api/disk", "", map[string]string{"Authorization": ""}); w.Code != 401 {
		t.Fatalf("needs the admin token: %d", w.Code)
	}
}

func TestAdminDiskUnknownSpaceIsNeverLow(t *testing.T) {
	e := newEnv(t)
	e.admin.MinFree = 1000
	e.admin.Space = func(string) (int64, int64) { return 0, 0 } // a stuck mount reads as 0, 0
	e.st.AddRoot("a", filepath.Join(e.parent, "docs"), false)
	w := e.do("GET", "/api/disk", "", nil)
	var v struct{ Roots []struct{ Low bool } }
	json.Unmarshal(w.Body.Bytes(), &v)
	if len(v.Roots) != 1 || v.Roots[0].Low {
		t.Fatalf("an unreadable disk must not raise an alarm: %s", w.Body)
	}
}
