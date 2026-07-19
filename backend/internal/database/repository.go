package database

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"

	"audiobook/backend/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ErrNotFound is returned by every read method when the row is
// missing. Callers should use errors.Is so GORM's ErrRecordNotFound is
// also recognised (see IsNotFound).
var ErrNotFound = errors.New("not found")

// ErrConflict signals an illegal state transition or a violated
// constraint. HTTP layer maps it to 409.
var ErrConflict = errors.New("conflict")

// NullString helpers — kept for backwards compatibility with callers
// that pass through *string fields.
func ptr(s string) *string { return &s }

// Event inserts a row in the `events` table. The data argument is
// JSON-encoded; pass nil to skip.
func (d *DB) Event(jobID *string, message, level, category string, data any) error {
	ev := Event{JobID: jobID, Message: message, Level: level, Category: category, CreatedAt: now()}
	if data != nil {
		raw, _ := json.Marshal(data)
		s := string(raw)
		ev.DataJSON = &s
	}
	return d.DB.Create(&ev).Error
}

// JobInput / ChapterInput / SegmentInput are the public payloads the
// service layer hands to CreateJob. Kept as a stable API.
type ChapterInput struct {
	ID                      string
	Position                int
	Title                   string
	Href                    *string
	Included                bool
	RawPath, NormalizedPath string
}
type SegmentInput struct {
	ID, ChapterID            string
	Position, GlobalPosition int
	SourceText, ModelText    string
	PauseAfterMS             int
	InputHash                string
}
type JobInput struct {
	ID, SourceFilename, SourceSHA256, SourceKind, Title, Author, Language, Description, OptionsJSON, WorkDir string
	CoverPath                                                                                                *string
	Chapters                                                                                                 []ChapterInput
	Segments                                                                                                 []SegmentInput
}

// CreateJob writes a job, its chapters, segments, and the initial
// "queued" event in a single GORM transaction.
func (d *DB) CreateJob(in JobInput) error {
	return d.DB.Transaction(func(tx *gorm.DB) error {
		ts := now()
		job := Job{
			ID: in.ID, Status: "queued", SourceFilename: in.SourceFilename, SourceSHA256: in.SourceSHA256,
			SourceKind: in.SourceKind, Title: in.Title, Author: in.Author, Language: in.Language,
			Description: in.Description, CoverPath: in.CoverPath, OptionsJSON: in.OptionsJSON,
			WorkDir: in.WorkDir, CreatedAt: ts, UpdatedAt: ts,
		}
		if err := tx.Create(&job).Error; err != nil {
			return err
		}
		if len(in.Chapters) > 0 {
			chs := make([]Chapter, 0, len(in.Chapters))
			for _, c := range in.Chapters {
				inc := 0
				if c.Included {
					inc = 1
				}
				chs = append(chs, Chapter{
					ID: c.ID, JobID: in.ID, Position: c.Position, Title: c.Title, Href: c.Href,
					Included: inc, RawPath: c.RawPath, NormalizedPath: c.NormalizedPath,
					Status: "pending",
				})
			}
			if err := tx.Create(&chs).Error; err != nil {
				return err
			}
		}
		if len(in.Segments) > 0 {
			segs := make([]Segment, 0, len(in.Segments))
			for _, s := range in.Segments {
				segs = append(segs, Segment{
					ID: s.ID, JobID: in.ID, ChapterID: s.ChapterID, Position: s.Position,
					GlobalPosition: s.GlobalPosition, SourceText: s.SourceText, ModelText: s.ModelText,
					PauseAfterMS: s.PauseAfterMS, InputHash: s.InputHash, Status: "pending", UpdatedAt: ts,
				})
			}
			if err := tx.Create(&segs).Error; err != nil {
				return err
			}
		}
		ev := Event{JobID: ptr(in.ID), Level: "info", Category: "job", Message: "任务已创建并进入队列", CreatedAt: ts}
		return tx.Create(&ev).Error
	})
}

