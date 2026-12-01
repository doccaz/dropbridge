package throttle

import (
	"bytes"
	"context"
	"io"
	"sync"
	"testing"
	"time"
)

const kib = 1024

func timeRead(t *testing.T, r io.Reader, n int) time.Duration {
	t.Helper()
	start := time.Now()
	got, err := io.Copy(io.Discard, io.LimitReader(r, int64(n)))
	if err != nil || got != int64(n) {
		t.Fatalf("copy: %d %v", got, err)
	}
	return time.Since(start)
}

func TestUnlimitedIsFast(t *testing.T) {
	g := NewGroup()
	l := g.Link(1, 0)
	if d := timeRead(t, l.Reader(context.Background(), bytes.NewReader(make([]byte, 4<<20))), 4<<20); d > 500*time.Millisecond {
		t.Fatalf("unlimited took %v", d)
	}
}

func TestLinkRateLimitsReader(t *testing.T) {
	g := NewGroup()
	l := g.Link(1, 256) // KiB/s
	// 320 KiB with a 64 KiB burst => at least (320-64)/256 = 1.0 s
	d := timeRead(t, l.Reader(context.Background(), bytes.NewReader(make([]byte, 320*kib))), 320*kib)
	if d < 900*time.Millisecond || d > 2500*time.Millisecond {
		t.Fatalf("took %v, want ~1s", d)
	}
}

func TestLimitIsSharedAcrossParallelStreams(t *testing.T) {
	g := NewGroup()
	var wg sync.WaitGroup
	start := time.Now()
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() { // each handler asks for the same link
			defer wg.Done()
			timeRead(t, g.Link(7, 256).Reader(context.Background(), bytes.NewReader(make([]byte, 128*kib))), 128*kib)
		}()
	}
	wg.Wait()
	// 4*128 = 512 KiB total, burst 64 KiB => >= (512-64)/256 = 1.75 s, not 0.5 s
	if d := time.Since(start); d < 1500*time.Millisecond {
		t.Fatalf("4 parallel streams finished in %v: limit is not shared", d)
	}
}

func TestGlobalAndLinkBothApply(t *testing.T) {
	g := NewGroup()
	g.SetGlobal(128) // slower than the link
	l := g.Link(1, 1024)
	d := timeRead(t, l.Reader(context.Background(), bytes.NewReader(make([]byte, 256*kib))), 256*kib)
	if d < 1200*time.Millisecond { // (256-64)/128 = 1.5 s
		t.Fatalf("global limit ignored: %v", d)
	}
}

func TestRateCanChangeLive(t *testing.T) {
	g := NewGroup()
	l := g.Link(1, 64)
	g.SetGlobal(0)
	l2 := g.Link(1, 0) // same link id, now unlimited
	if d := timeRead(t, l2.Reader(context.Background(), bytes.NewReader(make([]byte, 1<<20))), 1<<20); d > 500*time.Millisecond {
		t.Fatalf("raising the limit must take effect, took %v", d)
	}
	_ = l
}

func TestWriterIsLimited(t *testing.T) {
	g := NewGroup()
	l := g.Link(1, 256)
	var buf bytes.Buffer
	start := time.Now()
	w := l.Writer(context.Background(), &buf)
	if n, err := w.Write(make([]byte, 320*kib)); err != nil || n != 320*kib {
		t.Fatalf("write: %d %v", n, err)
	}
	if d := time.Since(start); d < 900*time.Millisecond {
		t.Fatalf("writer not throttled: %v", d)
	}
	if buf.Len() != 320*kib {
		t.Fatalf("data lost: %d", buf.Len())
	}
}

func TestContextCancelUnblocks(t *testing.T) {
	g := NewGroup()
	l := g.Link(1, 8)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := io.Copy(io.Discard, l.Reader(ctx, bytes.NewReader(make([]byte, 1<<20))))
		done <- err
	}()
	time.Sleep(100 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected an error after cancel")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancel did not unblock the reader")
	}
}

func TestNilLimitsPassThrough(t *testing.T) {
	var l *Limits
	if d := timeRead(t, l.Reader(context.Background(), bytes.NewReader(make([]byte, 1<<20))), 1<<20); d > 500*time.Millisecond {
		t.Fatal("nil Limits must not throttle")
	}
}

// A caller with a huge buffer must not trip the limiter's burst ceiling.
func TestLargeBufferReadDoesNotError(t *testing.T) {
	g := NewGroup()
	l := g.Link(1, 1024)
	buf := make([]byte, 1<<20)
	r := l.Reader(context.Background(), bytes.NewReader(make([]byte, 1<<20)))
	total := 0
	for {
		n, err := r.Read(buf)
		total += n
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("read after %d bytes: %v", total, err)
		}
	}
	if total != 1<<20 {
		t.Fatalf("total %d", total)
	}
}
