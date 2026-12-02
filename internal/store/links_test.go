package store

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func mkRoot(t *testing.T, s *Store, name string, ro bool) Root {
	t.Helper()
	r, err := s.AddRoot(name, "/data/"+name, ro)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestCreateAndLookupLink(t *testing.T) {
	s := open(t)
	r := mkRoot(t, s, "docs", false)
	l, err := s.CreateLink(NewLink{Token: "tok1", Label: "ACME", RootID: r.ID, Subpath: "in", Mode: ModeBoth, MaxBytes: 100, RateKbps: 512})
	if err != nil || l.ID == 0 {
		t.Fatalf("create: %+v %v", l, err)
	}
	got, root, err := s.LinkByToken("tok1")
	if err != nil || got.ID != l.ID || got.Subpath != "in" || got.Mode != ModeBoth || root.ID != r.ID || got.RateKbps != 512 {
		t.Fatalf("lookup: %+v %+v %v", got, root, err)
	}
	if _, _, err := s.LinkByToken("nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown token: %v", err)
	}
	if _, err := s.CreateLink(NewLink{Token: "tok1", RootID: r.ID, Mode: ModeDownload}); !errors.Is(err, ErrExists) {
		t.Fatalf("duplicate token: %v", err)
	}
	if _, err := s.CreateLink(NewLink{Token: "x", RootID: 999, Mode: ModeDownload}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing root: %v", err)
	}
	if _, err := s.CreateLink(NewLink{Token: "y", RootID: r.ID, Mode: "write"}); !errors.Is(err, ErrBadMode) {
		t.Fatalf("bad mode: %v", err)
	}
}

func TestLinkModeCannotExceedRootPermission(t *testing.T) {
	s := open(t)
	ro := mkRoot(t, s, "ro", true)
	for _, m := range []Mode{ModeUpload, ModeBoth} {
		if _, err := s.CreateLink(NewLink{Token: "t" + string(m), RootID: ro.ID, Mode: m}); !errors.Is(err, ErrModeNotAllowed) {
			t.Errorf("mode %s on read-only root: got %v want ErrModeNotAllowed", m, err)
		}
	}
	if _, err := s.CreateLink(NewLink{Token: "dl", RootID: ro.ID, Mode: ModeDownload}); err != nil {
		t.Fatalf("download on read-only root must work: %v", err)
	}
}

func TestEffectiveModeTracksRootFlag(t *testing.T) {
	cases := []struct {
		mode     Mode
		readOnly bool
		wantUp   bool
		wantDown bool
	}{
		{ModeBoth, false, true, true},
		{ModeBoth, true, false, true}, // root became read-only after link creation
		{ModeUpload, false, true, false},
		{ModeUpload, true, false, false},
		{ModeDownload, false, false, true},
		{ModeDownload, true, false, true},
	}
	for _, c := range cases {
		l, r := Link{Mode: c.mode}, Root{ReadOnly: c.readOnly}
		if l.CanUpload(r) != c.wantUp || l.CanDownload(r) != c.wantDown {
			t.Errorf("mode=%s ro=%v: up=%v down=%v want up=%v down=%v", c.mode, c.readOnly, l.CanUpload(r), l.CanDownload(r), c.wantUp, c.wantDown)
		}
	}
}

func TestLinkState(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	cases := []struct {
		name string
		l    Link
		want LinkState
	}{
		{"active", Link{}, StateActive},
		{"active future expiry", Link{ExpiresAt: now.Add(time.Hour)}, StateActive},
		{"expired", Link{ExpiresAt: now.Add(-time.Second)}, StateExpired},
		{"expires exactly now", Link{ExpiresAt: now}, StateExpired},
		{"revoked", Link{Revoked: true}, StateRevoked},
		{"revoked beats expired", Link{Revoked: true, ExpiresAt: now.Add(-time.Hour)}, StateRevoked},
	}
	for _, c := range cases {
		if got := c.l.State(now); got != c.want {
			t.Errorf("%s: got %s want %s", c.name, got, c.want)
		}
	}
}

