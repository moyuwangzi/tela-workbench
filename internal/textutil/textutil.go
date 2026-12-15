// Package textutil has the small string helpers the records need.
package textutil

import (
	"crypto/rand"
	"encoding/hex"
	"time"
)

// Trunc keeps the first n characters (not bytes) of s, like Python's s[:n].
func Trunc(s string, n int) string {
	if n <= 0 {
		return ""
	}
	i := 0
	for pos := range s {
		if i == n {
			return s[:pos]
		}
		i++
	}
	return s
}

// HexID is a random lowercase hex string of n characters.
func HexID(n int) string {
	b := make([]byte, (n+1)/2)
	rand.Read(b)
	return hex.EncodeToString(b)[:n]
}

// JobID is a sortable job id: yymmdd-HHMMSS-xxxx (local time).
func JobID() string {
	return time.Now().Format("060102-150405") + "-" + HexID(4)
}

// Now is the current time as Unix seconds with a fraction, as the records store it.
func Now() float64 {
	return float64(time.Now().UnixNano()) / 1e9
}
