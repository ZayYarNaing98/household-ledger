package ledger

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
)

// tokenPrefix makes leaked tokens easy to spot in logs and secret scanners.
const tokenPrefix = "hl_"

// NewToken returns a random API token. Show it to the user once; store only
// HashToken(token).
func NewToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return tokenPrefix + base64.RawURLEncoding.EncodeToString(b)
}

// HashToken returns the hex SHA-256 of a token. A fast hash is fine here
// because tokens are long and random, unlike passwords.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
