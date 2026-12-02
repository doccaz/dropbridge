package store

import (
	"fmt"
	"testing"
	"time"
)

func TestAuditAddAndList(t *testing.T) {
	s := open(t)
	base := time.Unix(1_700_000_000, 0)
	for i := 0; i < 5; i++ {
		if err := s.AddAudit(AuditEvent{Time: base.Add(time.Duration(i) * time.Second), LinkID: int64(i % 2), IP: "203.0.113.7",
			Event: "download", Detail: fmt.Sprintf("file%d.bin", i), Bytes: int64(i)}); err != nil {
			t.Fatal(err)
		}
	}
	all, err := s.ListAudit(0, 100)
	if err != nil || len(all) != 5 {
		t.Fatalf("list: %v %v", len(all), err)
	}
	if all[0].Detail != "file4.bin" || all[4].Detail != "file0.bin" {
		t.Fatalf("must be newest first, got %q ... %q", all[0].Detail, all[4].Detail)
	}
	if !all[0].Time.Equal(base.Add(4*time.Second)) || all[0].IP != "203.0.113.7" || all[0].Bytes != 4 || all[0].LinkID != 0 {
		t.Fatalf("fields not round-tripped: %+v", all[0])
	}
	// paging: before=<id of the 3rd newest> returns only older rows
	page, _ := s.ListAudit(all[2].ID, 100)
	if len(page) != 2 || page[0].Detail != "file1.bin" {
		t.Fatalf("paging wrong: %+v", page)
	}
	if lim, _ := s.ListAudit(0, 2); len(lim) != 2 {
		t.Fatalf("limit ignored: %d", len(lim))
	}
}

func TestAuditSurvivesLinkDeletion(t *testing.T) {
	s := open(t)
	if err := s.AddAudit(AuditEvent{Time: time.Now(), LinkID: 999, Event: "download"}); err != nil {
		t.Fatalf("an audit row must not require the link to exist (links get deleted): %v", err)
	}
}

func TestAuditTrim(t *testing.T) {
	s := open(t)
	for i := 0; i < 20; i++ {
		s.AddAudit(AuditEvent{Time: time.Now(), Event: "e", Detail: fmt.Sprint(i)})
	}
	if err := s.TrimAudit(8); err != nil {
		t.Fatal(err)
	}
	all, _ := s.ListAudit(0, 100)
	if len(all) != 8 || all[0].Detail != "19" || all[7].Detail != "12" {
		t.Fatalf("trim must keep the newest 8, got %d (%v..%v)", len(all), all[0].Detail, all[len(all)-1].Detail)
	}
}

func TestAuditLimitsFieldLength(t *testing.T) {
	s := open(t)
	long := make([]byte, 5000)
	for i := range long {
		long[i] = 'a'
	}
	s.AddAudit(AuditEvent{Time: time.Now(), Event: "upload_complete", Detail: string(long)})
	all, _ := s.ListAudit(0, 1)
	if len(all[0].Detail) > 512 {
		t.Fatalf("detail must be capped (customer controlled), got %d", len(all[0].Detail))
	}
}

func TestAuditRecordsWhoDidIt(t *testing.T) {
	s := open(t)
	if err := s.AddAudit(AuditEvent{Time: time.Unix(1_700_000_000, 0), Event: "file_delete", Actor: "admin", Detail: "docs: a.txt"}); err != nil {
		t.Fatal(err)
	}
	if err := s.AddAudit(AuditEvent{Time: time.Unix(1_700_000_001, 0), Event: "download", IP: "203.0.113.7"}); err != nil { // a customer: no actor
		t.Fatal(err)
	}
	got, _ := s.ListAudit(0, 10)
	if got[1].Actor != "admin" || got[0].Actor != "" {
		t.Fatalf("actors: %+v", got)
	}
	long := make([]byte, 300)
	for i := range long {
		long[i] = 'x'
	}
	s.AddAudit(AuditEvent{Time: time.Now(), Event: "x", Actor: string(long)})
	got, _ = s.ListAudit(0, 1)
	if len(got[0].Actor) > 64 {
		t.Fatalf("an actor name is not free text: %d bytes stored", len(got[0].Actor))
	}
}
