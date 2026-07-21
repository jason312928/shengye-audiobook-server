package queue

import (
	"path/filepath"
	"testing"

	"audiobook/backend/internal/database"
)

func TestFailTaskHonorsRetryBudget(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "queue.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.Initialize(); err != nil {
		t.Fatal(err)
	}
	jobID, chapterID, segmentID := database.NewID(), database.NewID(), database.NewID()
	if err := db.CreateJob(database.JobInput{
		ID: jobID, SourceFilename: "x", SourceSHA256: "h", SourceKind: "txt",
		Title: "x", Language: "zh", OptionsJSON: `{}`, WorkDir: t.TempDir(),
		Chapters: []database.ChapterInput{{ID: chapterID, Included: true}},
		Segments: []database.SegmentInput{{ID: segmentID, ChapterID: chapterID, ModelText: "x"}},
	}); err != nil {
		t.Fatal(err)
	}
	manager := New(db, 1)
	if err := manager.EnqueueSegment(segmentID, jobID, SegmentPayload{SegmentID: segmentID}); err != nil {
		t.Fatal(err)
	}
	first, err := manager.ClaimTask(database.TaskKindGenerate, "worker")
	if err != nil {
		t.Fatal(err)
	}
	retrying, err := manager.FailTask(first.ID, "first", true)
	if err != nil || !retrying {
		t.Fatalf("first failure should retry: retry=%v err=%v", retrying, err)
	}
	second, err := manager.ClaimTask(database.TaskKindGenerate, "worker")
	if err != nil {
		t.Fatal(err)
	}
	retrying, err = manager.FailTask(second.ID, "second", true)
	if err != nil || retrying {
		t.Fatalf("second failure should be terminal: retry=%v err=%v", retrying, err)
	}
}
