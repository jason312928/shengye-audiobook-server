package inference

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"audiobook/backend/internal/config"
)

func TestNeedsSpawn(t *testing.T) {
	cases := []struct {
		name string
		spec Spec
		want bool
	}{
		{"empty", Spec{}, false},
		{"only-command", Spec{Command: "python"}, false},
		{"command-and-args", Spec{Command: "python", Args: []string{"-m", "audiobook_inference", "tts"}}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := needsSpawn(c.spec); got != c.want {
				t.Fatalf("needsSpawn() = %v, want %v", got, c.want)
			}
		})
	}
}

func TestSplitHostPort(t *testing.T) {
	cases := []struct {
		raw      string
		defHost  string
		defPort  int
		wantHost string
		wantPort int
	}{
		{"", "127.0.0.1", 8791, "127.0.0.1", 8791},
		{"http://127.0.0.1:9000/", "127.0.0.1", 8791, "127.0.0.1", 9000},
		{"http://127.0.0.1:9000", "127.0.0.1", 8791, "127.0.0.1", 9000},
		{"not a url", "h", 1, "h", 1},
		{"http://127.0.0.1:99999/", "127.0.0.1", 8791, "127.0.0.1", 8791}, // out of range → fallback
	}
	for _, c := range cases {
		host, port := splitHostPort(c.raw, c.defHost, c.defPort)
		if host != c.wantHost || port != c.wantPort {
			t.Errorf("splitHostPort(%q) = (%q,%d), want (%q,%d)", c.raw, host, port, c.wantHost, c.wantPort)
		}
	}
}

func TestBuildFromConfigReturnsServiceBaseURLs(t *testing.T) {
	root := t.TempDir()
	pythonPath := filepath.Join(root, "inference", "src")
	if err := os.MkdirAll(filepath.Join(pythonPath, "audiobook_inference"), 0o755); err != nil {
		t.Fatal(err)
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		InferenceManageLocally: true,
		InferencePython:        executable,
		InferenceWorkingDir:    root,
		InferencePythonPath:    pythonPath,
		TTSBackend:             "local",
		TTSLocalURL:            "http://127.0.0.1:8791",
		ASREnabled:             true,
		ASRBackend:             "local",
		ASRLocalURL:            "http://127.0.0.1:8792",
	}
	manager, ttsURL, asrURL, err := BuildFromConfig(cfg, zapNop(t))
	if err != nil {
		t.Fatal(err)
	}
	if manager == nil {
		t.Fatal("expected manager")
	}
	if ttsURL != "http://127.0.0.1:8791" || asrURL != "http://127.0.0.1:8792" {
		t.Fatalf("dispatcher URLs must be service origins, got tts=%q asr=%q", ttsURL, asrURL)
	}
	for _, status := range manager.Status() {
		if !strings.HasSuffix(status.HealthURL, "/health") {
			t.Fatalf("health URL must use /health: %q", status.HealthURL)
		}
	}
}

func TestResolvePythonPath_FromExplicit(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "audiobook_inference"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := resolvePythonPath(dir, dir)
	if err != nil {
		t.Fatalf("resolvePythonPath: %v", err)
	}
	if got == "" {
		t.Fatal("empty path")
	}
}

func TestResolvePythonPath_ExplicitMissingPackage(t *testing.T) {
	dir := t.TempDir() // no audiobook_inference inside
	if _, err := resolvePythonPath(dir, dir); err == nil {
		t.Fatal("expected error when audiobook_inference package is missing")
	}
}

func TestResolvePythonPath_ParentDir(t *testing.T) {
	// layout: <root>/inference/src/audiobook_inference  ; cwd is
	// <root>/backend. The walker should discover the package
	// two levels up.
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "inference", "src", "audiobook_inference"), 0o755); err != nil {
		t.Fatal(err)
	}
	backend := filepath.Join(root, "backend")
	if err := os.MkdirAll(backend, 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := resolvePythonPath("", backend)
	if err != nil {
		t.Fatalf("resolvePythonPath: %v", err)
	}
	want, _ := filepath.Abs(filepath.Join(root, "inference", "src"))
	if !strings.EqualFold(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestManager_WaitReadyAndStop(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("skip subprocess test on windows CI")
	}
	// Stand up a tiny HTTP server that pretends to be the local
	// inference service: it always returns 200, so the health
	// probe should immediately mark us OK.
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			atomic.AddInt32(&hits, 1)
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	host, port := splitHostPort(srv.URL, "127.0.0.1", 0)
	m := New(zapNop(t))
	// Use a long-running command so the manager can SIGTERM it.
	m.Add(Spec{
		Kind:        KindTTS,
		DisplayName: "test",
		Command:     "sleep",
		Args:        []string{"30"},
		WorkingDir:  t.TempDir(),
		HealthURL:   HealthURLFor(host, port),
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	m.Start(ctx)

	doneReady := make(chan struct{})
	go func() {
		m.WaitReady(ctx)
		close(doneReady)
	}()
	select {
	case <-doneReady:
	case <-ctx.Done():
		t.Fatal("manager did not become ready in time")
	}
	if atomic.LoadInt32(&hits) == 0 {
		t.Fatal("expected at least one health probe")
	}
	m.Stop()
}
