package asr

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// LocalDispatcher forwards transcribe requests to the local Python
// faster-whisper server. It implements the Dispatcher interface and
// is the "local" half of the ASR backend selection, mirroring
// tts.LocalDispatcher.
type LocalDispatcher struct {
	baseURL     string
	http        *http.Client
	smallModel  string
	mediumModel string
}

// NewLocalDispatcher constructs a dispatcher pointing at the local
// Python server (e.g. http://127.0.0.1:8792).
func NewLocalDispatcher(baseURL string, timeout time.Duration, smallModel, mediumModel string) *LocalDispatcher {
	if timeout <= 0 {
		timeout = 5 * time.Minute
	}
	return &LocalDispatcher{
		baseURL:     baseURL,
		http:        &http.Client{Timeout: timeout},
		smallModel:  smallModel,
		mediumModel: mediumModel,
	}
}

// Kind returns "local" for observability.
func (d *LocalDispatcher) Kind() string { return "local" }

// Transcribe implements the Dispatcher interface.
func (d *LocalDispatcher) Transcribe(audio []byte, language, model string) (TranscribeResult, error) {
	modelID := d.smallModel
	if model == "medium" {
		modelID = d.mediumModel
	}
	if modelID == "" {
		modelID = model
	}
	payload := map[string]any{
		"audio_b64":  base64.StdEncoding.EncodeToString(audio),
		"language":   language,
		"model":      modelID,
		"model_kind": model,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return TranscribeResult{}, err
	}
	resp, err := d.http.Post(d.baseURL+"/transcribe", "application/json", bytes.NewReader(raw))
	if err != nil {
		return TranscribeResult{}, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return TranscribeResult{}, fmt.Errorf("ASR 服务返回 HTTP %d：%s", resp.StatusCode, string(body))
	}
	var out struct {
		Text             string  `json:"text"`
		Language         string  `json:"language"`
		Model            string  `json:"model"`
		InferenceSeconds float64 `json:"inference_seconds"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return TranscribeResult{}, fmt.Errorf("ASR 响应解析失败: %w", err)
	}
	return TranscribeResult{
		Text:             out.Text,
		Language:         out.Language,
		Model:            out.Model,
		InferenceSeconds: out.InferenceSeconds,
	}, nil
}
