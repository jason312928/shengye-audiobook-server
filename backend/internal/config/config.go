// Package config loads bootstrap and legacy Audiobook configuration. Runtime
// settings and model routing become database-owned after one-time migration;
// YAML/environment values are still read first so the controller can locate
// SQLite and import older deployments safely.
//
//	container      → set AUDIOBOOK_* env vars
//	local dev      → config.yaml locates SQLite
//	supervisor     → .env is sourced into env vars, which then override
//
// The exported Config struct is intentionally flat so that downstream
// packages (api/, controller/, service/) can keep using the same
// Cfg.TTSBackend / Cfg.MaxUploadMB / ... field accessors they had
// before. The nested YAML layout is purely for human readability.
package config

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/viper"
)

// Prefix is the environment-variable prefix that Viper treats as
// overrides. It is exported because the settings API also relies on
// it to compute the persisted key names.
const Prefix = "AUDIOBOOK_"

// EnvSep is the Viper key separator. Nested YAML keys like
// "tts.backend" are mapped to AUDIOBOOK_TTS_BACKEND.
const EnvSep = "."

// FirstNonEmpty returns the first configured value. It is shared by startup
// and provider clients when file configuration takes precedence over a
// secret supplied through the environment.
func FirstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

// Config is the in-memory, flat representation of all controller
// settings. The fields are intentionally exported and unvalidated at
// this layer — the runtime settings API performs range / choice
// validation when the user submits changes.
type Config struct {
	Host              string
	Port              int
	DataDir           string
	DatabasePath      string
	StaticDir         string
	ModelCache        string
	MaxUploadMB       int64
	MaxEPUBFiles      int
	MaxEPUBUnpackedMB int64
	DefaultQuality      string
	MaxRetries          int
	FFmpegMaxRetries    int
	FFmpegRetryBaseMs   int
	TTSBackend        string
	TTSModelPreset    string
	TTSModelClone     string
	TTSModelDesign    string
	TTSDevice         string
	TTSDType          string
	TTSAttention      string
	TTSAPIURL         string
	// TTSAPIKey is read from the YAML file when set. It is also
	// honoured from the AUDIOBOOK_TTS_API_KEY environment variable
	// at boot, so existing container deployments keep working
	// without writing secrets to disk.
	TTSAPIKey            string
	TTSAPIModel          string
	TTSAPITimeoutSeconds float64
	// TTSOnlineBackend selects the remote provider when TTSBackend=="online":
	// "dashscope" (Qwen TTS), "openai" (OpenAI-compatible /v1/audio/speech),
	// or "generic" (user-defined HTTP request/response template — the
	// third-party escape hatch).
	TTSOnlineBackend      string
	TTSAPIRequestTemplate string
	TTSAPIResponsePath    string
	TTSAPIExtraHeaders    string
	// TTSLocalURL is the base URL of the local Python Qwen3-TTS model
	// server. The Go TTS worker calls http(s)://<TTSLocalURL>/synthesize.
	TTSLocalURL string
	// TTSLocalTimeoutSeconds is the per-request timeout for the local
	// server. Defaults to 30 minutes (Qwen3-TTS cold-start is slow).
	TTSLocalTimeoutSeconds float64
	// ASRBackend mirrors TTSBackend: "local" | "online" | "auto".
	ASRBackend string
	// ASROnlineBackend names the online provider: "dashscope",
	// "openai", or "generic" (template-based).
	ASROnlineBackend string
	// ASRAPIURL / ASRAPIKey / ASRAPIModel / ASRAPIRequestTemplate /
	// ASRAPIResponsePath / ASRAPIExtraHeaders drive the generic
	// template engine. ASRAPIKey falls back to the
	// AUDIOBOOK_ASR_API_KEY env var at boot.
	ASRAPIURL             string
	ASRAPIKey             string
	ASRAPIModel           string
	ASRAPIRequestTemplate string
	ASRAPIResponsePath    string
	ASRAPIExtraHeaders    string
	ASRAPITimeoutSeconds  float64
	// ASRLocalURL is the base URL of the local Python faster-whisper
	// server. The Go ASR worker calls <ASRLocalURL>/transcribe.
	ASRLocalURL string
	// ASRLocalTimeoutSeconds is the per-request timeout for the local
	// server. Defaults to 5 minutes.
	ASRLocalTimeoutSeconds float64
	// TTSWorkerCount / ASRWorkerCount / AssemblerWorkerCount control
	// how many concurrent worker goroutines the controller spawns for
	// each pipeline stage. Defaults: 2 / 1 / 1.
	TTSWorkerCount             int
	ASRWorkerCount             int
	AssemblerWorkerCount       int
	AACBitrate                 string
	LoudnessLUFS               float64
	TruePeakDB                 float64
	WorkerPollSeconds          float64
	ASREnabled                 bool
	ASRModel                   string
	ASRModelMedium             string
	ASRDevice                  string
	ASRComputeType             string
	ASRCPUThreads              int
	ASRSmallBeamSize           int
	ASRMediumBeamSize          int
	ASRAcceptSimilarity        float64
	ASRShortPhoneticSimilarity float64

	// Inference lifecycle management. When InferenceManageLocally is
	// true (the default for local dev) the Go Controller spawns and
	// supervises the Python `audiobook_inference` servers itself, so
	// the operator only has to start the Controller binary. In
	// production deployments where an external process supervisor
	// (supervisord, systemd, k8s) is already running those Python
	// services, set this to false and the Controller will skip the
	// child management entirely.
	InferenceManageLocally bool
	// InferencePython is the absolute path to the Python interpreter
	// used to launch the local servers. Empty means auto-detect
	// (python3 then python on PATH).
	InferencePython string
	// InferenceWorkingDir is the working directory the Python
	// children should be spawned in. Empty means inherit the
	// Controller's current working directory.
	InferenceWorkingDir string
	// InferencePythonPath is the directory that contains the
	// `audiobook_inference` Python package; passed as PYTHONPATH
	// to the children. Empty means auto-detect: <cwd>/inference/src,
	// then <exe-dir>/inference/src.
	InferencePythonPath string

	// configPath is the on-disk path of the YAML file that was
	// loaded. It is used by the settings API to write updates back
	// to the same location.
	configPath string
}

