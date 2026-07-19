package api

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"audiobook/backend/internal/config"
	"github.com/gin-gonic/gin"
)

// runtimeField is the typed shape of a configurable setting shown in
// the UI. The frontend renders inputs based on Type and validates
// against Minimum/Maximum/Choices.
type runtimeField struct {
	Key     string   `json:"key"`
	Label   string   `json:"label"`
	Group   string   `json:"group"`
	Type    string   `json:"type"`
	Value   any      `json:"value"`
	Choices []string `json:"choices"`
	Minimum *float64 `json:"minimum"`
	Maximum *float64 `json:"maximum"`
	Hint    *string  `json:"hint"`
}

func (a *API) settings(c *gin.Context) {
	c.JSON(200, gin.H{
		"max_upload_mb":   a.Cfg.MaxUploadMB,
		"default_quality":  a.Cfg.DefaultQuality,
		"max_retries":      a.Cfg.MaxRetries,
		"tts_backend":      a.Cfg.TTSBackend,
		"models":           gin.H{"preset": a.Cfg.TTSModelPreset, "clone": a.Cfg.TTSModelClone, "design": a.Cfg.TTSModelDesign},
		"device":           a.Cfg.TTSDevice,
		"dtype":            a.Cfg.TTSDType,
		"attention":        a.Cfg.TTSAttention,
		"asr_enabled":      a.Cfg.ASREnabled,
		"loudness_lufs":    a.Cfg.LoudnessLUFS,
		"true_peak_db":     a.Cfg.TruePeakDB,
	})
}

func ptrFloat(v float64) *float64 { return &v }
func ptrString(v string) *string  { return &v }
func field(key, label, group, typ string, value any, choices []string, min, max *float64, hint string) runtimeField {
	var h *string
	if hint != "" {
		h = &hint
	}
	return runtimeField{key, label, group, typ, value, choices, min, max, h}
}

func (a *API) runtimeFields() []runtimeField {
	return []runtimeField{
		field("max_upload_mb", "最大上传大小（MB）", "任务与生成", "int", a.Cfg.MaxUploadMB, nil, ptrFloat(1), ptrFloat(4096), ""),
		field("default_quality", "默认质量", "任务与生成", "select", a.Cfg.DefaultQuality, []string{"fast", "standard", "high"}, nil, nil, ""),
		field("max_retries", "任务失败重试次数", "任务与生成", "int", a.Cfg.MaxRetries, nil, ptrFloat(0), ptrFloat(10), ""),
		field("aac_bitrate", "AAC 码率", "任务与生成", "select", a.Cfg.AACBitrate, []string{"64k", "96k", "128k"}, nil, nil, ""),
		field("loudness_lufs", "响度目标（LUFS）", "任务与生成", "float", a.Cfg.LoudnessLUFS, nil, ptrFloat(-30), ptrFloat(-12), ""),
		field("true_peak_db", "真实峰值（dB）", "任务与生成", "float", a.Cfg.TruePeakDB, nil, ptrFloat(-9), ptrFloat(-.1), ""),
		field("pipeline_depth", "流水线深度", "任务与生成", "int", a.Cfg.PipelineDepth, nil, ptrFloat(1), ptrFloat(4), ""),
		field("worker_poll_seconds", "Worker 轮询间隔（秒）", "任务与生成", "float", a.Cfg.WorkerPollSeconds, nil, ptrFloat(.1), ptrFloat(30), ""),
		field("tts_backend", "TTS 后端", "TTS", "select", a.Cfg.TTSBackend, []string{"local", "openai", "dashscope"}, nil, nil, "本地模型、OpenAI 兼容接口或阿里云百炼 DashScope"),
		field("tts_api_url", "远程 TTS 地址", "TTS", "text", a.Cfg.TTSAPIURL, nil, nil, nil, ""),
		field("tts_api_model", "远程 TTS 模型", "TTS", "text", a.Cfg.TTSAPIModel, nil, nil, nil, ""),
		field("tts_api_timeout_seconds", "远程请求超时（秒）", "TTS", "float", a.Cfg.TTSAPITimeoutSeconds, nil, ptrFloat(1), ptrFloat(3600), ""),
		field("tts_model_preset", "预设声音模型", "TTS", "text", a.Cfg.TTSModelPreset, nil, nil, nil, ""),
		field("tts_model_clone", "克隆声音模型", "TTS", "text", a.Cfg.TTSModelClone, nil, nil, nil, ""),
		field("tts_model_design", "描述声音模型", "TTS", "text", a.Cfg.TTSModelDesign, nil, nil, nil, ""),
		field("tts_device", "TTS 计算设备", "TTS", "text", a.Cfg.TTSDevice, nil, nil, nil, ""),
		field("tts_dtype", "TTS 计算精度", "TTS", "select", a.Cfg.TTSDType, []string{"float16", "bfloat16", "float32"}, nil, nil, ""),
		field("tts_attention", "Attention 实现", "TTS", "select", a.Cfg.TTSAttention, []string{"sdpa", "eager", "flash_attention_2"}, nil, nil, ""),
		field("asr_enabled", "启用 ASR 复核", "ASR 复核", "bool", a.Cfg.ASREnabled, nil, nil, nil, ""),
		field("asr_model", "ASR 模型（小）", "ASR 复核", "text", a.Cfg.ASRModel, nil, nil, nil, ""),
		field("asr_model_medium", "ASR 模型（中）", "ASR 复核", "text", a.Cfg.ASRModelMedium, nil, nil, nil, ""),
		field("asr_device", "ASR 计算设备", "ASR 复核", "select", a.Cfg.ASRDevice, []string{"cpu", "cuda"}, nil, nil, ""),
		field("asr_compute_type", "ASR 计算类型", "ASR 复核", "text", a.Cfg.ASRComputeType, nil, nil, nil, ""),
		field("asr_cpu_threads", "ASR CPU 线程", "ASR 复核", "int", a.Cfg.ASRCPUThreads, nil, ptrFloat(0), ptrFloat(64), ""),
		field("asr_small_beam_size", "小模型 beam", "ASR 复核", "int", a.Cfg.ASRSmallBeamSize, nil, ptrFloat(1), ptrFloat(10), ""),
		field("asr_medium_beam_size", "中模型 beam", "ASR 复核", "int", a.Cfg.ASRMediumBeamSize, nil, ptrFloat(1), ptrFloat(10), ""),
		field("asr_accept_similarity", "接受相似度", "ASR 复核", "float", a.Cfg.ASRAcceptSimilarity, nil, ptrFloat(0), ptrFloat(1), ""),
		field("asr_short_phonetic_similarity", "短句语音相似度", "ASR 复核", "float", a.Cfg.ASRShortPhoneticSimilarity, nil, ptrFloat(0), ptrFloat(1), ""),
	}
}

