package inference

import (
	"sync"
	"testing"

	"go.uber.org/zap"
)

// zapNop returns a no-op zap logger for tests. It is safe to share
// across goroutines (which is the case for the Manager) because
// zap.NewNop() does not mutate any shared state.
var zapNopOnce sync.Once

func zapNop(t *testing.T) *zap.Logger {
	t.Helper()
	zapNopOnce.Do(func() {})
	return zap.NewNop()
}