// Address returns the host:port pair the HTTP server should bind to.
func (c Config) Address() string { return fmt.Sprintf("%s:%d", c.Host, c.Port) }

// JobsDir is the directory holding per-job worktrees.
func (c Config) JobsDir() string { return filepath.Join(c.DataDir, "jobs") }

// VoicesDir is the directory holding cloned voice assets.
func (c Config) VoicesDir() string { return filepath.Join(c.DataDir, "voices") }

// BookshelfDir holds persisted uploaded books on the shelf.
func (c Config) BookshelfDir() string { return filepath.Join(c.DataDir, "bookshelf") }

// StagingDir holds temporary uploaded files before they are committed
// to a job worktree.
func (c Config) StagingDir() string { return filepath.Join(c.DataDir, "staging") }

// CacheDir is where per-segment audio / fingerprint cache lives.
func (c Config) CacheDir() string { return filepath.Join(c.DataDir, "cache", "segments") }

// ConfigPath returns the resolved path of the YAML file that the
// loader used (or wrote). The settings API exposes this to the UI so
// the user knows where their changes are persisted.
func (c Config) ConfigPath() string { return c.configPath }

// SetConfigPath records the on-disk path that should be written to
// on the next save. It is used after Load() to make the in-memory
// Config carry the path even when no file was found on disk.
func (c *Config) SetConfigPath(p string) { c.configPath = p }

