package controller

import (
	"path/filepath"
	"testing"
	"time"

	"audiobook/backend/internal/config"
	"audiobook/backend/internal/database"
	"audiobook/backend/internal/domain"
	"audiobook/backend/internal/queue"
)

func testJobs(t *testing.T) (*Controller, *database.DB, string, string) {
	t.Helper()
	db, err := database.Open(filepath.Join(t.TempDir(), "jobs.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Initialize(); err != nil {
		t.Fatal(err)
	}
	jobID, chapterID, segmentID := database.NewID(), database.NewID(), database.NewID()
	workDir := filepath.Join(t.TempDir(), "work")
	opts := domain.DefaultOptions()
	if err := db.CreateJob(database.JobInput{
		ID: jobID, SourceFilename: "book.txt", SourceSHA256: "hash", SourceKind: "txt",
		Title: "Book", Language: "zh", OptionsJSON: `{"quality":"standard","speaker":"Vivian"}`,
		WorkDir:  workDir,
		Chapters: []database.ChapterInput{{ID: chapterID, Position: 0, Title: "One", Included: true}},
		Segments: []database.SegmentInput{{ID: segmentID, ChapterID: chapterID, ModelText: "hello", InputHash: "input"}},
	}); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{MaxRetries: 2, ASREnabled: true}
	q := queue.New(db, cfg.MaxRetries)
	jobs := New(cfg, db, q)
	_ = opts
	return jobs, db, jobID, segmentID
}

func TestCreateSegmentTasksCarriesRuntimeContext(t *testing.T) {
	jobs, db, jobID, _ := testJobs(t)
	opts := domain.DefaultOptions()
	if err := jobs.CreateSegmentTasks(jobID, opts); err != nil {
		t.Fatal(err)
	}
	tasks, err := db.ListJobTasks(jobID)
	if err != nil || len(tasks) != 1 {
		t.Fatalf("tasks=%d err=%v", len(tasks), err)
	}
	payload := tasks[0].Payload()
	if payload["work_dir"] == "" || payload["options_json"] == "" {
		t.Fatalf("incomplete synthesis payload: %#v", payload)
	}
}

func TestPauseStopsClaimsAndSettles(t *testing.T) {
	jobs, db, jobID, _ := testJobs(t)
	if err := jobs.CreateSegmentTasks(jobID, domain.DefaultOptions()); err != nil {
		t.Fatal(err)
	}
	state, err := jobs.RequestAction(jobID, "pause")
	if err != nil {
		t.Fatal(err)
	}
	if state != "paused" {
		t.Fatalf("action response = %q", state)
	}
	job, err := db.GetJob(jobID)
	if err != nil {
		t.Fatal(err)
	}
	if job.Status != "paused" {
		t.Fatalf("stored status = %q, want paused", job.Status)
	}
	if _, err := jobs.Queue.ClaimTask(database.TaskKindGenerate, "worker"); err == nil {
		t.Fatal("paused job task must not be claimable")
	}
}

func TestPipelineBuildsGenerateValidateAssembleDAG(t *testing.T) {
	jobs, db, jobID, segmentID := testJobs(t)
	if err := jobs.CreateSegmentTasks(jobID, domain.DefaultOptions()); err != nil {
		t.Fatal(err)
	}
	generate, err := jobs.Queue.ClaimTask(database.TaskKindGenerate, "tts")
	if err != nil {
		t.Fatal(err)
	}
	if err := jobs.MarkRunning(jobID); err != nil {
		t.Fatal(err)
	}
	if err := db.PatchSegment(segmentID, database.SegmentPatch{Status: "completed"}); err != nil {
		t.Fatal(err)
	}
	if err := jobs.SynthesisCompleted(jobID, segmentID, generate.ID, "standard", "zh"); err != nil {
		t.Fatal(err)
	}
	if err := jobs.Queue.CompleteTask(generate.ID); err != nil {
		t.Fatal(err)
	}
	validate, err := jobs.Queue.ClaimTask(database.TaskKindValidateSmall, "asr")
	if err != nil {
		t.Fatal(err)
	}
	if validate.Payload()["language"] != "zh" {
		t.Fatalf("validation language = %#v", validate.Payload()["language"])
	}
	if err := jobs.ValidationCompleted(jobID, segmentID, validate.ID, "small", "zh", true); err != nil {
		t.Fatal(err)
	}
	if err := jobs.Queue.CompleteTask(validate.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := jobs.Queue.ClaimTask(database.TaskKindAssemble, "assembler"); err != nil {
		t.Fatalf("assemble task was not released after validation: %v", err)
	}
}

func TestRetryAfterAssemblerFailureEnqueuesReplacementAssembly(t *testing.T) {
	jobs, db, jobID, segmentID := testJobs(t)
	if err := db.PatchSegment(segmentID, database.SegmentPatch{Status: "completed"}); err != nil {
		t.Fatal(err)
	}
	if err := jobs.Queue.EnqueueAssemble(jobID, ""); err != nil {
		t.Fatal(err)
	}
	failed, err := jobs.Queue.ClaimTask(database.TaskKindAssemble, "assembler")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := jobs.Queue.FailTask(failed.ID, "encode failed", false); err != nil {
		t.Fatal(err)
	}
	finishedAt := time.Now().UTC().Format(time.RFC3339Nano)
	if err := db.Model(&database.Job{}).Where("id = ?", jobID).Updates(map[string]any{
		"status": "failed", "error": "encode failed", "finished_at": finishedAt,
	}).Error; err != nil {
		t.Fatal(err)
	}

	state, err := jobs.RequestAction(jobID, "retry")
	if err != nil {
		t.Fatal(err)
	}
	if state != "queued" {
		t.Fatalf("retry state = %q, want queued", state)
	}
	var job database.Job
	if err := db.First(&job, "id = ?", jobID).Error; err != nil {
		t.Fatal(err)
	}
	if job.FinishedAt != nil || job.Error != nil {
		t.Fatalf("retry did not clear terminal fields: %#v", job)
	}
	if _, err := jobs.Queue.ClaimTask(database.TaskKindAssemble, "assembler-retry"); err != nil {
		t.Fatalf("replacement assembly was not queued: %v", err)
	}
}

func TestStartupRecoversQueuedJobWithoutActiveTasks(t *testing.T) {
	jobs, db, _, segmentID := testJobs(t)
	if err := db.PatchSegment(segmentID, database.SegmentPatch{Status: "completed"}); err != nil {
		t.Fatal(err)
	}
	if _, err := jobs.RecoverInterrupted(); err != nil {
		t.Fatal(err)
	}
	if _, err := jobs.Queue.ClaimTask(database.TaskKindAssemble, "assembler-recovery"); err != nil {
		t.Fatalf("stalled queued job was not recovered: %v", err)
	}
}
