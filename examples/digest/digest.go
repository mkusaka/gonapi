package digest

import (
	"crypto/sha256"
	"encoding/hex"
)

//napi:export
func Digest(data []byte) string { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:]) }
