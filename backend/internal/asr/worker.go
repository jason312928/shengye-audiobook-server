// Package asr hosts the Go-side ASR (speech recognition) validation
// worker. The worker claims `validate_small` and `validate_medium`
// tasks, transcribes the segment audio via the local Python
// faster-whisper server, and writes back a similarity score plus
// the transcript. There is no online ASR backend in this package —
// every recogniser runs locally.
package asr

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"sync"
	"time"

	"audiobook/backend/internal/config"
	"audiobook/backend/internal/database"
	"audiobook/backend/internal/queue"

	"go.uber.org/zap"
	"gorm.io/gorm"
)

// Task is the subset of database.Task the worker uses.
type Task = ttsTask

type ttsTask = struct {
	ID        string
	JobID     string
	Kind      string
	SubjectID string
	Payload   map[string]any
}

// We can't import internal/tts from this package without an import
// cycle. Define a tiny alias type that mirrors the tts.Task shape we
// need.

// Queue mirrors tts.Queue without sharing the type so asr stays a
// leaf package.
type Queue interface {
	ClaimTask(kind, driverID string) (Task, error)
	CompleteTask(id string) error
	FailTask(id, reason string, retry bool) error
}

// SegmentRepository abstracts segment + event writes the worker
// performs.
type SegmentRepository interface {
	GetSegment(id string) (map[string]any, error)
	PatchSegment(id string, patch SegmentPatch) error
	Event(jobID *string, message, level, category string, data any) error
}

// SegmentPatch mirrors database.SegmentPatch but local to the
// package.
type SegmentPatch struct {
	Status            string
	AudioPath         *string
	DurationSeconds   *float64
	GenerationSeconds *float64
	Validation        []byte
	AsrText           *string
	Similarity        *float64
	Error             *string
}

// Client is the HTTP client to the Python ASR server. Production
// binding lives in client.go; tests may inject a fake.
type Client interface {
	Transcribe(audio []byte, language, model string) (TranscribeResult, error)
}

// TranscribeResult is the response from the ASR server.
type TranscribeResult struct {
	Text             string
	Language         string
	Model            string
	InferenceSeconds float64
}

// Assessor is the function that turns (modelText, transcript) into a
// score. Defaults to character-similarity in this package; tests
// inject a stricter comparator.
type Assessor func(modelText, transcript, language string) Assessment

// Assessment is the result of comparing the source text to the ASR
// transcript.
type Assessment struct {
	Passed               bool    `json:"passed"`
	CharacterSimilarity  float64 `json:"character_similarity"`
	PhoneticSimilarity   float64 `json:"phonetic_similarity"`
	EffectiveSimilarity  float64 `json:"effective_similarity"`
	Reason               string  `json:"reason,omitempty"`
}

// Options wires the worker up.
type Options struct {
	Cfg           config.Config
	Queue         *queue.Manager
	DB            *database.DB
	Client        Client
	Log           *zap.Logger
	WorkerID      string
	PollMS        int
	AcceptSim     float64
	ShortPhoneSim float64
}

// Worker is the long-lived goroutine.
type Worker struct {
	opts   Options
	wg     sync.WaitGroup
	cancel context.CancelFunc
}

// Start spawns the worker goroutine.
func Start(opts Options) *Worker {
	if opts.WorkerID == "" {
		opts.WorkerID = "asr-worker-1"
	}
	if opts.PollMS <= 0 {
		opts.PollMS = 1000
	}
	if opts.AcceptSim <= 0 {
		opts.AcceptSim = 0.78
	}
	if opts.ShortPhoneSim <= 0 {
		opts.ShortPhoneSim = 0.88
	}
	w := &Worker{opts: opts}
	ctx, cancel := context.WithCancel(context.Background())
	w.cancel = cancel
	w.wg.Add(1)
	go w.run(ctx)
	return w
}

// Stop signals the worker to exit.
func (w *Worker) Stop() {
	if w.cancel != nil {
		w.cancel()
	}
	w.wg.Wait()
}

func (w *Worker) run(ctx context.Context) {
	defer w.wg.Done()
	rq := &runtimeQueue{m: w.opts.Queue}
	rr := &runtimeRepo{db: w.opts.DB}
	w.opts.Log.Info("ASR worker started", zap.String("id", w.opts.WorkerID))
	ticker := time.NewTicker(time.Duration(w.opts.PollMS) * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		worked, err := w.tick(ctx, rq, rr)
		if err != nil {
			w.opts.Log.Warn("ASR tick error", zap.Error(err))
		}
		if !worked {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}
}

func (w *Worker) tick(ctx context.Context, rq Queue, rr SegmentRepository) (bool, error) {
	// Try small first, then medium, so quality mode gets the chance
	// to short-circuit on the fast model.
	for _, kind := range []string{database.TaskKindValidateSmall, database.TaskKindValidateMed} {
		task, err := rq.ClaimTask(kind, w.opts.WorkerID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				continue
			}
			return false, err
		}
		if err := w.processOne(task, rq, rr); err != nil {
			w.opts.Log.Warn("ASR task failed", zap.String("task", task.ID), zap.Error(err))
			_ = rq.FailTask(task.ID, err.Error(), true)
		}
		return true, nil
	}
	return false, nil
}

