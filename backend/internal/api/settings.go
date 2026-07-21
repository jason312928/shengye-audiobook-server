package api

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"

	"audiobook/backend/internal/config"
	"audiobook/backend/internal/runtimeconfig"

	"github.com/gin-gonic/gin"
)

// runtimeField is the typed shape of a configurable setting shown in
// the UI. The frontend renders inputs based on Type and validates
// against Minimum/Maximum/Choices. YAMLKey retains the stable dotted path used
// by the Config projection; persistence itself is database-backed.
type runtimeField struct {
	Key         string   `json:"key"`
	Label       string   `json:"label"`
	Group       string   `json:"group"`
	Type        string   `json:"type"`
	Value       any      `json:"value"`
	Choices     []string `json:"choices"`
	Minimum     *float64 `json:"minimum"`
	Maximum     *float64 `json:"maximum"`
	Hint        *string  `json:"hint"`
	YAMLKey     string   `json:"-"`
	EnvKey      string   `json:"-"`
	EnvOverride bool     `json:"overridden_by_env"`
}

func (a *API) settings(c *gin.Context) {
	c.JSON(200, gin.H{
		"max_upload_mb":   a.App.Config.MaxUploadMB,
		"default_quality": a.App.Config.DefaultQuality,
		"max_retries":     a.App.Config.MaxRetries,
		"tts_backend":     a.App.Config.TTSBackend,
		"models":          gin.H{"preset": a.App.Config.TTSModelPreset, "clone": a.App.Config.TTSModelClone, "design": a.App.Config.TTSModelDesign},
		"device":          a.App.Config.TTSDevice,
		"dtype":           a.App.Config.TTSDType,
		"attention":       a.App.Config.TTSAttention,
		"asr_backend":     a.App.Config.ASRBackend,
		"asr_enabled":     a.App.Config.ASREnabled,
		"loudness_lufs":   a.App.Config.LoudnessLUFS,
		"true_peak_db":    a.App.Config.TruePeakDB,
	})
}

func ptrFloat(v float64) *float64 { return &v }
func ptrString(v string) *string  { return &v }

// field constructs a runtimeField. yamlKey is the stable dotted path used to
// project submitted database settings onto Config.
func field(key, label, group, typ string, value any, choices []string, min, max *float64, hint, yamlKey string) runtimeField {
	var h *string
	if hint != "" {
		h = &hint
	}
	envKey := config.Prefix + strings.ToUpper(key)
	_, overridden := os.LookupEnv(envKey)
	return runtimeField{
		Key:         key,
		Label:       label,
		Group:       group,
		Type:        typ,
		Value:       value,
		Choices:     choices,
		Minimum:     min,
		Maximum:     max,
		Hint:        h,
		YAMLKey:     yamlKey,
		EnvKey:      envKey,
		EnvOverride: overridden,
	}
}

