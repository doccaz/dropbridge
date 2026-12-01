// Package throttle shapes transfer bandwidth with a global limit plus one
// limit per share link. Limits are token buckets shared by every concurrent
// request, so four parallel chunks together never exceed the configured rate.
package throttle

import (
	"context"
	"io"
	"sync"

	"golang.org/x/time/rate"
)

const (
	burst = 64 << 10 // bytes; also the largest single wait
	piece = 32 << 10 // reads/writes are split into pieces no larger than burst
)

type Group struct {
	mu       sync.Mutex
	global   *rate.Limiter
	globalKb int64
	links    map[int64]*rate.Limiter
}

func NewGroup() *Group {
	return &Group{global: rate.NewLimiter(rate.Inf, burst), links: map[int64]*rate.Limiter{}}
}

func limit(kbps int64) rate.Limit {
	if kbps <= 0 {
		return rate.Inf
	}
	return rate.Limit(kbps * 1024)
}

// SetGlobal changes the server-wide limit in KiB/s (0 = unlimited), live.
func (g *Group) SetGlobal(kbps int64) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.globalKb = kbps
	g.global.SetLimit(limit(kbps))
}

// GlobalKbps returns the current server-wide limit (0 = unlimited).
func (g *Group) GlobalKbps() int64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.globalKb
}

// Link returns the limits for a link id, creating or retuning its bucket.
func (g *Group) Link(id, kbps int64) *Limits {
	g.mu.Lock()
	defer g.mu.Unlock()
	l, ok := g.links[id]
	if !ok {
		l = rate.NewLimiter(limit(kbps), burst)
		g.links[id] = l
	} else if l.Limit() != limit(kbps) {
		l.SetLimit(limit(kbps))
	}
	return &Limits{ls: []*rate.Limiter{g.global, l}}
}

// Forget drops a link's bucket (e.g. when the link is revoked).
func (g *Group) Forget(id int64) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.links, id)
}

type Limits struct{ ls []*rate.Limiter }

func (l *Limits) wait(ctx context.Context, n int) error {
	if l == nil {
		return nil
	}
	for _, lim := range l.ls {
		if err := lim.WaitN(ctx, n); err != nil {
			return err
		}
	}
	return nil
}

func (l *Limits) Reader(ctx context.Context, r io.Reader) io.Reader {
	if l == nil {
		return r
	}
	return &reader{ctx, l, r}
}

func (l *Limits) Writer(ctx context.Context, w io.Writer) io.Writer {
	if l == nil {
		return w
	}
	return &writer{ctx, l, w}
}

type reader struct {
	ctx context.Context
	l   *Limits
	r   io.Reader
}

func (r *reader) Read(p []byte) (int, error) {
	if len(p) > piece {
		p = p[:piece]
	}
	n, err := r.r.Read(p)
	if n > 0 {
		if werr := r.l.wait(r.ctx, n); werr != nil {
			return n, werr
		}
	}
	return n, err
}

type writer struct {
	ctx context.Context
	l   *Limits
	w   io.Writer
}

func (w *writer) Write(p []byte) (int, error) {
	total := 0
	for len(p) > 0 {
		c := p
		if len(c) > piece {
			c = c[:piece]
		}
		if err := w.l.wait(w.ctx, len(c)); err != nil {
			return total, err
		}
		n, err := w.w.Write(c)
		total += n
		if err != nil {
			return total, err
		}
		p = p[len(c):]
	}
	return total, nil
}
