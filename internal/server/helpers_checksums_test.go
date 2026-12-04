package server

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"
)

func sha256hex(s string) string  { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }
func jsonStr(s string) string    { b, _ := json.Marshal(s); return string(b) }
func jsonDecode(b []byte, v any) { json.Unmarshal(b, v) }

var _ = strconv.Itoa
