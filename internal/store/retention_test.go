package store

import (
	"testing"
	"time"
)

func TestExpiredUploadsAreTheRecordedOnesOlderThanTheCutoff(t *testing.T) {
	s := open(t)
	rw := mkRoot(t, s, "rw", false)
	ro := mkRoot(t, s, "ro", true)
	l1, _ := s.CreateLink(NewLink{Token: "a", RootID: rw.ID, Subpath: "in", Mode: ModeBoth})
	l2, _ := s.CreateLink(NewLink{Token: "b", RootID: ro.ID, Mode: ModeDownload})
	now := time.Unix(1_700_000_000, 0)
	put := func(link int64, rel string, size int64, at time.Time) {
		if _, err := s.db.Exec(`INSERT INTO file_hashes(link_id, rel_path, size, sha256, created_at) VALUES(?,?,?,?,?)`, link, rel, size, "", at.Unix()); err != nil {
			t.Fatal(err)
		}
	}
	put(l1.ID, "old.bin", 10, now.Add(-40*24*time.Hour))
	put(l1.ID, "sub/older.bin", 20, now.Add(-90*24*time.Hour))
	put(l1.ID, "recent.bin", 30, now.Add(-2*24*time.Hour))
	put(l2.ID, "x.bin", 40, now.Add(-50*24*time.Hour))
	got, err := s.UploadedBefore(now.Add(-30*24*time.Hour), 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("%+v", got)
	}
	by := map[string]UploadedFile{}
	for _, g := range got {
		by[g.RelPath] = g
	}
	o := by["old.bin"]
	if o.LinkID != l1.ID || o.Size != 10 || o.RootPath != rw.Path || o.Subpath != "in" || o.ReadOnly || o.Created.Unix() != now.Add(-40*24*time.Hour).Unix() {
		t.Fatalf("%+v", o)
	}
	if !by["x.bin"].ReadOnly || by["x.bin"].RootPath != ro.Path {
		t.Fatalf("the share's read-only flag travels with the record: %+v", by["x.bin"])
	}
	if _, ok := by["recent.bin"]; ok {
		t.Fatal("a recent file is not expired")
	}
	// oldest first, and the batch size is respected
	two, _ := s.UploadedBefore(now.Add(-30*24*time.Hour), 2)
	if len(two) != 2 || two[0].RelPath != "sub/older.bin" {
		t.Fatalf("%+v", two)
	}
}

func TestOldIPAddressesAreBlankedAndNewOnesKept(t *testing.T) {
	s := open(t)
	now := time.Unix(1_700_000_000, 0)
	add := func(ev string, age time.Duration, ip string) {
		if err := s.AddAudit(AuditEvent{Time: now.Add(-age), LinkID: 1, IP: ip, Event: ev, Detail: "d", Bytes: 5, Actor: "admin"}); err != nil {
			t.Fatal(err)
		}
	}
	add("old1", 10*24*time.Hour, "203.0.113.5")
	add("old2", 8*24*time.Hour, "2001:db8::1")
	add("old-noip", 9*24*time.Hour, "")
	add("new", 1*24*time.Hour, "198.51.100.7")
	n, err := s.ForgetIPs(now.Add(-7 * 24 * time.Hour))
	if err != nil || n != 2 {
		t.Fatalf("two addresses were old enough to blank: %d %v", n, err)
	}
	all, _ := s.ListAudit(0, 100)
	for _, a := range all {
		switch a.Event {
		case "old1", "old2", "old-noip":
			if a.IP != "" {
				t.Errorf("%s still has %q", a.Event, a.IP)
			}
			if a.Detail != "d" || a.Bytes != 5 || a.Actor != "admin" || a.LinkID != 1 {
				t.Errorf("everything but the address stays: %+v", a)
			}
		case "new":
			if a.IP != "198.51.100.7" {
				t.Errorf("a recent address must be kept: %+v", a)
			}
		}
	}
	if n, _ := s.ForgetIPs(now.Add(-7 * 24 * time.Hour)); n != 0 {
		t.Fatalf("nothing left to blank: %d", n)
	}
}
