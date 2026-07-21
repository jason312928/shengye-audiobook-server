// Package asr worker: drains validate_small / validate_medium tasks
// from the queue, transcribes the segment audio via a Dispatcher
// (local or online), and writes the similarity score + transcript
// back to the segment row. The shape mirrors tts.Worker so both
// stages have an identical control flow.
package asr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"audiobook/backend/internal/config"
	"audiobook/backend/internal/database"
	"audiobook/backend/internal/domain"
	"audiobook/backend/internal/queue"
	"audiobook/backend/internal/taskruntime"

	"go.uber.org/zap"
	"gorm.io/gorm"
)

// Assessor is the function that turns (modelText, transcript) into a
// score. Defaults to character-similarity in this package; tests
// inject a stricter comparator.
type Assessor func(modelText, transcript, language string) Assessment

// Assessment is the result of comparing the source text to the ASR
// transcript.
type Assessment struct {
	Passed              bool    `json:"passed"`
	CharacterSimilarity float64 `json:"character_similarity"`
	PhoneticSimilarity  float64 `json:"phonetic_similarity"`
	EffectiveSimilarity float64 `json:"effective_similarity"`
	Reason              string  `json:"reason,omitempty"`
}

// Options wires the worker up.
type Options struct {
	Cfg      config.Config
	Queue    *queue.Manager
	DB       *database.DB
	Workflow interface {
		ValidationCompleted(jobID, segmentID, taskID, modelName, language string, passed bool) error
		SettleControl(jobID string) error
		TaskFailed(jobID, segmentID, reason string) error
	}
	Local         Dispatcher
	Online        Dispatcher
	Log           *zap.Logger
	WorkerID      string
	PollMS        int
	AcceptSim     float64
	ShortPhoneSim float64
}

// Worker is the long-lived goroutine.
type Worker struct {
	opts   Options
	runner *taskruntime.Runner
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
	w.runner = taskruntime.Start(taskruntime.Options{
		Name: "ASR", Log: opts.Log,
		PollInterval: time.Duration(opts.PollMS) * time.Millisecond,
		Tick: func(ctx context.Context) (bool, error) {
			return w.tick(ctx, opts.Queue, opts.DB)
		},
	})
	return w
}

// Stop signals the worker to exit.
func (w *Worker) Stop() {
	if w.runner != nil {
		w.runner.Stop()
	}
}

