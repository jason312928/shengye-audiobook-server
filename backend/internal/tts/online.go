package tts

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"go.uber.org/zap"
)

// DashScope voice alias table. Mirrors the previous Python
// implementation so existing preset names keep working.
var dashScopeVoiceAliases = map[string]string{
	"Vivian":   "Cherry",
	"Uncle_Fu": "Andre",
	"Eric":     "Dylan",
	"Ryan":     "Ethan",
	"Aiden":    "Ethan",
	"Ono_Anna": "Ono Anna",
}

// OnlineDispatcher calls a remote TTS HTTP API. The provider is
// selected by config.TTSOnlineBackend: "openai", "dashscope" or
// "generic". The first two are first-party clients with hard-coded
// request/response shapes; "generic" defers to genericDispatcher
// (generic.go) which uses a user-supplied JSON body template and a
// JSONPath to locate the audio in the response. The generic path
// is the third-party escape hatch: any HTTP service that takes a
// JSON request and returns audio bytes (or a URL) can be plugged
// in without code changes.
type OnlineDispatcher struct {
	apiURL       string
	apiKey       string
	apiModel     string
	backend      string // "openai" | "dashscope" | "generic"
	requestTpl   string
	responsePath string
	extraHeaders string
	http         *http.Client
	log          *zap.Logger
}

// NewOnlineDispatcher constructs a dispatcher from config. The
// generic-only fields (request template, response path, extra
// headers) are passed in from the config layer; this constructor
// keeps the signature compact by accepting a struct.
type OnlineOptions struct {
	APIURL       string
	APIKey       string
	APIModel     string
	Backend      string
	RequestTpl   string
	ResponsePath string
	ExtraHeaders string
	Timeout      time.Duration
	Log          *zap.Logger
}

// NewOnlineDispatcher constructs a dispatcher from options.
func NewOnlineDispatcher(opts OnlineOptions) *OnlineDispatcher {
	if opts.Timeout <= 0 {
		opts.Timeout = 120 * time.Second
	}
	return &OnlineDispatcher{
		apiURL:       opts.APIURL,
		apiKey:       opts.APIKey,
		apiModel:     opts.APIModel,
		backend:      opts.Backend,
		requestTpl:   opts.RequestTpl,
		responsePath: opts.ResponsePath,
		extraHeaders: opts.ExtraHeaders,
		http:         &http.Client{Timeout: opts.Timeout},
		log:          opts.Log,
	}
}

// Kind returns "online" for observability.
func (d *OnlineDispatcher) Kind() string { return "online" }

// Render implements the Dispatcher interface.
func (d *OnlineDispatcher) Render(req Request) (Result, error) {
	switch d.backend {
	case "dashscope":
		return d.renderDashScope(req)
	case "openai":
		return d.renderOpenAI(req)
	case "generic":
		return newGenericDispatcher(d.apiURL, d.apiKey, d.apiModel, d.requestTpl, d.responsePath, d.extraHeaders, d.http.Timeout).Render(req)
	}
	return Result{}, fmt.Errorf("未知的 TTS online_backend=%q（期望 dashscope / openai / generic）", d.backend)
}

// ── DashScope ─────────────────────────────────────────────────────────

// dashScopePayload is the JSON shape DashScope expects. The response
// is application/json containing output.audio.url which we then GET.
func (d *OnlineDispatcher) dashScopePayload(req Request) map[string]any {
	voice := req.Speaker
	if alias, ok := dashScopeVoiceAliases[voice]; ok {
		voice = alias
	}
	input := map[string]any{"text": req.Text, "voice": voice}
	language := languageName(req.Language)
	if language != "" {
		input["language_type"] = language
	}
	return map[string]any{
		"model": d.apiModel,
		"input": input,
	}
}

