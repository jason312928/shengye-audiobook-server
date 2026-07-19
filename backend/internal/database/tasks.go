package database

import (
	"encoding/json"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Task kinds. Drivers subscribe to a subset of these.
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
// (uuid). Drivers should use queue.Manager.EnqueueSegment /
// EnqueueValidation / EnqueueAssemble instead of going here directly.
func (d *DB) EnqueueTask(id, jobID, kind, subjectID string, priority int, payload map[string]any) error {
	raw, _ := json.Marshal(payload)
	ts := now()
	t := Task{
		ID: id, JobID: jobID, Kind: kind, SubjectID: subjectID, PayloadJSON: string(raw),
		Priority: priority, Status: "ready", Attempts: 0,
		CreatedAt: ts, UpdatedAt: ts,
	}
	return d.DB.Create(&t).Error
}

// ClaimTask atomically picks the next ready task of the given kind
// and marks it claimed. Returns gorm.ErrRecordNotFound when the queue
// is empty; callers should treat that as a normal idle signal, not an
// error.
func (d *DB) ClaimTask(kind, driverID string) (Task, error) {
	var id string
	err := d.DB.Transaction(func(tx *gorm.DB) error {
		row := tx.Raw(`
			SELECT id FROM tasks
			   WHERE status = 'ready'
			     AND kind = ?
			     AND (depends_on IS NULL OR depends_on IN (SELECT id FROM tasks WHERE status = 'done'))
			   ORDER BY priority DESC, created_at ASC
			   LIMIT 1`,
			kind,
		).Row()
		if err := row.Scan(&id); err != nil {
			return err
		}
		ts := now()
		lease := time.Now().UTC().Add(TaskLeaseSeconds * time.Second).Format(time.RFC3339Nano)
		return tx.Exec(
			`UPDATE tasks
			    SET status='claimed', claimed_by=?, claimed_at=?, lease_until=?,
			        attempts=attempts+1, updated_at=?
			  WHERE id=? AND status='ready'`,
			driverID, ts, lease, ts, id,
		).Error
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
		Where("job_id = ? AND status IN ?", jobID, []string{"ready", "claimed"}).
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

// TouchDriver records/refreshes a driver heartbeat. Called on
// register and on every periodic ping. The kinds field is a JSON
// array.
func (d *DB) TouchDriver(id string, kinds []string, version, device string, metadata map[string]any) error {
	kindsRaw, _ := json.Marshal(kinds)
	metaRaw, _ := json.Marshal(metadata)
	ts := now()
	drv := Driver{
		ID: id, Kinds: string(kindsRaw), Version: &version, Device: &device,
		LastSeenAt: ts, MetadataJSON: ptr(string(metaRaw)),
	}
	return d.DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{"kinds", "version", "device", "last_seen_at", "metadata_json"}),
	}).Create(&drv).Error
}

// ListActiveDrivers returns drivers whose last_seen_at is within the
// staleness window. Replaces the worker-heartbeat.json probe.
func (d *DB) ListActiveDrivers(staleAfter time.Duration) ([]Driver, error) {
	cutoff := time.Now().UTC().Add(-staleAfter).Format(time.RFC3339Nano)
	var rows []Driver
	if err := d.DB.Where("last_seen_at >= ?", cutoff).Order("last_seen_at DESC").Find(&rows).Error; err != nil {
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
