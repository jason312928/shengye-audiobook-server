package database

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestInitializeRepairsGlobalSegmentPositionIndex(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "segment-index.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.Initialize(); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`DROP INDEX uniq_segments_job_gpos`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`CREATE UNIQUE INDEX uniq_segments_job_gpos ON segments(global_position)`).Error; err != nil {
		t.Fatal(err)
	}

	if err := db.Initialize(); err != nil {
		t.Fatalf("repair bad segment index: %v", err)
	}
	var columns []struct {
		Seqno int    `gorm:"column:seqno"`
		Name  string `gorm:"column:name"`
	}
	if err := db.Raw(`PRAGMA index_info('uniq_segments_job_gpos')`).Scan(&columns).Error; err != nil {
		t.Fatal(err)
	}
	if len(columns) != 2 || columns[0].Name != "job_id" || columns[1].Name != "global_position" {
		t.Fatalf("unexpected segment position index: %#v", columns)
	}

	for i := 0; i < 2; i++ {
		jobID, chapterID := NewID(), NewID()
		if err := db.CreateJob(JobInput{
			ID: jobID, SourceFilename: "x.txt", SourceSHA256: "h", SourceKind: "txt",
			Title: "x", Language: "zh", OptionsJSON: `{}`, WorkDir: t.TempDir(),
			Chapters: []ChapterInput{{ID: chapterID, Included: true}},
			Segments: []SegmentInput{{ID: NewID(), ChapterID: chapterID, GlobalPosition: 0, ModelText: "x"}},
		}); err != nil {
			t.Fatalf("create job %d with global position zero: %v", i+1, err)
		}
	}
}

func TestPatchSegmentEnforcesLifecycle(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "fsm.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.Initialize(); err != nil {
		t.Fatal(err)
	}
	jobID, chapterID, segmentID := NewID(), NewID(), NewID()
	if err := db.CreateJob(JobInput{
		ID: jobID, SourceFilename: "x.txt", SourceSHA256: "h", SourceKind: "txt",
		Title: "x", Language: "zh", OptionsJSON: `{}`, WorkDir: t.TempDir(),
		Chapters: []ChapterInput{{ID: chapterID, Included: true}},
		Segments: []SegmentInput{{ID: segmentID, ChapterID: chapterID, ModelText: "x"}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.PatchSegment(segmentID, SegmentPatch{Status: "accepted"}); err != nil {
		t.Fatalf("pending -> accepted should be legal: %v", err)
	}
	err = db.PatchSegment(segmentID, SegmentPatch{Status: "completed"})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("accepted -> completed must be rejected with conflict, got %v", err)
	}
}

func TestPatchSegmentRefreshesJobTimingAggregates(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "aggregates.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.Initialize(); err != nil {
		t.Fatal(err)
	}
	jobID, chapterID, segmentID := NewID(), NewID(), NewID()
	if err := db.CreateJob(JobInput{
		ID: jobID, SourceFilename: "x.txt", SourceSHA256: "h", SourceKind: "txt",
		Title: "x", Language: "zh", OptionsJSON: `{}`, WorkDir: t.TempDir(),
		Chapters: []ChapterInput{{ID: chapterID, Included: true}},
		Segments: []SegmentInput{{ID: segmentID, ChapterID: chapterID, ModelText: "x"}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.PatchSegment(segmentID, SegmentPatch{Status: "processing"}); err != nil {
		t.Fatal(err)
	}
	duration, generation := 12.5, 2.5
	if err := db.PatchSegment(segmentID, SegmentPatch{
		Status: "completed", DurationSeconds: &duration, GenerationSeconds: &generation,
	}); err != nil {
		t.Fatal(err)
	}
	var job Job
	if err := db.First(&job, "id = ?", jobID).Error; err != nil {
		t.Fatal(err)
	}
	if job.GeneratedDurationSeconds != duration || job.GenerationSeconds != generation {
		t.Fatalf("unexpected aggregates: duration=%v generation=%v", job.GeneratedDurationSeconds, job.GenerationSeconds)
	}
}

func TestAddOutputCanReplaceExistingFormat(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "outputs.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.Initialize(); err != nil {
		t.Fatal(err)
	}
	jobID, chapterID := NewID(), NewID()
	if err := db.CreateJob(JobInput{
		ID: jobID, SourceFilename: "x.txt", SourceSHA256: "h", SourceKind: "txt",
		Title: "x", Language: "zh", OptionsJSON: `{}`, WorkDir: t.TempDir(),
		Chapters: []ChapterInput{{ID: chapterID, Included: true}},
		Segments: []SegmentInput{{ID: NewID(), ChapterID: chapterID, ModelText: "x"}},
	}); err != nil {
		t.Fatal(err)
	}

	first := map[string]any{
		"format": "m4b", "path": "first.m4b", "size_bytes": int64(10),
		"duration_seconds": 1.0, "codec": "aac", "chapter_count": 1,
	}
	if err := db.AddOutput(jobID, first); err != nil {
		t.Fatalf("insert output: %v", err)
	}
	second := map[string]any{
		"format": "m4b", "path": "second.m4b", "size_bytes": int64(20),
		"duration_seconds": 2.0, "codec": "aac", "chapter_count": 2,
	}
	if err := db.AddOutput(jobID, second); err != nil {
		t.Fatalf("replace output: %v", err)
	}

	var output Output
	if err := db.Where("job_id = ? AND format = ?", jobID, "m4b").First(&output).Error; err != nil {
		t.Fatal(err)
	}
	if output.Path != "second.m4b" || output.SizeBytes != 20 || output.ChapterCount != 2 {
		t.Fatalf("output was not replaced: %#v", output)
	}
}
