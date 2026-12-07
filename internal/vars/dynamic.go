package vars

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"strconv"
	"time"
)

// IsDynamic reports whether name is a built-in dynamic placeholder (starting with '$').
func IsDynamic(name string) bool {
	switch name {
	case "$timestamp", "$timestampMs", "$isoTimestamp",
		"$randomInt", "$uuid", "$guid",
		"$randomBoolean", "$randomHexColor", "$randomAlphaNumeric":
		return true
	default:
		return false
	}
}

// LookupDynamic evaluates a built-in dynamic variable placeholder.
func LookupDynamic(name string) (string, bool) {
	switch name {
	case "$timestamp":
		return strconv.FormatInt(time.Now().Unix(), 10), true
	case "$timestampMs":
		return strconv.FormatInt(time.Now().UnixMilli(), 10), true
	case "$isoTimestamp":
		return time.Now().UTC().Format(time.RFC3339), true
	case "$randomInt":
		return strconv.Itoa(cryptoIntN(1001)), true
	case "$uuid", "$guid":
		return NewUUID(), true
	case "$randomBoolean":
		if cryptoIntN(2) == 0 {
			return "false", true
		}
		return "true", true
	case "$randomHexColor":
		var b [3]byte
		_, _ = rand.Read(b[:])
		return fmt.Sprintf("#%02x%02x%02x", b[0], b[1], b[2]), true
	case "$randomAlphaNumeric":
		const alphabet = "abcdefghijklmnopqrstuvwxyz0123456789"
		return string(alphabet[cryptoIntN(len(alphabet))]), true
	default:
		return "", false
	}
}

// NewUUID returns a random RFC 4122 version 4 UUID string.
func NewUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func cryptoIntN(n int) int {
	if n <= 1 {
		return 0
	}
	var b [4]byte
	_, _ = rand.Read(b[:])
	return int(binary.LittleEndian.Uint32(b[:]) % uint32(n))
}