// ListJobs returns the most recent 100 jobs with their progress.
func (d *DB) ListJobs() ([]model.JobSummary, error) {
	var jobs []Job
	if err := d.DB.Order("created_at DESC").Limit(100).Find(&jobs).Error; err != nil {
		return nil, err
	}
	out := make([]model.JobSummary, 0, len(jobs))
	for i := range jobs {
		sum, err := d.summarise(&jobs[i])
		if err != nil {
			return nil, err
		}
		out = append(out, sum)
	}
	return out, nil
}

// summarise pre-computes the per-job counters that the listing
// endpoint surfaces (progress, realtime factor, current chapter).
func (d *DB) summarise(j *Job) (model.JobSummary, error) {
	row := d.DB.Raw(`
		SELECT
			(SELECT count(*) FROM segments WHERE job_id = ?) AS total,
			(SELECT count(*) FROM segments WHERE job_id = ? AND status IN ('completed','accepted')) AS completed,
			(SELECT c.title FROM segments s JOIN chapters c ON c.id = s.chapter_id
			   WHERE s.job_id = ? AND s.status = 'processing' LIMIT 1) AS current
	`, j.ID, j.ID, j.ID).Row()
	var total, completed int
	var current *string
	if err := row.Scan(&total, &completed, &current); err != nil {
		return model.JobSummary{}, err
	}
	progress := 0.0
	if total > 0 {
		progress = float64(completed) / float64(total)
	}
	var factor *float64
	if j.GeneratedDurationSeconds > 0 {
		v := j.GenerationSeconds / j.GeneratedDurationSeconds
		factor = &v
	}
	return model.JobSummary{
		ID: j.ID, Status: j.Status, Title: j.Title, Author: j.Author, Language: j.Language,
		CreatedAt: j.CreatedAt, UpdatedAt: j.UpdatedAt, Progress: progress,
		CompletedSegments: completed, TotalSegments: total,
		CurrentChapter: current, GeneratedDurationSeconds: j.GeneratedDurationSeconds,
		RealtimeFactor: factor, Error: j.Error,
	}, nil
}

