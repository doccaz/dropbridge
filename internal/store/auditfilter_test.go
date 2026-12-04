package store

import (
	"testing"
	"time"
)

func seedAudit(t *testing.T, s *Store) time.Time {
	t.Helper()
	base := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	add := func(day int, link int64, ev, detail string) {
		if err := s.AddAudit(AuditEvent{Time: base.Add(time.Duration(day) * 24 * time.Hour), LinkID: link, IP: "203.0.113.1", Event: ev, Detail: detail, Bytes: 7, Actor: ""}); err != nil {
			t.Fatal(err)
		}
	}
	add(0, 1, "upload_complete", "report-2026.pdf")
	add(0, 2, "upload_complete", "100% done_final.zip")
	add(1, 1, "download", "report-2026.pdf")
	add(2, 2, "password_fail", "")
	add(3, 0, "root_add", "docs")
	add(4, 1, "upload_complete", "Notes.TXT")
	return base
}

func ids(evs []AuditEvent) []string {
	var out []string
	for _, e := range evs {
		out = append(out, e.Event+":"+e.Detail)
	}
	return out
}

func TestAuditCanBeFilteredByLinkEventAndDate(t *testing.T) {
	s := open(t)
	base := seedAudit(t, s)
	q := func(f AuditFilter) []AuditEvent {
		t.Helper()
		out, err := s.QueryAudit(f, 0, 100)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if got := q(AuditFilter{}); len(got) != 6 || got[0].Detail != "Notes.TXT" {
		t.Fatalf("no filter is everything, newest first: %v", ids(got))
	}
	if got := q(AuditFilter{LinkID: 1}); len(got) != 3 {
		t.Fatalf("link 1: %v", ids(got))
	}
	if got := q(AuditFilter{Event: "upload_complete"}); len(got) != 3 {
		t.Fatalf("event: %v", ids(got))
	}
	if got := q(AuditFilter{LinkID: 1, Event: "upload_complete"}); len(got) != 2 {
		t.Fatalf("link and event together: %v", ids(got))
	}
	// the dates are inclusive of the whole day at both ends
	if got := q(AuditFilter{From: base.Add(24 * time.Hour), To: base.Add(2 * 24 * time.Hour)}); len(got) != 2 {
		t.Fatalf("days 1 to 2: %v", ids(got))
	}
	if got := q(AuditFilter{From: base.Add(5 * 24 * time.Hour)}); len(got) != 0 {
		t.Fatalf("%v", ids(got))
	}
	if got := q(AuditFilter{To: base.Add(-24 * time.Hour)}); len(got) != 0 {
		t.Fatalf("%v", ids(got))
	}
}

func TestAuditSearchIsPlainTextNotAPattern(t *testing.T) {
	s := open(t)
	seedAudit(t, s)
	q := func(text string) []string {
		out, err := s.QueryAudit(AuditFilter{Text: text}, 0, 100)
		if err != nil {
			t.Fatal(err)
		}
		return ids(out)
	}
	if got := q("REPORT"); len(got) != 2 {
		t.Fatalf("case does not matter: %v", got)
	}
	if got := q("100%"); len(got) != 1 {
		t.Fatalf("a percent sign is a percent sign, not 'anything': %v", got)
	}
	if got := q("done_final"); len(got) != 1 {
		t.Fatalf("%v", got)
	}
	if got := q("%"); len(got) != 1 {
		t.Fatalf("a lone %% matches only text that has one: %v", got)
	}
	if got := q("_"); len(got) != 1 {
		t.Fatalf("a lone _ matches only text that has one: %v", got)
	}
	if got := q(`\`); len(got) != 0 {
		t.Fatalf("%v", got)
	}
	if got := q("nothing like this"); len(got) != 0 {
		t.Fatalf("%v", got)
	}
}

func TestAFilteredPageContinuesWhereTheLastEnded(t *testing.T) {
	s := open(t)
	seedAudit(t, s)
	f := AuditFilter{Event: "upload_complete"}
	first, _ := s.QueryAudit(f, 0, 2)
	if len(first) != 2 {
		t.Fatalf("%v", ids(first))
	}
	rest, _ := s.QueryAudit(f, first[1].ID, 2)
	if len(rest) != 1 || rest[0].Detail != "report-2026.pdf" {
		t.Fatalf("%v", ids(rest))
	}
}
