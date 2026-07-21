package tts

import (
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"audiobook/backend/internal/gateway"
)

// gatewayDispatcher adapts the shared third-party HTTP gateway to TTS while
// keeping audio decoding in the TTS domain.
//
// The dispatcher is selected when cfg.TTSOnlineBackend == "generic".
// It expects three user-supplied fields:
//
//	api_request_template — JSON body, may reference ${text},
//	                       ${speaker}, ${voice_mode}, ${language},
//	                       ${seed}, ${temperature}, ${top_p},
//	                       ${top_k}, ${repetition_penalty},
//	                       ${api_key}, ${api_model}.
//	api_response_path    — JSONPath to the audio field. Two shapes
//	                       are supported:
//	                         $.audio_b64    (raw base64 inline)
//	                         $.audio_url    (URL to fetch)
//	                       Any other shape is returned as-is; if the
//	                       field is JSON-encoded audio bytes the
//	                       assembler will pass them through ffmpeg
//	                       like every other backend.
//	api_extra_headers    — newline-separated "K: V" pairs.
type gatewayDispatcher struct {
	apiModel string
	apiKey   string
	gateway  *gateway.TemplateClient
	http     *http.Client
}

// newGatewayDispatcher builds a gateway-backed TTS dispatcher. The
// caller (OnlineDispatcher) is responsible for picking the right
// implementation based on the configured backend.
func newGatewayDispatcher(apiURL, apiKey, model, requestTpl, responsePath, extraHeaders string, timeout time.Duration) *gatewayDispatcher {
	if timeout <= 0 {
		timeout = 120 * time.Second
	}
	httpClient := &http.Client{Timeout: timeout}
	return &gatewayDispatcher{apiModel: model, apiKey: apiKey, http: httpClient, gateway: gateway.NewTemplateClient(gateway.Config{
		URL: apiURL, APIKey: apiKey, RequestTemplate: requestTpl,
		ResponsePath: responsePath, ExtraHeaders: extraHeaders, HTTPClient: httpClient,
	})}
}

// Render implements the Dispatcher interface. Both clone / design
// (voice_mode != "preset") and preset flows share the same code
// path because the request template already encodes the variables
// the user wants.
func (d *gatewayDispatcher) Render(req Request) (Result, error) {
	vars := gateway.Variables{
		"text":           req.Text,
		"speaker":        req.Speaker,
		"voice_mode":     req.VoiceMode,
		"voice_id":       req.VoiceID,
		"voice_design":   req.VoiceDesign,
		"reference_text": req.ReferenceText,
		"language":       req.Language,
		"seed":           req.Seed,
		"api_key":        d.apiKey,
		"api_model":      d.apiModel,
	}
	if req.Temperature != nil {
		vars["temperature"] = *req.Temperature
	}
	if req.TopP != nil {
		vars["top_p"] = *req.TopP
	}
	if req.TopK != nil {
		vars["top_k"] = *req.TopK
	}
	if req.RepetitionPenalty != nil {
		vars["repetition_penalty"] = *req.RepetitionPenalty
	}
	field, err := d.gateway.Call(vars)
	if err != nil {
		return Result{}, fmt.Errorf("generic 在线 TTS：%w", err)
	}
	audio, isURL, err := decodeAudioField(field, "")
	if err != nil {
		return Result{}, err
	}
	if isURL {
		audio, err = fetchAudio(d.http, field)
		if err != nil {
			return Result{}, err
		}
	}
	return Result{
		Audio:             audio,
		SampleRate:        24000,
		GenerationSeconds: 0,
		Validation: map[string]any{
			"tts_backend":     "generic",
			"tts_model":       d.apiModel,
			"remote_response": true,
		},
	}, nil
}

// decodeAudioField accepts either a raw base64 string or a JSON
// object/array. URL detection is the caller's responsibility —
// callers usually inspect the JSONPath semantics: $.audio_b64 is
// base64, $.audio_url is a URL. Here we just look at the value: if
// it parses as JSON (starts with "{" or "[") and is not a plain
// string we treat it as already-decoded bytes encoded inside a JSON
// value, otherwise we try base64 and fall back to returning the raw
// string as the audio bytes (the assembler will then re-encode
// whatever it gets).
func decodeAudioField(field, _ string) ([]byte, bool, error) {
	if strings.HasPrefix(field, "http://") || strings.HasPrefix(field, "https://") {
		return nil, true, nil
	}
	if decoded, err := base64.StdEncoding.DecodeString(field); err == nil && len(decoded) > 0 {
		return decoded, false, nil
	}
	return []byte(field), false, nil
}

func fetchAudio(client *http.Client, url string) ([]byte, error) {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "audio/*")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("下载音频失败: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 || len(body) == 0 {
		return nil, fmt.Errorf("音频下载失败 HTTP %d（%d 字节）", resp.StatusCode, len(body))
	}
	return body, nil
}
