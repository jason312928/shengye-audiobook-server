package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"audiobook/backend/internal/database"
	"audiobook/backend/internal/lifecycle"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// registerInternal wires the driver-facing routes. These endpoints are
// intentionally kept under /api/internal/* so a future reverse-proxy
// rule can lock them down to the cluster network.
func (a *API) registerInternal(r *gin.Engine) {
	g := r.Group("/api/internal")
	g.POST("/drivers/heartbeat", a.driverHeartbeat)
	g.GET("/drivers", a.listDrivers)
	g.POST("/tasks/claim", a.claimTask)
	g.POST("/tasks/:id/complete", a.completeTask)
	g.POST("/tasks/:id/fail", a.failTask)
	g.GET("/jobs/:id", a.getJobInternal)
	g.GET("/jobs/:id/segments", a.listJobSegments)
	g.POST("/jobs/:id/outputs", a.addOutput)
	g.POST("/jobs/:id/chapters", a.completeChapters)
	g.PATCH("/jobs/:id", a.patchJob)
	g.GET("/segments/:id", a.getSegmentInternal)
	g.GET("/voices/:id", a.getVoiceInternal)
}

// driverHeartbeat upserts a driver row. Drivers call this on startup
// and on a regular interval. The kinds array is the set of task kinds
// the driver is willing to process.
func (a *API) driverHeartbeat(c *gin.Context) {
	var body struct {
		ID       string         `json:"id"`
		Kinds    []string       `json:"kinds"`
		Version  string         `json:"version"`
		Device   string         `json:"device"`
		Metadata map[string]any `json:"metadata"`
	}
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if e := decoder.Decode(&body); e != nil {
		detail(c, 422, e.Error())
		return
	}
	if body.ID == "" {
		detail(c, 422, "driver id 必填")
		return
	}
	if e := a.Queue.TouchDriver(body.ID, body.Kinds, body.Version, body.Device, body.Metadata); e != nil {
		handleErr(c, e)
		return
	}
	c.JSON(200, gin.H{"status": "ok", "server_time": time.Now().UTC().Format(time.RFC3339Nano)})
}

// listDrivers returns drivers seen within queue.DriverStaleAfter.
func (a *API) listDrivers(c *gin.Context) {
	drivers, e := a.Queue.ListActiveDrivers()
	if e != nil {
		handleErr(c, e)
		return
	}
	c.JSON(200, gin.H{"items": renderDrivers(drivers)})
}

// claimTask is invoked by drivers on every poll. It claims the next
// ready task of the requested kind. The response is a single Task JSON
// or HTTP 204 when the queue is empty.
func (a *API) claimTask(c *gin.Context) {
	var body struct {
		DriverID string `json:"driver_id"`
		Kind     string `json:"kind"`
	}
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if e := decoder.Decode(&body); e != nil {
		detail(c, 422, e.Error())
		return
	}
	if body.DriverID == "" || body.Kind == "" {
		detail(c, 422, "driver_id 和 kind 必填")
		return
	}
	task, e := a.Queue.ClaimTask(body.Kind, body.DriverID)
	if errors.Is(e, gorm.ErrRecordNotFound) || errors.Is(e, database.ErrNotFound) {
		c.Status(http.StatusNoContent)
		return
	}
	if e != nil {
		handleErr(c, e)
		return
	}
	c.JSON(200, jsonTask(task))
}

// completeTask marks a task done. The task must currently be claimed.
func (a *API) completeTask(c *gin.Context) {
	id := c.Param("id")
	if e := a.Queue.CompleteTask(id); e != nil {
		handleErr(c, e)
		return
	}
	c.JSON(200, gin.H{"status": "done"})
}

// failTask marks a task failed. With retry=true the task is re-queued;
// with retry=false it is terminally failed and the dependent segment
// transitions to needs_review.
func (a *API) failTask(c *gin.Context) {
	id := c.Param("id")
	var body struct {
		Reason string `json:"reason"`
		Retry  bool   `json:"retry"`
	}
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if e := decoder.Decode(&body); e != nil {
		detail(c, 422, e.Error())
		return
	}
	if e := a.Queue.FailTask(id, body.Reason, body.Retry); e != nil {
		handleErr(c, e)
		return
	}
	if !body.Retry {
		// On terminal failure, transition the segment to failed.
		task, e := a.DB.GetTask(id)
		if e == nil && task.SubjectID != "" {
			_ = a.markSegmentFailed(task.SubjectID, body.Reason)
		}
	}
	c.JSON(200, gin.H{"status": "recorded"})
}

// listJobSegments returns the segments of a job that the assembler
// driver will need to concatenate. The driver uses this to verify the
// job is ready to be assembled.
func (a *API) listJobSegments(c *gin.Context) {
	var rows []struct {
		ID             string
		Status         string
		GlobalPosition int
		AudioPath      *string
		Duration       float64 `gorm:"column:duration_seconds"`
	}
	if err := a.DB.Table("segments").
		Select("id, status, global_position, audio_path, duration_seconds").
		Where("job_id = ?", c.Param("id")).
		Order("global_position").
		Scan(&rows).Error; err != nil {
		handleErr(c, err)
		return
	}
	out := make([]gin.H, 0, len(rows))
	for _, r := range rows {
		out = append(out, gin.H{
			"id":               r.ID,
			"status":           r.Status,
			"global_position":  r.GlobalPosition,
			"audio_path":       nullableValue(r.AudioPath),
			"duration_seconds": r.Duration,
		})
	}
	c.JSON(200, gin.H{"items": out})
}

// getJobInternal returns the full job detail. Drivers use this to
// resolve work_dir, options, etc.
func (a *API) getJobInternal(c *gin.Context) {
	job, e := a.DB.GetJob(c.Param("id"))
	if e != nil {
		handleErr(c, e)
		return
	}
	c.JSON(200, job)
}

