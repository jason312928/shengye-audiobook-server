package database

import (
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"

	"gorm.io/gorm"
)

func TestClaimTaskConcurrentWorkersClaimEachTaskOnce(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "claim.sqlite3"))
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

	const taskCount = 24
	for i := 0; i < taskCount; i++ {
		if err := db.EnqueueTask(NewID(), jobID, TaskKindGenerate, fmt.Sprintf("segment-%d", i), 0, map[string]any{"position": i}); err != nil {
			t.Fatal(err)
		}
	}

	var wg sync.WaitGroup
	claimed := make(chan Task, taskCount)
	errs := make(chan error, 8)
	for worker := 0; worker < 8; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for {
				task, err := db.ClaimTask(TaskKindGenerate, fmt.Sprintf("worker-%d", worker))
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return
				}
				if err != nil {
					errs <- err
					return
				}
				claimed <- task
			}
		}(worker)
	}
	wg.Wait()
	close(claimed)
	close(errs)

	for err := range errs {
		t.Errorf("claim task: %v", err)
	}
	seen := make(map[string]bool, taskCount)
	for task := range claimed {
		if seen[task.ID] {
			t.Errorf("task %s was claimed more than once", task.ID)
		}
		seen[task.ID] = true
		if task.Status != TaskStatusClaimed || task.ClaimedBy == nil || task.Attempts != 1 {
			t.Errorf("unexpected claimed task state: %#v", task)
		}
	}
	if len(seen) != taskCount {
		t.Fatalf("claimed %d tasks, want %d", len(seen), taskCount)
	}
}
