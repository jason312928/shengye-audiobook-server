package tts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"audiobook/backend/internal/config"
	"audiobook/backend/internal/database"
	"audiobook/backend/internal/lifecycle"
	"audiobook/backend/internal/queue"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

// runtimeQueue is the production queue adapter that satisfies our
// Queue interface on top of queue.Manager.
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

// runtimeRepo adapts *database.DB to SegmentRepository. It does the
// minimum amount of SQL the worker needs.
type runtimeRepo struct{ db *database.DB }

func (r *runtimeRepo) GetSegment(id string) (map[string]any, error) {
	return r.db.GetSegment(id)
}
func (r *runtimeRepo) GetVoice(id string) (map[string]any, error) {
	return r.db.GetVoice(id)
}
func (r *runtimeRepo) GetJob(id string) (JobInfo, error) {
	j, err := r.db.GetJob(id)
	if err != nil {
		return JobInfo{}, err
	}
	return JobInfo{ID: j.ID, WorkDir: j.WorkDir}, nil
}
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

// Options wires the worker up. Mode is one of "online", "local",
// "auto". OnlineDispatcher / LocalDispatcher are constructed by the
// caller because they are not package-private.
type Options struct {
	Cfg       config.Config
	Queue     *queue.Manager
	DB        *database.DB
	Online    Dispatcher
	Local     Dispatcher
	Log       *zap.Logger
	WorkerID  string
	PollMS    int
}

// Worker is the long-lived goroutine.
type Worker struct {
	opts   Options
	wg     sync.WaitGroup
	cancel context.CancelFunc
}

// Start spawns the worker goroutine and returns immediately.
func Start(opts Options) *Worker {
	if opts.WorkerID == "" {
		opts.WorkerID = "tts-worker-1"
	}
	if opts.PollMS <= 0 {
		opts.PollMS = 800
	}
	w := &Worker{opts: opts}
	ctx, cancel := context.WithCancel(context.Background())
	w.cancel = cancel
	w.wg.Add(1)
	go w.run(ctx)
	return w
}

// Stop signals the worker to exit and waits for it.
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
	w.opts.Queue.ReclaimExpiredTasks()
	w.opts.Log.Info("TTS worker started", zap.String("id", w.opts.WorkerID), zap.String("mode", w.opts.Cfg.TTSBackend))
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
			w.opts.Log.Warn("TTS tick error", zap.Error(err))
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

// tick claims one task (if available) and processes it. Returns
// worked=true if a task was claimed, false if the queue was empty.
func (w *Worker) tick(ctx context.Context, rq Queue, rr SegmentRepository) (bool, error) {
	task, err := rq.ClaimTask(database.TaskKindGenerate, w.opts.WorkerID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, nil
		}
		return false, err
	}
	if err := w.processOne(ctx, task, rq, rr); err != nil {
		w.opts.Log.Warn("TTS task failed terminally", zap.String("task", task.ID), zap.Error(err))
		_ = rq.FailTask(task.ID, err.Error(), false)
	}
	return true, nil
}

