// Package queue wraps the task queue and driver registry so HTTP and
// controller layers don't speak SQL directly. All access goes through the
// Database in internal/database; this package only provides typed
// helpers, validation, and the public Task/Driver shapes.
package queue

import (
	"encoding/json"
	"fmt"
	"time"

	"audiobook/backend/internal/database"
)

// Task is the public view of a row in the `tasks` table. It is a value
// type to discourage drivers from mutating state outside the queue.
type Task = database.Task

// Driver is the public view of a row in the `drivers` table.
type Driver = database.Driver

// DriverStaleAfter is the heartbeat window after which a driver is
// considered offline by health checks.
const DriverStaleAfter = 15 * time.Second

// Manager is the single entry point for the task queue. Construct it
// once at process start and inject it into HTTP handlers / controller
// code.
type Manager struct {
	db *database.DB
}

// New wires a manager around an already-initialised database handle.
func New(db *database.DB) *Manager { return &Manager{db: db} }

// DB exposes the underlying database for callers that still need raw
// access (e.g., repository helpers and tests). Prefer Manager methods.
func (m *Manager) DB() *database.DB { return m.db }

// EnqueueSegment creates a `generate` task for a segment. The payload
// carries everything the TTS driver needs to render the segment
// (options, voice reference, paths).
func (m *Manager) EnqueueSegment(segmentID, jobID string, payload SegmentPayload) error {
	return m.db.EnqueueTask(newTaskID(), jobID, database.TaskKindGenerate, segmentID, defaultPriority, payload.ToMap())
}

// EnqueueValidation creates a validation task. kind must be
// "validate_small" or "validate_medium"; the segment is the subject.
func (m *Manager) EnqueueValidation(segmentID, jobID, kind string) error {
	if kind != database.TaskKindValidateSmall && kind != database.TaskKindValidateMed {
		return fmt.Errorf("unsupported validation kind %q", kind)
	}
	return m.db.EnqueueTask(newTaskID(), jobID, kind, segmentID, defaultPriority, map[string]any{"segment_id": segmentID})
}

// EnqueueAssemble creates an `assemble` task for a job. subject_id
// is the job id; the driver pulls the segment list itself.
func (m *Manager) EnqueueAssemble(jobID string, dependsOn string) error {
	payload := map[string]any{"job_id": jobID}
	return m.db.EnqueueAssemble(newTaskID(), jobID, dependsOn, payload)
}

// ClaimTask is invoked by drivers on every poll. Returns sql.ErrNoRows
// when the queue is empty; callers should treat that as a normal idle
// signal, not an error.
func (m *Manager) ClaimTask(kind, driverID string) (Task, error) {
	return m.db.ClaimTask(kind, driverID)
}

// CompleteTask is invoked by a driver after a successful run. The task
// must currently be in the `claimed` state.
func (m *Manager) CompleteTask(id string) error { return m.db.CompleteTask(id) }

// FailTask is invoked by a driver after an unrecoverable failure.
// retry=true re-queues the task; false marks it terminally failed.
func (m *Manager) FailTask(id, reason string, retry bool) error {
	return m.db.FailTask(id, reason, retry)
}

// CancelJobTasks cancels every still-unfinished task of a job. Used
// when the user cancels the job, or when the job is reset.
func (m *Manager) CancelJobTasks(jobID string) error {
	return m.db.CancelJobTasks(jobID)
}

// ReclaimExpiredTasks re-queues every claimed task whose lease has
// elapsed. Should be called on a ticker; idempotent.
func (m *Manager) ReclaimExpiredTasks() (int, error) { return m.db.ReclaimExpiredTasks() }

// TouchDriver records/refreshes a driver heartbeat.
func (m *Manager) TouchDriver(id string, kinds []string, version, device string, metadata map[string]any) error {
	return m.db.TouchDriver(id, kinds, version, device, metadata)
}

// ListActiveDrivers returns drivers seen within DriverStaleAfter.
func (m *Manager) ListActiveDrivers() ([]Driver, error) {
	return m.db.ListActiveDrivers(DriverStaleAfter)
}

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
