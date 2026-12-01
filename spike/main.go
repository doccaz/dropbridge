// dropbridge spike: chunked parallel upload + Range download + global throttle.
// Throwaway prototype to test behaviour through Cloudflare Tunnel. Not production code.
package main

import (
	_ "embed"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

//go:embed index.html
var indexHTML []byte

const chunkSize = 16 << 20 // 16 MiB, well under Cloudflare's 100 MB body cap

var (
	root      string
	token     string
	bucket    = &throttle{}
	uploadsMu sync.Mutex
	uploads   = map[string]*upload{}
)

type upload struct {
	mu       sync.Mutex
	ID, Name string
	Size     int64
	got      map[int]bool
	f        *os.File
	tmp      string
}

// throttle is a crude shared token bucket (bytes/sec). 0 = unlimited.
type throttle struct {
	bps  atomic.Int64
	mu   sync.Mutex
	next time.Time
}

func (t *throttle) wait(n int) {
	bps := t.bps.Load()
	if bps <= 0 {
		return
	}
	t.mu.Lock()
	now := time.Now()
	if t.next.Before(now) {
		t.next = now
	}
	t.next = t.next.Add(time.Duration(float64(n) / float64(bps) * float64(time.Second)))
	d := t.next.Sub(now)
	t.mu.Unlock()
	if d > 0 {
		time.Sleep(d)
	}
}

type slowReader struct{ r io.Reader }

func (s slowReader) Read(p []byte) (int, error) {
	if len(p) > 32<<10 {
		p = p[:32<<10]
	}
	n, err := s.r.Read(p)
	bucket.wait(n)
	return n, err
}

type slowWriter struct{ http.ResponseWriter }

func (s slowWriter) Write(p []byte) (int, error) {
	total := 0
	for len(p) > 0 {
		c := p
		if len(c) > 32<<10 {
			c = c[:32<<10]
		}
		n, err := s.ResponseWriter.Write(c)
		bucket.wait(n)
		total += n
		if err != nil {
			return total, err
		}
		p = p[len(c):]
	}
	return total, nil
}

func (s slowWriter) Unwrap() http.ResponseWriter { return s.ResponseWriter }

func auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		t := r.URL.Query().Get("t")
		if subtle.ConstantTimeCompare([]byte(t), []byte(token)) != 1 {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next(w, r)
	}
}

func safeName(n string) (string, bool) {
	n = filepath.Base(strings.ReplaceAll(n, "\\", "/"))
	if n == "." || n == ".." || n == "/" || strings.HasPrefix(n, ".") || n == "" {
		return "", false
	}
	return n, true
}