// Load reads the configuration from disk. Search order:
//
//  1. The file pointed to by AUDIOBOOK_CONFIG (absolute or relative).
//  2. ./config.yaml (relative to the process working directory).
//  3. /etc/audiobook/config.yaml (system-wide).
//
// When none of the above exist, Viper still starts with the in-code
// defaults so the binary can boot in a fresh checkout. In that case
// ConfigPath() returns the first candidate that would have been used,
// which lets the settings API create the file on first save.
//
// All keys may be overridden by AUDIOBOOK_<SECTION>_<KEY> environment
// variables (e.g. AUDIOBOOK_TTS_BACKEND=dashscope). The override is
// always applied last so the process-level env wins over the file.
func Load() (Config, error) {
	return loadFrom("", false)
}

// LoadFrom loads configuration from the given file path. The file
// must exist; missing files are reported as an error so callers can
// distinguish "first run" from "no config" if they want to.
func LoadFrom(path string) (Config, error) {
	return loadFrom(path, true)
}

func loadFrom(explicit string, mustExist bool) (Config, error) {
	v := newViper()
	candidates := configCandidates(explicit)
	if mustExist && explicit != "" {
		v.SetConfigFile(explicit)
		if err := v.ReadInConfig(); err != nil {
			return Config{}, fmt.Errorf("read config %s: %w", explicit, err)
		}
	} else {
		v.SetConfigName("config")
		v.SetConfigType("yaml")
		for _, dir := range candidates {
			v.AddConfigPath(dir)
		}
		// Viper only returns an error when no provider can be found
		// at all. We tolerate that here and rely on the in-code
		// defaults so the binary still boots cleanly.
		_ = v.ReadInConfig()
	}

	cfg := configFromViper(v)
	cfg.normalizeLegacyBackends()
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	if err := cfg.ensureDirectories(); err != nil {
		return Config{}, err
	}
	cfg.configPath = resolveConfigPath(explicit, v.ConfigFileUsed(), candidates)
	cfg.DatabasePath = databasePath(v.GetString("server.database_url"),
		filepath.Join(cfg.DataDir, "db", "audiobook.sqlite3"))
	return cfg, nil
}

func (c *Config) normalizeLegacyBackends() {
	switch c.TTSBackend {
	case "dashscope", "openai", "generic":
		c.TTSOnlineBackend = c.TTSBackend
		c.TTSBackend = "online"
	}
	switch c.ASRBackend {
	case "dashscope", "openai", "generic":
		c.ASROnlineBackend = c.ASRBackend
		c.ASRBackend = "online"
	}
}

// Validate rejects configuration that would otherwise fail only after a
// worker has claimed a task. Startup validation keeps misconfiguration out of
// the durable retry queue.
func (c Config) Validate() error {
	if c.MaxRetries < 0 {
		return fmt.Errorf("task.max_retries 不能为负数")
	}
	if c.WorkerPollSeconds <= 0 {
		return fmt.Errorf("task.worker_poll_seconds 必须大于 0")
	}
	if err := validateBackend("tts", c.TTSBackend, c.TTSAPIURL, c.TTSLocalURL); err != nil {
		return err
	}
	if c.ASREnabled {
		if err := validateBackend("asr", c.ASRBackend, c.ASRAPIURL, c.ASRLocalURL); err != nil {
			return err
		}
	}
	for name, raw := range map[string]string{
		"tts.local_url": c.TTSLocalURL, "tts.api_url": c.TTSAPIURL,
		"asr.local_url": c.ASRLocalURL, "asr.api_url": c.ASRAPIURL,
	} {
		if raw == "" {
			continue
		}
		parsed, err := url.Parse(raw)
		if err != nil || parsed.Scheme == "" || parsed.Host == "" {
			return fmt.Errorf("%s 不是有效的 HTTP URL: %q", name, raw)
		}
	}
	return nil
}

func validateBackend(name, backend, onlineURL, localURL string) error {
	switch backend {
	case "local":
		if localURL == "" {
			return fmt.Errorf("%s.backend=local 时必须配置 %s.local_url", name, name)
		}
	case "online":
		if onlineURL == "" {
			return fmt.Errorf("%s.backend=online 时必须配置 %s.api_url", name, name)
		}
	case "auto":
		if onlineURL == "" && localURL == "" {
			return fmt.Errorf("%s.backend=auto 时至少配置在线或本地后端", name)
		}
	default:
		return fmt.Errorf("%s.backend=%q 无效，应为 local / online / auto", name, backend)
	}
	return nil
}

