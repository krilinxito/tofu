package session

import (
	"crypto/rand"
	"strings"
	"time"
)

const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// NewULID returns a 26-char ULID: 48-bit ms timestamp + 80 random bits.
func NewULID(t time.Time) string {
	var b [16]byte
	ms := uint64(t.UnixMilli())
	for i := 5; i >= 0; i-- {
		b[i] = byte(ms)
		ms >>= 8
	}
	if _, err := rand.Read(b[6:]); err != nil {
		panic(err) // crypto/rand never fails on supported platforms
	}
	// 128 bits → 26 base32 chars (the first char carries 3 bits).
	var out [26]byte
	var acc uint64 // bit accumulator
	nbits := 2     // left-pad to 130 bits
	ci := 0
	for _, x := range b {
		acc = acc<<8 | uint64(x)
		nbits += 8
		for nbits >= 5 {
			nbits -= 5
			out[ci] = crockford[(acc>>nbits)&31]
			ci++
		}
	}
	return string(out[:])
}

// Short is the 6-char id used in multiplexer names and the CLI: the last 6 (random)
// characters of the ULID, lowercased.
func Short(id string) string {
	if len(id) < 6 {
		return strings.ToLower(id)
	}
	return strings.ToLower(id[len(id)-6:])
}
