// Package controller holds the orchestration layer between HTTP
// handlers and the database/queue. It owns multi-step workflows
// (job creation, segment accept/reopen, job pause/resume/cancel) and
// emits task-queue events whenever downstream drivers need to react.
package controller

import (
	"errors"
	"fmt"
	"time"

	"audiobook/backend/internal/config"
	"audiobook/backend/internal/database"
	"audiobook/backend/internal/lifecycle"
	"audiobook/backend/internal/model"
	"audiobook/backend/internal/queue"

	"gorm.io/gorm"
)

// Jobs is the public entry point for job/segment workflows.
// Construct it once at process start and inject it into HTTP
// handlers.
type Jobs struct {
	Cfg   config.Config
	DB    *database.DB
	Queue *queue.Manager
}

// NewJobs wires the controller with its dependencies.
func NewJobs(cfg config.Config, db *database.DB, q *queue.Manager) *Jobs {
	return &Jobs{Cfg: cfg, DB: db, Queue: q}
}

// CreateSegmentTasks walks the segments of a freshly created job
// and enqueues a `generate` task for each one. Called by the HTTP
// layer after service.CreateJob has finished writing the job,
// chapters, and segments.
func (j *Jobs) CreateSegmentTasks(jobID string, options model.GenerationOptions) error {
	var segs []struct {
		ID             string
		GlobalPosition int
		ModelText      string
		InputHash      string
	}
	if err := j.DB.Table("segments").
		Select("id, global_position, model_text, input_hash").
		Where("job_id = ? AND status = ?", jobID, "pending").
		Order("global_position").
		Scan(&segs).Error; err != nil {
		return err
	}
	optionsJSON, _ := encodeOptions(options)
	for _, s := range segs {
		if err := j.Queue.EnqueueSegment(s.ID, jobID, queue.SegmentPayload{
			SegmentID: s.ID, JobID: jobID, GlobalPosition: s.GlobalPosition,
			ModelText: s.ModelText, InputHash: s.InputHash,
			OptionsJSON: string(optionsJSON),
		}); err != nil {
			return err
		}
	}
	return nil
}

// RequestAction implements pause/resume/cancel/retry as a
// state-machine transition. The transition table is in package lifecycle.
func (j *Jobs) RequestAction(jobID, action string) (string, error) {
	transitions := map[string]map[lifecycle.JobStatus]lifecycle.JobStatus{
		"pause":  {lifecycle.JobQueued: lifecycle.JobPausing, lifecycle.JobRunning: lifecycle.JobPausing},
		"resume": {lifecycle.JobPaused: lifecycle.JobQueued},
		"cancel": {lifecycle.JobQueued: lifecycle.JobCancelling, lifecycle.JobPaused: lifecycle.JobCancelling, lifecycle.JobRunning: lifecycle.JobCancelling, lifecycle.JobPausing: lifecycle.JobCancelling, lifecycle.JobAssembling: lifecycle.JobCancelling},
		"retry":  {lifecycle.JobFailed: lifecycle.JobQueued, lifecycle.JobCancelled: lifecycle.JobQueued},
	}
	var state lifecycle.JobStatus
	var target lifecycle.JobStatus
	err := j.DB.Transaction(func(tx *gorm.DB) error {
		var st string
		if e := tx.Model(&database.Job{}).Select("status").Where("id = ?", jobID).Scan(&st).Error; e != nil {
			if errors.Is(e, gorm.ErrRecordNotFound) {
				return database.ErrNotFound
			}
			return e
		}
		state = lifecycle.JobStatus(st)
		t, ok := transitions[action][state]
		if !ok {
			return fmt.Errorf("%w: 任务状态 %s 不能执行 %s", database.ErrConflict, state, action)
		}
		target = t
		if e := lifecycle.ApplyJobTransition(state, target); e != nil {
			return e
		}
		retry := 0
		if action == "retry" {
			retry = 1
		}
		ts := time.Now().UTC().Format(time.RFC3339Nano)
		if e := tx.Model(&database.Job{}).Where("id = ?", jobID).Updates(map[string]any{
			"status":      string(target),
			"error":       nil,
			"updated_at":  ts,
			"retry_count": gorm.Expr("retry_count + ?", retry),
		}).Error; e != nil {
			return e
		}
		if action == "retry" {
			if e := tx.Model(&database.Segment{}).
				Where("job_id = ? AND status IN ?", jobID, []string{"failed", "needs_review"}).
				Updates(map[string]any{"status": "pending", "error": nil, "updated_at": ts}).Error; e != nil {
				return e
			}
		}
		ev := database.Event{JobID: strPtr(jobID), Level: "info", Category: "job", Message: "已请求操作：" + action, CreatedAt: ts}
		return tx.Create(&ev).Error
	})
	if err != nil {
		return "", err
	}
	switch action {
	case "cancel":
		_ = j.Queue.CancelJobTasks(jobID)
	case "retry":
		if e := j.CreateSegmentTasks(jobID, model.DefaultOptions()); e != nil {
			return string(target), e
		}
	}
	return string(target), nil
}