func TestRevokeAndList(t *testing.T) {
	s := open(t)
	r := mkRoot(t, s, "docs", false)
	l, _ := s.CreateLink(NewLink{Token: "a", RootID: r.ID, Mode: ModeBoth})
	s.CreateLink(NewLink{Token: "b", RootID: r.ID, Mode: ModeDownload})
	if err := s.RevokeLink(l.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.RevokeLink(9999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("revoke missing: %v", err)
	}
	got, _, _ := s.LinkByToken("a")
	if !got.Revoked {
		t.Fatal("link must be marked revoked")
	}
	ls, err := s.ListLinks()
	if err != nil || len(ls) != 2 {
		t.Fatalf("list: %+v %v", ls, err)
	}
}

func TestQuotaReservation(t *testing.T) {
	s := open(t)
	r := mkRoot(t, s, "docs", false)
	l, _ := s.CreateLink(NewLink{Token: "q", RootID: r.ID, Mode: ModeUpload, MaxBytes: 100})
	if err := s.ReserveBytes(l.ID, 60); err != nil {
		t.Fatal(err)
	}
	if err := s.ReserveBytes(l.ID, 41); !errors.Is(err, ErrQuota) {
		t.Fatalf("over quota: %v", err)
	}
	if err := s.ReserveBytes(l.ID, 40); err != nil { // exactly fills it
		t.Fatalf("exact fit: %v", err)
	}
	if err := s.ReleaseBytes(l.ID, 60); err != nil {
		t.Fatal(err)
	}
	if err := s.ReserveBytes(l.ID, 60); err != nil {
		t.Fatalf("after release: %v", err)
	}
	// unlimited link
	u, _ := s.CreateLink(NewLink{Token: "u", RootID: r.ID, Mode: ModeUpload})
	if err := s.ReserveBytes(u.ID, 1<<40); err != nil {
		t.Fatalf("unlimited: %v", err)
	}
	// release never goes negative
	s.ReleaseBytes(u.ID, 1<<50)
	got, _, _ := s.LinkByToken("u")
	if got.UsedBytes != 0 {
		t.Fatalf("used=%d want 0", got.UsedBytes)
	}
}

func TestRootDeleteBlockedByLinks(t *testing.T) {
	s := open(t)
	r := mkRoot(t, s, "docs", false)
	s.CreateLink(NewLink{Token: "a", RootID: r.ID, Mode: ModeBoth})
	if err := s.DeleteRoot(r.ID); !errors.Is(err, ErrInUse) {
		t.Fatalf("want ErrInUse, got %v", err)
	}
	if err := s.DeleteRootAndLinks(r.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.LinkByToken("a"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("links must be gone: %v", err)
	}
	if roots, _ := s.ListRoots(); len(roots) != 0 {
		t.Fatal("root must be gone")
	}
}

func TestLinkByIDReflectsRootChanges(t *testing.T) {
	s := open(t)
	r := mkRoot(t, s, "docs", false)
	l, _ := s.CreateLink(NewLink{Token: "a", RootID: r.ID, Mode: ModeBoth})
	got, root, err := s.LinkByID(l.ID)
	if err != nil || got.Token != "a" || root.ID != r.ID {
		t.Fatalf("%+v %+v %v", got, root, err)
	}
	if _, _, err := s.LinkByID(999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
	if _, err := s.db.Exec(`UPDATE roots SET read_only=1 WHERE id=?`, r.ID); err != nil {
		t.Fatal(err)
	}
	got, root, _ = s.LinkByID(l.ID)
	if got.CanUpload(root) || !got.CanDownload(root) {
		t.Fatal("a root turned read-only must block uploads for existing links")
	}
}

func strp(s string) *string        { return &s }
func i64p(n int64) *int64          { return &n }
func modep(m Mode) *Mode           { return &m }
func timep(t time.Time) *time.Time { return &t }

func TestUpdateLinkChangesOnlyWhatIsGiven(t *testing.T) {
	s := open(t)
	r := mkRoot(t, s, "docs", false)
	l, _ := s.CreateLink(NewLink{Token: "tok1", Label: "ACME", RootID: r.ID, Subpath: "in", Mode: ModeBoth, MaxBytes: 100, RateKbps: 512, PasswordHash: "h1"})

	got, err := s.UpdateLink(l.ID, LinkUpdate{Mode: modep(ModeDownload), RateKbps: i64p(64)})
	if err != nil {
		t.Fatal(err)
	}
	if got.Mode != ModeDownload || got.RateKbps != 64 || got.Label != "ACME" || got.MaxBytes != 100 || got.PasswordHash != "h1" || got.Token != "tok1" || got.Subpath != "in" {
		t.Fatalf("partial update touched other fields: %+v", got)
	}
	again, _, _ := s.LinkByID(l.ID)
	if again.Mode != ModeDownload || again.RateKbps != 64 {
		t.Fatalf("not persisted: %+v", again)
	}

	// every field, including clearing the password and the expiry
	exp := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	got, err = s.UpdateLink(l.ID, LinkUpdate{Label: strp("Renamed"), Mode: modep(ModeUpload), PasswordHash: strp(""), ExpiresAt: timep(exp), MaxBytes: i64p(0), RateKbps: i64p(0)})
	if err != nil || got.Label != "Renamed" || got.Mode != ModeUpload || got.HasPassword || !got.ExpiresAt.Equal(exp) || got.MaxBytes != 0 || got.RateKbps != 0 {
		t.Fatalf("full update: %+v %v", got, err)
	}
	got, _ = s.UpdateLink(l.ID, LinkUpdate{ExpiresAt: timep(time.Time{})})
	if !got.ExpiresAt.IsZero() {
		t.Fatalf("expiry not cleared: %v", got.ExpiresAt)
	}
	// used bytes are the server's, not the admin's
	if got.UsedBytes != 0 {
		t.Fatal("used bytes changed")
	}
}

func TestUpdateLinkRefusesWhatCreateRefuses(t *testing.T) {
	s := open(t)
	rw := mkRoot(t, s, "rw", false)
	ro := mkRoot(t, s, "ro", true)
	l, _ := s.CreateLink(NewLink{Token: "a", RootID: rw.ID, Mode: ModeBoth})
	lro, _ := s.CreateLink(NewLink{Token: "b", RootID: ro.ID, Mode: ModeDownload})
	if _, err := s.UpdateLink(lro.ID, LinkUpdate{Mode: modep(ModeBoth)}); !errors.Is(err, ErrModeNotAllowed) {
		t.Fatalf("read-only folder must stay download-only: %v", err)
	}
	if _, err := s.UpdateLink(l.ID, LinkUpdate{Mode: modep("write")}); !errors.Is(err, ErrBadMode) {
		t.Fatalf("bad mode: %v", err)
	}
	if _, err := s.UpdateLink(999, LinkUpdate{Label: strp("x")}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown link: %v", err)
	}
	if err := s.RevokeLink(l.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateLink(l.ID, LinkUpdate{Label: strp("x")}); !errors.Is(err, ErrRevoked) {
		t.Fatalf("a revoked link cannot be edited back to life: %v", err)
	}
	after, _, _ := s.LinkByID(lro.ID)
	if after.Mode != ModeDownload {
		t.Fatalf("a refused update must change nothing: %+v", after)
	}
}

func TestMarkOpenedIsTrueExactlyOnce(t *testing.T) {
	s := open(t)
	r := mkRoot(t, s, "docs", false)
	l, _ := s.CreateLink(NewLink{Token: "t1", RootID: r.ID, Mode: ModeBoth})
	other, _ := s.CreateLink(NewLink{Token: "t2", RootID: r.ID, Mode: ModeBoth})
	var firsts int32
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ { // parallel first visits: only one may be "first"
		wg.Add(1)
		go func() {
			defer wg.Done()
			if first, err := s.MarkOpened(l.ID, time.Unix(1_700_000_000, 0)); err != nil {
				t.Error(err)
			} else if first {
				atomic.AddInt32(&firsts, 1)
			}
		}()
	}
	wg.Wait()
	if firsts != 1 {
		t.Fatalf("%d callers were told they were first", firsts)
	}
	if first, _ := s.MarkOpened(other.ID, time.Unix(1_700_000_001, 0)); !first {
		t.Fatal("another link has its own first visit")
	}
	if first, _ := s.MarkOpened(l.ID, time.Unix(1_700_000_002, 0)); first {
		t.Fatal("it is persistent: a later visit is not the first")
	}
}

func TestMigrationV6DoesNotAnnounceOldLinksAsNew(t *testing.T) {
	// a link that was opened before the upgrade must not report "first opened" again afterwards
	s := open(t)
	r := mkRoot(t, s, "docs", false)
	l, _ := s.CreateLink(NewLink{Token: "t1", RootID: r.ID, Mode: ModeBoth})
	s.AddAudit(AuditEvent{Time: time.Unix(1_600_000_000, 0), LinkID: l.ID, Event: "session_start"})
	s.db.Exec(`UPDATE links SET opened_at=0`)
	if err := backfillOpened(s.db); err != nil {
		t.Fatal(err)
	}
	if first, _ := s.MarkOpened(l.ID, time.Now()); first {
		t.Fatal("this link was opened before")
	}
}
