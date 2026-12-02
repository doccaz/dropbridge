package server

import (
	"sync"
	"time"
)

// newSpaceProbe wraps a "how much room is on this file system" function so that it is safe to call while
// serving customers: the answer is remembered for ttl, only one probe per path runs at a time, and a probe
// that does not answer within timeout (a dropped NFS or SMB mount can block statfs for as long as the network
// is down) is reported as unknown instead of hanging the request. The stuck probe keeps going in the
// background and its answer is used once it arrives.
func newSpaceProbe(fn func(path string) (total, free int64, err error), timeout, ttl time.Duration, now func() time.Time) func(string) (int64, int64, bool) {
	type reading struct {
		total, free int64
		at          time.Time
	}
	var (
		mu     sync.Mutex
		cache  = map[string]reading{}
		flight = map[string]chan struct{}{}
	)
	return func(path string) (int64, int64, bool) {
		mu.Lock()
		if r, ok := cache[path]; ok && now().Sub(r.at) < ttl {
			mu.Unlock()
			return r.total, r.free, true
		}
		ch, running := flight[path]
		if !running {
			ch = make(chan struct{})
			flight[path] = ch
			go func() {
				total, free, err := fn(path)
				mu.Lock()
				if err == nil {
					cache[path] = reading{total, free, now()}
				}
				delete(flight, path)
				mu.Unlock()
				close(ch)
			}()
		}
		mu.Unlock()
		select {
		case <-ch:
		case <-time.After(timeout):
			return 0, 0, false
		}
		mu.Lock()
		defer mu.Unlock()
		r, ok := cache[path]
		return r.total, r.free, ok
	}
}