// GetJob returns the full detail (chapters, outputs, recent events) of
// a job plus the unfolded options.
func (d *DB) GetJob(id string) (model.JobDetail, error) {
	var j Job
	err := d.DB.First(&j, "id = ?", id).Error
	if IsNotFound(err) {
		return model.JobDetail{}, ErrNotFound
	}
	if err != nil {
		return model.JobDetail{}, err
	}
	sum, err := d.summarise(&j)
	if err != nil {
		return model.JobDetail{}, err
	}
	detail := model.JobDetail{
		JobSummary:     sum,
		SourceFilename: j.SourceFilename,
		Chapters:       []map[string]any{},
		Outputs:        []map[string]any{},
		RecentEvents:   []map[string]any{},
		RetryCount:     j.RetryCount,
		StartedAt:      j.StartedAt,
		FinishedAt:     j.FinishedAt,
		WorkDir:        j.WorkDir,
	}
	if err := json.Unmarshal([]byte(j.OptionsJSON), &detail.Options); err != nil {
		return detail, err
	}
	if remaining := sum.TotalSegments - sum.CompletedSegments; sum.CompletedSegments > 0 && j.GenerationSeconds > 0 && remaining > 0 {
		v := float64(remaining) * j.GenerationSeconds / float64(sum.CompletedSegments)
		detail.EstimatedRemainingSeconds = &v
	}
	// Chapters with computed status.
	var chs []Chapter
	if err := d.DB.Where("job_id = ?", id).Order("position").Find(&chs).Error; err != nil {
		return detail, err
	}
	for _, c := range chs {
		var total, completed, processing, review int64
		row := d.DB.Raw(`SELECT
			(SELECT count(*) FROM segments WHERE chapter_id = ?),
			(SELECT count(*) FROM segments WHERE chapter_id = ? AND status IN ('completed','accepted')),
			(SELECT count(*) FROM segments WHERE chapter_id = ? AND status = 'processing'),
			(SELECT count(*) FROM segments WHERE chapter_id = ? AND status IN ('failed','needs_review'))`,
			c.ID, c.ID, c.ID, c.ID).Row()
		if err := row.Scan(&total, &completed, &processing, &review); err != nil {
			return detail, err
		}
		status := "pending"
		switch {
		case total > 0 && completed == total:
			status = "completed"
		case processing > 0:
			status = "running"
		case review > 0:
			status = "needs_review"
		}
		detail.Chapters = append(detail.Chapters, map[string]any{
			"id": c.ID, "position": c.Position, "title": c.Title, "href": c.Href,
			"included": c.Included, "raw_path": c.RawPath, "normalized_path": c.NormalizedPath,
			"status": status, "output_path": c.OutputPath, "duration_seconds": c.DurationSeconds,
			"total_segments": total, "completed_segments": completed,
		})
	}
	// Outputs.
	var outs []Output
	if err := d.DB.Where("job_id = ?", id).Order("format").Find(&outs).Error; err != nil {
		return detail, err
	}
	for _, o := range outs {
		detail.Outputs = append(detail.Outputs, map[string]any{
			"id": o.ID, "format": o.Format, "path": o.Path, "size_bytes": o.SizeBytes,
			"duration_seconds": o.DurationSeconds, "codec": o.Codec, "bitrate": o.Bitrate,
			"sample_rate": o.SampleRate, "channels": o.Channels, "chapter_count": o.ChapterCount,
			"report_path": o.ReportPath, "created_at": o.CreatedAt,
		})
	}
	// Recent events (latest 100).
	var evs []Event
	if err := d.DB.Where("job_id = ?", id).Order("id DESC").Limit(100).Find(&evs).Error; err != nil {
		return detail, err
	}
	for _, e := range evs {
		detail.RecentEvents = append(detail.RecentEvents, map[string]any{
			"id": e.ID, "level": e.Level, "category": e.Category, "message": e.Message,
			"data_json": e.DataJSON, "created_at": e.CreatedAt,
		})
	}
	return detail, nil
}

// RequestAction implements the user-facing state machine (pause /
// resume / cancel / retry) on the jobs table.
func (d *DB) RequestAction(id, action string) (string, error) {
	transitions := map[string]map[string]string{
		"pause":  {"queued": "paused", "running": "pausing"},
		"resume": {"paused": "queued"},
		"cancel": {"queued": "cancelled", "paused": "cancelled", "running": "cancelling", "pausing": "cancelling"},
		"retry":  {"failed": "queued", "cancelled": "queued"},
	}
	var state string
	var target string
	err := d.DB.Transaction(func(tx *gorm.DB) error {
		var j Job
		if e := tx.First(&j, "id = ?", id).Error; IsNotFound(e) {
			return ErrNotFound
		} else if e != nil {
			return e
		}
		state = j.Status
		t, ok := transitions[action][state]
		if !ok {
			return fmt.Errorf("%w: 任务状态 %s 不能执行 %s", ErrConflict, state, action)
		}
		target = t
		retry := 0
		if action == "retry" {
			retry = 1
		}
		ts := now()
		if e := tx.Model(&Job{}).Where("id = ?", id).Updates(map[string]any{
			"status": target, "error": nil, "updated_at": ts, "retry_count": gorm.Expr("retry_count + ?", retry),
		}).Error; e != nil {
			return e
		}
		if action == "retry" {
			if e := tx.Model(&Segment{}).Where("job_id = ? AND status IN ?", id, []string{"failed", "needs_review"}).Updates(map[string]any{
				"status": "pending", "error": nil, "updated_at": ts,
			}).Error; e != nil {
				return e
			}
		}
		ev := Event{JobID: ptr(id), Level: "info", Category: "job", Message: "已请求操作：" + action, CreatedAt: ts}
		return tx.Create(&ev).Error
	})
	return target, err
}

