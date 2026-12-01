package server

import (
	"strconv"
	"sync/atomic"
	"time"

	"github.com/doccaz/dropbridge/internal/store"
)

// SettingClosesAt holds the unix time at which the public side stops serving (0 = never).
const SettingClosesAt = "public_closes_at"

// Gate decides whether the public listener is open. Closing is a gate, not a process exit:
// restart policies (compose, Kubernetes) would otherwise bring the server straight back with a fresh timer.
type Gate struct {
	st *store.Store
	at atomic.Int64
}

func NewGate(st *store.Store) (*Gate, error) {
	g := &Gate{st: st}
	if v, ok, err := st.Setting(SettingClosesAt); err != nil {
		return nil, err
	} else if ok {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			g.at.Store(n)
		}
	}
	return g, nil
}

func (g *Gate) ClosesAt() time.Time {
	n := g.at.Load()
	if n <= 0 {
		return time.Time{}
	}
	return time.Unix(n, 0)
}

func (g *Gate) Closed(now time.Time) bool {
	n := g.at.Load()
	return n > 0 && now.Unix() >= n
}

// Set changes the deadline; the zero time means "never close".
func (g *Gate) Set(t time.Time) error {
	var n int64
	if !t.IsZero() {
		n = t.Unix()
	}
	if err := g.st.SetSetting(SettingClosesAt, strconv.FormatInt(n, 10)); err != nil {
		return err
	}
	g.at.Store(n)
	return nil
}

// Seed applies --close-after on first start only: once the setting exists (even as "never"),
// restarts keep it, so a restart never extends the deadline.
func (g *Gate) Seed(d time.Duration, now time.Time) error {
	if d <= 0 {
		return nil
	}
	if _, ok, err := g.st.Setting(SettingClosesAt); err != nil || ok {
		return err
	}
	return g.Set(now.Add(d))
}