func (d *OnlineDispatcher) dashScopeEndpoint() string {
	base := strings.TrimRight(d.apiURL, "/")
	// Accept either an OpenAI-compatible URL or a DashScope base.
	// Strip a trailing /compatible-mode/v1/audio/speech so we can
	// re-append the DashScope marker.
	marker := "/api/v1/services/aigc/multimodal-generation/generation"
	for _, suffix := range []string{"/compatible-mode/v1/audio/speech", "/compatible-mode/v1", "/api/v1"} {
		if strings.HasSuffix(base, suffix) {
			base = strings.TrimSuffix(base, suffix)
			break
		}
	}
	return base + marker
}

func (d *OnlineDispatcher) renderDashScope(req Request) (Result, error) {
	if d.apiModel == "" {
		return Result{}, fmt.Errorf("dashscope 需要配置 tts.api_model")
	}
	body, err := json.Marshal(d.dashScopePayload(req))
	if err != nil {
		return Result{}, err
	}
	httpReq, err := http.NewRequestWithContext(context.Background(), "POST", d.dashScopeEndpoint(), bytes.NewReader(body))
	if err != nil {
		return Result{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	if d.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+d.apiKey)
	}
	resp, err := d.http.Do(httpReq)
	if err != nil {
		return Result{}, fmt.Errorf("dashscope 请求失败: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		detail := strings.TrimSpace(string(raw))
		if len(detail) > 2000 {
			detail = detail[:2000]
		}
		hint := ""
		if resp.StatusCode == 404 {
			hint = "；请在设置中确认后端类型和远程 TTS 地址"
		}
		return Result{}, fmt.Errorf("dashscope 返回 HTTP %d：%s%s", resp.StatusCode, detail, hint)
	}
	// DashScope returns JSON with output.audio.url. The audio URL is
	// short-lived; we download it immediately and return the bytes.
	var respBody struct {
		Output struct {
			Audio json.RawMessage `json:"audio"`
		} `json:"output"`
	}
	if err := json.Unmarshal(raw, &respBody); err != nil {
		// Some DashScope endpoints return SSE-style streams. Try to
		// recover by scanning the response for the first event with
		// an audio.url field.
		if audio, ok := extractDashScopeAudioFromStream(raw); ok {
			return d.fetchDashScopeAudio(audio)
		}
		return Result{}, fmt.Errorf("dashscope 响应不是 JSON: %s", string(raw[:min(200, len(raw))]))
	}
	url, err := audioURLFromJSON(respBody.Output.Audio)
	if err != nil {
		return Result{}, err
	}
	return d.fetchDashScopeAudio(url)
}

func (d *OnlineDispatcher) fetchDashScopeAudio(url string) (Result, error) {
	httpReq, err := http.NewRequestWithContext(context.Background(), "GET", url, nil)
	if err != nil {
		return Result{}, err
	}
	httpReq.Header.Set("Accept", "audio/*")
	resp, err := d.http.Do(httpReq)
	if err != nil {
		return Result{}, fmt.Errorf("下载 dashscope 音频失败: %w", err)
	}
	defer resp.Body.Close()
	audio, err := io.ReadAll(resp.Body)
	if err != nil {
		return Result{}, err
	}
	if resp.StatusCode >= 400 || len(audio) == 0 {
		return Result{}, fmt.Errorf("dashscope 音频下载失败 HTTP %d（%d 字节）", resp.StatusCode, len(audio))
	}
	// DashScope returns MP3-encoded audio; we re-encode to FLAC via
	// the assembler subprocess step, but the segment's audio_path
	// pointer can point at the raw bytes for now. The queue stores
	// raw audio in a temp file written by the worker.
	return Result{
		Audio:             audio,
		SampleRate:        24000,
		GenerationSeconds: 0,
		Validation: map[string]any{
			"tts_backend":     "dashscope",
			"tts_model":       d.apiModel,
			"remote_response": true,
		},
	}, nil
}

// extractDashScopeAudioFromStream walks an SSE response line by line
// looking for the first data: line that contains audio.url.
func extractDashScopeAudioFromStream(raw []byte) (string, bool) {
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" || payload == "[DONE]" {
			continue
		}
		var evt struct {
			Output struct {
				Audio json.RawMessage `json:"audio"`
			} `json:"output"`
		}
		if err := json.Unmarshal([]byte(payload), &evt); err != nil {
			continue
		}
		if url, err := audioURLFromJSON(evt.Output.Audio); err == nil {
			return url, true
		}
	}
	return "", false
}

