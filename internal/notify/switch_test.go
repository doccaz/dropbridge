package notify

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"
)

func quiet() Config {
	return Config{Window: 20 * time.Millisecond, Timeout: time.Second, Logf: func(string, ...any) {}}
}

func TestSwitchStartsOffAndNilIsSafe(t *testing.T) {
	var nilSw *Switch
	nilSw.Notify(Event{Kind: Test}) // must not panic
	if nilSw.Enabled() || nilSw.Describe() != "" {
		t.Fatal("a nil switch is off")
	}
	if err := nilSw.Send(context.Background(), Event{Kind: Test}); err == nil {
		t.Fatal("a nil switch cannot send")
	}
	nilSw.Close(time.Millisecond)

	s := NewSwitch(quiet())
	if s.Enabled() || s.Describe() != "" {
		t.Fatal("new switch is off")
	}
	if err := s.Send(context.Background(), Event{Kind: Test}); err == nil {
		t.Fatal("off switch cannot send")
	}
}

func TestSwitchSetTurnsItOnAndRoutesToTheNewAddress(t *testing.T) {
	a, b := newSink(t), newSink(t)
	s := NewSwitch(quiet())
	t.Cleanup(func() { s.Close(time.Second) })
	if err := s.Set(a.URL+"/one", "json"); err != nil {
		t.Fatal(err)
	}
	if !s.Enabled() || s.Describe() != "json" {
		t.Fatalf("enabled=%v format=%q", s.Enabled(), s.Describe())
	}
	s.Notify(Event{Kind: FirstOpen, LinkID: 1, Link: "A"})
	a.wait(t, 1)
	if err := s.Set(b.URL+"/two", "json"); err != nil {
		t.Fatal(err)
	}
	s.Notify(Event{Kind: FirstOpen, LinkID: 2, Link: "B"})
	h := b.wait(t, 1)
	if h[0].path != "/two" || len(a.got()) != 1 {
		t.Fatalf("new address %v, old sink got %d", h, len(a.got()))
	}
}

func TestSwitchSetEmptyTurnsItOff(t *testing.T) {
	a := newSink(t)
	s := NewSwitch(quiet())
	t.Cleanup(func() { s.Close(time.Second) })
	if err := s.Set(a.URL, "json"); err != nil {
		t.Fatal(err)
	}
	if err := s.Set("", "auto"); err != nil {
		t.Fatal(err)
	}
	if s.Enabled() {
		t.Fatal("still on")
	}
	s.Notify(Event{Kind: FirstOpen, LinkID: 1})
	time.Sleep(80 * time.Millisecond)
	if n := len(a.got()); n != 0 {
		t.Fatalf("a cleared switch sent %d requests", n)
	}
}

func TestSwitchBadAddressKeepsTheOldOneAndDoesNotEchoInput(t *testing.T) {
	a := newSink(t)
	s := NewSwitch(quiet())
	t.Cleanup(func() { s.Close(time.Second) })
	if err := s.Set(a.URL, "json"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"ftp://example.org/SECRET-xyz", "not a url SECRET-xyz", "https:///SECRET-xyz"} {
		err := s.Set(bad, "json")
		if err == nil {
			t.Fatalf("%q accepted", bad)
		}
		if strings.Contains(err.Error(), "SECRET") {
			t.Errorf("error echoes the input: %v", err)
		}
	}
	if err := s.Set(a.URL, "carrier-pigeon"); err == nil {
		t.Fatal("unknown format accepted")
	}
	if !s.Enabled() {
		t.Fatal("a failed Set must keep the previous address")
	}
	s.Notify(Event{Kind: FirstOpen, LinkID: 1})
	a.wait(t, 1)
}

func TestSwitchChangeDoesNotLoseABatchThatIsStillWaiting(t *testing.T) {
	a, b := newSink(t), newSink(t)
	cfg := quiet()
	cfg.Window = time.Hour // the batch can only leave through a flush
	s := NewSwitch(cfg)
	t.Cleanup(func() { s.Close(time.Second) })
	s.Set(a.URL+"/old", "json")
	s.Notify(Event{Kind: Upload, LinkID: 7, Link: "L", Names: []string{"x.bin"}, Count: 1, Bytes: 10})
	s.Set(b.URL+"/new", "json")
	h := a.wait(t, 1)
	if h[0].path != "/old" || !strings.Contains(h[0].body, "x.bin") {
		t.Fatalf("the waiting batch must be delivered, to the address it was gathered for: %+v", h)
	}
}

func TestSwitchCloseFlushesAndLaterSetFails(t *testing.T) {
	a := newSink(t)
	cfg := quiet()
	cfg.Window = time.Hour
	s := NewSwitch(cfg)
	s.Set(a.URL, "json")
	s.Notify(Event{Kind: Upload, LinkID: 1, Count: 1, Names: []string{"f"}})
	s.Close(time.Second)
	a.wait(t, 1)
	if err := s.Set(a.URL, "json"); err == nil {
		t.Fatal("Set after Close must fail, not start a goroutine nobody will stop")
	}
}

func TestSwitchIsSafeUnderConcurrentUse(t *testing.T) {
	a := newSink(t)
	s := NewSwitch(quiet())
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				s.Notify(Event{Kind: FirstOpen, LinkID: int64(j)})
				_ = s.Enabled()
				_ = s.Describe()
			}
		}()
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				if j%3 == 0 {
					s.Set("", "auto")
				} else {
					s.Set(a.URL, "json")
				}
			}
		}()
	}
	wg.Wait()
	s.Close(2 * time.Second)
}