// DeleteJob removes a job row and returns its work_dir so the HTTP
// layer can wipe the on-disk tree.
func (d *DB) DeleteJob(id string) (string, error) {
	var dir string
	err := d.DB.Transaction(func(tx *gorm.DB) error {
		var j Job
		if e := tx.First(&j, "id = ?", id).Error; IsNotFound(e) {
			return ErrNotFound
		} else if e != nil {
			return e
		}
		for _, active := range []string{"running", "assembling", "pausing", "cancelling"} {
			if j.Status == active {
				return fmt.Errorf("%w: 运行中的任务不能删除", ErrConflict)
			}
		}
		dir = j.WorkDir
		return tx.Delete(&j).Error
	})
	return dir, err
}

// Events is a thin convenience wrapper used by the /events endpoint.
func (d *DB) Events(id string) ([]map[string]any, error) {
	detail, e := d.GetJob(id)
	if e != nil {
		return nil, e
	}
	return detail.RecentEvents, nil
}

// GetSegment returns the raw segment fields as a map[string]any so
// the public API shape stays unchanged.
func (d *DB) GetSegment(id string) (map[string]any, error) {
	var s Segment
	if err := d.DB.First(&s, "id = ?", id).Error; IsNotFound(err) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	return map[string]any{
		"id": s.ID, "job_id": s.JobID, "chapter_id": s.ChapterID, "position": s.Position,
		"global_position": s.GlobalPosition, "source_text": s.SourceText, "model_text": s.ModelText,
		"pause_after_ms": s.PauseAfterMS, "input_hash": s.InputHash, "status": s.Status,
		"attempts": s.Attempts, "audio_path": s.AudioPath, "duration_seconds": s.DurationSeconds,
		"generation_seconds": s.GenerationSeconds, "validation_json": s.ValidationJSON,
		"asr_text": s.AsrText, "similarity": s.Similarity, "error": s.Error, "updated_at": s.UpdatedAt,
	}, nil
}

// ReviewSegments returns the failed/needs-review (or accepted) set of
// segments for a job, paginated.
func (d *DB) ReviewSegments(jobID string, page, pageSize int, viewName string) (map[string]any, error) {
	var exists int64
	if err := d.DB.Model(&Job{}).Where("id = ?", jobID).Count(&exists).Error; err != nil {
		return nil, err
	}
	if exists == 0 {
		return nil, ErrNotFound
	}
	statuses := []string{"failed", "needs_review"}
	if viewName == "accepted" {
		statuses = []string{"accepted"}
	}
	var total, review, accepted int64
	d.DB.Model(&Segment{}).Where("job_id = ? AND status IN ?", jobID, statuses).Count(&total)
	d.DB.Model(&Segment{}).Where("job_id = ? AND status IN ?", jobID, []string{"failed", "needs_review"}).Count(&review)
	d.DB.Model(&Segment{}).Where("job_id = ? AND status = ?", jobID, "accepted").Count(&accepted)

	type row struct {
		Segment
		ChapterTitle string `gorm:"column:chapter_title"`
	}
	var rows []row
	if err := d.DB.
		Table("segments s").
		Select("s.*, c.title AS chapter_title").
		Joins("JOIN chapters c ON c.id = s.chapter_id").
		Where("s.job_id = ? AND s.status IN ?", jobID, statuses).
		Order("s.global_position").
		Limit(pageSize).Offset((page - 1) * pageSize).
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	items := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		items = append(items, map[string]any{
			"id": r.ID, "global_position": r.GlobalPosition, "chapter_title": r.ChapterTitle,
			"source_text": r.SourceText, "model_text": r.ModelText, "status": r.Status,
			"error": r.Error, "audio_path": r.AudioPath, "asr_text": r.AsrText,
			"similarity": r.Similarity, "attempts": r.Attempts,
		})
	}
	pages := int(math.Ceil(float64(total) / float64(pageSize)))
	return map[string]any{
		"items": items, "page": page, "page_size": pageSize, "pages": pages,
		"total": total, "review_total": review, "accepted_total": accepted,
	}, nil
}

