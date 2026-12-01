package server

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"

	"github.com/doccaz/dropbridge/internal/store"
)

const settingAdminHash = "admin_token_hash"

// EnsureAdminToken returns the stored admin token hash. When none exists (or
// reset is true) it generates a new random token, stores its hash, and returns
// the plaintext token exactly once; otherwise the returned token is empty.
func EnsureAdminToken(st *store.Store, reset bool) (hash, token string, err error) {
	if !reset {
		if h, ok, err := st.Setting(settingAdminHash); err != nil {
			return "", "", err
		} else if ok {
			return h, "", nil
		}
	}
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", "", err
	}
	token = base64.RawURLEncoding.EncodeToString(b)
	hash = HashToken(token)
	return hash, token, st.SetSetting(settingAdminHash, hash)
}

const settingSessionKey = "session_key"

// EnsureSessionKey returns the persistent HMAC key used to sign session cookies,
// creating it on first use. Rotating it (deleting the setting) logs everyone out.
func EnsureSessionKey(st *store.Store) ([]byte, error) {
	if v, ok, err := st.Setting(settingSessionKey); err != nil {
		return nil, err
	} else if ok {
		if k, err := hex.DecodeString(v); err == nil && len(k) >= 32 {
			return k, nil
		}
	}
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		return nil, err
	}
	return k, st.SetSetting(settingSessionKey, hex.EncodeToString(k))
}

const SettingGlobalKbps = "global_kbps"
