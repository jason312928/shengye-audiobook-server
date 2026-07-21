// Package queue wraps the task queue and driver registry so HTTP and
// controller layers don't speak SQL directly. All access goes through the
// Database in internal/database; this package only provides typed
// helpers, validation, and the public Task shape.
package queue

import (
	"encoding/json"
	"fmt"

	"audiobook/backend/internal/database"

	"gorm.io/gorm"
)

// Task is the public view of a row in the `tasks` table. It is a value
// type to discourage workers from mutating state outside the queue.
type Task = database.Task

// Manager is the single entry point for the task queue. Construct it
// once at process start and inject it into HTTP handlers / controller
// code.
type Manager struct {
	db         *database.DB
	maxRetries int
}

// New wires a manager around an already-initialised database handle.
func New(db *database.DB, configuredRetries ...int) *Manager {
	maxRetries := 2
	if len(configuredRetries) > 0 && configuredRetries[0] >= 0 {
		maxRetries = configuredRetries[0]
	}
	return &Manager{db: db, maxRetries: maxRetries}
}

// DB exposes the underlying database for callers that still need raw
// access (e.g., repository helpers and tests). Prefer Manager methods.
func (m *Manager) DB() *database.DB { return m.db }

// EnqueueSegment creates a `generate` task for a segment. The payload
// carries everything the TTS driver needs to render the segment
// (options, voice reference, paths).
func (m *Manager) EnqueueSegment(segmentID, jobID string, payload SegmentPayload) error {
	payload.SegmentID = segmentID
	payload.JobID = jobID
	return m.EnqueueSegments(jobID, []SegmentPayload{payload})
}

// EnqueueSegments inserts a job's synthesis fan-out atomically. A queue write
// failure can no longer leave a job with only a prefix of its segments.
func (m *Manager) EnqueueSegments(jobID string, payloads []SegmentPayload) error {
	return m.db.Transaction(func(tx *gorm.DB) error {
		ts := database.Now()
		for _, payload := range payloads {
			payload.JobID = jobID
			raw, err := json.Marshal(payload)
			if err != nil {
				return err
			}
			task := database.Task{
				ID: newTaskID(), JobID: jobID, Kind: database.TaskKindGenerate,
				SubjectID: payload.SegmentID, PayloadJSON: string(raw),
				Priority: defaultPriority, Status: database.TaskStatusReady,
				CreatedAt: ts, UpdatedAt: ts,
			}
			if err := tx.Create(&task).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// EnqueueValidation creates a validation task. kind must be
// "validate_small" or "validate_medium"; the segment is the subject.
func (m *Manager) EnqueueValidation(segmentID, jobID, kind, dependsOn, language string) error {
	if kind != database.TaskKindValidateSmall && kind != database.TaskKindValidateMed {
		return fmt.Errorf("unsupported validation kind %q", kind)
	}
	return m.db.EnqueueTask(newTaskID(), jobID, kind, segmentID, defaultPriority,
		map[string]any{"segment_id": segmentID, "language": language}, dependsOn)
}

// EnqueueAssemble creates an `assemble` task for a job. subject_id
// is the job id; the driver pulls the segment list itself.
func (m *Manager) EnqueueAssemble(jobID string, dependsOn string) error {
	payload := map[string]any{"job_id": jobID}
	return m.db.EnqueueAssemble(newTaskID(), jobID, dependsOn, payload)
}

// ClaimTask is invoked by workers on every poll. Returns sql.ErrNoRows
// when the queue is empty; callers should treat that as a normal idle
// signal, not an error.
func (m *Manager) ClaimTask(kind, driverID string) (Task, error) {
	return m.db.ClaimTask(kind, driverID)
}

// CompleteTask is invoked by a worker after a successful run. The task
// must currently be in the `claimed` state.
func (m *Manager) CompleteTask(id string) error { return m.db.CompleteTask(id) }

func (m *Manager) RenewTaskLease(id, workerID string) error {
	return m.db.RenewTaskLease(id, workerID)
}

// FailTask is invoked by a worker after an unsuccessful attempt.
// retry=true re-queues the task; false marks it terminally failed.
func (m *Manager) FailTask(id, reason string, retry bool) (bool, error) {
	if retry {
		task, err := m.db.GetTask(id)
		if err != nil {
			return false, err
		}
		// Attempts is incremented when a task is claimed. maxRetries is
		// the number of retries after the first attempt.
		retry = task.Attempts <= m.maxRetries
	}
	return retry, m.db.FailTask(id, reason, retry)
}

// CancelJobTasks cancels every still-unfinished task of a job. Used
// when the user cancels the job, or when the job is reset.
func (m *Manager) CancelJobTasks(jobID string) error {
	return m.db.CancelJobTasks(jobID)
}

// ReclaimExpiredTasks re-queues every claimed task whose lease has
// elapsed. Should be called on a ticker; idempotent.
func (m *Manager) ReclaimExpiredTasks() (int, error) { return m.db.ReclaimExpiredTasks() }

// SegmentPayload is the standard payload for a `generate` task.
type SegmentPayload struct {
	SegmentID       string `json:"segment_id"`
	JobID           string `json:"job_id"`
	WorkDir         string `json:"work_dir"`
	GlobalPosition  int    `json:"global_position"`
	ModelText       string `json:"model_text"`
	InputHash       string `json:"input_hash"`
	OptionsJSON     string `json:"options_json"`
	VoiceAnchorText string `json:"voice_anchor_text,omitempty"`
}

// ToMap renders the payload as the generic map expected by the queue.
func (p SegmentPayload) ToMap() map[string]any {
	raw, _ := json.Marshal(p)
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	return out
}