// RegenerateSegment rewinds a segment to `pending` and clears every
// derived field. Returns the owning job id.
func (d *DB) RegenerateSegment(id, text, hash string) (string, error) {
	var jobID string
	err := d.DB.Transaction(func(tx *gorm.DB) error {
		var s Segment
		if e := tx.First(&s, "id = ?", id).Error; IsNotFound(e) {
			return ErrNotFound
		} else if e != nil {
			return e
		}
		jobID = s.JobID
		ts := now()
		if e := tx.Model(&Segment{}).Where("id = ?", id).Updates(map[string]any{
			"model_text": text, "input_hash": hash, "status": "pending", "attempts": 0, "error": nil,
			"audio_path": nil, "duration_seconds": 0, "generation_seconds": 0,
			"validation_json": nil, "asr_text": nil, "similarity": nil, "updated_at": ts,
		}).Error; e != nil {
			return e
		}
		if e := tx.Exec(`UPDATE jobs SET status='queued', error=NULL, finished_at=NULL, updated_at=?,
			generated_duration_seconds = (SELECT coalesce(sum(duration_seconds),0) FROM segments WHERE job_id=? AND status IN ('completed','accepted')),
			generation_seconds        = (SELECT coalesce(sum(generation_seconds),0) FROM segments WHERE job_id=? AND status IN ('completed','accepted'))
			WHERE id=?`, ts, jobID, jobID, jobID).Error; e != nil {
			return e
		}
		return tx.Where("job_id = ?", jobID).Delete(&Output{}).Error
	})
	return jobID, err
}

// AcceptSegment marks a segment accepted. The caller (controller) is
// responsible for enqueueing the assemble task afterwards.
func (d *DB) AcceptSegment(id string) (string, error) {
	var jobID string
	err := d.DB.Transaction(func(tx *gorm.DB) error {
		var s Segment
		if e := tx.First(&s, "id = ?", id).Error; IsNotFound(e) {
			return ErrNotFound
		} else if e != nil {
			return e
		}
		if s.AudioPath == nil || *s.AudioPath == "" {
			return fmt.Errorf("%w: 当前片段没有可接受的音频", ErrConflict)
		}
		jobID = s.JobID
		ts := now()
		if e := tx.Model(&Segment{}).Where("id = ?", id).Updates(map[string]any{
			"status": "accepted", "error": nil, "updated_at": ts,
		}).Error; e != nil {
			return e
		}
		return tx.Model(&Job{}).Where("id = ?", jobID).Updates(map[string]any{
			"status": "queued", "error": nil, "finished_at": nil, "updated_at": ts,
		}).Error
	})
	return jobID, err
}

// ReopenSegment reverses an accepted segment back to needs_review.
func (d *DB) ReopenSegment(id string) (string, error) {
	var jobID string
	err := d.DB.Transaction(func(tx *gorm.DB) error {
		var s Segment
		if e := tx.First(&s, "id = ?", id).Error; IsNotFound(e) {
			return ErrNotFound
		} else if e != nil {
			return e
		}
		if s.Status != "accepted" {
			return fmt.Errorf("%w: 只有已人工接受的片段可以撤销", ErrConflict)
		}
		jobID = s.JobID
		ts := now()
		errMsg := "已撤销人工接受；可试听、修改或重新生成"
		if e := tx.Model(&Segment{}).Where("id = ?", id).Updates(map[string]any{
			"status": "needs_review", "error": errMsg, "updated_at": ts,
		}).Error; e != nil {
			return e
		}
		jobErr := "有片段撤销了人工接受，需要重新处理"
		if e := tx.Model(&Job{}).Where("id = ?", jobID).Updates(map[string]any{
			"status": "failed", "error": jobErr, "updated_at": ts, "finished_at": ts,
		}).Error; e != nil {
			return e
		}
		return tx.Where("job_id = ?", jobID).Delete(&Output{}).Error
	})
	return jobID, err
}

