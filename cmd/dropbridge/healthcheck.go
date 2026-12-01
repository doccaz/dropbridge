package main

import (
	"fmt"
	"net"
	"net/http"
	"time"
)

// healthURL turns a listen address such as ":8080" or "0.0.0.0:8080" into a loopback URL.
func healthURL(listen string) (string, error) {
	_, port, err := net.SplitHostPort(listen)
	if err != nil {
		return "", err
	}
	return "http://" + net.JoinHostPort("127.0.0.1", port) + "/healthz", nil
}

// healthcheck probes the public listener; it exists because the container image has no shell or curl.
func healthcheck(listen string) error {
	u, err := healthURL(listen)
	if err != nil {
		return err
	}
	c := http.Client{Timeout: 3 * time.Second}
	resp, err := c.Get(u)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("healthz returned %s", resp.Status)
	}
	return nil
}
