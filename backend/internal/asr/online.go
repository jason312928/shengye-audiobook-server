package asr

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"time"

	"audiobook/backend/internal/config"
	"audiobook/backend/internal/gateway"
)

// OnlineDispatcher calls one of the built-in OpenAI / DashScope ASR
// protocols, or the generic JSON template gateway.
type OnlineDispatcher struct {
	apiURL   string
	apiModel string
	apiKey   string
	backend  string
	gateway  *gateway.TemplateClient
	http     *http.Client
}

// OnlineOptions collects the online ASR provider configuration.
type OnlineOptions struct {
	APIURL       string
	APIKey       string
	APIModel     string
	Backend      string
	RequestTpl   string
	ResponsePath string
	ExtraHeaders string
	Timeout      time.Duration
}

func NewOnlineDispatcher(opts OnlineOptions) *OnlineDispatcher {
	if opts.Timeout <= 0 {
		opts.Timeout = 60 * time.Second
	}
	if opts.Backend == "" {
		opts.Backend = "generic"
	}
	httpClient := &http.Client{Timeout: opts.Timeout}
	return &OnlineDispatcher{
		apiURL:   opts.APIURL,
		apiModel: opts.APIModel,
		apiKey:   opts.APIKey,
		backend:  opts.Backend,
		http:     httpClient,
		gateway: gateway.NewTemplateClient(gateway.Config{
			URL: opts.APIURL, APIKey: opts.APIKey, RequestTemplate: opts.RequestTpl,
			ResponsePath: opts.ResponsePath, ExtraHeaders: opts.ExtraHeaders,
			Timeout: opts.Timeout, HTTPClient: httpClient,
		}),
	}
}

func (d *OnlineDispatcher) Kind() string { return "online" }

func (d *OnlineDispatcher) Transcribe(audio []byte, language, model string) (TranscribeResult, error) {
	switch d.backend {
	case "openai":
		return d.transcribeOpenAI(audio, language, model)
	case "dashscope":
		return d.transcribeDashScope(audio, language, model)
	case "generic":
		return d.transcribeGeneric(audio, language, model)
	default:
		return TranscribeResult{}, fmt.Errorf("未知的 ASR online_backend=%q（期望 dashscope / openai / generic）", d.backend)
	}
}

func (d *OnlineDispatcher) transcribeGeneric(audio []byte, language, model string) (TranscribeResult, error) {
	resolvedModel := config.FirstNonEmpty(d.apiModel, model)
	text, err := d.gateway.Call(gateway.Variables{
		"audio_b64":  base64.StdEncoding.EncodeToString(audio),
		"audio_size": len(audio),
		"language":   language,
		"model":      model,
		"api_key":    d.apiKey,
		"api_model":  resolvedModel,
	})
	if err != nil {
		return TranscribeResult{}, fmt.Errorf("在线 ASR：%w", err)
	}
	return TranscribeResult{Text: text, Language: language, Model: resolvedModel}, nil
}

// ── OpenAI transcription API ─────────────────────────────────────────

func (d *OnlineDispatcher) openAIEndpoint() string {
	base := strings.TrimRight(d.apiURL, "/")
	if !strings.HasSuffix(base, "/audio/transcriptions") {
		base += "/audio/transcriptions"
	}
	return base
}

