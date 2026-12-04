package server

import (
	crand "crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"net/http"
	"strconv"
	"time"
)

// The connection test: a signed-in customer can measure what their connection does to this server, with the same
// speed limit as their transfers and without using a download, a quota or any disk. The bytes sent are random, so a
// proxy that compresses cannot make the test flatter itself. Each request is capped, and the one thing the page can
// report back (numbers only, once in a while) lands in the activity log, so "it is slow" has a figure the sender can see.

const (
	maxSpeedtestBytes  = 32 << 20
	speedtestReportGap = 30 * time.Second
)

func (p *public) speedGet(w http.ResponseWriter, r *http.Request, s *session) {
	n, err := strconv.ParseInt(r.URL.Query().Get("bytes"), 10, 64)
	if err != nil || n < 1 || n > maxSpeedtestBytes {
		http.Error(w, "bytes must be between 1 and 33554432", http.StatusBadRequest)
		return
	}
	var seed [32]byte
	crand.Read(seed[:])
	rng := rand.NewChaCha8(seed)
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Length", strconv.FormatInt(n, 10))
	h.Set("Cache-Control", "no-store")
	out := throttledWriter{w, s.lim.Writer(r.Context(), w)}
	buf := make([]byte, 32<<10)
	for left := n; left > 0 && r.Context().Err() == nil; {
		chunk := buf[:min(int64(len(buf)), left)]
		rng.Read(chunk)
		if _, err := out.Write(chunk); err != nil {
			return
		}
		left -= int64(len(chunk))
	}
}

func (p *public) speedPost(w http.ResponseWriter, r *http.Request, s *session) {
	start := time.Now()
	body := s.lim.Reader(r.Context(), http.MaxBytesReader(w, r.Body, maxSpeedtestBytes))
	n, err := io.Copy(io.Discard, body)
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		http.Error(w, "too much data", http.StatusRequestEntityTooLarge)
		return
	}
	if err != nil {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"bytes": n, "ms": time.Since(start).Milliseconds()})
}

// speedReport records one connection test in the activity log: three numbers, checked, at most one every half minute.
func (p *public) speedReport(w http.ResponseWriter, r *http.Request, s *session) {
	var in struct {
		DownMbit float64 `json:"downMbit"`
		UpMbit   float64 `json:"upMbit"`
		PingMs   float64 `json:"pingMs"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10))
	dec.DisallowUnknownFields()
	ok := func(v, max float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0 && v <= max }
	if err := dec.Decode(&in); err != nil || !ok(in.DownMbit, 100000) || !ok(in.UpMbit, 100000) || !ok(in.PingMs, 60000) {
		http.Error(w, "invalid numbers", http.StatusBadRequest)
		return
	}
	if !p.allowReport(s.cred) {
		http.Error(w, "one report at a time", http.StatusTooManyRequests)
		return
	}
	p.audit(r, s.link.ID, "speedtest", fmt.Sprintf("down %.1f Mbit/s, up %.1f Mbit/s, ping %d ms", in.DownMbit, in.UpMbit, int64(math.Round(in.PingMs))), 0)
	w.WriteHeader(http.StatusNoContent)
}

func (p *public) allowReport(cred string) bool {
	p.onceMu.Lock()
	defer p.onceMu.Unlock()
	if p.reportAt == nil {
		p.reportAt = map[string]time.Time{}
	}
	now := p.Now()
	if last, ok := p.reportAt[cred]; ok && now.Sub(last) < speedtestReportGap {
		return false
	}
	for k, t := range p.reportAt { // keep the map from growing without end
		if now.Sub(t) > time.Hour {
			delete(p.reportAt, k)
		}
	}
	p.reportAt[cred] = now
	return true
}
