package database

import (
	"encoding/json"
	"fmt"

	"gorm.io/gorm"
)

// defaultPriority matches the SQL default (100) for tasks. Higher
// numbers run sooner.
const defaultPriority = 100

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

// Queue wraps *DB with task-queue semantics: retry limits and typed
// payloads. Construct with NewQueue.
type Queue struct {
	*DB
	maxRetries int
}

// NewQueue wires a Queue around an already-initialised database handle.
// The optional maxRetries argument overrides the default retry budget.
func NewQueue(db *DB, configuredRetries ...int) *Queue {
	maxRetries := 2
	if len(configuredRetries) > 0 && configuredRetries[0] >= 0 {
		maxRetries = configuredRetries[0]
	}
	return &Queue{DB: db, maxRetries: maxRetries}
}

// EnqueueSegment creates a `generate` task for a segment. The payload
// carries everything the TTS driver needs to render the segment
// (options, voice reference, paths).
func (q *Queue) EnqueueSegment(segmentID, jobID string, payload SegmentPayload) error {
	payload.SegmentID = segmentID
	payload.JobID = jobID
	return q.EnqueueSegments(jobID, []SegmentPayload{payload})
}

// EnqueueSegments inserts a job's synthesis fan-out atomically. A queue write
// failure can no longer leave a job with only a prefix of its segments.
func (q *Queue) EnqueueSegments(jobID string, payloads []SegmentPayload) error {
	return q.DB.Transaction(func(tx *gorm.DB) error {
		ts := Now()
		for _, payload := range payloads {
			payload.JobID = jobID
			raw, err := json.Marshal(payload)
			if err != nil {
				return err
			}
			task := Task{
				ID: NewID(), JobID: jobID, Kind: TaskKindGenerate,
				SubjectID: payload.SegmentID, PayloadJSON: string(raw),
				Priority: defaultPriority, Status: TaskStatusReady,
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
func (q *Queue) EnqueueValidation(segmentID, jobID, kind, dependsOn, language string) error {
	if kind != TaskKindValidateSmall && kind != TaskKindValidateMed {
		return fmt.Errorf("unsupported validation kind %q", kind)
	}
	return q.EnqueueTask(NewID(), jobID, kind, segmentID, defaultPriority,
		map[string]any{"segment_id": segmentID, "language": language}, dependsOn)
}

// EnqueueAssemble creates an `assemble` task for a job. subject_id
// is the job id; the driver pulls the segment list itself.
func (q *Queue) EnqueueAssemble(jobID, dependsOn string) error {
	payload := map[string]any{"job_id": jobID}
	return q.DB.EnqueueAssemble(NewID(), jobID, dependsOn, payload)
}

// FailTask is invoked by a worker after an unsuccessful attempt.
// retry=true re-queues the task; false marks it terminally failed.
// The retry budget (maxRetries) is enforced automatically.
func (q *Queue) FailTask(id, reason string, retry bool) (bool, error) {
	if retry {
		task, err := q.GetTask(id)
		if err != nil {
			return false, err
		}
		// Attempts is incremented when a task is claimed. maxRetries is
		// the number of retries after the first attempt.
		retry = task.Attempts <= q.maxRetries
	}
	return retry, q.DB.FailTask(id, reason, retry)
}