// ListVoices returns every persisted voice, ordered newest-first.
func (d *DB) ListVoices() ([]map[string]any, error) {
	var vs []Voice
	if err := d.DB.Order("created_at DESC").Find(&vs).Error; err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(vs))
	for _, v := range vs {
		out = append(out, map[string]any{
			"id": v.ID, "name": v.Name, "mode": v.Mode, "speaker": v.Speaker,
			"reference_audio_path": v.ReferenceAudioPath, "reference_text": v.ReferenceText,
			"language": v.Language, "notes": v.Notes, "validation_json": v.ValidationJSON,
			"created_at": v.CreatedAt, "updated_at": v.UpdatedAt,
		})
	}
	return out, nil
}

// GetVoice returns a single voice row as a map.
func (d *DB) GetVoice(id string) (map[string]any, error) {
	var v Voice
	err := d.DB.First(&v, "id = ?", id).Error
	if IsNotFound(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"id": v.ID, "name": v.Name, "mode": v.Mode, "speaker": v.Speaker,
		"reference_audio_path": v.ReferenceAudioPath, "reference_text": v.ReferenceText,
		"language": v.Language, "notes": v.Notes, "validation_json": v.ValidationJSON,
	}, nil
}

// CreateVoice persists a freshly uploaded voice. The validation map is
// JSON-encoded into the validation_json column.
func (d *DB) CreateVoice(id, name, audio, text, language, notes string, validation any) error {
	raw, _ := json.Marshal(validation)
	ts := now()
	v := Voice{
		ID: id, Name: name, Mode: "clone", ReferenceAudioPath: ptr(audio),
		ReferenceText: ptr(text), Language: defaultStr(language, "auto"),
		Notes: notes, ValidationJSON: ptr(string(raw)),
		CreatedAt: ts, UpdatedAt: ts,
	}
	return d.DB.Create(&v).Error
}

// DeleteVoice removes a voice and returns its reference audio path so
// the HTTP layer can wipe the on-disk tree.
func (d *DB) DeleteVoice(id string) (string, error) {
	var audio string
	err := d.DB.Transaction(func(tx *gorm.DB) error {
		var v Voice
		if e := tx.First(&v, "id = ?", id).Error; IsNotFound(e) {
			return ErrNotFound
		} else if e != nil {
			return e
		}
		if v.ReferenceAudioPath != nil {
			audio = *v.ReferenceAudioPath
		}
		// Guard: voice is referenced by an unfinished job?
		var rows []Job
		if e := tx.Where("status NOT IN ?", []string{"completed", "cancelled", "failed"}).Find(&rows).Error; e != nil {
			return e
		}
		for _, j := range rows {
			var opts map[string]any
			if err := json.Unmarshal([]byte(j.OptionsJSON), &opts); err != nil {
				continue
			}
			if opts["voice_id"] == id {
				return fmt.Errorf("%w: 声音正被未结束任务使用", ErrConflict)
			}
		}
		return tx.Delete(&v).Error
	})
	return audio, err
}

// SegmentPatch is the driver-facing PATCH payload: every field is
// optional except Status, which the FSM has already validated by the
// time we reach the database layer.
type SegmentPatch struct {
	Status            string
	AudioPath         *string
	DurationSeconds   *float64
	GenerationSeconds *float64
	Validation        []byte
	AsrText           *string
	Similarity        *float64
	Error             *string
}