func (a *API) runtimeFields() []runtimeField {
	return []runtimeField{
		field("max_upload_mb", "最大上传大小（MB）", "任务与生成", "int", a.App.Config.MaxUploadMB, nil, ptrFloat(1), ptrFloat(4096), "", "server.max_upload_mb"),
		field("default_quality", "默认质量", "任务与生成", "select", a.App.Config.DefaultQuality, []string{"fast", "standard", "high"}, nil, nil, "", "task.default_quality"),
		field("max_retries", "任务失败重试次数", "任务与生成", "int", a.App.Config.MaxRetries, nil, ptrFloat(0), ptrFloat(10), "", "task.max_retries"),
		field("aac_bitrate", "AAC 码率", "任务与生成", "select", a.App.Config.AACBitrate, []string{"64k", "96k", "128k"}, nil, nil, "", "task.aac_bitrate"),
		field("loudness_lufs", "响度目标（LUFS）", "任务与生成", "float", a.App.Config.LoudnessLUFS, nil, ptrFloat(-30), ptrFloat(-12), "", "task.loudness_lufs"),
		field("true_peak_db", "真实峰值（dB）", "任务与生成", "float", a.App.Config.TruePeakDB, nil, ptrFloat(-9), ptrFloat(-.1), "", "task.true_peak_db"),
		field("worker_poll_seconds", "Worker 轮询间隔（秒）", "任务与生成", "float", a.App.Config.WorkerPollSeconds, nil, ptrFloat(.1), ptrFloat(30), "", "task.worker_poll_seconds"),
		field("tts_api_timeout_seconds", "远程请求超时（秒）", "TTS", "float", a.App.Config.TTSAPITimeoutSeconds, nil, ptrFloat(1), ptrFloat(3600), "", "tts.api_timeout_seconds"),
		field("tts_local_timeout_seconds", "本地 TTS 请求超时（秒）", "TTS", "float", a.App.Config.TTSLocalTimeoutSeconds, nil, ptrFloat(1), ptrFloat(3600), "", "tts.local_timeout_seconds"),
		field("tts_worker_count", "TTS Worker 并行数", "TTS", "int", a.App.Config.TTSWorkerCount, nil, ptrFloat(1), ptrFloat(8), "", "tts.worker_count"),
		field("tts_device", "TTS 计算设备", "TTS", "text", a.App.Config.TTSDevice, nil, nil, nil, "", "tts.device"),
		field("tts_dtype", "TTS 计算精度", "TTS", "select", a.App.Config.TTSDType, []string{"float16", "bfloat16", "float32"}, nil, nil, "", "tts.dtype"),
		field("tts_attention", "Attention 实现", "TTS", "select", a.App.Config.TTSAttention, []string{"sdpa", "eager", "flash_attention_2"}, nil, nil, "", "tts.attention"),
		field("asr_api_timeout_seconds", "远程 ASR 请求超时（秒）", "ASR 复核", "float", a.App.Config.ASRAPITimeoutSeconds, nil, ptrFloat(1), ptrFloat(3600), "", "asr.api_timeout_seconds"),
		field("asr_device", "ASR 计算设备", "ASR 复核", "select", a.App.Config.ASRDevice, []string{"cpu", "cuda"}, nil, nil, "", "asr.device"),
		field("asr_compute_type", "ASR 计算类型", "ASR 复核", "text", a.App.Config.ASRComputeType, nil, nil, nil, "", "asr.compute_type"),
		field("asr_cpu_threads", "ASR CPU 线程", "ASR 复核", "int", a.App.Config.ASRCPUThreads, nil, ptrFloat(0), ptrFloat(64), "", "asr.cpu_threads"),
		field("asr_small_beam_size", "小模型 beam", "ASR 复核", "int", a.App.Config.ASRSmallBeamSize, nil, ptrFloat(1), ptrFloat(10), "", "asr.small_beam_size"),
		field("asr_medium_beam_size", "中模型 beam", "ASR 复核", "int", a.App.Config.ASRMediumBeamSize, nil, ptrFloat(1), ptrFloat(10), "", "asr.medium_beam_size"),
		field("asr_accept_similarity", "接受相似度", "ASR 复核", "float", a.App.Config.ASRAcceptSimilarity, nil, ptrFloat(0), ptrFloat(1), "", "asr.accept_similarity"),
		field("asr_short_phonetic_similarity", "短句语音相似度", "ASR 复核", "float", a.App.Config.ASRShortPhoneticSimilarity, nil, ptrFloat(0), ptrFloat(1), "", "asr.short_phonetic_similarity"),
		field("asr_local_timeout_seconds", "本地 ASR 请求超时（秒）", "ASR 复核", "float", a.App.Config.ASRLocalTimeoutSeconds, nil, ptrFloat(1), ptrFloat(3600), "", "asr.local_timeout_seconds"),
		field("asr_worker_count", "ASR Worker 并行数", "ASR 复核", "int", a.App.Config.ASRWorkerCount, nil, ptrFloat(1), ptrFloat(8), "", "asr.worker_count"),
	}
}

func (a *API) runtimeSettings(c *gin.Context) {
	c.JSON(200, gin.H{
		"fields":           a.runtimeFields(),
		"config_path":      a.App.Config.DatabasePath,
		"groups":           []string{"任务与生成", "TTS", "ASR 复核"},
		"restart_required": true,
	})
}