// newViper constructs a Viper instance pre-configured with our
// defaults, the AUDIOBOOK_ env prefix and the dot-to-underscore
// replacer that maps nested keys to flat env vars.
func newViper() *viper.Viper {
	v := viper.New()
	v.SetEnvPrefix(strings.TrimSuffix(Prefix, "_"))
	v.SetEnvKeyReplacer(strings.NewReplacer(EnvSep, "_"))
	v.AutomaticEnv()
	applyDefaults(v)
	return v
}

// applyDefaults registers every key in Viper's default registry. This
// is what lets a fresh checkout boot without any config.yaml on
// disk: GetInt / GetString return these values when nothing else is
// set.
func applyDefaults(v *viper.Viper) {
	v.SetDefault("server.host", "0.0.0.0")
	v.SetDefault("server.port", 8787)
	v.SetDefault("server.data_dir", "/data/audiobook")
	v.SetDefault("server.database_url", "")
	v.SetDefault("server.static_dir", "frontend/dist")
	v.SetDefault("server.model_cache", "/data/models")
	v.SetDefault("server.max_upload_mb", 500)
	v.SetDefault("server.max_epub_files", 10000)
	v.SetDefault("server.max_epub_unpacked_mb", 2048)

	v.SetDefault("task.default_quality", "standard")
	v.SetDefault("task.max_retries", 2)
	v.SetDefault("task.ffmpeg_max_retries", 3)
	v.SetDefault("task.ffmpeg_retry_base_ms", 1000)
	v.SetDefault("task.worker_poll_seconds", 1.0)
	v.SetDefault("task.aac_bitrate", "96k")
	v.SetDefault("task.loudness_lufs", -18.0)
	v.SetDefault("task.true_peak_db", -2.0)

	v.SetDefault("tts.backend", "local")
	v.SetDefault("tts.model_preset", "Qwen/Qwen3-TTS-12Hz-1.7B-CustomVoice")
	v.SetDefault("tts.model_clone", "Qwen/Qwen3-TTS-12Hz-1.7B-Base")
	v.SetDefault("tts.model_design", "Qwen/Qwen3-TTS-12Hz-1.7B-VoiceDesign")
	v.SetDefault("tts.device", "cuda:0")
	v.SetDefault("tts.dtype", "float16")
	v.SetDefault("tts.attention", "sdpa")
	v.SetDefault("tts.api_url", "")
	v.SetDefault("tts.api_key", "")
	v.SetDefault("tts.api_model", "")
	v.SetDefault("tts.api_timeout_seconds", 120.0)
	v.SetDefault("tts.online_backend", "dashscope")
	v.SetDefault("tts.api_request_template", "")
	v.SetDefault("tts.api_response_path", "")
	v.SetDefault("tts.api_extra_headers", "")
	v.SetDefault("tts.local_url", "http://127.0.0.1:8791")
	v.SetDefault("tts.local_timeout_seconds", 1800.0)
	v.SetDefault("tts.worker_count", 2)

	v.SetDefault("asr.enabled", true)
	v.SetDefault("asr.model", "small")
	v.SetDefault("asr.model_medium", "medium")
	v.SetDefault("asr.device", "cpu")
	v.SetDefault("asr.compute_type", "int8")
	v.SetDefault("asr.cpu_threads", 6)
	v.SetDefault("asr.small_beam_size", 1)
	v.SetDefault("asr.medium_beam_size", 3)
	v.SetDefault("asr.accept_similarity", 0.78)
	v.SetDefault("asr.short_phonetic_similarity", 0.88)
	v.SetDefault("asr.local_url", "http://127.0.0.1:8792")
	v.SetDefault("asr.local_timeout_seconds", 300.0)
	v.SetDefault("asr.worker_count", 1)
	// ASR online (mirrors TTS online): built-in OpenAI / DashScope
	// protocols plus a generic request-template escape hatch.
	v.SetDefault("asr.backend", "local")
	v.SetDefault("asr.online_backend", "generic")
	v.SetDefault("asr.api_url", "")
	v.SetDefault("asr.api_key", "")
	v.SetDefault("asr.api_model", "")
	v.SetDefault("asr.api_timeout_seconds", 60.0)
	v.SetDefault("asr.api_request_template", "")
	v.SetDefault("asr.api_response_path", "")
	v.SetDefault("asr.api_extra_headers", "")

	v.SetDefault("assembler.worker_count", 1)

	// Inference domain. Defaults to "true" so a single `audiobook-api`
	// invocation is enough on a developer laptop; production deployments
	// that already supervise the Python servers externally flip this
	// off (see ops/supervisor/audiobook.conf.in).
	v.SetDefault("inference.manage_locally", true)
	v.SetDefault("inference.python", "")
	v.SetDefault("inference.working_dir", "")
	v.SetDefault("inference.python_path", "")
}

