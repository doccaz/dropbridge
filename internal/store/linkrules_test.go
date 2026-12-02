package store

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestNormalizeTypesAcceptsTheLimit(t *testing.T) {
	if _, err := NormalizeTypes(manyTypes(30)); err != nil {
		t.Fatal(err)
	}
}

func TestNormalizeTypes(t *testing.T) {
	ok := map[string]string{
		"":                        "",
		"   ":                     "",
		"pdf":                     ".pdf",
		".PDF":                    ".pdf",
		"pdf, .zip;docx\n.tar.gz": ".pdf,.zip,.docx,.tar.gz",
		"pdf pdf .pdf":            ".pdf", // duplicates collapse
		"JPG,jpeg,Png":            ".jpg,.jpeg,.png",
	}
	for in, want := range ok {
		got, err := NormalizeTypes(in)
		if err != nil || got != want {
			t.Errorf("%q => %q, %v (want %q)", in, got, err, want)
		}
	}
	for _, bad := range []string{".", "..", "../x", ".exe;rm -rf", "a/b", ".a b!", "*", ".*", "é", ".pdf\x00", strings.Repeat("a", 17), ".a.b.c.d", manyTypes(31)} {
		if got, err := NormalizeTypes(bad); err == nil {
			t.Errorf("%q should be refused, got %q", bad, got)
		}
	}
}

func TestAllowsFile(t *testing.T) {
	cases := []struct {
		types, name string
		want        bool
	}{
		{"", "anything", true},
		{"", "", true},
		{".pdf", "report.pdf", true},
		{".pdf", "REPORT.PDF", true},
		{".pdf", "report.pdf.exe", false},
		{".pdf", "pdf", false},
		{".pdf", ".pdf", false}, // a name that is only the extension has no name
		{".pdf", "noextension", false},
		{".pdf,.zip", "a/b/c.ZIP", true},
		{".pdf", "dir.pdf/file.txt", false}, // the file decides, not a folder name
		{".tar.gz", "x.tar.gz", true},
		{".tar.gz", "x.gz", false},
		{".gz", "x.tar.gz", true},
		{".pdf", "report (2).pdf", true}, // a name made unique on collision keeps its extension
		{".jpg", "FOTO.JPG", true},
		{".pdf", "relatório.PDF", true},
	}
	for _, c := range cases {
		if got := AllowsFile(c.types, c.name); got != c.want {
			t.Errorf("AllowsFile(%q, %q) = %v, want %v", c.types, c.name, got, c.want)
		}
	}
}

func TestLinkRulesRoundTripThroughEveryQuery(t *testing.T) {
	s := open(t)
	r := mkRoot(t, s, "docs", false)
	l, err := s.CreateLink(NewLink{Token: "t1", RootID: r.ID, Mode: ModeBoth, Message: "Upload the logs\nnamed by date", AllowedTypes: ".log,.zip", MaxFileBytes: 5 << 20})
	if err != nil {
		t.Fatal(err)
	}
	check := func(where string, got Link) {
		t.Helper()
		if got.Message != "Upload the logs\nnamed by date" || got.AllowedTypes != ".log,.zip" || got.MaxFileBytes != 5<<20 {
			t.Errorf("%s: %q %q %d", where, got.Message, got.AllowedTypes, got.MaxFileBytes)
		}
	}
	check("create", l)
	byTok, _, _ := s.LinkByToken("t1")
	check("LinkByToken", byTok)
	byID, _, _ := s.LinkByID(l.ID)
	check("LinkByID", byID)
	list, _ := s.ListLinks()
	check("ListLinks", list[0])

	msg, types, size := "new", ".pdf", int64(0)
	u, err := s.UpdateLink(l.ID, LinkUpdate{Message: &msg, AllowedTypes: &types, MaxFileBytes: &size})
	if err != nil || u.Message != "new" || u.AllowedTypes != ".pdf" || u.MaxFileBytes != 0 {
		t.Fatalf("%+v %v", u, err)
	}
	again, _, _ := s.LinkByToken("t1")
	if again.Message != "new" || again.AllowedTypes != ".pdf" || again.MaxFileBytes != 0 {
		t.Fatalf("stored: %+v", again)
	}
	// an update that does not mention them leaves them alone
	label := "renamed"
	u, _ = s.UpdateLink(l.ID, LinkUpdate{Label: &label})
	if u.Message != "new" || u.AllowedTypes != ".pdf" {
		t.Fatalf("untouched fields changed: %+v", u)
	}
}

func TestOldLinksHaveNoRules(t *testing.T) {
	s := open(t)
	r := mkRoot(t, s, "docs", false)
	l, _ := s.CreateLink(NewLink{Token: "t1", RootID: r.ID, Mode: ModeBoth})
	got, _, _ := s.LinkByToken("t1")
	if got.Message != "" || got.AllowedTypes != "" || got.MaxFileBytes != 0 || l.AllowedTypes != "" {
		t.Fatalf("%+v", got)
	}
	_ = time.Now
}

func manyTypes(n int) string {
	var p []string
	for i := 0; i < n; i++ {
		p = append(p, fmt.Sprintf("t%d", i))
	}
	return strings.Join(p, ",")
}