func audioURLFromJSON(raw json.RawMessage) (string, error) {
	if len(raw) == 0 {
		return "", fmt.Errorf("dashscope 响应中缺少 output.audio")
	}
	// audio is either a string URL or {"url": "..."}
	var asString string
	if err := json.Unmarshal(raw, &asString); err == nil && asString != "" {
		return asString, nil
	}
	var asObject struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(raw, &asObject); err == nil && asObject.URL != "" {
		return asObject.URL, nil
	}
	return "", fmt.Errorf("dashscope 响应中无法解析 output.audio: %s", string(raw))
}

// ── OpenAI ────────────────────────────────────────────────────────────

func (d *OnlineDispatcher) openAIEndpoint() string {
	base := strings.TrimRight(d.apiURL, "/")
	if !strings.HasSuffix(base, "/audio/speech") {
		base += "/audio/speech"
	}
	return base
}

func (d *OnlineDispatcher) renderOpenAI(req Request) (Result, error) {
	if d.apiModel == "" {
		return Result{}, fmt.Errorf("openai 兼容后端需要配置 tts.api_model")
	}
	if req.VoiceMode != "preset" {
		return Result{}, fmt.Errorf("openai 兼容后端目前仅支持预设音色")
	}
	payload := map[string]any{
		"model":           d.apiModel,
		"input":           req.Text,
		"voice":           req.Speaker,
		"response_format": "wav",
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return Result{}, err
	}
	httpReq, err := http.NewRequestWithContext(context.Background(), "POST", d.openAIEndpoint(), bytes.NewReader(body))
	if err != nil {
		return Result{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "audio/wav")
	if d.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+d.apiKey)
	}
	resp, err := d.http.Do(httpReq)
	if err != nil {
		return Result{}, fmt.Errorf("openai 请求失败: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		detail := strings.TrimSpace(string(raw))
		if len(detail) > 2000 {
			detail = detail[:2000]
		}
		return Result{}, fmt.Errorf("openai 返回 HTTP %d：%s", resp.StatusCode, detail)
	}
	// Some OpenAI-compatible servers reply with JSON {audio: ...}.
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.HasPrefix(ct, "application/json") {
		var payload struct {
			Output struct {
				Audio json.RawMessage `json:"audio"`
			} `json:"output"`
		}
		if err := json.Unmarshal(raw, &payload); err == nil {
			if url, err := audioURLFromJSON(payload.Output.Audio); err == nil {
				// Treat as a remote audio URL: try a relative fetch
				// against the same base.
				return d.fetchDashScopeAudio(strings.TrimRight(d.apiURL, "/") + url)
			}
		}
		// Some servers return base64 inline. Last resort: try
		// base64-decode the whole body.
		if decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw))); err == nil && len(decoded) > 0 {
			raw = decoded
		}
	}
	if len(raw) == 0 {
		return Result{}, fmt.Errorf("openai 返回了空音频")
	}
	return Result{
		Audio:             raw,
		SampleRate:        24000,
		GenerationSeconds: 0,
		Validation: map[string]any{
			"tts_backend":     "openai",
			"tts_model":       d.apiModel,
			"remote_response": true,
		},
	}, nil
}

// languageName maps our 2-letter language codes to DashScope's
// full names. Empty input means "auto".
func languageName(code string) string {
	switch strings.ToLower(code) {
	case "zh", "zh-cn":
		return "Chinese"
	case "en":
		return "English"
	case "ja":
		return "Japanese"
	case "ko":
		return "Korean"
	case "de":
		return "German"
	case "fr":
		return "French"
	case "ru":
		return "Russian"
	case "pt":
		return "Portuguese"
	case "es":
		return "Spanish"
	case "it":
		return "Italian"
	}
	return ""
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