func (a *API) updateRuntimeSettings(c *gin.Context) {
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	var payload struct {
		Values map[string]any `json:"values"`
	}
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if e := decoder.Decode(&payload); e != nil {
		detail(c, 422, e.Error())
		return
	}
	fields := map[string]runtimeField{}
	for _, f := range a.runtimeFields() {
		fields[f.Key] = f
	}
	updates := map[string]configUpdate{}
	for key, value := range payload.Values {
		f, ok := fields[key]
		if !ok {
			detail(c, 422, "不支持的字段："+key)
			return
		}
		raw, e := parseRuntime(f, value)
		if e != nil {
			detail(c, 422, e.Error())
			return
		}
		updates[f.YAMLKey] = configUpdate{YAMLKey: f.YAMLKey, Raw: raw}
	}
	applyConfigUpdates(&a.App.Config, updates)
	if e := runtimeconfig.Save(a.DB, a.App.Config); e != nil {
		handleErr(c, e)
		return
	}
	a.runtimeSettings(c)
}

// configUpdate is the strongly-typed value that should be persisted
// for a single Config key. Keeping the type at package level lets
// updateRuntimeSettings and applyConfigUpdates share the same map
// type without anonymous-struct gymnastics.
type configUpdate struct {
	YAMLKey string
	Raw     any
}

// applyConfigUpdates mutates cfg before runtimeconfig.Save atomically stores
// the resulting execution settings in SQLite.
func applyConfigUpdates(cfg *config.Config, updates map[string]configUpdate) {
	if cfg == nil {
		return
	}
	for _, u := range updates {
		switch u.YAMLKey {
		case "server.max_upload_mb":
			if v, ok := u.Raw.(int64); ok {
				cfg.MaxUploadMB = v
			}
		case "task.default_quality":
			cfg.DefaultQuality = u.Raw.(string)
		case "task.max_retries":
			cfg.MaxRetries = u.Raw.(int)
		case "task.aac_bitrate":
			cfg.AACBitrate = u.Raw.(string)
		case "task.loudness_lufs":
			cfg.LoudnessLUFS = u.Raw.(float64)
		case "task.true_peak_db":
			cfg.TruePeakDB = u.Raw.(float64)
		case "task.worker_poll_seconds":
			cfg.WorkerPollSeconds = u.Raw.(float64)
		case "tts.backend":
			cfg.TTSBackend = u.Raw.(string)
		case "tts.online_backend":
			cfg.TTSOnlineBackend = u.Raw.(string)
		case "tts.api_url":
			cfg.TTSAPIURL = u.Raw.(string)
		case "tts.api_key":
			cfg.TTSAPIKey = u.Raw.(string)
		case "tts.api_model":
			cfg.TTSAPIModel = u.Raw.(string)
		case "tts.api_timeout_seconds":
			cfg.TTSAPITimeoutSeconds = u.Raw.(float64)
		case "tts.api_request_template":
			cfg.TTSAPIRequestTemplate = u.Raw.(string)
		case "tts.api_response_path":
			cfg.TTSAPIResponsePath = u.Raw.(string)
		case "tts.api_extra_headers":
			cfg.TTSAPIExtraHeaders = u.Raw.(string)
		case "tts.local_url":
			cfg.TTSLocalURL = u.Raw.(string)
		case "tts.local_timeout_seconds":
			cfg.TTSLocalTimeoutSeconds = u.Raw.(float64)
		case "tts.worker_count":
			cfg.TTSWorkerCount = u.Raw.(int)
		case "tts.model_preset":
			cfg.TTSModelPreset = u.Raw.(string)
		case "tts.model_clone":
			cfg.TTSModelClone = u.Raw.(string)
		case "tts.model_design":
			cfg.TTSModelDesign = u.Raw.(string)
		case "tts.device":
			cfg.TTSDevice = u.Raw.(string)
		case "tts.dtype":
			cfg.TTSDType = u.Raw.(string)
		case "tts.attention":
			cfg.TTSAttention = u.Raw.(string)
		case "asr.enabled":
			cfg.ASREnabled = u.Raw.(bool)
		case "asr.backend":
			cfg.ASRBackend = u.Raw.(string)
		case "asr.online_backend":
			cfg.ASROnlineBackend = u.Raw.(string)
		case "asr.api_url":
			cfg.ASRAPIURL = u.Raw.(string)
		case "asr.api_key":
			cfg.ASRAPIKey = u.Raw.(string)
		case "asr.api_model":
			cfg.ASRAPIModel = u.Raw.(string)
		case "asr.api_timeout_seconds":
			cfg.ASRAPITimeoutSeconds = u.Raw.(float64)
		case "asr.api_request_template":
			cfg.ASRAPIRequestTemplate = u.Raw.(string)
		case "asr.api_response_path":
			cfg.ASRAPIResponsePath = u.Raw.(string)
		case "asr.api_extra_headers":
			cfg.ASRAPIExtraHeaders = u.Raw.(string)
		case "asr.model":
			cfg.ASRModel = u.Raw.(string)
		case "asr.model_medium":
			cfg.ASRModelMedium = u.Raw.(string)
		case "asr.device":
			cfg.ASRDevice = u.Raw.(string)
		case "asr.compute_type":
			cfg.ASRComputeType = u.Raw.(string)
		case "asr.cpu_threads":
			cfg.ASRCPUThreads = u.Raw.(int)
		case "asr.small_beam_size":
			cfg.ASRSmallBeamSize = u.Raw.(int)
		case "asr.medium_beam_size":
			cfg.ASRMediumBeamSize = u.Raw.(int)
		case "asr.accept_similarity":
			cfg.ASRAcceptSimilarity = u.Raw.(float64)
		case "asr.short_phonetic_similarity":
			cfg.ASRShortPhoneticSimilarity = u.Raw.(float64)
		case "asr.local_url":
			cfg.ASRLocalURL = u.Raw.(string)
		case "asr.local_timeout_seconds":
			cfg.ASRLocalTimeoutSeconds = u.Raw.(float64)
		case "asr.worker_count":
			cfg.ASRWorkerCount = u.Raw.(int)
		}
	}
}