// PatchSegment applies a SegmentPatch in a single UPDATE. The Status
// field is required and the caller MUST have validated the FSM
// transition beforehand.
func (d *DB) PatchSegment(id string, p SegmentPatch) error {
	sets := map[string]any{"status": p.Status, "updated_at": now()}
	if p.AudioPath != nil {
		sets["audio_path"] = *p.AudioPath
	}
	if p.DurationSeconds != nil {
		sets["duration_seconds"] = *p.DurationSeconds
	}
	if p.GenerationSeconds != nil {
		sets["generation_seconds"] = *p.GenerationSeconds
	}
	if p.Validation != nil {
		sets["validation_json"] = string(p.Validation)
	}
	if p.AsrText != nil {
		sets["asr_text"] = *p.AsrText
	}
	if p.Similarity != nil {
		sets["similarity"] = *p.Similarity
	}
	if p.Error != nil {
		sets["error"] = *p.Error
	}
	res := d.DB.Model(&Segment{}).Where("id = ?", id).Updates(sets)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// AddOutput records (or replaces) an output (m4a/m4b) for a job.
// Called by the assembler driver once ffmpeg has produced the
// deliverable.
func (d *DB) AddOutput(jobID string, output map[string]any) error {
	format, _ := output["format"].(string)
	if format == "" {
		return fmt.Errorf("output.format 必填")
	}
	ts := now()
	row := Output{
		ID:              NewID(),
		JobID:           jobID,
		Format:          format,
		Path:            strFrom(output, "path"),
		SizeBytes:       int64From(output, "size_bytes"),
		DurationSeconds: floatFrom(output, "duration_seconds"),
		Codec:           strFrom(output, "codec"),
		ChapterCount:    intFrom(output, "chapter_count"),
		CreatedAt:       ts,
	}
	if v, ok := output["bitrate"]; ok {
		if x, ok := v.(int); ok {
			row.Bitrate = &x
		}
	}
	if v, ok := output["sample_rate"]; ok {
		if x, ok := v.(int); ok {
			row.SampleRate = &x
		}
	}
	if v, ok := output["channels"]; ok {
		if x, ok := v.(int); ok {
			row.Channels = &x
		}
	}
	if v, ok := output["report_path"].(string); ok && v != "" {
		row.ReportPath = &v
	}
	return d.DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "job_id"}, {Name: "format"}},
		DoUpdates: clause.AssignmentColumns([]string{"path", "size_bytes", "duration_seconds", "codec", "bitrate", "sample_rate", "channels", "chapter_count", "report_path", "updated_at"}),
	}).Create(&row).Error
}

