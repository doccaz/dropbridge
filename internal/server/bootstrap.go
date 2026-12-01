package server

import (
	"crypto/rand"
	"encoding/base64"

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
