package notify

import (
	"context"
	"errors"
	"sync"
	"time"
)

// Switch is a Notifier whose address can be changed while the server runs (from the admin page). It is what the
// public and admin sides hold, so a change takes effect everywhere at once. A nil *Switch and a Switch with no
// address are both "off": every method is safe to call on them.
type Switch struct {
	base Config // Window, Timeout, Queue, Client and Logf for every notifier it builds; URL and Format are ignored

	mu     sync.RWMutex
	cur    *Notifier
	closed bool
}

func NewSwitch(base Config) *Switch {
	base.URL, base.Format = "", ""
	return &Switch{base: base}
}

// Set replaces the address. An empty url turns notifications off. A bad address or format changes nothing, and
// the error never repeats the input (it may be a secret). Whatever the old notifier had gathered is still
// delivered, to the address it was gathered for.
func (s *Switch) Set(url, format string) error {
	if s == nil {
		return errors.New("notifications are not available")
	}
	cfg := s.base
	cfg.URL, cfg.Format = url, format
	n, err := New(cfg)
	if err != nil {
		return err
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		n.Close(0)
		return errors.New("the server is shutting down")
	}
	old := s.cur
	s.cur = n
	s.mu.Unlock()
	if old != nil {
		go old.Close(5 * time.Second) // Close waits for delivery: never inside a request
	}
	return nil
}

func (s *Switch) current() *Notifier {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cur
}

func (s *Switch) Enabled() bool    { return s.current() != nil }
func (s *Switch) Describe() string { return s.current().Describe() }
func (s *Switch) Notify(e Event)   { s.current().Notify(e) }

func (s *Switch) Send(ctx context.Context, e Event) error {
	return s.current().Send(ctx, e)
}

// Close delivers what is still waiting and stops; later Set calls fail.
func (s *Switch) Close(wait time.Duration) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.closed = true
	cur := s.cur
	s.cur = nil
	s.mu.Unlock()
	cur.Close(wait)
}
