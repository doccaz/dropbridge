package store

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var at = time.Unix(1_700_000_000, 0)

func limitedLink(t *testing.T, s *Store, max int64) Link {
	t.Helper()
	r := mkRoot(t, s, "docs"+string(rune('a'+int(max))), false)
	l, err := s.CreateLink(NewLink{Token: "tk" + string(rune('a'+int(max))), RootID: r.ID, Mode: ModeBoth, MaxDownloads: max})
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestClaimsAreTakenOncePerCredentialAndFile(t *testing.T) {
	s := open(t)
	l := limitedLink(t, s, 2)
	got, err := s.ClaimDownload(l.ID, "cred-A", "a.txt", at)
	if err != nil || got != ClaimNew {
		t.Fatalf("first: %v %v", got, err)
	}
	// the same credential asking for the same file again, for any range or retry, is the same download
	for i := 0; i < 5; i++ {
		if got, _ := s.ClaimDownload(l.ID, "cred-A", "a.txt", at); got != ClaimHeld {
			t.Fatalf("repeat %d: %v", i, got)
		}
	}
	if used := usedOf(t, s, l.ID); used != 1 {
		t.Fatalf("one download, not six: %d", used)
	}
	// another file is another download; another session is another download
	if got, _ := s.ClaimDownload(l.ID, "cred-A", "b.txt", at); got != ClaimLast { // 2 of 2: this one used the last allowed download
		t.Fatalf("another file: %v", got)
	}
	if got, _ := s.ClaimDownload(l.ID, "cred-B", "a.txt", at); got != ClaimRefused {
		t.Fatalf("the limit of 2 is used: %v", got)
	}
	// ... but the claims already held still finish: running out must not end a download in progress
	for _, f := range []string{"a.txt", "b.txt"} {
		if got, _ := s.ClaimDownload(l.ID, "cred-A", f, at); got != ClaimHeld {
			t.Fatalf("the last allowed download must be able to finish (%s): %v", f, got)
		}
	}
	if used := usedOf(t, s, l.ID); used != 2 {
		t.Fatalf("%d", used)
	}
}

func usedOf(t *testing.T, s *Store, id int64) int64 {
	t.Helper()
	l, _, err := s.LinkByID(id)
	if err != nil {
		t.Fatal(err)
	}
	return l.UsedDownloads
}

func TestTwentyParallelFirstRequestsTakeExactlyOneClaim(t *testing.T) {
	s := open(t)
	l := limitedLink(t, s, 1)
	var news, held, refused int32
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			switch got, err := s.ClaimDownload(l.ID, "cred", "big.bin", at); {
			case err != nil:
				t.Error(err)
			case got == ClaimNew || got == ClaimLast:
				atomic.AddInt32(&news, 1)
			case got == ClaimHeld:
				atomic.AddInt32(&held, 1)
			default:
				atomic.AddInt32(&refused, 1)
			}
		}()
	}
	wg.Wait()
	if news != 1 || held != 19 || refused != 0 || usedOf(t, s, l.ID) != 1 {
		t.Fatalf("new=%d held=%d refused=%d used=%d", news, held, refused, usedOf(t, s, l.ID))
	}
	if got, _ := s.ClaimDownload(l.ID, "someone-else", "big.bin", at); got != ClaimRefused {
		t.Fatalf("a second session on a one-time link: %v", got)
	}
}

func TestClaimsMakeNoDifferenceOnALinkWithoutALimit(t *testing.T) {
	s := open(t)
	r := mkRoot(t, s, "docs", false)
	l, _ := s.CreateLink(NewLink{Token: "free", RootID: r.ID, Mode: ModeBoth})
	for i := 0; i < 3; i++ {
		if got, err := s.ClaimDownload(l.ID, "c", "a", at); err != nil || got != ClaimUnlimited {
			t.Fatalf("%v %v", got, err)
		}
	}
	if usedOf(t, s, l.ID) != 0 {
		t.Fatal("an unlimited link counts nothing")
	}
}

func TestOnlyTheClaimThatUsesTheLastDownloadSaysSo(t *testing.T) {
	s := open(t)
	l := limitedLink(t, s, 2)
	if got, _ := s.ClaimDownload(l.ID, "c", "a", at); got != ClaimNew {
		t.Fatalf("1 of 2: %v", got)
	}
	if got, _ := s.ClaimDownload(l.ID, "c", "b", at); got != ClaimLast {
		t.Fatalf("2 of 2: %v", got)
	}
	if got, _ := s.ClaimDownload(l.ID, "c", "b", at); got != ClaimHeld {
		t.Fatalf("held claims never say it again: %v", got)
	}
	got, _, _ := s.LinkByID(l.ID)
	if !got.Exhausted() {
		t.Fatalf("%+v", got)
	}
	if (Link{MaxDownloads: 0, UsedDownloads: 5}).Exhausted() {
		t.Fatal("no limit is never exhausted")
	}
}

func TestEditingALinkNeverTouchesTheCountAndTheLimitRoundTrips(t *testing.T) {
	s := open(t)
	l := limitedLink(t, s, 3)
	s.ClaimDownload(l.ID, "c", "a", at)
	label := "renamed"
	u, err := s.UpdateLink(l.ID, LinkUpdate{Label: &label})
	if err != nil || u.UsedDownloads != 1 || u.MaxDownloads != 3 {
		t.Fatalf("%+v %v", u, err)
	}
	max := int64(10)
	u, _ = s.UpdateLink(l.ID, LinkUpdate{MaxDownloads: &max})
	if u.MaxDownloads != 10 || u.UsedDownloads != 1 {
		t.Fatalf("raising the limit keeps the count: %+v", u)
	}
	for name, got := range map[string]func() Link{
		"LinkByToken": func() Link { x, _, _ := s.LinkByToken("tkd"); return x },
		"ListLinks":   func() Link { x, _ := s.ListLinks(); return x[0] },
	} {
		if g := got(); g.MaxDownloads != 10 || g.UsedDownloads != 1 {
			t.Errorf("%s: %+v", name, g)
		}
	}
	// a claim taken between an editor's read and write must not be lost
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(2)
		go func() { defer wg.Done(); s.ClaimDownload(l.ID, "x"+string(rune('a'+i)), "f", at) }()
		go func() { defer wg.Done(); s.UpdateLink(l.ID, LinkUpdate{Label: &label}) }()
	}
	wg.Wait()
	if got := usedOf(t, s, l.ID); got != 10 { // 1 earlier + 9 more fit under the limit of 10
		t.Fatalf("a claim was lost to an edit, or one too many was allowed: %d", got)
	}
}

func TestDeletingAShareDeletesItsClaims(t *testing.T) {
	s := open(t)
	l := limitedLink(t, s, 1)
	s.ClaimDownload(l.ID, "c", "a", at)
	if err := s.DeleteRootAndLinks(l.RootID); err != nil {
		t.Fatal(err)
	}
	var n int
	s.db.QueryRow(`SELECT COUNT(*) FROM download_claims`).Scan(&n)
	if n != 0 {
		t.Fatalf("%d claims left behind", n)
	}
}
