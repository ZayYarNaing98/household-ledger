package discord

import (
	"crypto/ed25519"
	"encoding/hex"
	"errors"
	"math"
	"net/http"
	"strconv"
	"time"
)

// maxSkew rejects replays of old signed requests.
const maxSkew = 5 * time.Minute

// verify checks Discord's Ed25519 signature over timestamp+body. Discord
// sends test requests with bad signatures and disables the endpoint if they
// are accepted, so this is mandatory.
func verify(key ed25519.PublicKey, r *http.Request, body []byte, now time.Time) error {
	sig, err := hex.DecodeString(r.Header.Get("X-Signature-Ed25519"))
	if err != nil || len(sig) != ed25519.SignatureSize {
		return errors.New("missing or malformed signature")
	}
	ts := r.Header.Get("X-Signature-Timestamp")
	secs, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return errors.New("missing or malformed timestamp")
	}
	if math.Abs(now.Sub(time.Unix(secs, 0)).Seconds()) > maxSkew.Seconds() {
		return errors.New("timestamp too far from now")
	}
	if !ed25519.Verify(key, append([]byte(ts), body...), sig) {
		return errors.New("bad signature")
	}
	return nil
}
