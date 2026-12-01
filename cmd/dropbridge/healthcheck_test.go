package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHealthURL(t *testing.T) {
	for in, want := range map[string]string{
		":8080":          "http://127.0.0.1:8080/healthz",
		"0.0.0.0:9000":   "http://127.0.0.1:9000/healthz",
		"127.0.0.1:8081": "http://127.0.0.1:8081/healthz",
	} {
		if got, err := healthURL(in); err != nil || got != want {
			t.Errorf("healthURL(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := healthURL("nonsense"); err == nil {
		t.Error("an address without a port must be rejected")
	}
}

func TestHealthcheck(t *testing.T) {
	ok := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ok.Listener = l
	ok.Start()
	defer ok.Close()
	if err := healthcheck(l.Addr().String()); err != nil {
		t.Errorf("healthy server reported unhealthy: %v", err)
	}

	bad := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }))
	l2, _ := net.Listen("tcp", "127.0.0.1:0")
	bad.Listener = l2
	bad.Start()
	defer bad.Close()
	if err := healthcheck(l2.Addr().String()); err == nil {
		t.Error("a 503 must be reported as unhealthy")
	}

	l3, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := l3.Addr().String()
	l3.Close()
	if err := healthcheck(addr); err == nil {
		t.Error("a closed port must be reported as unhealthy")
	}
}
