package notification

import (
	"crypto/rand"
	"encoding/hex"
	"time"
)

func newLeaseToken() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "lease_" + hex.EncodeToString([]byte(time.Now().UTC().Format("20060102150405.000000000")))
	}
	return "lease_" + hex.EncodeToString(b[:])
}