// RegenerateSegment rewinds a single segment to `pending` and
// enqueues a fresh `generate` task. The same logic used to live in
// database.RegenerateSegment; it now uses FSM and the queue.
func (j *Jobs) RegenerateSegment(segmentID, modelText, inputHash string) (string, error) {
	var jobID string
	err := j.DB.Transaction(func(tx *gorm.DB) error {
		var s database.Segment
		if e := tx.Select("job_id, status").First(&s, "id = ?", segmentID).Error; e != nil {
			if errors.Is(e, gorm.ErrRecordNotFound) {
				return database.ErrNotFound
			}
			return e
		}
		if e := lifecycle.ApplySegmentTransition(lifecycle.SegmentStatus(s.Status), lifecycle.SegmentPending); e != nil {
			return e
		}
		jobID = s.JobID
		ts := time.Now().UTC().Format(time.RFC3339Nano)
		if e := tx.Model(&database.Segment{}).Where("id = ?", segmentID).Updates(map[string]any{
			"model_text": modelText, "input_hash": inputHash, "status": "pending",
			"attempts": 0, "error": nil, "audio_path": nil, "duration_seconds": 0,
			"generation_seconds": 0, "validation_json": nil, "asr_text": nil,
			"similarity": nil, "updated_at": ts,
		}).Error; e != nil {
			return e
		}
		if e := tx.Model(&database.Job{}).Where("id = ?", jobID).Updates(map[string]any{
			"status":      "queued",
			"error":       nil,
			"finished_at": nil,
			"updated_at":  ts,
		}).Error; e != nil {
			return e
		}
		return tx.Where("job_id = ?", jobID).Delete(&database.Output{}).Error
	})
	if err != nil {
		return "", err
	}
	if err := j.Queue.EnqueueSegment(segmentID, jobID, queue.SegmentPayload{
		SegmentID: segmentID, JobID: jobID, ModelText: modelText, InputHash: inputHash,
	}); err != nil {
		return jobID, err
	}
	return jobID, nil
}

// AcceptSegment marks a segment accepted. The caller is responsible
// for enqueueing the assemble task afterwards.
func (j *Jobs) AcceptSegment(segmentID string) (string, error) {
	var jobID string
	err := j.DB.Transaction(func(tx *gorm.DB) error {
		var s database.Segment
		if e := tx.Select("job_id, status, audio_path").First(&s, "id = ?", segmentID).Error; e != nil {
			if errors.Is(e, gorm.ErrRecordNotFound) {
				return database.ErrNotFound
			}
			return e
		}
		if s.AudioPath == nil || *s.AudioPath == "" {
			return fmt.Errorf("%w: 当前片段没有可接受的音频", database.ErrConflict)
		}
		if e := lifecycle.ApplySegmentTransition(lifecycle.SegmentStatus(s.Status), lifecycle.SegmentAccepted); e != nil {
			return e
		}
		jobID = s.JobID
		ts := time.Now().UTC().Format(time.RFC3339Nano)
		if e := tx.Model(&database.Segment{}).Where("id = ?", segmentID).Updates(map[string]any{
			"status":     "accepted",
			"error":      nil,
			"updated_at": ts,
		}).Error; e != nil {
			return e
		}
		return tx.Model(&database.Job{}).Where("id = ?", jobID).Updates(map[string]any{
			"status":      "queued",
			"error":       nil,
			"finished_at": nil,
			"updated_at":  ts,
		}).Error
	})
	return jobID, err
}

