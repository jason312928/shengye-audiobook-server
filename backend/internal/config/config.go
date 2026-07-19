package config

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const Prefix = "AUDIOBOOK_"

type Config struct {
	Host                       string
	Port                       int
	DataDir                    string
	DatabasePath               string
	StaticDir                  string
	ModelCache                 string
	MaxUploadMB                int64
	MaxEPUBFiles               int
	MaxEPUBUnpackedMB          int64
	DefaultQuality             string
	MaxRetries                 int
	TTSBackend                 string
	TTSModelPreset             string
	TTSModelClone              string
	TTSModelDesign             string
	TTSDevice                  string
	TTSDType                   string
	TTSAttention               string
	TTSAPIURL                  string
	TTSAPIModel                string
	TTSAPITimeoutSeconds       float64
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
	PipelineDepth              int
}

func Load() (Config, error) {
	loadDotEnv(".env")
	c := Config{
		Host: env("HOST", "0.0.0.0"), Port: envInt("PORT", 8787),
		DataDir: env("DATA_DIR", "/data/audiobook"), StaticDir: env("STATIC_DIR", "frontend/dist"),
		ModelCache: env("MODEL_CACHE", "/data/models"), MaxUploadMB: int64(envInt("MAX_UPLOAD_MB", 500)),
		MaxEPUBFiles: envInt("MAX_EPUB_FILES", 10000), MaxEPUBUnpackedMB: int64(envInt("MAX_EPUB_UNPACKED_MB", 2048)),
		DefaultQuality: env("DEFAULT_QUALITY", "standard"), MaxRetries: envInt("MAX_RETRIES", 2),
		TTSBackend: env("TTS_BACKEND", "local"), TTSModelPreset: env("TTS_MODEL_PRESET", "Qwen/Qwen3-TTS-12Hz-1.7B-CustomVoice"),
		TTSModelClone: env("TTS_MODEL_CLONE", "Qwen/Qwen3-TTS-12Hz-1.7B-Base"), TTSModelDesign: env("TTS_MODEL_DESIGN", "Qwen/Qwen3-TTS-12Hz-1.7B-VoiceDesign"),
		TTSDevice: env("TTS_DEVICE", "cuda:0"), TTSDType: env("TTS_DTYPE", "float16"), TTSAttention: env("TTS_ATTENTION", "sdpa"),
		TTSAPIURL: env("TTS_API_URL", ""), TTSAPIModel: env("TTS_API_MODEL", ""), TTSAPITimeoutSeconds: envFloat("TTS_API_TIMEOUT_SECONDS", 120), AACBitrate: env("AAC_BITRATE", "96k"),
		LoudnessLUFS: envFloat("LOUDNESS_LUFS", -18), TruePeakDB: envFloat("TRUE_PEAK_DB", -2),
		WorkerPollSeconds: envFloat("WORKER_POLL_SECONDS", 1), ASREnabled: envBool("ASR_ENABLED", true), ASRModel: env("ASR_MODEL", "small"), ASRModelMedium: env("ASR_MODEL_MEDIUM", "medium"), ASRDevice: env("ASR_DEVICE", "cpu"), ASRComputeType: env("ASR_COMPUTE_TYPE", "int8"), ASRCPUThreads: envInt("ASR_CPU_THREADS", 6), ASRSmallBeamSize: envInt("ASR_SMALL_BEAM_SIZE", 1), ASRMediumBeamSize: envInt("ASR_MEDIUM_BEAM_SIZE", 3), ASRAcceptSimilarity: envFloat("ASR_ACCEPT_SIMILARITY", .78), ASRShortPhoneticSimilarity: envFloat("ASR_SHORT_PHONETIC_SIMILARITY", .88), PipelineDepth: envInt("PIPELINE_DEPTH", 2),
	}
	for _, d := range []string{c.DataDir, c.JobsDir(), c.VoicesDir(), c.StagingDir(), c.CacheDir(), filepath.Join(c.DataDir, "db"), c.ModelCache} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return Config{}, err
		}
	}
	c.DatabasePath = databasePath(env("DATABASE_URL", ""), filepath.Join(c.DataDir, "db", "audiobook.sqlite3"))
	return c, nil
}

func (c Config) Address() string    { return fmt.Sprintf("%s:%d", c.Host, c.Port) }
func (c Config) JobsDir() string    { return filepath.Join(c.DataDir, "jobs") }
func (c Config) VoicesDir() string  { return filepath.Join(c.DataDir, "voices") }
func (c Config) StagingDir() string { return filepath.Join(c.DataDir, "staging") }
func (c Config) CacheDir() string   { return filepath.Join(c.DataDir, "cache", "segments") }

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

func env(key, fallback string) string {
	if v := os.Getenv(Prefix + key); v != "" {
		return v
	}
	return fallback
}
func envInt(key string, fallback int) int {
	v, e := strconv.Atoi(env(key, ""))
	if e == nil {
		return v
	}
	return fallback
}
func envFloat(key string, fallback float64) float64 {
	v, e := strconv.ParseFloat(env(key, ""), 64)
	if e == nil {
		return v
	}
	return fallback
}
func envBool(key string, fallback bool) bool {
	v, e := strconv.ParseBool(env(key, ""))
	if e == nil {
		return v
	}
	return fallback
}

func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		line := strings.TrimSpace(s.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok || os.Getenv(strings.TrimSpace(key)) != "" {
			continue
		}
		_ = os.Setenv(strings.TrimSpace(key), strings.Trim(strings.TrimSpace(value), "\"'"))
	}
}
