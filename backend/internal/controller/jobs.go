// Package controller holds the orchestration layer between HTTP
// handlers and the database/queue. It owns multi-step workflows
// (job creation, segment accept/reopen, job pause/resume/cancel) and
// emits task-queue events whenever downstream workers need to react.
package controller

import (
	"errors"
	"fmt"
	"time"

	"audiobook/backend/internal/config"
	"audiobook/backend/internal/database"
	"audiobook/backend/internal/domain"
	"audiobook/backend/internal/queue"

	"gorm.io/gorm"
)

// Controller is the process-wide application layer. It owns ingestion and
// job/segment workflows and is shared by HTTP handlers and pipeline workers.
type Controller struct {
	Config config.Config
	DB     *database.DB
	Queue  *queue.Manager
}

// New wires the application controller with its dependencies.
func New(cfg config.Config, db *database.DB, q *queue.Manager) *Controller {
	return &Controller{Config: cfg, DB: db, Queue: q}
}

// CreateSegmentTasks walks the segments of a freshly created job
// and enqueues a `generate` task for each one. Called by the HTTP
// layer after service.CreateJob has finished writing the job,
// chapters, and segments.
func (j *Controller) CreateSegmentTasks(jobID string, options domain.GenerationOptions) error {
	var job database.Job
	if err := j.DB.Select("id", "work_dir").First(&job, "id = ?", jobID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return database.ErrNotFound
		}
		return err
	}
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
	payloads := make([]queue.SegmentPayload, 0, len(segs))
	for _, s := range segs {
		payloads = append(payloads, queue.SegmentPayload{
			SegmentID: s.ID, JobID: jobID, GlobalPosition: s.GlobalPosition,
			ModelText: s.ModelText, InputHash: s.InputHash,
			OptionsJSON: string(optionsJSON), WorkDir: job.WorkDir,
		})
	}
	return j.Queue.EnqueueSegments(jobID, payloads)
}

