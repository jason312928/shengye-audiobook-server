package tts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"audiobook/backend/internal/config"
	"audiobook/backend/internal/database"
	"audiobook/backend/internal/domain"
	"audiobook/backend/internal/media"
	"audiobook/backend/internal/queue"
	"audiobook/backend/internal/taskruntime"

	"go.uber.org/zap"
	"gorm.io/gorm"
)

// Options wires the worker up. Mode is one of "online", "local",
// "auto". OnlineDispatcher / LocalDispatcher are constructed by the
// caller because they are not package-private.
type Options struct {
	Cfg      config.Config
	Queue    *queue.Manager
	DB       *database.DB
	Workflow interface {
		MarkRunning(jobID string) error
		SynthesisCompleted(jobID, segmentID, taskID, quality, language string) error
		SettleControl(jobID string) error
		TaskFailed(jobID, segmentID, reason string) error
	}
	Online   Dispatcher
	Local    Dispatcher
	Log      *zap.Logger
	WorkerID string
	PollMS   int
}

// Worker is the long-lived goroutine.
type Worker struct {
	opts   Options
	runner *taskruntime.Runner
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
	w.runner = taskruntime.Start(taskruntime.Options{
		Name: "TTS", Log: opts.Log,
		PollInterval: time.Duration(opts.PollMS) * time.Millisecond,
		Tick: func(ctx context.Context) (bool, error) {
			return w.tick(ctx, opts.Queue, opts.DB)
		},
	})
	return w
}

