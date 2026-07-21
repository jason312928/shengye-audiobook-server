package database

import (
	"encoding/json"
	"errors"
	"time"

	"gorm.io/gorm"
)

// Task kinds. In-process workers subscribe to a subset of these.
const (
	TaskKindGenerate      = "generate"
	TaskKindValidateSmall = "validate_small"
	TaskKindValidateMed   = "validate_medium"
	TaskKindAssemble      = "assemble"
)

// Task statuses.
const (
	TaskStatusReady     = "ready"
	TaskStatusClaimed   = "claimed"
	TaskStatusDone      = "done"
	TaskStatusFailed    = "failed"
	TaskStatusCancelled = "cancelled"
)

// TaskLeaseSeconds is the soft lease window before an orphaned claim
// is eligible for re-claim by another driver.
const TaskLeaseSeconds = 60

// EnqueueTask inserts a new ready task. Caller provides a fresh id
// (uuid). Workers should use queue.Manager.EnqueueSegment /
// EnqueueValidation / EnqueueAssemble instead of going here directly.
func (d *DB) EnqueueTask(id, jobID, kind, subjectID string, priority int, payload map[string]any, dependsOn ...string) error {
	raw, _ := json.Marshal(payload)
	ts := now()
	t := Task{
		ID: id, JobID: jobID, Kind: kind, SubjectID: subjectID, PayloadJSON: string(raw),
		Priority: priority, Status: "ready", Attempts: 0,
		CreatedAt: ts, UpdatedAt: ts,
	}
	if len(dependsOn) > 0 {
		t.DependsOn = nilIfEmpty(dependsOn[0])
	}
	return d.DB.Create(&t).Error
}

// ClaimTask atomically picks the next ready task of the given kind
// and marks it claimed. Returns gorm.ErrRecordNotFound when the queue
// is empty; callers should treat that as a normal idle signal, not an
// error.
func (d *DB) ClaimTask(kind, workerID string) (Task, error) {
	var id string
	err := d.DB.Transaction(func(tx *gorm.DB) error {
		row := tx.Raw(`
			SELECT t.id FROM tasks t
			   JOIN jobs j ON j.id = t.job_id
			   WHERE t.status = 'ready'
			     AND t.kind = ?
			     AND j.status IN ('queued', 'running')
			     AND (t.depends_on IS NULL OR t.depends_on IN (SELECT id FROM tasks WHERE status = 'done'))
			   ORDER BY t.priority DESC, t.created_at ASC
			   LIMIT 1`,
			kind,
		).Row()
		if err := row.Scan(&id); err != nil {
			return err
		}
		ts := now()
		lease := time.Now().UTC().Add(TaskLeaseSeconds * time.Second).Format(time.RFC3339Nano)
		result := tx.Exec(
			`UPDATE tasks
			    SET status='claimed', claimed_by=?, claimed_at=?, lease_until=?,
			        attempts=attempts+1, updated_at=?
			  WHERE id=? AND status='ready'`,
			workerID, ts, lease, ts, id,
		)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return gorm.ErrRecordNotFound
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) || err.Error() == "sql: no rows in result set" {
			return Task{}, gorm.ErrRecordNotFound
		}
		return Task{}, err
	}
	var t Task
	if err := d.DB.First(&t, "id = ?", id).Error; err != nil {
		return Task{}, err
	}
	return t, nil
}

// CompleteTask marks a task done and returns the task row.
func (d *DB) CompleteTask(id string) error {
	ts := now()
	res := d.DB.Model(&Task{}).
		Where("id = ? AND status = ?", id, "claimed").
		Updates(map[string]any{"status": "done", "updated_at": ts, "last_error": nil})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return errors.New("task not in claimed state")
	}
	return nil
}

// RenewTaskLease extends an in-flight claim. Long TTS and FFmpeg operations
// routinely exceed the base lease, so workers heartbeat until processing
// finishes to prevent duplicate execution.
func (d *DB) RenewTaskLease(id, driverID string) error {
	ts := now()
	lease := time.Now().UTC().Add(TaskLeaseSeconds * time.Second).Format(time.RFC3339Nano)
	result := d.DB.Model(&Task{}).
		Where("id = ? AND status = ? AND claimed_by = ?", id, TaskStatusClaimed, driverID).
		Updates(map[string]any{"lease_until": lease, "updated_at": ts})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return errors.New("task lease is no longer owned by worker")
	}
	return nil
}

// FailTask either reschedules (retry) or marks terminal failure.
func (d *DB) FailTask(id, reason string, retry bool) error {
	ts := now()
	if retry {
		return d.DB.Model(&Task{}).
			Where("id = ? AND status = ?", id, "claimed").
			Updates(map[string]any{
				"status":      "ready",
				"claimed_by":  nil,
				"claimed_at":  nil,
				"lease_until": nil,
				"last_error":  reason,
				"updated_at":  ts,
			}).Error
	}
	return d.DB.Model(&Task{}).
		Where("id = ? AND status = ?", id, "claimed").
		Updates(map[string]any{"status": "failed", "last_error": reason, "updated_at": ts}).Error
}

// CancelJobTasks cancels every still-unfinished task belonging to a
// job.
func (d *DB) CancelJobTasks(jobID string) error {
	ts := now()
	return d.DB.Model(&Task{}).
		Where("job_id = ? AND status = ?", jobID, TaskStatusReady).
		UpdateColumns(map[string]any{"status": "cancelled", "updated_at": ts}).Error
}

// ReclaimExpiredTasks re-queues any claimed task whose lease has
// expired. Called by the Controller on startup and on a periodic
// ticker.
func (d *DB) ReclaimExpiredTasks() (int, error) {
	ts := now()
	res := d.DB.Exec(
		`UPDATE tasks SET status='ready', claimed_by=NULL, claimed_at=NULL, lease_until=NULL,
		        last_error='lease expired', updated_at=?
		  WHERE status='claimed' AND lease_until IS NOT NULL AND lease_until < ?`,
		ts, ts,
	)
	if res.Error != nil {
		return 0, res.Error
	}
	return int(res.RowsAffected), nil
}

// GetTask fetches a single task by id.
func (d *DB) GetTask(id string) (Task, error) {
	var t Task
	if err := d.DB.First(&t, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return Task{}, ErrNotFound
		}
		return Task{}, err
	}
	return t, nil
}

// ListJobTasks returns all tasks for a job, ordered by creation time.
func (d *DB) ListJobTasks(jobID string) ([]Task, error) {
	var rows []Task
	if err := d.DB.Where("job_id = ?", jobID).Order("created_at").Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// EnqueueAssemble is a thin convenience wrapper exposed for the
// queue.Manager. It mirrors the dedicated INSERT path used by the
// original implementation.
func (d *DB) EnqueueAssemble(id, jobID, dependsOn string, payload map[string]any) error {
	raw, _ := json.Marshal(payload)
	ts := now()
	t := Task{
		ID: id, JobID: jobID, Kind: TaskKindAssemble, SubjectID: jobID, DependsOn: nilIfEmpty(dependsOn),
		PayloadJSON: string(raw), Priority: 100, Status: "ready",
		CreatedAt: ts, UpdatedAt: ts,
	}
	return d.DB.Create(&t).Error
}

func nilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