// RequestAction implements pause/resume/cancel/retry as a
// state-machine transition. The transition table is in package domain.
func (j *Controller) RequestAction(jobID, action string) (string, error) {
	var state domain.JobStatus
	var target domain.JobStatus
	err := j.DB.Transaction(func(tx *gorm.DB) error {
		var row database.Job
		if e := tx.Select("id", "status").First(&row, "id = ?", jobID).Error; e != nil {
			if errors.Is(e, gorm.ErrRecordNotFound) {
				return database.ErrNotFound
			}
			return e
		}
		state = domain.JobStatus(row.Status)
		var e error
		target, e = domain.JobActionTarget(action, state)
		if e != nil {
			return fmt.Errorf("%w: 任务状态 %s 不能执行 %s", database.ErrConflict, state, action)
		}
		retry := 0
		if action == "retry" {
			retry = 1
		}
		ts := time.Now().UTC().Format(time.RFC3339Nano)
		jobUpdates := map[string]any{
			"status":      string(target),
			"error":       nil,
			"updated_at":  ts,
			"retry_count": gorm.Expr("retry_count + ?", retry),
		}
		if action == "retry" {
			jobUpdates["finished_at"] = nil
		}
		if e := tx.Model(&database.Job{}).Where("id = ?", jobID).Updates(jobUpdates).Error; e != nil {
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
		if e := j.Queue.CancelJobTasks(jobID); e != nil {
			return string(target), e
		}
		if e := j.SettleControl(jobID); e != nil {
			return string(target), e
		}
	case "pause":
		if e := j.SettleControl(jobID); e != nil {
			return string(target), e
		}
	case "retry":
		detail, e := j.DB.GetJob(jobID)
		if e != nil {
			return string(target), e
		}
		if e := j.CreateSegmentTasks(jobID, detail.Options); e != nil {
			return string(target), e
		}
		// A failed assembler leaves all segments completed, so there are no
		// synthesis tasks to recreate. Re-enter the assembly stage directly.
		if e := j.maybeEnqueueAssembly(jobID, ""); e != nil {
			return string(target), e
		}
	}
	if action == "pause" || action == "cancel" {
		var row database.Job
		if e := j.DB.Select("status").First(&row, "id = ?", jobID).Error; e != nil {
			return string(target), e
		}
		target = domain.JobStatus(row.Status)
	}
	return string(target), nil
}

// RegenerateSegment rewinds a single segment to `pending` and
// enqueues a fresh `generate` task. The same logic used to live in
// database.RegenerateSegment; it now uses FSM and the queue.
func (j *Controller) RegenerateSegment(segmentID, modelText, inputHash string) (string, error) {
	var jobID string
	var globalPosition int
	err := j.DB.Transaction(func(tx *gorm.DB) error {
		var s database.Segment
		if e := tx.Select("job_id", "status", "global_position").First(&s, "id = ?", segmentID).Error; e != nil {
			if errors.Is(e, gorm.ErrRecordNotFound) {
				return database.ErrNotFound
			}
			return e
		}
		if e := domain.ApplySegmentTransition(domain.SegmentStatus(s.Status), domain.SegmentPending); e != nil {
			return e
		}
		jobID = s.JobID
		globalPosition = s.GlobalPosition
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
	if err := j.DB.RefreshJobAggregates(jobID); err != nil {
		return jobID, err
	}
	detail, err := j.DB.GetJob(jobID)
	if err != nil {
		return jobID, err
	}
	optionsJSON, err := encodeOptions(detail.Options)
	if err != nil {
		return jobID, err
	}
	if err := j.Queue.EnqueueSegment(segmentID, jobID, queue.SegmentPayload{
		SegmentID: segmentID, JobID: jobID, GlobalPosition: globalPosition,
		ModelText: modelText, InputHash: inputHash, WorkDir: detail.WorkDir,
		OptionsJSON: string(optionsJSON),
	}); err != nil {
		return jobID, err
	}
	return jobID, nil
}

// AcceptSegment marks a segment accepted. The caller is responsible
// for enqueueing the assemble task afterwards.
func (j *Controller) AcceptSegment(segmentID string) (string, error) {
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
		if e := domain.ApplySegmentTransition(domain.SegmentStatus(s.Status), domain.SegmentAccepted); e != nil {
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
	if err == nil {
		err = j.DB.RefreshJobAggregates(jobID)
	}
	return jobID, err
}

// ReopenSegment reverses an accepted segment back to needs_review.
func (j *Controller) ReopenSegment(segmentID string) (string, error) {
	var jobID string
	err := j.DB.Transaction(func(tx *gorm.DB) error {
		var s database.Segment
		if e := tx.Select("job_id, status").First(&s, "id = ?", segmentID).Error; e != nil {
			if errors.Is(e, gorm.ErrRecordNotFound) {
				return database.ErrNotFound
			}
			return e
		}
		if s.Status != string(domain.SegmentAccepted) {
			return fmt.Errorf("%w: 只有已人工接受的片段可以撤销", database.ErrConflict)
		}
		if e := domain.ApplySegmentTransition(domain.SegmentAccepted, domain.SegmentNeedsReview); e != nil {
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
	if err == nil {
		err = j.DB.RefreshJobAggregates(jobID)
	}
	return jobID, err
}

// RecoverInterrupted re-queues every claim that was orphaned by a
// crash. Called once on controller startup before workers start
// polling.
func (j *Controller) RecoverInterrupted() (int, error) {
	reclaimed, err := j.Queue.ReclaimExpiredTasks()
	if err != nil {
		return 0, err
	}
	if err := j.recoverStalledQueuedJobs(); err != nil {
		return reclaimed, err
	}
	return reclaimed, nil
}

// recoverStalledQueuedJobs repairs jobs produced by an interrupted enqueue or
// by older retry logic that moved a failed assembly back to queued without
// creating a replacement task.
func (j *Controller) recoverStalledQueuedJobs() error {
	var jobs []database.Job
	if err := j.DB.Select("id").Where("status = ?", string(domain.JobQueued)).Find(&jobs).Error; err != nil {
		return err
	}
	for _, job := range jobs {
		var active int64
		if err := j.DB.Model(&database.Task{}).
			Where("job_id = ? AND status IN ?", job.ID, []string{database.TaskStatusReady, database.TaskStatusClaimed}).
			Count(&active).Error; err != nil {
			return err
		}
		if active > 0 {
			continue
		}
		detail, err := j.DB.GetJob(job.ID)
		if err != nil {
			return err
		}
		if err := j.CreateSegmentTasks(job.ID, detail.Options); err != nil {
			return err
		}
		if err := j.maybeEnqueueAssembly(job.ID, ""); err != nil {
			return err
		}
	}
	return nil
}

// SettlePendingControls reconciles transitional control states after startup
// recovery or lease reclamation. This prevents a crashed worker from leaving a
// job permanently stuck in pausing/cancelling.
func (j *Controller) SettlePendingControls() error {
	var rows []database.Job
	if err := j.DB.Select("id").Where("status IN ?", []string{
		string(domain.JobPausing), string(domain.JobCancelling),
	}).Find(&rows).Error; err != nil {
		return err
	}
	for _, row := range rows {
		if err := j.SettleControl(row.ID); err != nil {
			return err
		}
	}
	return nil
}

// MarkRunning records the first active pipeline step. It is idempotent and
// deliberately leaves pause/cancel states untouched when a task was already
// in flight as the user issued the command.
func (j *Controller) MarkRunning(jobID string) error {
	return j.DB.Transaction(func(tx *gorm.DB) error {
		var row database.Job
		if err := tx.Select("id", "status").First(&row, "id = ?", jobID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return database.ErrNotFound
			}
			return err
		}
		if domain.JobStatus(row.Status) != domain.JobQueued {
			return nil
		}
		if err := domain.ApplyJobTransition(domain.JobQueued, domain.JobRunning); err != nil {
			return err
		}
		ts := time.Now().UTC().Format(time.RFC3339Nano)
		return tx.Model(&database.Job{}).Where("id = ? AND status = ?", jobID, string(domain.JobQueued)).
			Updates(map[string]any{"status": string(domain.JobRunning), "started_at": ts, "updated_at": ts}).Error
	})
}

// SettleControl finalises pausing/cancelling after the last in-flight task has
// returned. Ready tasks are retained for resume and cancelled for cancel by
// RequestAction; no worker may claim new work in either transitional state.
func (j *Controller) SettleControl(jobID string) error {
	var claimed int64
	if err := j.DB.Model(&database.Task{}).
		Where("job_id = ? AND status = ?", jobID, database.TaskStatusClaimed).
		Count(&claimed).Error; err != nil {
		return err
	}
	if claimed > 0 {
		return nil
	}
	var row database.Job
	if err := j.DB.Select("id", "status").First(&row, "id = ?", jobID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return database.ErrNotFound
		}
		return err
	}
	switch domain.JobStatus(row.Status) {
	case domain.JobPausing:
		return j.SetJobStatus(jobID, string(domain.JobPaused), nil)
	case domain.JobCancelling:
		if err := j.Queue.CancelJobTasks(jobID); err != nil {
			return err
		}
		return j.SetJobStatus(jobID, string(domain.JobCancelled), nil)
	default:
		return nil
	}
}

// TaskFailed records the durable terminal state after the retry budget is
// exhausted. Queue failure and domain failure are updated together by the
// worker so the UI cannot remain stuck on "processing".
func (j *Controller) TaskFailed(jobID, segmentID, reason string) error {
	if segmentID != "" {
		if err := j.DB.PatchSegment(segmentID, database.SegmentPatch{
			Status: string(domain.SegmentFailed), Error: &reason,
		}); err != nil {
			return err
		}
	}
	return j.SetJobStatus(jobID, string(domain.JobFailed), &reason)
}

// SynthesisCompleted advances one segment to ASR validation, or directly
// toward assembly when validation is disabled/fast. The downstream task
// depends on the current task so it cannot be claimed before CompleteTask.
func (j *Controller) SynthesisCompleted(jobID, segmentID, taskID, quality, language string) error {
	if j.Config.ASREnabled && quality != "fast" {
		if language == "" || language == "auto" {
			var job database.Job
			if err := j.DB.Select("language").First(&job, "id = ?", jobID).Error; err != nil {
				return err
			}
			language = job.Language
			if language == "" {
				language = "auto"
			}
		}
		return j.Queue.EnqueueValidation(segmentID, jobID, database.TaskKindValidateSmall, taskID, language)
	}
	return j.maybeEnqueueAssembly(jobID, taskID)
}

// ValidationCompleted implements the small -> medium escalation and enqueues
// final assembly only after every other pipeline task has drained.
func (j *Controller) ValidationCompleted(jobID, segmentID, taskID, modelName, language string, passed bool) error {
	if !passed && modelName == "small" {
		return j.Queue.EnqueueValidation(segmentID, jobID, database.TaskKindValidateMed, taskID, language)
	}
	if !passed {
		message := "ASR 复核未通过，需要人工处理"
		if err := j.DB.PatchSegment(segmentID, database.SegmentPatch{
			Status: string(domain.SegmentNeedsReview), Error: &message,
		}); err != nil {
			return err
		}
		return j.SetJobStatus(jobID, string(domain.JobFailed), &message)
	}
	return j.maybeEnqueueAssembly(jobID, taskID)
}

func (j *Controller) maybeEnqueueAssembly(jobID, currentTaskID string) error {
	var incomplete int64
	if err := j.DB.Model(&database.Segment{}).
		Where("job_id = ? AND status NOT IN ?", jobID, []string{string(domain.SegmentCompleted), string(domain.SegmentAccepted)}).
		Count(&incomplete).Error; err != nil {
		return err
	}
	if incomplete > 0 {
		return nil
	}
	var active int64
	if err := j.DB.Model(&database.Task{}).
		Where("job_id = ? AND id <> ? AND kind IN ? AND status IN ?", jobID, currentTaskID,
			[]string{database.TaskKindGenerate, database.TaskKindValidateSmall, database.TaskKindValidateMed},
			[]string{database.TaskStatusReady, database.TaskStatusClaimed}).
		Count(&active).Error; err != nil {
		return err
	}
	if active > 0 {
		return nil
	}
	var assembling int64
	if err := j.DB.Model(&database.Task{}).
		Where("job_id = ? AND kind = ? AND status IN ?", jobID, database.TaskKindAssemble,
			[]string{database.TaskStatusReady, database.TaskStatusClaimed}).
		Count(&assembling).Error; err != nil {
		return err
	}
	if assembling > 0 {
		return nil
	}
	return j.Queue.EnqueueAssemble(jobID, currentTaskID)
}

// SetJobStatus is the assembler-side job state transition. The
// controller's FSM guards the move and rejects illegal transitions
// with a 409.
func (j *Controller) SetJobStatus(jobID, status string, errorPtr *string) error {
	target := domain.JobStatus(status)
	return j.DB.Transaction(func(tx *gorm.DB) error {
		var row database.Job
		if e := tx.Select("id", "status").First(&row, "id = ?", jobID).Error; e != nil {
			if errors.Is(e, gorm.ErrRecordNotFound) {
				return database.ErrNotFound
			}
			return e
		}
		if e := domain.ApplyJobTransition(domain.JobStatus(row.Status), target); e != nil {
			return e
		}
		ts := time.Now().UTC().Format(time.RFC3339Nano)
		updates := map[string]any{
			"status":     string(target),
			"error":      errorPtr,
			"updated_at": ts,
		}
		if target == domain.JobCompleted || target == domain.JobFailed || target == domain.JobCancelled {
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
func encodeOptions(o domain.GenerationOptions) ([]byte, error) {
	return encodeJSON(o)
}

func strPtr(s string) *string { return &s }
