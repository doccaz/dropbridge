package server

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"

	"github.com/doccaz/dropbridge/internal/notify"
	"github.com/doccaz/dropbridge/internal/store"
)

// The webhook address is a secret (Slack and Discord put the token in it). Once the admin can set it from the
// page it has to live in the database, in plain text like any other setting: it is sent to the receiver on every
// message, so it cannot be stored hashed. It is never returned by any endpoint, never written to the activity
// log or the config export, and never repeated in an error.
const (
	SettingNotifyURL    = "notify_url"
	SettingNotifyFormat = "notify_format"
)

// LoadNotify sets the switch from the database. The flag/env value only seeds the setting when the admin has never
// set one, so a change made on the page (even clearing it) survives restarts. A bad flag stops startup; a bad
// stored value leaves notifications off and the server running.
func LoadNotify(st *store.Store, sw *notify.Switch, flagURL, flagFormat string) error {
	url, format, ok, err := storedNotify(st)
	if err != nil {
		return err
	}
	if !ok {
		flagURL = strings.TrimSpace(flagURL)
		if flagURL == "" {
			return nil
		}
		if err := sw.Set(flagURL, flagFormat); err != nil {
			return err
		}
		return saveNotify(st, flagURL, flagFormat)
	}
	if err := sw.Set(url, format); err != nil {
		log.Printf("notifications: the stored address is not usable (%v); they stay off until you set a new one", err)
	}
	return nil
}

func storedNotify(st *store.Store) (url, format string, ok bool, err error) {
	if url, ok, err = st.Setting(SettingNotifyURL); err != nil || !ok {
		return "", "", false, err
	}
	if format, _, err = st.Setting(SettingNotifyFormat); err != nil {
		return "", "", false, err
	}
	if format == "" {
		format = "auto"
	}
	return url, format, true, nil
}

func saveNotify(st *store.Store, url, format string) error {
	if format == "" {
		format = "auto"
	}
	if err := st.SetSetting(SettingNotifyURL, url); err != nil {
		return err
	}
	return st.SetSetting(SettingNotifyFormat, format)
}

func (a *admin) putNotify(w http.ResponseWriter, r *http.Request) {
	var in struct {
		URL    string `json:"url"`
		Format string `json:"format"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest) // never the decoder's message: it can quote the input
		return
	}
	in.URL, in.Format = strings.TrimSpace(in.URL), strings.TrimSpace(in.Format)
	if in.Format == "" {
		in.Format = "auto"
	}
	if err := a.Notify.Set(in.URL, in.Format); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest) // notify's errors never contain the address
		return
	}
	if err := saveNotify(a.Store, in.URL, in.Format); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	detail := "cleared"
	if in.URL != "" {
		detail = "set (" + a.Notify.Describe() + ")"
	}
	a.audit(r, 0, "notify", detail, 0)
	a.notifyStatus(w, r)
}