// patchSegment is the driver-side state transition. Drivers use this
// to mark a segment processing/completed/failed and to record
// generation timings and validation data.
func (a *API) patchSegment(c *gin.Context) {
	var body struct {
		Status            *string         `json:"status"`
		AudioPath         *string         `json:"audio_path"`
		DurationSeconds   *float64        `json:"duration_seconds"`
		GenerationSeconds *float64        `json:"generation_seconds"`
		Validation        json.RawMessage `json:"validation"`
		AsrText           *string         `json:"asr_text"`
		Similarity        *float64        `json:"similarity"`
		Error             *string         `json:"error"`
	}
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if e := decoder.Decode(&body); e != nil {
		detail(c, 422, e.Error())
		return
	}
	if body.Status == nil {
		detail(c, 422, "status 必填")
		return
	}
	current, e := a.DB.GetSegment(c.Param("id"))
	if e != nil {
		handleErr(c, e)
		return
	}
	from := lifecycle.SegmentStatus(current["status"].(string))
	to := lifecycle.SegmentStatus(*body.Status)
	if e = lifecycle.ApplySegmentTransition(from, to); e != nil {
		handleErr(c, e)
		return
	}
	if e = a.DB.PatchSegment(c.Param("id"), database.SegmentPatch{
		Status:            string(to),
		AudioPath:         body.AudioPath,
		DurationSeconds:   body.DurationSeconds,
		GenerationSeconds: body.GenerationSeconds,
		Validation:        body.Validation,
		AsrText:           body.AsrText,
		Similarity:        body.Similarity,
		Error:             body.Error,
	}); e != nil {
		handleErr(c, e)
		return
	}
	c.JSON(200, gin.H{"status": string(to)})
}

// markSegmentFailed moves a segment to the failed terminal state and
// writes the given error. Used by the failTask handler.
func (a *API) markSegmentFailed(segmentID, reason string) error {
	current, e := a.DB.GetSegment(segmentID)
	if e != nil {
		return e
	}
	from := lifecycle.SegmentStatus(current["status"].(string))
	if !lifecycle.CanTransitionSegment(from, lifecycle.SegmentFailed) {
		return fmt.Errorf("cannot mark segment %s as failed (current %s)", segmentID, from)
	}
	return a.DB.PatchSegment(segmentID, database.SegmentPatch{Status: string(lifecycle.SegmentFailed), Error: &reason})
}

// getSegmentInternal returns the full row for a single segment. Drivers
// call this to read audio_path, model_text, source_text and validation
// data without going through the public API.
func (a *API) getSegmentInternal(c *gin.Context) {
	segment, e := a.DB.GetSegment(c.Param("id"))
	if e != nil {
		handleErr(c, e)
		return
	}
	c.JSON(200, segment)
}

// getVoiceInternal returns the row for a single voice. The TTS driver
// uses this to load clone references.
func (a *API) getVoiceInternal(c *gin.Context) {
	voice, e := a.DB.GetVoice(c.Param("id"))
	if e != nil {
		handleErr(c, e)
		return
	}
	c.JSON(200, voice)
}

// addOutput records a final output (m4a/m4b) for a job. Used by the
// assembler driver once ffmpeg has produced the deliverable files.
func (a *API) addOutput(c *gin.Context) {
	var body map[string]any
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if e := decoder.Decode(&body); e != nil {
		detail(c, 422, e.Error())
		return
	}
	if err := a.DB.AddOutput(c.Param("id"), body); err != nil {
		handleErr(c, err)
		return
	}
	c.JSON(200, gin.H{"status": "recorded"})
}

// completeChapters marks a batch of chapters as completed and stores
// their per-chapter file path and duration. Used by the assembler
// driver.
func (a *API) completeChapters(c *gin.Context) {
	var body []map[string]any
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if e := decoder.Decode(&body); e != nil {
		detail(c, 422, e.Error())
		return
	}
	if err := a.DB.CompleteChapters(c.Param("id"), body); err != nil {
		handleErr(c, err)
		return
	}
	c.JSON(200, gin.H{"status": "recorded"})
}

// patchJob is the assembler-side job status update (running /
// assembling / completed / failed). The Controller's FSM guards the
// transition.
func (a *API) patchJob(c *gin.Context) {
	var body struct {
		Status *string `json:"status"`
		Error  *string `json:"error"`
	}
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if e := decoder.Decode(&body); e != nil {
		detail(c, 422, e.Error())
		return
	}
	if body.Status == nil {
		detail(c, 422, "status 必填")
		return
	}
	if err := a.Jobs.SetJobStatus(c.Param("id"), *body.Status, body.Error); err != nil {
		handleErr(c, err)
		return
	}
	c.JSON(200, gin.H{"status": *body.Status})
}

// jsonTask renders a Task as the driver-facing JSON payload. Keeps
// numeric formatting consistent.
func jsonTask(t database.Task) gin.H {
	return gin.H{
		"id":          t.ID,
		"job_id":      t.JobID,
		"kind":        t.Kind,
		"subject_id":  t.SubjectID,
		"depends_on":  nullableValue(t.DependsOn),
		"payload":     t.Payload(),
		"priority":    t.Priority,
		"status":      t.Status,
		"claimed_by":  nullableValue(t.ClaimedBy),
		"claimed_at":  nullableValue(t.ClaimedAt),
		"lease_until": nullableValue(t.LeaseUntil),
		"attempts":    t.Attempts,
		"last_error":  nullableValue(t.LastError),
		"created_at":  t.CreatedAt,
		"updated_at":  t.UpdatedAt,
	}
}
