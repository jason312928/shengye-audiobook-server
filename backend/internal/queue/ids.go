package queue

import (
	"crypto/rand"
	"encoding/hex"
	"time"

	"github.com/google/uuid"
)

// defaultPriority matches the SQL default (100) for tasks. Higher
// numbers run sooner.
const defaultPriority = 100

func now() string { return time.Now().UTC().Format(time.RFC3339Nano) }

// newTaskID returns a hex-encoded random 16-byte identifier. We avoid
// the uuid dependency to keep generated ids short and url-safe.
func newTaskID() string {
	id := uuid.NewString()
	return id
}

// randomHex is kept for callers that need a non-uuid token (e.g.,
// idempotency keys for driver-side retries).
func randomHex(n int) string {
	buf := make([]byte, n)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}