// configFromViper projects the nested Viper view onto the flat
// Config struct. Every accessor goes through Viper so that env-var
// overrides (and future remote config providers) just work.
func configFromViper(v *viper.Viper) Config {
	cfg := Config{
		Host:                       v.GetString("server.host"),
		Port:                       v.GetInt("server.port"),
		DataDir:                    v.GetString("server.data_dir"),
		StaticDir:                  v.GetString("server.static_dir"),
		ModelCache:                 v.GetString("server.model_cache"),
		MaxUploadMB:                int64(v.GetInt("server.max_upload_mb")),
		MaxEPUBFiles:               v.GetInt("server.max_epub_files"),
		MaxEPUBUnpackedMB:          int64(v.GetInt("server.max_epub_unpacked_mb")),
		DefaultQuality:             v.GetString("task.default_quality"),
		MaxRetries:                 v.GetInt("task.max_retries"),
		FFmpegMaxRetries:           v.GetInt("task.ffmpeg_max_retries"),
		FFmpegRetryBaseMs:          v.GetInt("task.ffmpeg_retry_base_ms"),
		WorkerPollSeconds:          v.GetFloat64("task.worker_poll_seconds"),
		AACBitrate:                 v.GetString("task.aac_bitrate"),
		LoudnessLUFS:               v.GetFloat64("task.loudness_lufs"),
		TruePeakDB:                 v.GetFloat64("task.true_peak_db"),
		TTSBackend:                 v.GetString("tts.backend"),
		TTSModelPreset:             v.GetString("tts.model_preset"),
		TTSModelClone:              v.GetString("tts.model_clone"),
		TTSModelDesign:             v.GetString("tts.model_design"),
		TTSDevice:                  v.GetString("tts.device"),
		TTSDType:                   v.GetString("tts.dtype"),
		TTSAttention:               v.GetString("tts.attention"),
		TTSAPIURL:                  v.GetString("tts.api_url"),
		TTSAPIKey:                  v.GetString("tts.api_key"),
		TTSAPIModel:                v.GetString("tts.api_model"),
		TTSAPITimeoutSeconds:       v.GetFloat64("tts.api_timeout_seconds"),
		TTSOnlineBackend:           v.GetString("tts.online_backend"),
		TTSAPIRequestTemplate:      v.GetString("tts.api_request_template"),
		TTSAPIResponsePath:         v.GetString("tts.api_response_path"),
		TTSAPIExtraHeaders:         v.GetString("tts.api_extra_headers"),
		TTSLocalURL:                v.GetString("tts.local_url"),
		TTSLocalTimeoutSeconds:     v.GetFloat64("tts.local_timeout_seconds"),
		TTSWorkerCount:             v.GetInt("tts.worker_count"),
		ASREnabled:                 v.GetBool("asr.enabled"),
		ASRModel:                   v.GetString("asr.model"),
		ASRModelMedium:             v.GetString("asr.model_medium"),
		ASRDevice:                  v.GetString("asr.device"),
		ASRComputeType:             v.GetString("asr.compute_type"),
		ASRCPUThreads:              v.GetInt("asr.cpu_threads"),
		ASRSmallBeamSize:           v.GetInt("asr.small_beam_size"),
		ASRMediumBeamSize:          v.GetInt("asr.medium_beam_size"),
		ASRAcceptSimilarity:        v.GetFloat64("asr.accept_similarity"),
		ASRShortPhoneticSimilarity: v.GetFloat64("asr.short_phonetic_similarity"),
		ASRLocalURL:                v.GetString("asr.local_url"),
		ASRLocalTimeoutSeconds:     v.GetFloat64("asr.local_timeout_seconds"),
		ASRWorkerCount:             v.GetInt("asr.worker_count"),
		ASRBackend:                 v.GetString("asr.backend"),
		ASROnlineBackend:           v.GetString("asr.online_backend"),
		ASRAPIURL:                  v.GetString("asr.api_url"),
		ASRAPIKey:                  v.GetString("asr.api_key"),
		ASRAPIModel:                v.GetString("asr.api_model"),
		ASRAPITimeoutSeconds:       v.GetFloat64("asr.api_timeout_seconds"),
		ASRAPIRequestTemplate:      v.GetString("asr.api_request_template"),
		ASRAPIResponsePath:         v.GetString("asr.api_response_path"),
		ASRAPIExtraHeaders:         v.GetString("asr.api_extra_headers"),
		AssemblerWorkerCount:       v.GetInt("assembler.worker_count"),
		InferenceManageLocally:     v.GetBool("inference.manage_locally"),
		InferencePython:            v.GetString("inference.python"),
		InferenceWorkingDir:        v.GetString("inference.working_dir"),
		InferencePythonPath:        v.GetString("inference.python_path"),
	}
	return cfg
}

