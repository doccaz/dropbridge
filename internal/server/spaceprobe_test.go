package server

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestSpaceProbeCachesBriefly(t *testing.T) {
	var calls atomic.Int32
	now := time.Unix(1_700_000_000, 0)
	p := newSpaceProbe(func(path string) (int64, int64, error) { calls.Add(1); return 1000, 400, nil }, time.Second, 5*time.Second, func() time.Time { return now })
	for i := 0; i < 3; i++ {
		total, free, ok := p("/x")
		if !ok || total != 1000 || free != 400 {
			t.Fatalf("%d %d %v", total, free, ok)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("statfs ran %d times for three reads in a row", calls.Load())
	}
	if _, _, ok := p("/y"); !ok || calls.Load() != 2 {
		t.Fatal("another path is a different reading")
	}
	now = now.Add(6 * time.Second)
	p("/x")
	if calls.Load() != 3 {
		t.Fatalf("a stale reading must be refreshed: %d", calls.Load())
	}
}

func TestSpaceProbeNeverHangsOnAStuckFileSystem(t *testing.T) {
	// a dropped NFS mount can block statfs for as long as the network is down
	release := make(chan struct{})
	var calls atomic.Int32
	p := newSpaceProbe(func(path string) (int64, int64, error) { calls.Add(1); <-release; return 10, 5, nil }, 60*time.Millisecond, time.Second, time.Now)
	start := time.Now()
	if _, _, ok := p("/nfs"); ok {
		t.Fatal("a probe that never answers cannot be ok")
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("it waited %v", d)
	}
	// while the first probe is still stuck, others must not pile up behind it
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); p("/nfs") }()
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("%d probes of the same stuck path were started", calls.Load())
	}
	close(release) // the network comes back
	time.Sleep(50 * time.Millisecond)
	if total, free, ok := p("/nfs"); !ok || total != 10 || free != 5 {
		t.Fatalf("after recovery: %d %d %v", total, free, ok)
	}
}

func TestSpaceProbeReportsAnErrorAsUnknown(t *testing.T) {
	p := newSpaceProbe(func(string) (int64, int64, error) { return 0, 0, errors.New("boom") }, time.Second, time.Second, time.Now)
	if _, _, ok := p("/x"); ok {
		t.Fatal("an error is not a reading")
	}
}
