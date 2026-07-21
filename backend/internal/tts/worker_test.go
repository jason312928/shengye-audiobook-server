package tts

import (
	"strings"
	"testing"

	"audiobook/backend/internal/config"

	"go.uber.org/zap"
)

// stubDispatcher is a no-op Dispatcher used by pickDispatcher tests.
type stubDispatcher struct{ kind string }

func (s *stubDispatcher) Render(Request) (Result, error) { return Result{}, nil }
func (s *stubDispatcher) Kind() string                   { return s.kind }

// TestPickDispatcher_NeverPanics covers the regression where a
// misconfigured controller (e.g. tts.backend=="online" but
// api_url is empty so the OnlineDispatcher is nil) used to crash
// the worker goroutine with a nil-pointer dereference. The fix
// routes every branch through pickDispatcher, which returns a
// descriptive error instead.
func TestPickDispatcher_NeverPanics(t *testing.T) {
	cases := []struct {
		name    string
		backend string
		online  Dispatcher
		local   Dispatcher
		wantErr string // substring expected in error message
	}{
		{"online-ok", "online", &stubDispatcher{"online"}, nil, ""},
		{"online-nil", "online", nil, &stubDispatcher{"local"}, "online 但未配置 tts.api_url"},
		{"local-ok", "local", nil, &stubDispatcher{"local"}, ""},
		{"local-nil", "local", &stubDispatcher{"online"}, nil, "local 但未配置 tts.local_url"},
		{"auto-online-only", "auto", &stubDispatcher{"online"}, nil, ""},
		{"auto-local-only", "auto", nil, &stubDispatcher{"local"}, ""},
		{"auto-online-preferred", "auto", &stubDispatcher{"online"}, &stubDispatcher{"local"}, ""},
		{"auto-both-nil", "auto", nil, nil, "auto 但既未配置在线 TTS"},
		{"empty-backend", "", &stubDispatcher{"online"}, &stubDispatcher{"local"}, "未识别的 tts.backend"},
		{"bogus-backend", "hybrid", &stubDispatcher{"online"}, &stubDispatcher{"local"}, "未识别的 tts.backend"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := &Worker{opts: Options{
				Cfg:    config.Config{TTSBackend: c.backend},
				Online: c.online,
				Local:  c.local,
				Log:    zap.NewNop(),
			}}
			dispatcher, err := w.pickDispatcher()
			if c.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if dispatcher == nil {
					t.Fatal("expected non-nil dispatcher")
				}
				return
			}
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", c.wantErr)
			}
			if !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("error %q does not contain %q", err.Error(), c.wantErr)
			}
			if dispatcher != nil {
				t.Fatalf("expected nil dispatcher on error, got %#v", dispatcher)
			}
		})
	}
}
