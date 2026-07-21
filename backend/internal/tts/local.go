package tts

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"go.uber.org/zap"
)

// LocalDispatcher forwards synthesis requests to the local Python
// Qwen3-TTS model server. It maintains an in-process cache of
// voice_tokens keyed by (mode, job_id, voice_id) so the server does
// not re-create clone prompts for every segment.
type LocalDispatcher struct {
	baseURL string
	http    *http.Client
	log     *zap.Logger
	tokens  *tokenCache
}

// NewLocalDispatcher constructs a dispatcher pointing at the local
// Python server (e.g. http://127.0.0.1:8791).
func NewLocalDispatcher(baseURL string, timeout time.Duration, log *zap.Logger) *LocalDispatcher {
	if timeout <= 0 {
		timeout = 30 * time.Minute
	}
	return &LocalDispatcher{
		baseURL: baseURL,
		http:    &http.Client{Timeout: timeout},
		log:     log,
		tokens:  newTokenCache(),
	}
}

// Kind returns "local" for observability.
func (d *LocalDispatcher) Kind() string { return "local" }

// Invalidate clears the cached voice token. Called when a job ends
// or when the user deletes a voice.
func (d *LocalDispatcher) Invalidate(voiceMode, jobID, voiceID string) {
	d.tokens.invalidate(voiceMode, jobID, voiceID)
}

// Render implements the Dispatcher interface.
func (d *LocalDispatcher) Render(req Request) (Result, error) {
	if req.VoiceMode == "preset" {
		return d.renderPreset(req)
	}
	return d.renderCloneOrDesign(req)
}

func (d *LocalDispatcher) renderPreset(req Request) (Result, error) {
	if req.Speaker == "" {
		return Result{}, fmt.Errorf("preset 模式需要 speaker")
	}
	payload := map[string]any{
		"text":       req.Text,
		"voice_mode": "preset",
		"model":      req.ModelPreset,
		"speaker":    req.Speaker,
		"language":   req.Language,
		"seed":       req.Seed,
	}
	applyOptionalGenArgs(payload, req)
	var resp synthesizeResp
	if err := d.post("/synthesize", payload, &resp); err != nil {
		return Result{}, err
	}
	audio, err := base64.StdEncoding.DecodeString(resp.AudioB64)
	if err != nil {
		return Result{}, fmt.Errorf("local TTS 响应 audio_b64 解析失败: %w", err)
	}
	model := resp.Model
	if model == "" {
		model = req.ModelPreset
	}
	return Result{
		Audio:             audio,
		SampleRate:        resp.SampleRate,
		GenerationSeconds: resp.GenerationSeconds,
		Validation: map[string]any{
			"tts_backend":     "local",
			"tts_model":       model,
			"remote_response": true,
		},
	}, nil
}

func (d *LocalDispatcher) renderCloneOrDesign(req Request) (Result, error) {
	modelKey := req.ModelClone
	if req.VoiceMode == "design" {
		modelKey = req.ModelDesign + "\x00" + req.ModelClone
	}
	tok := d.tokens.get(req.VoiceMode, req.JobID, req.VoiceID, modelKey)
	if tok == "" {
		// Build the prompt server-side. Pass the reference audio
		// inline so the server has everything it needs.
		prepareReq := map[string]any{
			"voice_mode": req.VoiceMode,
			"job_id":     req.JobID,
			"voice_id":   req.VoiceID,
			"language":   req.Language,
			"seed":       req.Seed,
			"model":      req.ModelClone,
		}
		if req.ReferenceText != "" {
			prepareReq["reference_text"] = req.ReferenceText
		}
		if req.VoiceMode == "clone" && len(req.ReferenceAudio) > 0 {
			prepareReq["reference_audio_b64"] = base64.StdEncoding.EncodeToString(req.ReferenceAudio)
		}
		if req.VoiceMode == "design" {
			prepareReq["voice_design"] = req.VoiceDesign
			prepareReq["model"] = req.ModelDesign
			prepareReq["clone_model"] = req.ModelClone
		}
		var resp prepareResp
		if err := d.post("/prepare_voice", prepareReq, &resp); err != nil {
			return Result{}, err
		}
		tok = resp.VoiceToken
		d.tokens.put(req.VoiceMode, req.JobID, req.VoiceID, modelKey, tok)
	}
	payload := map[string]any{
		"text":        req.Text,
		"voice_mode":  req.VoiceMode,
		"voice_token": tok,
		"model":       req.ModelClone,
		"language":    req.Language,
		"seed":        req.Seed,
	}
	applyOptionalGenArgs(payload, req)
	var resp synthesizeResp
	if err := d.post("/synthesize", payload, &resp); err != nil {
		return Result{}, err
	}
	audio, err := base64.StdEncoding.DecodeString(resp.AudioB64)
	if err != nil {
		return Result{}, fmt.Errorf("local TTS 响应 audio_b64 解析失败: %w", err)
	}
	model := resp.Model
	if model == "" {
		model = req.ModelClone
	}
	return Result{
		Audio:             audio,
		SampleRate:        resp.SampleRate,
		GenerationSeconds: resp.GenerationSeconds,
		Validation: map[string]any{
			"tts_backend":     "local",
			"tts_model":       model,
			"voice_token":     tok,
			"remote_response": true,
		},
	}, nil
}

func applyOptionalGenArgs(payload map[string]any, req Request) {
	if req.Temperature != nil {
		payload["temperature"] = *req.Temperature
	}
	if req.TopP != nil {
		payload["top_p"] = *req.TopP
	}
	if req.TopK != nil {
		payload["top_k"] = *req.TopK
	}
	if req.RepetitionPenalty != nil {
		payload["repetition_penalty"] = *req.RepetitionPenalty
	}
}

func (d *LocalDispatcher) post(path string, body any, out any) error {
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), d.http.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", d.baseURL+path, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := d.http.Do(req)
	if err != nil {
		return fmt.Errorf("local TTS 请求失败: %w", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		detail := string(data)
		if len(detail) > 2000 {
			detail = detail[:2000]
		}
		return fmt.Errorf("local TTS 返回 HTTP %d：%s", resp.StatusCode, detail)
	}
	if out != nil {
		return json.Unmarshal(data, out)
	}
	return nil
}

type synthesizeResp struct {
	AudioB64          string  `json:"audio_b64"`
	SampleRate        int     `json:"sample_rate"`
	GenerationSeconds float64 `json:"generation_seconds"`
	Model             string  `json:"model"`
}

type prepareResp struct {
	VoiceToken string `json:"voice_token"`
	Model      string `json:"model"`
	CacheHit   bool   `json:"cache_hit"`
}

// ── Token cache ───────────────────────────────────────────────────────

type tokenCache struct {
	entries map[string]string
}

func newTokenCache() *tokenCache {
	return &tokenCache{entries: map[string]string{}}
}

func tokenKey(mode, jobID, voiceID, model string) string {
	return mode + "\x00" + jobID + "\x00" + voiceID + "\x00" + model
}

func (c *tokenCache) get(mode, jobID, voiceID, model string) string {
	return c.entries[tokenKey(mode, jobID, voiceID, model)]
}

func (c *tokenCache) put(mode, jobID, voiceID, model, token string) {
	c.entries[tokenKey(mode, jobID, voiceID, model)] = token
}

func (c *tokenCache) invalidate(mode, jobID, voiceID string) {
	prefix := mode + "\x00" + jobID + "\x00" + voiceID + "\x00"
	for key := range c.entries {
		if len(key) >= len(prefix) && key[:len(prefix)] == prefix {
			delete(c.entries, key)
		}
	}
}
