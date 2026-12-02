package store

import (
	"errors"
	"testing"
	"time"
)

func TestTrashRows(t *testing.T) {
	s := open(t)
	base := time.Unix(1_700_000_000, 0)
	rows := []TrashRow{
		{ID: "1111111111111111", RootPath: "/shares/a", OrigPath: "docs/x.txt", Name: "x.txt", Size: 10, Actor: "admin", DeletedAt: base},
		{ID: "2222222222222222", RootPath: "/shares/a", OrigPath: "docs", Name: "docs", Dir: true, Size: 99, Actor: "admin", DeletedAt: base.Add(time.Hour)},
		{ID: "3333333333333333", RootPath: "/shares/b", OrigPath: "y", Name: "y", Actor: "admin", DeletedAt: base.Add(2 * time.Hour)},
	}
	for _, r := range rows {
		if err := s.AddTrash(r); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.AddTrash(rows[0]); err == nil {
		t.Fatal("the same slot id twice must be refused")
	}
	a, err := s.ListTrash("/shares/a")
	if err != nil || len(a) != 2 || a[0].ID != rows[1].ID { // newest first
		t.Fatalf("%+v %v", a, err)
	}
	if !a[0].Dir || a[0].Size != 99 || a[1].OrigPath != "docs/x.txt" || !a[1].DeletedAt.Equal(base) || a[1].Actor != "admin" {
		t.Fatalf("fields not round-tripped: %+v", a)
	}
	if b, _ := s.ListTrash("/shares/b"); len(b) != 1 {
		t.Fatalf("another share's trash leaked: %+v", b)
	}
	got, err := s.GetTrash(rows[2].ID)
	if err != nil || got.RootPath != "/shares/b" {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := s.GetTrash("ffffffffffffffff"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown: %v", err)
	}
	old, err := s.ExpiredTrash(base.Add(90 * time.Minute))
	if err != nil || len(old) != 2 {
		t.Fatalf("expired: %+v %v", old, err)
	}
	if err := s.DeleteTrash(rows[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteTrash(rows[0].ID); err != nil {
		t.Fatalf("deleting a row that is gone is not an error: %v", err)
	}
	if a, _ := s.ListTrash("/shares/a"); len(a) != 1 {
		t.Fatalf("%+v", a)
	}
}

func TestTrashOutlivesItsRoot(t *testing.T) {
	// "stop sharing" removes the root from the list; what was deleted from it stays recoverable and still expires
	s := open(t)
	r, _ := s.AddRoot("docs", "/shares/docs", false)
	s.AddTrash(TrashRow{ID: "1111111111111111", RootPath: r.Path, OrigPath: "a", Name: "a", DeletedAt: time.Now()})
	if err := s.DeleteRoot(r.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.ListTrash(r.Path); len(got) != 1 {
		t.Fatalf("removing the root dropped its trash records: %+v", got)
	}
}
