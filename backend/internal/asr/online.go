package asr

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"audiobook/backend/internal/httptpl"
)

// OnlineDispatcher calls a third-party HTTP ASR service. Today the
// only "provider" is the generic template engine — users supply the
// request body template and the JSONPath to the transcript so any
// OpenAI-Whisper-compatible gateway (Azure, Groq, Together, ...) or
// custom proxy works without code changes. The first-party DashScope
// / OpenAI providers can be added later in this file following the
// same shape as tts.OnlineDispatcher.
type OnlineDispatcher struct {
	apiURL        string
	apiKey        string
	apiModel      string
	requestTpl    string
	responsePath  string
	extraHeaders  string
	http          *http.Client
	providerLabel string
}

// OnlineOptions collects every knob the generic ASR online
// dispatcher needs. It mirrors the shape of tts.OnlineDispatcher
// construction (apiURL, apiKey, model) plus the template fields.
// Named OnlineOptions (not Options) to avoid colliding with the
// worker's Options struct.
type OnlineOptions struct {
	APIURL        string
	APIKey        string
	APIModel      string
	RequestTpl    string
	ResponsePath  string
	ExtraHeaders  string
	Timeout       time.Duration
	ProviderLabel string
}

// NewOnlineDispatcher builds an OnlineDispatcher from the user
// configuration. The provider label is what shows up in events
// (e.g. "online / openai-compatible" or "online / my-gateway").
func NewOnlineDispatcher(opts OnlineOptions) *OnlineDispatcher {
	if opts.Timeout <= 0 {
		opts.Timeout = 60 * time.Second
	}
	if opts.ProviderLabel == "" {
		opts.ProviderLabel = "generic"
	}
	return &OnlineDispatcher{
		apiURL:        opts.APIURL,
		apiKey:        opts.APIKey,
		apiModel:      opts.APIModel,
		requestTpl:    opts.RequestTpl,
		responsePath:  opts.ResponsePath,
		extraHeaders:  opts.ExtraHeaders,
		http:          &http.Client{Timeout: opts.Timeout},
		providerLabel: opts.ProviderLabel,
	}
}

// Kind returns "online" for observability. The concrete provider is
// reported via the per-result Model field.
func (d *OnlineDispatcher) Kind() string { return "online" }

// Transcribe implements the Dispatcher interface. It renders the
// user-supplied request body template, POSTs it, and extracts the
// transcript via the configured JSONPath.
func (d *OnlineDispatcher) Transcribe(audio []byte, language, model string) (TranscribeResult, error) {
	if d.apiURL == "" {
		return TranscribeResult{}, fmt.Errorf("在线 ASR 未配置 api_url")
	}
	if d.requestTpl == "" {
		return TranscribeResult{}, fmt.Errorf("在线 ASR 未配置请求体模板 (api_request_template)")
	}
	if d.responsePath == "" {
		return TranscribeResult{}, fmt.Errorf("在线 ASR 未配置响应字段路径 (api_response_path)，例如 $.text")
	}
	vars := httptpl.Vars{
		"audio_b64":  base64.StdEncoding.EncodeToString(audio),
		"audio_size": len(audio),
		"language":   language,
		"model":      model,
		"api_key":    d.apiKey,
		"api_model":  firstNonEmpty(d.apiModel, model),
	}
	body := httptpl.Render(d.requestTpl, vars)
	// Make sure the body is valid JSON before sending. The user
	// template is opaque, so the most useful error we can give is
	// the JSON parser message.
	if !json.Valid([]byte(body)) {
		return TranscribeResult{}, fmt.Errorf("在线 ASR 请求体不是合法 JSON：请检查 api_request_template")
	}
	req, err := http.NewRequest("POST", d.apiURL, bytes.NewReader([]byte(body)))
	if err != nil {
		return TranscribeResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if d.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+d.apiKey)
	}
	// Optional extra headers in "K1: V1\nK2: V2" form. Empty
	// fragments are skipped so trailing newlines are tolerated.
	for _, line := range strings.Split(d.extraHeaders, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		idx := strings.Index(line, ":")
		if idx < 0 {
			continue
		}
		req.Header.Set(strings.TrimSpace(line[:idx]), strings.TrimSpace(line[idx+1:]))
	}
	resp, err := d.http.Do(req)
	if err != nil {
		return TranscribeResult{}, fmt.Errorf("在线 ASR 请求失败: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		detail := strings.TrimSpace(string(raw))
		if len(detail) > 2000 {
			detail = detail[:2000]
		}
		return TranscribeResult{}, fmt.Errorf("在线 ASR 返回 HTTP %d：%s", resp.StatusCode, detail)
	}
	text := httptpl.Extract(raw, d.responsePath)
	if text == "" {
		return TranscribeResult{}, fmt.Errorf("在线 ASR 响应中未找到 %s，请检查 api_response_path 与服务返回", d.responsePath)
	}
	return TranscribeResult{
		Text:             text,
		Language:         language,
		Model:            firstNonEmpty(d.apiModel, model),
		InferenceSeconds: 0, // generic providers don't expose timing
	}, nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