func (a *API) runtimeSettings(c *gin.Context) {
	cwd, _ := os.Getwd()
	c.JSON(200, gin.H{
		"fields":           a.runtimeFields(),
		"env_file":         filepath.Join(cwd, ".env"),
		"groups":           []string{"任务与生成", "TTS", "ASR 复核"},
		"restart_required": true,
	})
}

func (a *API) updateRuntimeSettings(c *gin.Context) {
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
	updates := map[string]string{}
	for key, value := range payload.Values {
		f, ok := fields[key]
		if !ok {
			detail(c, 422, "不支持的字段："+key)
			return
		}
		formatted, e := validateRuntime(f, value)
		if e != nil {
			detail(c, 422, e.Error())
			return
		}
		updates[config.Prefix+strings.ToUpper(key)] = formatted
	}
	if e := mergeEnv(".env", updates); e != nil {
		handleErr(c, e)
		return
	}
	if fresh, e := config.Load(); e == nil {
		a.Cfg = fresh
		a.Svc.Config = fresh
		a.Jobs.Cfg = fresh
	}
	a.runtimeSettings(c)
}

func validateRuntime(f runtimeField, value any) (string, error) {
	if f.Type == "bool" {
		v, ok := value.(bool)
		if !ok {
			return "", fmt.Errorf("%s 必须是布尔值", f.Label)
		}
		return strconv.FormatBool(v), nil
	}
	if f.Type == "text" {
		v, ok := value.(string)
		if !ok {
			return "", fmt.Errorf("%s 必须是文本", f.Label)
		}
		return v, nil
	}
	if f.Type == "select" {
		v, ok := value.(string)
		if !ok {
			return "", fmt.Errorf("%s 必须是文本", f.Label)
		}
		valid := false
		for _, x := range f.Choices {
			if v == x {
				valid = true
			}
		}
		if !valid {
			return "", fmt.Errorf("%s 必须是允许值之一", f.Label)
		}
		return v, nil
	}
	n, ok := value.(float64)
	if !ok {
		return "", fmt.Errorf("%s 必须是数字", f.Label)
	}
	if f.Type == "int" && n != float64(int64(n)) {
		return "", fmt.Errorf("%s 必须是整数", f.Label)
	}
	if f.Minimum != nil && n < *f.Minimum {
		return "", fmt.Errorf("%s 不能小于 %v", f.Label, *f.Minimum)
	}
	if f.Maximum != nil && n > *f.Maximum {
		return "", fmt.Errorf("%s 不能大于 %v", f.Label, *f.Maximum)
	}
	return strconv.FormatFloat(n, 'f', -1, 64), nil
}

func mergeEnv(path string, updates map[string]string) error {
	raw, _ := os.ReadFile(path)
	lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
	seen := map[string]bool{}
	out := []string{}
	for _, line := range lines {
		trim := strings.TrimSpace(line)
		key, _, ok := strings.Cut(trim, "=")
		if ok {
			if value, exists := updates[key]; exists {
				if !seen[key] {
					out = append(out, key+"="+value)
					seen[key] = true
				}
				continue
			}
		}
		if line != "" {
			out = append(out, line)
		}
	}
	for key, value := range updates {
		if !seen[key] {
			out = append(out, key+"="+value)
		}
	}
	if err := os.WriteFile(path, []byte(strings.Join(out, "\n")+"\n"), 0o644); err != nil {
		return err
	}
	for key, value := range updates {
		_ = os.Setenv(key, value)
	}
	return nil
}
