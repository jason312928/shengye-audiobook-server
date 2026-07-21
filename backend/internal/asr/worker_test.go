package asr

import (
	"errors"
	"testing"

	"audiobook/backend/internal/config"

	"go.uber.org/zap"
)

type testDispatcher struct {
	kind  string
	err   error
	calls int
}

func (d *testDispatcher) Kind() string { return d.kind }
func (d *testDispatcher) Transcribe([]byte, string, string) (TranscribeResult, error) {
	d.calls++
	if d.err != nil {
		return TranscribeResult{}, d.err
	}
	return TranscribeResult{Text: "ok"}, nil
}

func TestAutoFallsBackToLocal(t *testing.T) {
	online := &testDispatcher{kind: "online", err: errors.New("offline")}
	local := &testDispatcher{kind: "local"}
	w := &Worker{opts: Options{
		Cfg: config.Config{ASRBackend: "auto"}, Online: online, Local: local, Log: zap.NewNop(),
	}}
	result, used, err := w.transcribe([]byte("audio"), "zh", "small")
	if err != nil {
		t.Fatal(err)
	}
	if result.Text != "ok" || used != local || online.calls != 1 || local.calls != 1 {
		t.Fatalf("fallback mismatch: result=%#v used=%v online=%d local=%d", result, used.Kind(), online.calls, local.calls)
	}
}
