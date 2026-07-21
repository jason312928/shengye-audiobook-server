package config

import (
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// yamlSections is the on-disk representation of the Config struct.
// Each subsection mirrors the layout documented in config.yaml.example
// and is written verbatim by Write. We keep this separate from the
// flat Config type so that the runtime view stays ergonomic for
// callers while the persisted form stays human-friendly.
type yamlSections struct {
	Server    yamlServer    `yaml:"server"`
	Task      yamlTask      `yaml:"task"`
	TTS       yamlTTS       `yaml:"tts"`
	ASR       yamlASR       `yaml:"asr"`
	Inference yamlInference `yaml:"inference"`
	Assembler yamlAssembler `yaml:"assembler"`
}

type yamlServer struct {
	Host              string `yaml:"host"`
	Port              int    `yaml:"port"`
	DataDir           string `yaml:"data_dir"`
	DatabaseURL       string `yaml:"database_url"`
	StaticDir         string `yaml:"static_dir"`
	ModelCache        string `yaml:"model_cache"`
	MaxUploadMB       int64  `yaml:"max_upload_mb"`
	MaxEPUBFiles      int    `yaml:"max_epub_files"`
	MaxEPUBUnpackedMB int64  `yaml:"max_epub_unpacked_mb"`
}

type yamlTask struct {
	DefaultQuality    string  `yaml:"default_quality"`
	MaxRetries        int     `yaml:"max_retries"`
	WorkerPollSeconds float64 `yaml:"worker_poll_seconds"`
	AACBitrate        string  `yaml:"aac_bitrate"`
	LoudnessLUFS      float64 `yaml:"loudness_lufs"`
	TruePeakDB        float64 `yaml:"true_peak_db"`
}

type yamlTTS struct {
	Backend             string  `yaml:"backend"`
	ModelPreset         string  `yaml:"model_preset"`
	ModelClone          string  `yaml:"model_clone"`
	ModelDesign         string  `yaml:"model_design"`
	Device              string  `yaml:"device"`
	DType               string  `yaml:"dtype"`
	Attention           string  `yaml:"attention"`
	APIURL              string  `yaml:"api_url"`
	APIKey              string  `yaml:"api_key"`
	APIModel            string  `yaml:"api_model"`
	APITimeoutSeconds   float64 `yaml:"api_timeout_seconds"`
	OnlineBackend       string  `yaml:"online_backend"`
	APIRequestTemplate  string  `yaml:"api_request_template"`
	APIResponsePath     string  `yaml:"api_response_path"`
	APIExtraHeaders     string  `yaml:"api_extra_headers"`
	LocalURL            string  `yaml:"local_url"`
	LocalTimeoutSeconds float64 `yaml:"local_timeout_seconds"`
	WorkerCount         int     `yaml:"worker_count"`
}

type yamlASR struct {
	Enabled                 bool    `yaml:"enabled"`
	Model                   string  `yaml:"model"`
	ModelMedium             string  `yaml:"model_medium"`
	Device                  string  `yaml:"device"`
	ComputeType             string  `yaml:"compute_type"`
	CPUThreads              int     `yaml:"cpu_threads"`
	SmallBeamSize           int     `yaml:"small_beam_size"`
	MediumBeamSize          int     `yaml:"medium_beam_size"`
	AcceptSimilarity        float64 `yaml:"accept_similarity"`
	ShortPhoneticSimilarity float64 `yaml:"short_phonetic_similarity"`
	LocalURL                string  `yaml:"local_url"`
	LocalTimeoutSeconds     float64 `yaml:"local_timeout_seconds"`
	WorkerCount             int     `yaml:"worker_count"`
	// Online (mirrors TTSOnline). Today only "generic" is wired.
	Backend            string  `yaml:"backend"`
	OnlineBackend      string  `yaml:"online_backend"`
	APIURL             string  `yaml:"api_url"`
	APIKey             string  `yaml:"api_key"`
	APIModel           string  `yaml:"api_model"`
	APITimeoutSeconds  float64 `yaml:"api_timeout_seconds"`
	APIRequestTemplate string  `yaml:"api_request_template"`
	APIResponsePath    string  `yaml:"api_response_path"`
	APIExtraHeaders    string  `yaml:"api_extra_headers"`
}

type yamlAssembler struct {
	WorkerCount int `yaml:"worker_count"`
}

type yamlInference struct {
	ManageLocally bool   `yaml:"manage_locally"`
	Python        string `yaml:"python"`
	WorkingDir    string `yaml:"working_dir"`
	PythonPath    string `yaml:"python_path"`
}

// toYAML projects the flat Config struct onto the nested YAML
// representation. The inverse is done by Load(); the two functions
// are kept symmetric on purpose so the persisted file is round-trip
// stable.
func (c Config) toYAML() yamlSections {
	return yamlSections{
		Server: yamlServer{
			Host:              c.Host,
			Port:              c.Port,
			DataDir:           c.DataDir,
			DatabaseURL:       c.databaseURL(),
			StaticDir:         c.StaticDir,
			ModelCache:        c.ModelCache,
			MaxUploadMB:       c.MaxUploadMB,
			MaxEPUBFiles:      c.MaxEPUBFiles,
			MaxEPUBUnpackedMB: c.MaxEPUBUnpackedMB,
		},
		Task: yamlTask{
			DefaultQuality:    c.DefaultQuality,
			MaxRetries:        c.MaxRetries,
			WorkerPollSeconds: c.WorkerPollSeconds,
			AACBitrate:        c.AACBitrate,
			LoudnessLUFS:      c.LoudnessLUFS,
			TruePeakDB:        c.TruePeakDB,
		},
		TTS: yamlTTS{
			Backend:             c.TTSBackend,
			ModelPreset:         c.TTSModelPreset,
			ModelClone:          c.TTSModelClone,
			ModelDesign:         c.TTSModelDesign,
			Device:              c.TTSDevice,
			DType:               c.TTSDType,
			Attention:           c.TTSAttention,
			APIURL:              c.TTSAPIURL,
			APIKey:              c.TTSAPIKey,
			APIModel:            c.TTSAPIModel,
			APITimeoutSeconds:   c.TTSAPITimeoutSeconds,
			OnlineBackend:       c.TTSOnlineBackend,
			APIRequestTemplate:  c.TTSAPIRequestTemplate,
			APIResponsePath:     c.TTSAPIResponsePath,
			APIExtraHeaders:     c.TTSAPIExtraHeaders,
			LocalURL:            c.TTSLocalURL,
			LocalTimeoutSeconds: c.TTSLocalTimeoutSeconds,
			WorkerCount:         c.TTSWorkerCount,
		},
		ASR: yamlASR{
			Enabled:                 c.ASREnabled,
			Model:                   c.ASRModel,
			ModelMedium:             c.ASRModelMedium,
			Device:                  c.ASRDevice,
			ComputeType:             c.ASRComputeType,
			CPUThreads:              c.ASRCPUThreads,
			SmallBeamSize:           c.ASRSmallBeamSize,
			MediumBeamSize:          c.ASRMediumBeamSize,
			AcceptSimilarity:        c.ASRAcceptSimilarity,
			ShortPhoneticSimilarity: c.ASRShortPhoneticSimilarity,
			LocalURL:                c.ASRLocalURL,
			LocalTimeoutSeconds:     c.ASRLocalTimeoutSeconds,
			WorkerCount:             c.ASRWorkerCount,
			Backend:                 c.ASRBackend,
			OnlineBackend:           c.ASROnlineBackend,
			APIURL:                  c.ASRAPIURL,
			APIKey:                  c.ASRAPIKey,
			APIModel:                c.ASRAPIModel,
			APITimeoutSeconds:       c.ASRAPITimeoutSeconds,
			APIRequestTemplate:      c.ASRAPIRequestTemplate,
			APIResponsePath:         c.ASRAPIResponsePath,
			APIExtraHeaders:         c.ASRAPIExtraHeaders,
		},
		Inference: yamlInference{
			ManageLocally: c.InferenceManageLocally,
			Python:        c.InferencePython,
			WorkingDir:    c.InferenceWorkingDir,
			PythonPath:    c.InferencePythonPath,
		},
		Assembler: yamlAssembler{WorkerCount: c.AssemblerWorkerCount},
	}
}

// databaseURL reverses databasePath() to recover the canonical
// sqlite:/// form so the on-disk YAML stays self-describing.
func (c Config) databaseURL() string {
	if c.DatabasePath == "" {
		return ""
	}
	if abs, err := filepath.Abs(c.DatabasePath); err == nil {
		if filepath.IsAbs(abs) {
			return "sqlite:////" + filepath.ToSlash(abs)
		}
		return "sqlite:///" + filepath.ToSlash(abs)
	}
	return c.DatabasePath
}

// Write serialises c as YAML to path, creating the parent directory
// if necessary. The file is rewritten in full: any comments the user
// added by hand are lost (this matches the typical behaviour of
// "save settings" forms). The schema and key names are kept stable
// by yamlSections above, so external tooling that reads the file
// does not need to track UI changes.
func Write(path string, c Config) error {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	data, err := yaml.Marshal(c.toYAML())
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}
	// Prepend a short header so the file is recognisable when
	// opened by hand. The body itself is well-formed YAML.
	header := "# Audiobook Controller 配置 — 由 Controller 自动生成。\n" +
		"# 字段说明见 config.yaml.example；任何键都可被 AUDIOBOOK_<SECTION>_<KEY> 环境变量覆盖。\n"
	body := header + string(data)
	return os.WriteFile(path, []byte(body), 0o644)
}