// CompleteChapters marks a batch of chapters as completed and stores
// their per-chapter file path and duration. Called by the assembler
// driver.
func (d *DB) CompleteChapters(jobID string, chapters []map[string]any) error {
	return d.DB.Transaction(func(tx *gorm.DB) error {
		for _, item := range chapters {
			pos, _ := item["position"].(float64)
			if err := tx.Exec(
				`UPDATE chapters SET status='completed', output_path=?, duration_seconds=? WHERE job_id=? AND position=?`,
				strFrom(item, "path"), floatFrom(item, "duration_seconds"), jobID, int(pos),
			).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// small value helpers — keep them tiny and obvious.

func strFrom(m map[string]any, key string) string {
	if v, ok := m[key]; ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}

func intFrom(m map[string]any, key string) int {
	if v, ok := m[key]; ok {
		switch x := v.(type) {
		case int:
			return x
		case int64:
			return int(x)
		case float64:
			return int(x)
		}
	}
	return 0
}

func int64From(m map[string]any, key string) int64 {
	if v, ok := m[key]; ok {
		switch x := v.(type) {
		case int:
			return int64(x)
		case int64:
			return x
		case float64:
			return int64(x)
		}
	}
	return 0
}

func floatFrom(m map[string]any, key string) float64 {
	if v, ok := m[key]; ok {
		if x, ok := v.(float64); ok {
			return x
		}
	}
	return 0
}

func defaultStr(v, fallback string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return fallback
	}
	return v
}

// ── Bookshelf ───────────────────────────────────────────────────────

// BookshelfBookInput is the payload for CreateBook.
type BookshelfBookInput struct {
	ID             string
	Title          string
	Author         string
	Language       string
	Description    string
	SourceFilename string
	SourceSHA256   string
	SourceKind     string
	CoverPath      *string
	FilePath       string
	ChaptersJSON   string
	WarningsJSON   string
}

// CreateBook inserts a row into the books table.
func (d *DB) CreateBook(in BookshelfBookInput) error {
	ts := now()
	b := Book{
		ID: in.ID, Title: in.Title, Author: in.Author, Language: in.Language,
		Description: in.Description, SourceFilename: in.SourceFilename,
		SourceSHA256: in.SourceSHA256, SourceKind: in.SourceKind,
		CoverPath: in.CoverPath, FilePath: in.FilePath,
		ChaptersJSON: in.ChaptersJSON, WarningsJSON: in.WarningsJSON,
		CreatedAt: ts, UpdatedAt: ts,
	}
	return d.DB.Create(&b).Error
}

// ListBooks returns all books on the shelf, newest first.
func (d *DB) ListBooks() ([]map[string]any, error) {
	var books []Book
	if err := d.DB.Order("created_at DESC").Find(&books).Error; err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(books))
	for _, b := range books {
		var chapters []map[string]any
		json.Unmarshal([]byte(b.ChaptersJSON), &chapters)
		var warnings []string
		json.Unmarshal([]byte(b.WarningsJSON), &warnings)
		out = append(out, map[string]any{
			"id": b.ID, "title": b.Title, "author": b.Author,
			"language": b.Language, "description": b.Description,
			"source_filename": b.SourceFilename, "source_kind": b.SourceKind,
			"cover_path": b.CoverPath, "chapter_count": len(chapters),
			"warnings": warnings, "created_at": b.CreatedAt,
		})
	}
	return out, nil
}

// GetBook returns the full detail of a bookshelf entry including
// its stored chapters and warnings.
func (d *DB) GetBook(id string) (map[string]any, error) {
	var b Book
	if err := d.DB.First(&b, "id = ?", id).Error; IsNotFound(err) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	var chapters []map[string]any
	json.Unmarshal([]byte(b.ChaptersJSON), &chapters)
	var warnings []string
	json.Unmarshal([]byte(b.WarningsJSON), &warnings)
	return map[string]any{
		"id": b.ID, "title": b.Title, "author": b.Author,
		"language": b.Language, "description": b.Description,
		"source_filename": b.SourceFilename, "source_kind": b.SourceKind,
		"cover_path": b.CoverPath, "file_path": b.FilePath,
		"chapters": chapters, "warnings": warnings,
		"created_at": b.CreatedAt, "updated_at": b.UpdatedAt,
	}, nil
}

// UpdateBookChapters rewrites the chapters_json and warnings_json for
// an existing book (used after the user edits chapters on the shelf).
func (d *DB) UpdateBookChapters(id string, chaptersJSON, warningsJSON string) error {
	ts := now()
	res := d.DB.Model(&Book{}).Where("id = ?", id).Updates(map[string]any{
		"chapters_json": chaptersJSON,
		"warnings_json": warningsJSON,
		"updated_at":    ts,
	})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteBook removes a book from the shelf and returns its file_path
// and cover_path so the HTTP layer can clean up on-disk files.
func (d *DB) DeleteBook(id string) (filePath string, coverPath *string, err error) {
	err = d.DB.Transaction(func(tx *gorm.DB) error {
		var b Book
		if e := tx.First(&b, "id = ?", id).Error; IsNotFound(e) {
			return ErrNotFound
		} else if e != nil {
			return e
		}
		filePath = b.FilePath
		coverPath = b.CoverPath
		return tx.Delete(&b).Error
	})
	return
}
