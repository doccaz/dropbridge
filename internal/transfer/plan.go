// Package transfer holds the chunked-transfer rules shared by server and UI.
package transfer

import "time"

const (
	MinChunk    = 256 << 10 // 256 KiB
	MaxChunk    = 16 << 20  // 16 MiB: far below Cloudflare Free's 100 MB request cap
	MaxParallel = 6         // browsers allow ~6 connections per host
	// TargetChunkTime is how long one chunk should take when the link rate is
	// shared by all parallel chunks. Short chunks lose little work when a
	// transfer is interrupted and keep client-side progress close to what the
	// server has stored (parallel chunks sharing a throttle all finish together).
	TargetChunkTime = 30 * time.Second
	// MaxChunkTime is the hard ceiling, well under Cloudflare's 125 s proxy read
	// timeout (524). It only matters at the minimum chunk size.
	MaxChunkTime = 100 * time.Second
	// MinRateKbps is the slowest per-link limit we accept: one MinChunk must
	// still finish within MaxChunkTime.
	MinRateKbps = 3
)

// Plan is what the server tells the client to use for one upload.
type Plan struct {
	ChunkSize int64
	Parallel  int
}

// ValidRate reports whether kbps is an acceptable per-link rate limit
// (0 means unlimited).
func ValidRate(kbps int64) bool { return kbps == 0 || kbps >= MinRateKbps }

// PlanChunks picks a chunk size and parallelism so that wantParallel chunks
// sharing rateKbps (KiB/s, 0 = unlimited) each finish within TargetChunkTime.
// Parallelism is reduced before chunks fall under MinChunk.
func PlanChunks(rateKbps int64, wantParallel int) Plan {
	if wantParallel < 1 {
		wantParallel = 1
	}
	if wantParallel > MaxParallel {
		wantParallel = MaxParallel
	}
	if rateKbps <= 0 {
		return Plan{ChunkSize: MaxChunk, Parallel: wantParallel}
	}
	budget := rateKbps * 1024 * int64(TargetChunkTime/time.Second) // bytes moved per target window
	par := wantParallel
	chunk := budget / int64(par)
	for chunk < MinChunk && par > 1 {
		par--
		chunk = budget / int64(par)
	}
	if chunk > MaxChunk {
		chunk = MaxChunk
	}
	if chunk < MinChunk {
		chunk = MinChunk
	}
	return Plan{ChunkSize: chunk, Parallel: par}
}

func NumChunks(size, chunk int64) int {
	if size <= 0 {
		return 0
	}
	return int((size + chunk - 1) / chunk)
}