func (w *Worker) tick(ctx context.Context, rq Queue, rr SegmentRepository) (bool, error) {
	// Try small first, then medium, so quality mode gets the chance
	// to short-circuit on the fast domain.
	for _, kind := range []string{database.TaskKindValidateSmall, database.TaskKindValidateMed} {
		task, err := rq.ClaimTask(kind, w.opts.WorkerID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				continue
			}
			return false, err
		}
		stopLease := taskruntime.KeepAlive(ctx, time.Duration(database.TaskLeaseSeconds/3)*time.Second,
			func() error { return rq.RenewTaskLease(task.ID, w.opts.WorkerID) }, w.opts.Log)
		processErr := w.processOne(task, rq, rr)
		stopLease()
		var bookkeepingErr error
		if processErr != nil {
			w.opts.Log.Warn("ASR task failed", zap.String("task", task.ID), zap.Error(processErr))
			retrying, failErr := rq.FailTask(task.ID, processErr.Error(), true)
			if failErr != nil {
				bookkeepingErr = fmt.Errorf("record ASR task failure: %w", failErr)
			} else if retrying {
				reason := processErr.Error()
				if err := rr.PatchSegment(task.SubjectID, SegmentPatch{
					Status: string(domain.SegmentCompleted), Error: &reason,
				}); err != nil {
					bookkeepingErr = fmt.Errorf("reset segment for ASR retry: %w", err)
				}
			} else if !retrying && w.opts.Workflow != nil {
				if err := w.opts.Workflow.TaskFailed(task.JobID, task.SubjectID, processErr.Error()); err != nil {
					bookkeepingErr = fmt.Errorf("record terminal ASR failure: %w", err)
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
	return false, nil
}

func (w *Worker) processOne(task Task, rq Queue, rr SegmentRepository) error {
	payload := task.Payload()
	segID, _ := payload["segment_id"].(string)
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
	language, _ := payload["language"].(string)
	if language == "" {
		language = "auto"
	}
	model := "small"
	if task.Kind == database.TaskKindValidateMed {
		model = "medium"
	}

	transcript, dispatcher, err := w.transcribe(audio, language, model)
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
		"model":      transcript.Model,
		"model_kind": model,
		"text":       transcript.Text,
		"passed":     assessment.Passed,
		"character":  assessment.CharacterSimilarity,
		"phonetic":   assessment.PhoneticSimilarity,
		"effective":  assessment.EffectiveSimilarity,
		"reason":     assessment.Reason,
		"duration":   transcript.InferenceSeconds,
		"backend":    dispatcher.Kind(),
	}
	merged["asr_inference_seconds"] = transcript.InferenceSeconds
	raw, _ := json.Marshal(merged)
	sim := assessment.EffectiveSimilarity
	asrText := transcript.Text
	if err := rr.PatchSegment(segID, SegmentPatch{
		Status:     string(domain.SegmentCompleted),
		Validation: raw,
		AsrText:    &asrText,
		Similarity: &sim,
	}); err != nil {
		return err
	}
	if w.opts.Workflow != nil {
		if err := w.opts.Workflow.ValidationCompleted(task.JobID, segID, task.ID, model, language, assessment.Passed); err != nil {
			return fmt.Errorf("推进校验流水线失败: %w", err)
		}
	}
	if err := rq.CompleteTask(task.ID); err != nil {
		return err
	}
	_ = rr.Event(&task.JobID, fmt.Sprintf("片段 %s ASR %s 校验 %s（%.3f）", segID, model, outcomeLabel(assessment.Passed), assessment.EffectiveSimilarity),
		eventLevel(assessment.Passed), "quality", map[string]any{
			"task":       task.ID,
			"model":      transcript.Model,
			"model_kind": model,
			"similarity": assessment.EffectiveSimilarity,
			"backend":    dispatcher.Kind(),
		})
	return nil
}

func (w *Worker) transcribe(audio []byte, language, model string) (TranscribeResult, Dispatcher, error) {
	dispatcher, err := w.pickDispatcher(model)
	if err != nil {
		return TranscribeResult{}, nil, err
	}
	result, err := dispatcher.Transcribe(audio, language, model)
	if err != nil && w.opts.Cfg.ASRBackend == string(ModeAuto) && dispatcher == w.opts.Online && w.opts.Local != nil {
		w.opts.Log.Warn("online ASR failed, falling back to local", zap.Error(err))
		dispatcher = w.opts.Local
		result, err = dispatcher.Transcribe(audio, language, model)
	}
	return result, dispatcher, err
}

// pickDispatcher selects which Dispatcher to use for a task based on
// the configured ASR backend. Auto mode falls back to local on
// retriable failures (caller does not retry inside this function —
// the queue's retry counter decides whether the worker gives up).
func (w *Worker) pickDispatcher(_ string) (Dispatcher, error) {
	switch w.opts.Cfg.ASRBackend {
	case "local":
		if w.opts.Local == nil {
			return nil, fmt.Errorf("asr.backend=local 但未配置 asr.local_url")
		}
		return w.opts.Local, nil
	case "online":
		if w.opts.Online == nil {
			return nil, fmt.Errorf("asr.backend=online 但未配置在线 ASR（api_url / api_request_template / api_response_path）")
		}
		return w.opts.Online, nil
	case "auto":
		if w.opts.Online != nil {
			return w.opts.Online, nil
		}
		if w.opts.Local != nil {
			return w.opts.Local, nil
		}
		return nil, fmt.Errorf("asr.backend=auto 但既未配置在线 ASR 也未配置本地 ASR")
	default:
		if w.opts.Local != nil {
			return w.opts.Local, nil
		}
		if w.opts.Online != nil {
			return w.opts.Online, nil
		}
		return nil, fmt.Errorf("未识别的 asr.backend=%q", w.opts.Cfg.ASRBackend)
	}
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