// Stop signals the worker to exit and waits for it.
func (w *Worker) Stop() {
	if w.runner != nil {
		w.runner.Stop()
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
	stopLease := taskruntime.KeepAlive(ctx, time.Duration(database.TaskLeaseSeconds/3)*time.Second,
		func() error { return rq.RenewTaskLease(task.ID, w.opts.WorkerID) }, w.opts.Log)
	processErr := w.processOne(ctx, task, rq, rr)
	stopLease()
	var bookkeepingErr error
	if processErr != nil {
		w.opts.Log.Warn("TTS task failed", zap.String("task", task.ID), zap.Error(processErr))
		retrying, failErr := rq.FailTask(task.ID, processErr.Error(), true)
		if failErr != nil {
			bookkeepingErr = fmt.Errorf("record TTS task failure: %w", failErr)
		} else if retrying {
			reason := processErr.Error()
			if err := rr.PatchSegment(task.SubjectID, SegmentPatch{
				Status: string(domain.SegmentPending), Error: &reason,
			}); err != nil {
				bookkeepingErr = fmt.Errorf("reset segment for retry: %w", err)
			}
		} else if !retrying && w.opts.Workflow != nil {
			if err := w.opts.Workflow.TaskFailed(task.JobID, task.SubjectID, processErr.Error()); err != nil {
				bookkeepingErr = fmt.Errorf("record terminal TTS failure: %w", err)
			}
		}
	}
	if w.opts.Workflow != nil {
		if err := w.opts.Workflow.SettleControl(task.JobID); err != nil {
			bookkeepingErr = errors.Join(bookkeepingErr, fmt.Errorf("settle job control: %w", err))
		}
	}
	return true, bookkeepingErr
}

func (w *Worker) processOne(ctx context.Context, task Task, rq Queue, rr SegmentRepository) error {
	if w.opts.Workflow != nil {
		if err := w.opts.Workflow.MarkRunning(task.JobID); err != nil {
			return fmt.Errorf("标记任务运行失败: %w", err)
		}
	}
	payload := task.Payload()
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
	if err := rr.PatchSegment(segID, SegmentPatch{Status: string(domain.SegmentProcessing)}); err != nil {
		return fmt.Errorf("标记片段处理中失败: %w", err)
	}
	_ = rr.Event(&task.JobID,
		fmt.Sprintf("片段 %d 开始生成音频", pos),
		"info", "model", map[string]any{"task": task.ID})

	// Decode the GenerationOptions from the payload so we know which
	// voice mode / speaker / seed to use.
	var opts struct {
		VoiceMode         string   `json:"voice_mode"`
		Speaker           string   `json:"speaker"`
		VoiceID           *string  `json:"voice_id"`
		VoiceDesign       *string  `json:"voice_design"`
		Language          string   `json:"language"`
		Quality           string   `json:"quality"`
		Seed              int      `json:"seed"`
		Temperature       *float64 `json:"temperature"`
		TopP              *float64 `json:"top_p"`
		TopK              *int     `json:"top_k"`
		RepetitionPenalty *float64 `json:"repetition_penalty"`
	}
	_ = json.Unmarshal([]byte(optionsJSON), &opts)

	req := Request{
		JobID:             task.JobID,
		SegmentID:         segID,
		GlobalPosition:    pos,
		Text:              text,
		Language:          opts.Language,
		VoiceMode:         opts.VoiceMode,
		ModelPreset:       w.opts.Cfg.TTSModelPreset,
		ModelClone:        w.opts.Cfg.TTSModelClone,
		ModelDesign:       w.opts.Cfg.TTSModelDesign,
		Speaker:           opts.Speaker,
		Seed:              opts.Seed,
		Temperature:       opts.Temperature,
		TopP:              opts.TopP,
		TopK:              opts.TopK,
		RepetitionPenalty: opts.RepetitionPenalty,
		WorkDir:           workDir,
		JobIDForToken:     task.JobID,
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

	// Dispatch. The picker mirrors asr.Worker.pickDispatcher so the
	// same nil-safety rules apply on both sides of the pipeline.
	// Returning an error (instead of dereferencing a missing
	// dispatcher) is critical: a misconfigured controller must
	// surface as a task failure, not a controller crash.
	var (
		res Result
		err error
	)
	dispatcher, pickErr := w.pickDispatcher()
	if pickErr != nil {
		err = pickErr
	} else {
		res, err = dispatcher.Render(req)
		if w.opts.Cfg.TTSBackend == string(ModeAuto) && err != nil && dispatcher == w.opts.Online && w.opts.Local != nil {
			w.opts.Log.Warn("online TTS failed, falling back to local", zap.Error(err))
			res, err = w.opts.Local.Render(req)
		}
	}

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
	if probed, e := media.Duration(segPath); e == nil && probed > 0 {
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
	if err := rr.PatchSegment(segID, SegmentPatch{
		Status:            string(domain.SegmentCompleted),
		AudioPath:         strPtr(segPath),
		DurationSeconds:   floatPtr(duration),
		GenerationSeconds: floatPtr(res.GenerationSeconds),
		Validation:        validationJSON,
	}); err != nil {
		return fmt.Errorf("更新片段完成状态失败: %w", err)
	}
	if w.opts.Workflow != nil {
		if err := w.opts.Workflow.SynthesisCompleted(task.JobID, segID, task.ID, opts.Quality, opts.Language); err != nil {
			return fmt.Errorf("推进生成流水线失败: %w", err)
		}
	}
	if err := rq.CompleteTask(task.ID); err != nil {
		return err
	}
	_ = rr.Event(&task.JobID,
		fmt.Sprintf("片段 %d 生成完成（%d 秒，%v 模式）", pos, int(duration), w.opts.Cfg.TTSBackend),
		"info", "model", map[string]any{
			"task":               task.ID,
			"generation_seconds": res.GenerationSeconds,
			"duration_seconds":   duration,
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
	if len(audio) == 0 {
		return "", fmt.Errorf("dispatcher returned empty audio")
	}
	if sampleRate <= 0 {
		sampleRate = 24000
	}
	dir := filepath.Join(workDir, "segments")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	out := filepath.Join(dir, fmt.Sprintf("%08d.flac", position))
	tmp := out + ".partial"
	defer os.Remove(tmp)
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
	// 带重试的 ffmpeg 转码，应对瞬态 I/O 或系统负载波动
	var ffmpegErr error
	maxRetries := w.opts.Cfg.FFmpegMaxRetries
	if maxRetries < 0 {
		maxRetries = 0
	}
	retryBase := time.Duration(w.opts.Cfg.FFmpegRetryBaseMs) * time.Millisecond
	if retryBase <= 0 {
		retryBase = time.Second
	}
	for attempt := 0; attempt <= maxRetries; attempt++ {
		if attempt > 0 {
			delay := retryBase * time.Duration(1<<(attempt-1))
			w.opts.Log.Warn("ffmpeg 转码失败，重试中",
				zap.Int("attempt", attempt),
				zap.Int("maxRetries", maxRetries),
				zap.Duration("delay", delay),
				zap.Error(ffmpegErr))
			time.Sleep(delay)
		}
		cmd := exec.Command("ffmpeg", args...)
		out, err := cmd.CombinedOutput()
		if err == nil {
			ffmpegErr = nil
			break
		}
		ffmpegErr = fmt.Errorf("ffmpeg 转码失败: %s: %w", string(out), err)
	}
	if ffmpegErr != nil {
		return "", fmt.Errorf("ffmpeg 重试 %d 次后仍失败: %w", maxRetries, ffmpegErr)
	}
	if err := os.Rename(tmp, out); err != nil {
		return "", err
	}
	return out, nil
}

// pickDispatcher selects which Dispatcher to use for a task based
// on the configured TTS backend. Mirrors asr.Worker.pickDispatcher
// so the same nil-safety rules apply on both sides of the
// pipeline: returning an error (instead of dereferencing a missing
// dispatcher) is critical because a misconfigured controller must
// surface as a task failure, not a controller crash.
//
// In "auto" mode we always prefer Online; the caller falls back to
// Local on a non-nil retriable error. We never silently degrade to
// "treat as local" for an unknown backend, because that hid bugs
// where a typo / stale config turned into a nil-pointer panic.
func (w *Worker) pickDispatcher() (Dispatcher, error) {
	switch w.opts.Cfg.TTSBackend {
	case "local":
		if w.opts.Local == nil {
			return nil, fmt.Errorf("tts.backend=local 但未配置 tts.local_url（或 Go Controller 启动时本地推理服务未就绪）")
		}
		return w.opts.Local, nil
	case "online":
		if w.opts.Online == nil {
			return nil, fmt.Errorf("tts.backend=online 但未配置 tts.api_url（在线 TTS dispatcher 未构造）")
		}
		return w.opts.Online, nil
	case "auto":
		if w.opts.Online != nil {
			return w.opts.Online, nil
		}
		if w.opts.Local != nil {
			return w.opts.Local, nil
		}
		return nil, fmt.Errorf("tts.backend=auto 但既未配置在线 TTS 也未配置本地 TTS")
	default:
		return nil, fmt.Errorf("未识别的 tts.backend=%q（应为 local / online / auto）", w.opts.Cfg.TTSBackend)
	}
}

func strPtr(s string) *string     { return &s }
func floatPtr(f float64) *float64 { return &f }