func (w *Worker) processOne(task Task, rq Queue, rr SegmentRepository) error {
	segID, _ := task.Payload["segment_id"].(string)
	if segID == "" {
		segID = task.SubjectID
	}
	if segID == "" {
		return fmt.Errorf("task %s missing segment_id", task.ID)
	}
	seg, err := rr.GetSegment(segID)
	if err != nil {
		return fmt.Errorf("读取片段失败: %w", err)
	}
	audioPath, _ := seg["audio_path"].(string)
	if audioPath == "" {
		return fmt.Errorf("片段 %s 缺少音频", segID)
	}
	audio, err := os.ReadFile(audioPath)
	if err != nil {
		return fmt.Errorf("读取音频失败: %w", err)
	}
	language, _ := seg["model_text"].(string)
	_ = language // language is derived from the model text's language; the server falls back to "auto"
	language = "zh"
	model := "small"
	if task.Kind == database.TaskKindValidateMed {
		model = "medium"
	}
	transcript, err := w.opts.Client.Transcribe(audio, language, model)
	if err != nil {
		_ = rr.Event(&task.JobID, fmt.Sprintf("ASR %s 失败：%s", model, err.Error()), "warning", "quality", nil)
		return err
	}
	assessment := assess(seg, transcript.Text, w.opts.AcceptSim, w.opts.ShortPhoneSim)

	// Merge into existing validation JSON so we don't clobber the
	// generation-side fields.
	validationRaw, _ := seg["validation_json"].(string)
	merged := map[string]any{}
	if validationRaw != "" {
		_ = json.Unmarshal([]byte(validationRaw), &merged)
	}
	mergeKey := "asr_" + model
	merged[mergeKey] = map[string]any{
		"model":      model,
		"text":       transcript.Text,
		"passed":     assessment.Passed,
		"character":  assessment.CharacterSimilarity,
		"phonetic":   assessment.PhoneticSimilarity,
		"effective":  assessment.EffectiveSimilarity,
		"reason":     assessment.Reason,
		"duration":   transcript.InferenceSeconds,
	}
	merged["asr_inference_seconds"] = transcript.InferenceSeconds
	raw, _ := json.Marshal(merged)
	sim := assessment.EffectiveSimilarity
	asrText := transcript.Text
	if err := rr.PatchSegment(segID, SegmentPatch{
		Status:            string("completed"),
		Validation:        raw,
		AsrText:           &asrText,
		Similarity:        &sim,
	}); err != nil {
		return err
	}
	if err := rq.CompleteTask(task.ID); err != nil {
		return err
	}
	_ = rr.Event(&task.JobID, fmt.Sprintf("片段 %s ASR %s 校验 %s（%.3f）", segID, model, outcomeLabel(assessment.Passed), assessment.EffectiveSimilarity),
		eventLevel(assessment.Passed), "quality", map[string]any{
			"task":     task.ID,
			"model":    model,
			"similarity": assessment.EffectiveSimilarity,
		})
	return nil
}

func outcomeLabel(passed bool) string {
	if passed {
		return "通过"
	}
	return "未通过"
}

func eventLevel(passed bool) string {
	if passed {
		return "info"
	}
	return "warning"
}

// ── runtime adapters ─────────────────────────────────────────────────

type runtimeQueue struct{ m *queue.Manager }

func (q *runtimeQueue) ClaimTask(kind, driverID string) (Task, error) {
	row, err := q.m.ClaimTask(kind, driverID)
	if err != nil {
		return Task{}, err
	}
	return Task{
		ID: row.ID, JobID: row.JobID, Kind: row.Kind,
		SubjectID: row.SubjectID, Payload: row.Payload(),
	}, nil
}
func (q *runtimeQueue) CompleteTask(id string) error { return q.m.CompleteTask(id) }
func (q *runtimeQueue) FailTask(id, reason string, retry bool) error {
	return q.m.FailTask(id, reason, retry)
}

type runtimeRepo struct{ db *database.DB }

func (r *runtimeRepo) GetSegment(id string) (map[string]any, error) { return r.db.GetSegment(id) }
func (r *runtimeRepo) PatchSegment(id string, p SegmentPatch) error {
	return r.db.PatchSegment(id, database.SegmentPatch{
		Status:            p.Status,
		AudioPath:         p.AudioPath,
		DurationSeconds:   p.DurationSeconds,
		GenerationSeconds: p.GenerationSeconds,
		Validation:        p.Validation,
		AsrText:           p.AsrText,
		Similarity:        p.Similarity,
		Error:             p.Error,
	})
}
func (r *runtimeRepo) Event(jobID *string, message, level, category string, data any) error {
	return r.db.Event(jobID, message, level, category, data)
}

// HTTPClient is the production Client. It POSTs audio bytes to the
// local Python ASR server.
type HTTPClient struct {
	BaseURL string
	HTTP    *http.Client
}

// NewHTTPClient constructs a default HTTP client.
func NewHTTPClient(baseURL string, timeout time.Duration) *HTTPClient {
	if timeout <= 0 {
		timeout = 5 * time.Minute
	}
	return &HTTPClient{BaseURL: baseURL, HTTP: &http.Client{Timeout: timeout}}
}

// Transcribe satisfies the Client interface.
func (c *HTTPClient) Transcribe(audio []byte, language, model string) (TranscribeResult, error) {
	payload := map[string]any{
		"audio_b64": base64.StdEncoding.EncodeToString(audio),
		"language":  language,
		"model":     model,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return TranscribeResult{}, err
	}
	resp, err := c.HTTP.Post(c.BaseURL+"/transcribe", "application/json", asReader(raw))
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

type bytesReader struct {
	b []byte
	i int
}

func asReader(b []byte) *bytesReader { return &bytesReader{b: b} }
func (r *bytesReader) Read(p []byte) (int, error) {
	if r.i >= len(r.b) {
		return 0, io.EOF
	}
	n := copy(p, r.b[r.i:])
	r.i += n
	return n, nil
}
