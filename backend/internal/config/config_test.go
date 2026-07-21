package config

import (
	"os"
	"path/filepath"
	"testing"
)

// withClearedEnv removes every AUDIOBOOK_* variable for the duration
// of a test so that the host environment does not influence
// expectations. The previous values are restored on cleanup.
func withClearedEnv(t *testing.T) {
	t.Helper()
	prev := map[string]string{}
	for _, kv := range os.Environ() {
		const p = "AUDIOBOOK_"
		if len(kv) > len(p) && kv[:len(p)] == p {
			eq := -1
			for i, c := range kv {
				if c == '=' {
					eq = i
					break
				}
			}
			if eq >= 0 {
				prev[kv[:eq]] = kv[eq+1:]
			}
			os.Unsetenv(kv[:eq])
		}
	}
	t.Cleanup(func() {
		for k, v := range prev {
			os.Setenv(k, v)
		}
	})
}

// chdir changes the working directory for the duration of a test so
// that Load()'s candidate search starts from a temp dir.
func chdir(t *testing.T, dir string) {
	t.Helper()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
}

func TestLoadFromYAML(t *testing.T) {
	withClearedEnv(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	yaml := `
server:
  host: 127.0.0.1
  port: 9000
  data_dir: %DATA%
  database_url: ""
  static_dir: frontend/dist
  model_cache: %DATA%/models
  max_upload_mb: 250
  max_epub_files: 200
  max_epub_unpacked_mb: 1024

task:
  default_quality: high
  max_retries: 4
  worker_poll_seconds: 2.5
  aac_bitrate: 128k
  loudness_lufs: -16
  true_peak_db: -1.0

tts:
  backend: dashscope
  model_preset: model-A
  model_clone: model-B
  model_design: model-C
  device: cuda:1
  dtype: bfloat16
  attention: eager
  api_url: https://example.com/v1
  api_key: secret-key
  api_model: gpt-x
  api_timeout_seconds: 60

asr:
  enabled: false
  model: large-v3
  model_medium: medium
  device: cuda
  compute_type: float16
  cpu_threads: 8
  small_beam_size: 5
  medium_beam_size: 7
  accept_similarity: 0.9
  short_phonetic_similarity: 0.95
`
	body := []byte(yaml)
	body = []byte(expand(body, "%DATA%", filepath.Join(dir, "data")))
	if err := os.WriteFile(path, body, 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := LoadFrom(path)
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}
	if cfg.Host != "127.0.0.1" || cfg.Port != 9000 {
		t.Fatalf("server: %+v", cfg)
	}
	if cfg.MaxUploadMB != 250 || cfg.MaxEPUBFiles != 200 || cfg.MaxEPUBUnpackedMB != 1024 {
		t.Fatalf("limits: %+v", cfg)
	}
	if cfg.DefaultQuality != "high" || cfg.MaxRetries != 4 {
		t.Fatalf("task: %+v", cfg)
	}
	if cfg.AACBitrate != "128k" || cfg.LoudnessLUFS != -16 || cfg.TruePeakDB != -1.0 {
		t.Fatalf("encoding: %+v", cfg)
	}
	if cfg.WorkerPollSeconds != 2.5 {
		t.Fatalf("poll: %+v", cfg)
	}
	if cfg.TTSBackend != "online" || cfg.TTSOnlineBackend != "dashscope" || cfg.TTSDType != "bfloat16" || cfg.TTSAttention != "eager" {
		t.Fatalf("tts: %+v", cfg)
	}
	if cfg.TTSAPIURL != "https://example.com/v1" || cfg.TTSAPIModel != "gpt-x" || cfg.TTSAPITimeoutSeconds != 60 {
		t.Fatalf("tts api: %+v", cfg)
	}
	if cfg.ASREnabled {
		t.Fatalf("asr.enabled: %+v", cfg)
	}
	if cfg.ASRCPUThreads != 8 || cfg.ASRSmallBeamSize != 5 || cfg.ASRMediumBeamSize != 7 {
		t.Fatalf("asr: %+v", cfg)
	}
	if cfg.ASRAcceptSimilarity != 0.9 || cfg.ASRShortPhoneticSimilarity != 0.95 {
		t.Fatalf("asr sim: %+v", cfg)
	}
	if cfg.ConfigPath() != path {
		t.Fatalf("config path: %q", cfg.ConfigPath())
	}
}

// expand performs a tiny, test-only string substitution so the YAML
// fixture can use placeholder tokens instead of hard-coded OS paths.
func expand(b []byte, old, neu string) []byte {
	out := make([]byte, 0, len(b))
	i := 0
	for i < len(b) {
		if i+len(old) <= len(b) && string(b[i:i+len(old)]) == old {
			out = append(out, neu...)
			i += len(old)
			continue
		}
		out = append(out, b[i])
		i++
	}
	return out
}

func TestEnvOverrides(t *testing.T) {
	withClearedEnv(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte(`
server:
  port: 8000
tts:
  backend: local
`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AUDIOBOOK_SERVER_PORT", "9999")
	t.Setenv("AUDIOBOOK_TTS_BACKEND", "openai")
	t.Setenv("AUDIOBOOK_TTS_API_URL", "https://example.com/v1")

	cfg, err := LoadFrom(path)
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}
	if cfg.Port != 9999 {
		t.Fatalf("port override: %d", cfg.Port)
	}
	if cfg.TTSBackend != "online" || cfg.TTSOnlineBackend != "openai" {
		t.Fatalf("tts backend override: %q", cfg.TTSBackend)
	}
}

func TestNormalizeLegacyASRBackend(t *testing.T) {
	cfg := Config{ASRBackend: "dashscope"}
	cfg.normalizeLegacyBackends()
	if cfg.ASRBackend != "online" || cfg.ASROnlineBackend != "dashscope" {
		t.Fatalf("asr backend = %q, provider = %q", cfg.ASRBackend, cfg.ASROnlineBackend)
	}
}

func TestDefaultsWhenFileMissing(t *testing.T) {
	withClearedEnv(t)
	// Load() must succeed even if no config.yaml is on disk by
	// falling back to the in-code defaults. We chdir to an empty
	// temp dir so Viper does not pick up the project root file.
	dir := t.TempDir()
	chdir(t, dir)
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Port != 8787 {
		t.Fatalf("default port: %d", cfg.Port)
	}
	if cfg.TTSBackend != "local" {
		t.Fatalf("default tts backend: %q", cfg.TTSBackend)
	}
	if cfg.ASREnabled != true {
		t.Fatalf("default asr enabled: %v", cfg.ASREnabled)
	}
	if cfg.DataDir != "/data/audiobook" {
		t.Fatalf("default data dir: %q", cfg.DataDir)
	}
}

func TestDirectoriesAreCreated(t *testing.T) {
	withClearedEnv(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte(`
server:
  data_dir: `+filepath.Join(dir, "data")+`
  model_cache: `+filepath.Join(dir, "models")+`
`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadFrom(path)
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}
	for _, d := range []string{
		cfg.DataDir, cfg.JobsDir(), cfg.VoicesDir(),
		cfg.StagingDir(), cfg.CacheDir(), cfg.ModelCache,
	} {
		if _, err := os.Stat(d); err != nil {
			t.Fatalf("missing %s: %v", d, err)
		}
	}
}

func TestWriteRoundTrip(t *testing.T) {
	withClearedEnv(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "out.yaml")
	cfg := Config{
		Host: "0.0.0.0", Port: 9100,
		DataDir:     filepath.Join(dir, "data"),
		StaticDir:   "frontend/dist",
		ModelCache:  filepath.Join(dir, "models"),
		MaxUploadMB: 123, MaxEPUBFiles: 456, MaxEPUBUnpackedMB: 789,
		DefaultQuality: "fast", MaxRetries: 1,
		WorkerPollSeconds: 0.5, AACBitrate: "64k", LoudnessLUFS: -20, TruePeakDB: -3,
		TTSBackend: "online", TTSOnlineBackend: "openai", TTSModelPreset: "p", TTSModelClone: "c", TTSModelDesign: "d",
		TTSDevice: "cpu", TTSDType: "float32", TTSAttention: "sdpa",
		TTSAPIURL: "https://example.com/v1", TTSAPIModel: "m", TTSAPITimeoutSeconds: 30,
		ASREnabled: true, ASRBackend: "local", ASRLocalURL: "http://127.0.0.1:8792", ASRModel: "tiny", ASRModelMedium: "medium",
		ASRDevice: "cpu", ASRComputeType: "int8", ASRCPUThreads: 2,
		ASRSmallBeamSize: 1, ASRMediumBeamSize: 2,
		ASRAcceptSimilarity: 0.5, ASRShortPhoneticSimilarity: 0.6,
	}
	if err := Write(path, cfg); err != nil {
		t.Fatalf("Write: %v", err)
	}
	round, err := LoadFrom(path)
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}
	if round.Port != cfg.Port || round.TTSBackend != cfg.TTSBackend ||
		round.ASREnabled != cfg.ASREnabled || round.ASRModel != cfg.ASRModel ||
		round.AACBitrate != cfg.AACBitrate || round.MaxUploadMB != cfg.MaxUploadMB {
		t.Fatalf("round trip mismatch:\n got %+v\n want %+v", round, cfg)
	}
}

func TestDatabasePathResolution(t *testing.T) {
	withClearedEnv(t)
	// Relative sqlite:// URLs are resolved to a file path.
	if got, want := databasePath("sqlite:///var/lib/x.db", ""), filepath.FromSlash("var/lib/x.db"); got != want {
		t.Fatalf("relative: %q want %q", got, want)
	}
	// Absolute URLs get the leading slash back.
	if got, want := databasePath("sqlite:////data/x.db", ""), filepath.FromSlash("/data/x.db"); got != want {
		t.Fatalf("absolute: %q want %q", got, want)
	}
	// Empty input returns the fallback unchanged.
	if got := databasePath("", "/fallback/x.db"); got != "/fallback/x.db" {
		t.Fatalf("empty: %q", got)
	}
	// Unknown schemes pass through.
	if got := databasePath("/literal/path.db", ""); got != "/literal/path.db" {
		t.Fatalf("literal: %q", got)
	}
}

func TestSetConfigPath(t *testing.T) {
	withClearedEnv(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("server:\n  port: 1234\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadFrom(path)
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}
	cfg.SetConfigPath("/tmp/another.yaml")
	if cfg.ConfigPath() != "/tmp/another.yaml" {
		t.Fatalf("SetConfigPath did not stick: %q", cfg.ConfigPath())
	}
}