// parseRuntime validates a single field's submitted value and
// returns the strongly-typed value to persist. The output type
// matches the type expected by the corresponding Config field.
func parseRuntime(f runtimeField, value any) (any, error) {
	if f.Type == "bool" {
		v, ok := value.(bool)
		if !ok {
			return nil, fmt.Errorf("%s 必须是布尔值", f.Label)
		}
		return v, nil
	}
	if f.Type == "text" || f.Type == "select" || f.Type == "password" || f.Type == "textarea" {
		v, ok := value.(string)
		if !ok {
			return nil, fmt.Errorf("%s 必须是文本", f.Label)
		}
		if f.Type == "select" {
			valid := false
			for _, x := range f.Choices {
				if v == x {
					valid = true
				}
			}
			if !valid {
				return nil, fmt.Errorf("%s 必须是允许值之一", f.Label)
			}
		}
		return v, nil
	}
	n, ok := value.(float64)
	if !ok {
		return nil, fmt.Errorf("%s 必须是数字", f.Label)
	}
	if f.Type == "int" {
		if n != float64(int64(n)) {
			return nil, fmt.Errorf("%s 必须是整数", f.Label)
		}
		return int(n), nil
	}
	if f.Minimum != nil && n < *f.Minimum {
		return nil, fmt.Errorf("%s 不能小于 %v", f.Label, *f.Minimum)
	}
	if f.Maximum != nil && n > *f.Maximum {
		return nil, fmt.Errorf("%s 不能大于 %v", f.Label, *f.Maximum)
	}
	return n, nil
}

// validateRuntime returns the canonical string form of a typed
// value, mirroring the on-disk format that the .env-based loader
// used to write. It is kept for callers that still want a flat
// AUDIOBOOK_KEY=VALUE view (e.g. log lines).
func validateRuntime(f runtimeField, value any) (string, error) {
	typed, err := parseRuntime(f, value)
	if err != nil {
		return "", err
	}
	switch v := typed.(type) {
	case bool:
		return strconv.FormatBool(v), nil
	case int:
		return strconv.Itoa(v), nil
	case int64:
		return strconv.FormatInt(v, 10), nil
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64), nil
	case string:
		return v, nil
	}
	return fmt.Sprintf("%v", typed), nil
}