// configCandidates returns the search order used by Viper when no
// explicit file path is supplied. The first entry is the working
// directory, the last is the system-wide default.
func configCandidates(explicit string) []string {
	if explicit != "" {
		if abs, err := filepath.Abs(explicit); err == nil {
			return []string{filepath.Dir(abs)}
		}
		return []string{filepath.Dir(explicit)}
	}
	if cwd, err := os.Getwd(); err == nil {
		return []string{cwd, "/etc/audiobook"}
	}
	return []string{"/etc/audiobook"}
}

// resolveConfigPath decides which path the settings API should write
// to. If a file was actually loaded we return that path, otherwise
// the first candidate so the first save creates the file there.
func resolveConfigPath(explicit, used string, candidates []string) string {
	if explicit != "" {
		return explicit
	}
	if used != "" {
		return used
	}
	if len(candidates) > 0 {
		return filepath.Join(candidates[0], "config.yaml")
	}
	return "config.yaml"
}

// ensureDirectories creates every data directory the controller
// needs on first boot. It is safe to call repeatedly.
func (c Config) ensureDirectories() error {
	for _, d := range []string{
		c.DataDir,
		c.JobsDir(),
		c.VoicesDir(),
		c.BookshelfDir(),
		c.StagingDir(),
		c.CacheDir(),
		filepath.Join(c.DataDir, "db"),
		c.ModelCache,
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	return nil
}

// databasePath mirrors the previous helper that decoded the
// sqlite:// URL form into a local file path.
func databasePath(raw, fallback string) string {
	if raw == "" {
		return fallback
	}
	for _, prefix := range []string{"sqlite:////", "sqlite:///"} {
		if strings.HasPrefix(raw, prefix) {
			p := strings.TrimPrefix(raw, prefix)
			if prefix == "sqlite:////" {
				p = "/" + p
			}
			return filepath.FromSlash(p)
		}
	}
	return raw
}
