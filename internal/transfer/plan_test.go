package transfer

import (
	"testing"
	"time"
)

func TestUnlimitedRateUsesMaxChunk(t *testing.T) {
	p := PlanChunks(0, 4)
	if p.ChunkSize != MaxChunk || p.Parallel != 4 {
		t.Fatalf("%+v", p)
	}
}

// Two invariants. Hard: a chunk request must always finish inside Cloudflare's
// 125 s read timeout, with margin (MaxChunkTime), even when `Parallel` chunks
// share the link rate. Soft: unless we are at the minimum chunk size, a chunk
// takes about TargetChunkTime, so little work is lost when a transfer is
// interrupted and progress stays close to what the server has stored.
func TestChunkAlwaysFitsTimeout(t *testing.T) {
	for _, kbps := range []int64{MinRateKbps, 4, 10, 16, 32, 64, 100, 256, 512, 1024, 4096, 10240, 100000} {
		for _, want := range []int{1, 2, 4, 6} {
			p := PlanChunks(kbps, want)
			if p.ChunkSize < MinChunk || p.ChunkSize > MaxChunk {
				t.Errorf("rate=%d want=%d: chunk %d outside [%d,%d]", kbps, want, p.ChunkSize, MinChunk, MaxChunk)
			}
			if p.Parallel < 1 || p.Parallel > want {
				t.Errorf("rate=%d want=%d: parallel %d out of range", kbps, want, p.Parallel)
			}
			secs := float64(p.ChunkSize) * float64(p.Parallel) / float64(kbps*1024)
			// literal on purpose: Cloudflare's read timeout is 125 s; keep 25 s of margin
			if secs > 100 {
				t.Errorf("rate=%d KiB/s want=%d: chunk=%d parallel=%d takes %.1fs > 100s hard limit", kbps, want, p.ChunkSize, p.Parallel, secs)
			}
			if p.ChunkSize > MinChunk && p.ChunkSize < MaxChunk && secs > TargetChunkTime.Seconds()+0.001 {
				t.Errorf("rate=%d KiB/s want=%d: chunk=%d parallel=%d takes %.1fs > target %v", kbps, want, p.ChunkSize, p.Parallel, secs, TargetChunkTime)
			}
		}
	}
}

func TestSlowLinksReduceParallelismFirst(t *testing.T) {
	// 512 KiB/s: 16 MiB chunks at 4-way would take 128 s, so we must shrink.
	p := PlanChunks(512, 4)
	if p.ChunkSize >= 8<<20 || p.Parallel != 4 {
		t.Fatalf("512 KiB/s must not use 16 MiB chunks at 4-way: %+v", p)
	}
	// very slow: only one stream, small chunks
	p = PlanChunks(MinRateKbps, 4)
	if p.Parallel != 1 || p.ChunkSize < MinChunk || p.ChunkSize > 2*MinChunk {
		t.Fatalf("slowest rate: %+v", p)
	}
}

func TestFastLinksKeepFullParallelism(t *testing.T) {
	p := PlanChunks(100000, 4) // ~100 MB/s
	if p.ChunkSize != MaxChunk || p.Parallel != 4 {
		t.Fatalf("%+v", p)
	}
}

func TestParallelIsCapped(t *testing.T) {
	if p := PlanChunks(0, 99); p.Parallel != MaxParallel {
		t.Fatalf("parallel not capped: %+v", p)
	}
	if p := PlanChunks(0, 0); p.Parallel != 1 {
		t.Fatalf("zero request must become 1: %+v", p)
	}
}

func TestValidRate(t *testing.T) {
	if ValidRate(-1) || ValidRate(MinRateKbps-1) && MinRateKbps > 1 {
		t.Fatal("too-low rates must be invalid")
	}
	if !ValidRate(0) || !ValidRate(MinRateKbps) || !ValidRate(1<<20) {
		t.Fatal("0 (unlimited) and >= MinRateKbps must be valid")
	}
}

func TestNumChunks(t *testing.T) {
	cases := []struct {
		size, chunk int64
		want        int
	}{{0, 10, 0}, {1, 10, 1}, {10, 10, 1}, {11, 10, 2}, {100, 10, 10}}
	for _, c := range cases {
		if got := NumChunks(c.size, c.chunk); got != c.want {
			t.Errorf("NumChunks(%d,%d)=%d want %d", c.size, c.chunk, got, c.want)
		}
	}
	_ = time.Second
}