// ReopenSegment reverses an accepted segment back to needs_review.
func (j *Jobs) ReopenSegment(segmentID string) (string, error) {
	var jobID string
	err := j.DB.Transaction(func(tx *gorm.DB) error {
		var s database.Segment
		if e := tx.Select("job_id, status").First(&s, "id = ?", segmentID).Error; e != nil {
			if errors.Is(e, gorm.ErrRecordNotFound) {
				return database.ErrNotFound
			}
			return e
		}
		if s.Status != string(lifecycle.SegmentAccepted) {
			return fmt.Errorf("%w: 只有已人工接受的片段可以撤销", database.ErrConflict)
		}
		if e := lifecycle.ApplySegmentTransition(lifecycle.SegmentAccepted, lifecycle.SegmentNeedsReview); e != nil {
			return e
		}
		jobID = s.JobID
		ts := time.Now().UTC().Format(time.RFC3339Nano)
		errMsg := "已撤销人工接受；可试听、修改或重新生成"
		if e := tx.Model(&database.Segment{}).Where("id = ?", segmentID).Updates(map[string]any{
			"status": "needs_review", "error": errMsg, "updated_at": ts,
		}).Error; e != nil {
			return e
		}
		jobErr := "有片段撤销了人工接受，需要重新处理"
		if e := tx.Model(&database.Job{}).Where("id = ?", jobID).Updates(map[string]any{
			"status": "failed", "error": jobErr, "updated_at": ts, "finished_at": ts,
		}).Error; e != nil {
			return e
		}
		return tx.Where("job_id = ?", jobID).Delete(&database.Output{}).Error
	})
	return jobID, err
}

// RecoverInterrupted re-queues every claim that was orphaned by a
// crash. Called once on controller startup before drivers start
// polling.
func (j *Jobs) RecoverInterrupted() (int, error) {
	return j.Queue.ReclaimExpiredTasks()
}

// SetJobStatus is the assembler-side job state transition. The
// controller's FSM guards the move and rejects illegal transitions
// with a 409.
func (j *Jobs) SetJobStatus(jobID, status string, errorPtr *string) error {
	target := lifecycle.JobStatus(status)
	return j.DB.Transaction(func(tx *gorm.DB) error {
		var state string
		if e := tx.Model(&database.Job{}).Select("status").Where("id = ?", jobID).Scan(&state).Error; e != nil {
			if errors.Is(e, gorm.ErrRecordNotFound) {
				return database.ErrNotFound
			}
			return e
		}
		if e := lifecycle.ApplyJobTransition(lifecycle.JobStatus(state), target); e != nil {
			return e
		}
		ts := time.Now().UTC().Format(time.RFC3339Nano)
		updates := map[string]any{
			"status":     string(target),
			"error":      errorPtr,
			"updated_at": ts,
		}
		if target == lifecycle.JobCompleted || target == lifecycle.JobFailed || target == lifecycle.JobCancelled {
			updates["finished_at"] = ts
		}
		if e := tx.Model(&database.Job{}).Where("id = ?", jobID).Updates(updates).Error; e != nil {
			return e
		}
		ev := database.Event{JobID: strPtr(jobID), Level: "info", Category: "job", Message: "状态变更为 " + string(target), CreatedAt: ts}
		return tx.Create(&ev).Error
	})
}

// encodeOptions renders the model options as a JSON byte slice.
// Kept as a small helper so callers can use the same encoding
// everywhere.
func encodeOptions(o model.GenerationOptions) ([]byte, error) {
	return encodeJSON(o)
}

func strPtr(s string) *string { return &s }
