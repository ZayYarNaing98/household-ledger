package ledger

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
)

// sessionPrefix makes leaked tokens easy to spot in logs and secret scanners.
const sessionPrefix = "hls_"

// newSessionToken returns a random session token. Give it to the browser;
// store only HashToken(token).
func newSessionToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return sessionPrefix + base64.RawURLEncoding.EncodeToString(b)
}

// HashToken returns the hex SHA-256 of a token. A fast hash is fine here
// because tokens are long and random, unlike passwords.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
