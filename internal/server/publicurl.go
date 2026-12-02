package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/doccaz/dropbridge/internal/store"
)

// SettingPublicURL is the address customers reach this server at (for example the tunnel's hostname).
// The server itself cannot know it, so the admin UI uses it to build the links it hands out.
const SettingPublicURL = "public_url"

// NormalizePublicURL returns scheme://host[:port] in canonical form, or "" for an empty input.
func NormalizePublicURL(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	if len(s) > 300 {
		return "", errors.New("address is too long")
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Hostname() == "" {
		return "", errors.New("enter an address like https://files.example.org")
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery || strings.Trim(u.Path, "/") != "" || strings.ContainsAny(s, " \t\r\n") {
		return "", errors.New("use only the scheme and host, for example https://files.example.org")
	}
	return u.Scheme + "://" + strings.ToLower(u.Host), nil
}

// SeedPublicURL stores the flag/env value only when the admin has never set one, so a change made in the
// UI (even clearing it) survives restarts.
func SeedPublicURL(st *store.Store, v string) error {
	n, err := NormalizePublicURL(v)
	if err != nil {
		return err
	}
	if n == "" {
		return nil
	}
	if _, ok, err := st.Setting(SettingPublicURL); err != nil || ok {
		return err
	}
	return st.SetSetting(SettingPublicURL, n)
}

func (a *admin) getPublicURL(w http.ResponseWriter, r *http.Request) {
	v, _, err := a.Store.Setting(SettingPublicURL)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"url": v})
}

func (a *admin) putPublicURL(w http.ResponseWriter, r *http.Request) {
	var in struct {
		URL string `json:"url"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	n, err := NormalizePublicURL(in.URL)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := a.Store.SetSetting(SettingPublicURL, n); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	a.audit(r, 0, "public_url", n, 0)
	writeJSON(w, http.StatusOK, map[string]string{"url": n})
}