func jsonOut(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func main() {
	root = os.Getenv("DB_ROOT")
	if root == "" {
		root = "./data"
	}
	os.MkdirAll(filepath.Join(root, ".partial"), 0o755)
	token = os.Getenv("DB_TOKEN")
	if token == "" {
		b := make([]byte, 12)
		rand.Read(b)
		token = hex.EncodeToString(b)
	}
	addr := os.Getenv("DB_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(indexHTML)
	})

	mux.HandleFunc("GET /api/files", auth(func(w http.ResponseWriter, r *http.Request) {
		ents, _ := os.ReadDir(root)
		type fi struct {
			Name string `json:"name"`
			Size int64  `json:"size"`
		}
		out := []fi{}
		for _, e := range ents {
			if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			if info, err := e.Info(); err == nil {
				out = append(out, fi{e.Name(), info.Size()})
			}
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
		jsonOut(w, out)
	}))

	mux.HandleFunc("POST /api/upload", auth(func(w http.ResponseWriter, r *http.Request) {
		name, ok := safeName(r.URL.Query().Get("name"))
		size, err := strconv.ParseInt(r.URL.Query().Get("size"), 10, 64)
		if !ok || err != nil || size < 0 {
			http.Error(w, "bad name/size", http.StatusBadRequest)
			return
		}
		b := make([]byte, 8)
		rand.Read(b)
		id := hex.EncodeToString(b)
		tmp := filepath.Join(root, ".partial", id)
		f, err := os.Create(tmp)
		if err != nil || f.Truncate(size) != nil {
			http.Error(w, "cannot create", http.StatusInternalServerError)
			return
		}
		u := &upload{ID: id, Name: name, Size: size, got: map[int]bool{}, f: f, tmp: tmp}
		uploadsMu.Lock()
		uploads[id] = u
		uploadsMu.Unlock()
		jsonOut(w, map[string]any{"id": id, "chunkSize": chunkSize})
	}))

	mux.HandleFunc("PUT /api/upload/{id}/{n}", auth(func(w http.ResponseWriter, r *http.Request) {
		uploadsMu.Lock()
		u := uploads[r.PathValue("id")]
		uploadsMu.Unlock()
		n, err := strconv.Atoi(r.PathValue("n"))
		if u == nil || err != nil || n < 0 {
			http.Error(w, "unknown upload/chunk", http.StatusNotFound)
			return
		}
		off := int64(n) * chunkSize
		want := u.Size - off
		if want <= 0 && u.Size != 0 {
			http.Error(w, "chunk out of range", http.StatusBadRequest)
			return
		}
		if want > chunkSize {
			want = chunkSize
		}
		ow := io.NewOffsetWriter(u.f, off)
		got, err := io.Copy(ow, slowReader{http.MaxBytesReader(w, r.Body, want)})
		if err != nil || got != want {
			http.Error(w, fmt.Sprintf("short/invalid chunk: got %d want %d", got, want), http.StatusBadRequest)
			return
		}
		u.mu.Lock()
		u.got[n] = true
		u.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}))

	mux.HandleFunc("GET /api/upload/{id}", auth(func(w http.ResponseWriter, r *http.Request) {
		uploadsMu.Lock()
		u := uploads[r.PathValue("id")]
		uploadsMu.Unlock()
		if u == nil {
			http.NotFound(w, r)
			return
		}
		u.mu.Lock()
		have := []int{}
		for k := range u.got {
			have = append(have, k)
		}
		u.mu.Unlock()
		sort.Ints(have)
		jsonOut(w, map[string]any{"received": have})
	}))

	mux.HandleFunc("POST /api/upload/{id}/complete", auth(func(w http.ResponseWriter, r *http.Request) {
		uploadsMu.Lock()
		u := uploads[r.PathValue("id")]
		uploadsMu.Unlock()
		if u == nil {
			http.NotFound(w, r)
			return
		}
		need := int((u.Size + chunkSize - 1) / chunkSize)
		u.mu.Lock()
		missing := 0
		for i := 0; i < need; i++ {
			if !u.got[i] {
				missing++
			}
		}
		u.mu.Unlock()
		if missing > 0 {
			http.Error(w, fmt.Sprintf("%d chunks missing", missing), http.StatusConflict)
			return
		}
		u.f.Close()
		dst := filepath.Join(root, u.Name)
		if err := os.Rename(u.tmp, dst); err != nil {
			http.Error(w, "rename failed", http.StatusInternalServerError)
			return
		}
		uploadsMu.Lock()
		delete(uploads, u.ID)
		uploadsMu.Unlock()
		jsonOut(w, map[string]any{"name": u.Name, "size": u.Size})
	}))

	mux.HandleFunc("GET /files/{name}", auth(func(w http.ResponseWriter, r *http.Request) {
		name, ok := safeName(r.PathValue("name"))
		if !ok {
			http.NotFound(w, r)
			return
		}
		f, err := os.Open(filepath.Join(root, name))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		st, _ := f.Stat()
		if st.IsDir() {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+strings.ReplaceAll(name, " ", "%20"))
		http.ServeContent(slowWriter{w}, r, name, st.ModTime(), f) // handles Range + If-Range
	}))

	// live throttle, KiB/s, 0 = unlimited
	mux.HandleFunc("POST /api/throttle", auth(func(w http.ResponseWriter, r *http.Request) {
		k, err := strconv.ParseInt(r.URL.Query().Get("kbps"), 10, 64)
		if err != nil || k < 0 {
			http.Error(w, "bad kbps", http.StatusBadRequest)
			return
		}
		bucket.bps.Store(k * 1024)
		jsonOut(w, map[string]any{"kbps": k})
	}))

	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	log.Printf("dropbridge spike on http://%s/?t=%s  root=%s", addr, token, root)
	log.Fatal(srv.ListenAndServe())
}
