// Package id generates sortable, URL-safe identifiers.
//
// The format follows ULID: 48 bits of millisecond time followed by 80 random
// bits, written as 26 Crockford base32 characters. IDs created later sort
// after earlier ones, which keeps "newest first" queries cheap.
package id

import (
	"crypto/rand"
	"encoding/binary"
	"time"
)

const alphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// New returns a new ID with the given prefix, for example New("tx") returns
// "tx_01JDQ8...". The prefix makes IDs self-describing in logs and chat.
func New(prefix string) string {
	return prefix + "_" + newULID(time.Now())
}

func newULID(t time.Time) string {
	var b [16]byte
	ms := uint64(t.UnixMilli())
	// First 6 bytes: big-endian milliseconds.
	var tmp [8]byte
	binary.BigEndian.PutUint64(tmp[:], ms)
	copy(b[:6], tmp[2:])
	// Remaining 10 bytes: randomness. crypto/rand.Read never fails on
	// supported platforms (Go 1.24+ panics internally instead).
	_, _ = rand.Read(b[6:])
	return encode(b)
}

// encode writes 128 bits as 26 base32 characters (the first carries 3 bits).
func encode(b [16]byte) string {
	hi := binary.BigEndian.Uint64(b[:8])
	lo := binary.BigEndian.Uint64(b[8:])
	var out [26]byte
	for i := 25; i >= 0; i-- {
		out[i] = alphabet[lo&31]
		// Shift the 128-bit value right by 5.
		lo = lo>>5 | hi<<59
		hi >>= 5
	}
	return string(out[:])
}
