package server

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/doccaz/dropbridge/internal/store"
)

func gateStore(t *testing.T) (*store.Store, string) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "db.sqlite")
	st, err := store.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st, p
}

func TestGateOpenByDefault(t *testing.T) {
	st, _ := gateStore(t)
	g, err := NewGate(st)
	if err != nil {
		t.Fatal(err)
	}
	if g.Closed(time.Now()) || !g.ClosesAt().IsZero() {
		t.Fatal("a fresh gate must stay open forever")
	}
}

func TestGateClosesAtDeadline(t *testing.T) {
	st, _ := gateStore(t)
	g, _ := NewGate(st)
	now := time.Unix(1_700_000_000, 0)
	if err := g.Set(now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if g.Closed(now.Add(59 * time.Minute)) {
		t.Fatal("closed too early")
	}
	if !g.Closed(now.Add(time.Hour)) {
		t.Fatal("must be closed exactly at the deadline")
	}
	if err := g.Set(time.Time{}); err != nil || g.Closed(now.Add(48*time.Hour)) {
		t.Fatalf("Set(zero) must reopen forever: %v", err)
	}
}

func TestGateDeadlineSurvivesRestart(t *testing.T) {
	st, _ := gateStore(t)
	g, _ := NewGate(st)
	deadline := time.Unix(1_700_003_600, 0)
	g.Set(deadline)
	g2, err := NewGate(st) // a new process reading the same database
	if err != nil || !g2.ClosesAt().Equal(deadline) {
		t.Fatalf("deadline lost across restart: %v %v", g2.ClosesAt(), err)
	}
}

// --close-after must seed the deadline once; a restart (compose restart policy!) must not extend it.
func TestGateSeedOnlyOnce(t *testing.T) {
	st, _ := gateStore(t)
	now := time.Unix(1_700_000_000, 0)
	g, _ := NewGate(st)
	if err := g.Seed(2*time.Hour, now); err != nil {
		t.Fatal(err)
	}
	want := now.Add(2 * time.Hour)
	if !g.ClosesAt().Equal(want) {
		t.Fatalf("seed: %v want %v", g.ClosesAt(), want)
	}
	g2, _ := NewGate(st)
	if err := g2.Seed(2*time.Hour, now.Add(90*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if !g2.ClosesAt().Equal(want) {
		t.Fatalf("restart moved the deadline to %v", g2.ClosesAt())
	}
}

// If the admin chose "never", a later restart with --close-after must respect that choice.
func TestGateSeedRespectsExplicitNever(t *testing.T) {
	st, _ := gateStore(t)
	g, _ := NewGate(st)
	g.Set(time.Time{})
	g2, _ := NewGate(st)
	g2.Seed(time.Hour, time.Now())
	if !g2.ClosesAt().IsZero() {
		t.Fatal("explicit 'never' was overridden by the flag")
	}
}

func TestGateSeedZeroDurationDoesNothing(t *testing.T) {
	st, _ := gateStore(t)
	g, _ := NewGate(st)
	g.Seed(0, time.Now())
	if !g.ClosesAt().IsZero() {
		t.Fatal("no flag, no deadline")
	}
	// and it must not have written a setting that would block a later seed
	if _, ok, _ := st.Setting(SettingClosesAt); ok {
		t.Fatal("Seed(0) must not persist anything")
	}
}