func (d *OnlineDispatcher) transcribeOpenAI(audio []byte, language, _ string) (TranscribeResult, error) {
	if d.apiURL == "" {
		return TranscribeResult{}, fmt.Errorf("openai 需要配置 asr.api_url")
	}
	if d.apiModel == "" {
		return TranscribeResult{}, fmt.Errorf("openai 需要配置 asr.api_model")
	}
	resolvedModel := d.apiModel

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	_, filename := audioFormat(audio)
	filePart, err := writer.CreateFormFile("file", filename)
	if err != nil {
		return TranscribeResult{}, err
	}
	if _, err := filePart.Write(audio); err != nil {
		return TranscribeResult{}, err
	}
	if err := writer.WriteField("model", resolvedModel); err != nil {
		return TranscribeResult{}, err
	}
	if err := writer.WriteField("response_format", "json"); err != nil {
		return TranscribeResult{}, err
	}
	if normalized := normalizedLanguage(language); normalized != "" {
		if err := writer.WriteField("language", normalized); err != nil {
			return TranscribeResult{}, err
		}
	}
	if err := writer.Close(); err != nil {
		return TranscribeResult{}, err
	}

	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, d.openAIEndpoint(), &body)
	if err != nil {
		return TranscribeResult{}, err
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Accept", "application/json")
	if d.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+d.apiKey)
	}
	raw, err := d.do(req, "openai")
	if err != nil {
		return TranscribeResult{}, err
	}
	var payload struct {
		Text     string `json:"text"`
		Language string `json:"language"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return TranscribeResult{}, fmt.Errorf("openai 响应不是合法 JSON: %w", err)
	}
	if strings.TrimSpace(payload.Text) == "" {
		return TranscribeResult{}, fmt.Errorf("openai 响应中缺少 text")
	}
	return TranscribeResult{
		Text: payload.Text, Language: config.FirstNonEmpty(payload.Language, language), Model: resolvedModel,
	}, nil
}

// ── DashScope Qwen3-ASR-Flash synchronous API ────────────────────────

func (d *OnlineDispatcher) dashScopeEndpoint() string {
	base := strings.TrimRight(d.apiURL, "/")
	const endpoint = "/api/v1/services/aigc/multimodal-generation/generation"
	if strings.HasSuffix(base, endpoint) {
		return base
	}
	for _, suffix := range []string{"/compatible-mode/v1/chat/completions", "/compatible-mode/v1", "/api/v1"} {
		if strings.HasSuffix(base, suffix) {
			base = strings.TrimSuffix(base, suffix)
			break
		}
	}
	return base + endpoint
}

func (d *OnlineDispatcher) transcribeDashScope(audio []byte, language, _ string) (TranscribeResult, error) {
	if d.apiURL == "" {
		return TranscribeResult{}, fmt.Errorf("dashscope 需要配置 asr.api_url")
	}
	if d.apiModel == "" {
		return TranscribeResult{}, fmt.Errorf("dashscope 需要配置 asr.api_model")
	}
	resolvedModel := d.apiModel
	mimeType, _ := audioFormat(audio)
	asrOptions := map[string]any{"enable_itn": false}
	if normalized := normalizedLanguage(language); normalized != "" {
		asrOptions["language"] = normalized
	}
	payload := map[string]any{
		"model": resolvedModel,
		"input": map[string]any{"messages": []any{
			map[string]any{"role": "user", "content": []any{
				map[string]any{"audio": "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(audio)},
			}},
		}},
		"parameters": map[string]any{"asr_options": asrOptions},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return TranscribeResult{}, err
	}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, d.dashScopeEndpoint(), bytes.NewReader(body))
	if err != nil {
		return TranscribeResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if d.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+d.apiKey)
	}
	raw, err := d.do(req, "dashscope")
	if err != nil {
		return TranscribeResult{}, err
	}
	var response struct {
		Output struct {
			Choices []struct {
				Message struct {
					Content []struct {
						Text string `json:"text"`
					} `json:"content"`
					Annotations []struct {
						Language string `json:"language"`
					} `json:"annotations"`
				} `json:"message"`
			} `json:"choices"`
		} `json:"output"`
		Usage struct {
			Seconds float64 `json:"seconds"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		return TranscribeResult{}, fmt.Errorf("dashscope 响应不是合法 JSON: %w", err)
	}
	if len(response.Output.Choices) == 0 || len(response.Output.Choices[0].Message.Content) == 0 {
		return TranscribeResult{}, fmt.Errorf("dashscope 响应中缺少转写文本")
	}
	message := response.Output.Choices[0].Message
	var text strings.Builder
	for _, part := range message.Content {
		text.WriteString(part.Text)
	}
	if strings.TrimSpace(text.String()) == "" {
		return TranscribeResult{}, fmt.Errorf("dashscope 响应中转写文本为空")
	}
	resultLanguage := language
	if len(message.Annotations) > 0 && message.Annotations[0].Language != "" {
		resultLanguage = message.Annotations[0].Language
	}
	return TranscribeResult{
		Text: text.String(), Language: resultLanguage, Model: resolvedModel,
		InferenceSeconds: response.Usage.Seconds,
	}, nil
}

func (d *OnlineDispatcher) do(req *http.Request, provider string) ([]byte, error) {
	resp, err := d.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s 请求失败: %w", provider, err)
	}
	defer resp.Body.Close()
	raw, readErr := io.ReadAll(resp.Body)
	if readErr != nil {
		return nil, readErr
	}
	if resp.StatusCode >= http.StatusBadRequest {
		detail := strings.TrimSpace(string(raw))
		if len(detail) > 2000 {
			detail = detail[:2000]
		}
		return nil, fmt.Errorf("%s 返回 HTTP %d：%s", provider, resp.StatusCode, detail)
	}
	return raw, nil
}

func normalizedLanguage(language string) string {
	language = strings.ToLower(strings.TrimSpace(language))
	if language == "" || language == "auto" {
		return ""
	}
	if language == "zh-cn" {
		return "zh"
	}
	return language
}

func audioFormat(audio []byte) (mimeType, filename string) {
	switch {
	case len(audio) >= 4 && string(audio[:4]) == "fLaC":
		return "audio/flac", "audio.flac"
	case len(audio) >= 12 && string(audio[:4]) == "RIFF" && string(audio[8:12]) == "WAVE":
		return "audio/wav", "audio.wav"
	case len(audio) >= 3 && string(audio[:3]) == "ID3":
		return "audio/mpeg", "audio.mp3"
	case len(audio) >= 2 && audio[0] == 0xff && audio[1]&0xe0 == 0xe0:
		return "audio/mpeg", "audio.mp3"
	case len(audio) >= 4 && string(audio[:4]) == "OggS":
		return "audio/ogg", "audio.ogg"
	default:
		return "audio/wav", "audio.wav"
	}
}
