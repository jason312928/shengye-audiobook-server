package lifecycle

import (
	"errors"
	"testing"
)

func TestJobTransitions(t *testing.T) {
	cases := []struct {
		from, to JobStatus
		ok       bool
	}{
		{JobQueued, JobRunning, true},
		{JobQueued, JobCancelling, true},
		{JobQueued, JobCompleted, false},
		{JobRunning, JobPausing, true},
		{JobRunning, JobCancelling, true},
		{JobPausing, JobPaused, true},
		{JobPaused, JobQueued, true},
		{JobAssembling, JobCompleted, true},
		{JobAssembling, JobFailed, true},
		{JobFailed, JobQueued, true},
		{JobCancelled, JobQueued, true},
		{JobCompleted, JobQueued, false},
	}
	for _, c := range cases {
		got := CanTransitionJob(c.from, c.to)
		if got != c.ok {
			t.Errorf("CanTransitionJob(%s,%s) = %v, want %v", c.from, c.to, got, c.ok)
		}
	}
}

func TestSegmentTransitions(t *testing.T) {
	if !CanTransitionSegment(SegmentProcessing, SegmentCompleted) {
		t.Fatal("processing -> completed must be legal")
	}
	if CanTransitionSegment(SegmentAccepted, SegmentCompleted) {
		t.Fatal("accepted -> completed must be illegal")
	}
	if !CanTransitionSegment(SegmentNeedsReview, SegmentPending) {
		t.Fatal("needs_review -> pending must be legal for retry")
	}
}

func TestApplyErrors(t *testing.T) {
	err := ApplyJobTransition(JobCompleted, JobQueued)
	if !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("expected ErrInvalidTransition, got %v", err)
	}
}