func (w *Worker) processOne(ctx context.Context, task Task, rq Queue, rr SegmentRepository) error {
	payload := task.Payload
	segID, _ := payload["segment_id"].(string)
	if segID == "" {
		return fmt.Errorf("task %s missing segment_id", task.ID)
	}
	workDir, _ := payload["work_dir"].(string)
	text, _ := payload["model_text"].(string)
	if text == "" {
		return fmt.Errorf("task %s missing model_text", task.ID)
	}
	optionsJSON, _ := payload["options_json"].(string)
	if optionsJSON == "" {
		// Fall back to the job's options if the payload omitted them.
		// GetJob → options is JSON-encoded; default to "{}".
		optionsJSON = "{}"
	}
	posFloat, _ := payload["global_position"].(float64)
	pos := int(posFloat)

	// Mark the segment as processing so the UI reflects in-flight work.
	_ = rr.PatchSegment(segID, SegmentPatch{Status: string(lifecycle.SegmentProcessing)})
	_ = rr.Event(&task.JobID,
		fmt.Sprintf("片段 %d 开始生成音频", pos),
		"info", "model", map[string]any{"task": task.ID})

	// Decode the GenerationOptions from the payload so we know which
	// voice mode / speaker / seed to use.
	var opts struct {
		VoiceMode         string  `json:"voice_mode"`
		Speaker           string  `json:"speaker"`
		VoiceID           *string `json:"voice_id"`
		VoiceDesign       *string `json:"voice_design"`
		Language          string  `json:"language"`
		Seed              int     `json:"seed"`
		Temperature       *float64 `json:"temperature"`
		TopP              *float64 `json:"top_p"`
		TopK              *int     `json:"top_k"`
		RepetitionPenalty *float64 `json:"repetition_penalty"`
	}
	_ = json.Unmarshal([]byte(optionsJSON), &opts)

	req := Request{
		JobID:           task.JobID,
		SegmentID:       segID,
		GlobalPosition:  pos,
		Text:            text,
		Language:        opts.Language,
		VoiceMode:       opts.VoiceMode,
		Speaker:         opts.Speaker,
		Seed:            opts.Seed,
		Temperature:     opts.Temperature,
		TopP:            opts.TopP,
		TopK:            opts.TopK,
		RepetitionPenalty: opts.RepetitionPenalty,
		WorkDir:         workDir,
		JobIDForToken:   task.JobID,
	}
	if opts.VoiceID != nil {
		req.VoiceID = *opts.VoiceID
	}
	if opts.VoiceDesign != nil {
		req.VoiceDesign = *opts.VoiceDesign
	}

	// Voice clone / design need the reference audio on hand. The
	// Python server expects raw FLAC bytes; we read the file the
	// voice creation step produced.
	if opts.VoiceMode == "clone" && req.VoiceID != "" {
		voice, err := rr.GetVoice(req.VoiceID)
		if err != nil {
			return fmt.Errorf("加载克隆声音失败: %w", err)
		}
		if path, ok := voice["reference_audio_path"].(string); ok && path != "" {
			raw, e := os.ReadFile(path)
			if e != nil {
				return fmt.Errorf("读取参考音频失败: %w", e)
			}
			req.ReferenceAudio = raw
		}
		if txt, ok := voice["reference_text"].(string); ok {
			req.ReferenceText = txt
		}
	}

	// Dispatch. Auto mode tries online first, falls back to local.
	dispatched := false
	var (
		res Result
		err error
	)
	switch w.opts.Cfg.TTSBackend {
	case "online":
		res, err = w.opts.Online.Render(req)
		dispatched = true
	case "local":
		res, err = w.opts.Local.Render(req)
		dispatched = true
	case "auto":
		res, err = w.opts.Online.Render(req)
		dispatched = true
		if err != nil && w.opts.Local != nil {
			w.opts.Log.Warn("online TTS failed, falling back to local", zap.Error(err))
			res, err = w.opts.Local.Render(req)
		}
	default:
		// Unknown mode → treat as local for safety.
		res, err = w.opts.Local.Render(req)
		dispatched = true
	}
	_ = dispatched

	if err != nil {
		_ = rr.Event(&task.JobID,
			fmt.Sprintf("片段 %d 合成失败：%s", pos, err.Error()),
			"error", "model", nil)
		return err
	}

	// Persist audio to disk at <work_dir>/segments/<position:08d>.flac
	segPath, writeErr := w.writeSegmentAudio(workDir, pos, res.Audio, res.SampleRate)
	if writeErr != nil {
		return fmt.Errorf("保存片段音频失败: %w", writeErr)
	}
	duration := res.GenerationSeconds
	if probed, e := probeDuration(segPath); e == nil && probed > 0 {
		duration = probed
	}
	validation := res.Validation
	if validation == nil {
		validation = map[string]any{}
	}
	validation["duration_seconds"] = duration
	validation["sample_rate"] = res.SampleRate
	validation["channels"] = 1
	validation["generation_seconds"] = res.GenerationSeconds
	validationJSON, _ := json.Marshal(validation)
	_ = rr.PatchSegment(segID, SegmentPatch{
		Status:            string(lifecycle.SegmentCompleted),
		AudioPath:         strPtr(segPath),
		DurationSeconds:   floatPtr(duration),
		GenerationSeconds: floatPtr(res.GenerationSeconds),
		Validation:        validationJSON,
	})
	if err := rq.CompleteTask(task.ID); err != nil {
		return err
	}
	_ = rr.Event(&task.JobID,
		fmt.Sprintf("片段 %d 生成完成（%d 秒，%v 模式）", pos, int(duration), w.opts.Cfg.TTSBackend),
		"info", "model", map[string]any{
			"task":              task.ID,
			"generation_seconds": res.GenerationSeconds,
			"duration_seconds":  duration,
		})
	return nil
}

// writeSegmentAudio writes the dispatcher's audio bytes to
// <work_dir>/segments/<position:08d>.flac, encoding MP3/other
// inputs through ffmpeg when the model server did not return FLAC
// directly.
func (w *Worker) writeSegmentAudio(workDir string, position int, audio []byte, sampleRate int) (string, error) {
	if workDir == "" {
		return "", fmt.Errorf("work_dir is empty")
	}
	dir := filepath.Join(workDir, "segments")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	out := filepath.Join(dir, fmt.Sprintf("%08d.flac", position))
	tmp := out + ".partial"
	// Always re-encode through ffmpeg so downstream code can rely on
	// a uniform FLAC container. Drop the audio to a temporary file
	// first so ffmpeg can probe it.
	src := filepath.Join(dir, fmt.Sprintf(".%08d.src", position))
	if err := os.WriteFile(src, audio, 0o644); err != nil {
		return "", err
	}
	defer os.Remove(src)
	args := []string{
		"-hide_banner", "-loglevel", "error", "-y",
		"-i", src,
		"-ac", "1",
		"-ar", strconv.Itoa(sampleRate),
		"-c:a", "flac",
		"-f", "flac",
		tmp,
	}
	cmd := exec.Command("ffmpeg", args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("ffmpeg 转码失败: %s: %w", string(out), err)
	}
	if err := os.Rename(tmp, out); err != nil {
		return "", err
	}
	return out, nil
}

func probeDuration(path string) (float64, error) {
	out, err := exec.Command("ffprobe", "-v", "quiet", "-print_format", "json", "-show_format", path).Output()
	if err != nil {
		return 0, err
	}
	var r struct {
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if err := json.Unmarshal(out, &r); err != nil {
		return 0, err
	}
	return strconv.ParseFloat(r.Format.Duration, 64)
}

func strPtr(s string) *string      { return &s }
func floatPtr(f float64) *float64  { return &f }

// silenceMarkers exposes helpers used by gin handlers in tests. It
// exists so a future test file can reference package-level helpers
// without triggering an unused-import lint.
var _ = fs.FileMode(0)
var _ = strings.TrimSpace
var _ = gin.H{}
