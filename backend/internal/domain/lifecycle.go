// Package lifecycle is the single source of truth for status
// transitions across jobs and segments. Repository and workflow code
// MUST call these helpers rather than mutating status fields
// directly.
package domain

import "fmt"

// JobStatus is the public lifecycle state of a job.
type JobStatus string

const (
	JobQueued     JobStatus = "queued"
	JobRunning    JobStatus = "running"
	JobPausing    JobStatus = "pausing"
	JobPaused     JobStatus = "paused"
	JobAssembling JobStatus = "assembling"
	JobCompleted  JobStatus = "completed"
	JobCancelling JobStatus = "cancelling"
	JobCancelled  JobStatus = "cancelled"
	JobFailed     JobStatus = "failed"
)

// jobTransitions encodes the legal status moves. Anything not listed is
// rejected; the controller decides which next state to record after
// observing worker progress.
var jobTransitions = map[JobStatus]map[JobStatus]bool{
	JobQueued:     {JobRunning: true, JobAssembling: true, JobCancelling: true, JobPausing: true},
	JobRunning:    {JobPausing: true, JobCancelling: true, JobAssembling: true, JobFailed: true},
	JobPausing:    {JobPaused: true, JobCancelling: true},
	JobPaused:     {JobQueued: true, JobCancelling: true},
	JobAssembling: {JobCompleted: true, JobFailed: true, JobCancelling: true},
	JobCancelling: {JobCancelled: true, JobFailed: true},
	JobFailed:     {JobQueued: true},
	JobCancelled:  {JobQueued: true},
}

// CanTransitionJob reports whether moving a job from one status to another
// is allowed by the state machine.
func CanTransitionJob(from, to JobStatus) bool {
	if from == to {
		return true
	}
	if next, ok := jobTransitions[from]; ok {
		return next[to]
	}
	return false
}

// ApplyJobTransition returns nil if the move is legal and a sentinel
// error otherwise. Callers should treat the error as a 409 conflict.
func ApplyJobTransition(from, to JobStatus) error {
	if CanTransitionJob(from, to) {
		return nil
	}
	return fmt.Errorf("%w: job %s -> %s", ErrInvalidTransition, from, to)
}

// JobActionTarget maps a user command to its canonical next state. Keeping
// this mapping beside the transition graph prevents HTTP and persistence
// layers from developing independent state machines.
func JobActionTarget(action string, from JobStatus) (JobStatus, error) {
	targets := map[string]map[JobStatus]JobStatus{
		"pause": {
			JobQueued: JobPausing, JobRunning: JobPausing,
		},
		"resume": {
			JobPaused: JobQueued,
		},
		"cancel": {
			JobQueued: JobCancelling, JobRunning: JobCancelling,
			JobPaused: JobCancelling, JobPausing: JobCancelling,
			JobAssembling: JobCancelling,
		},
		"retry": {
			JobFailed: JobQueued, JobCancelled: JobQueued,
		},
	}
	target, ok := targets[action][from]
	if !ok {
		return "", fmt.Errorf("%w: job %s cannot %s", ErrInvalidTransition, from, action)
	}
	if err := ApplyJobTransition(from, target); err != nil {
		return "", err
	}
	return target, nil
}

// SegmentStatus is the public lifecycle state of a single segment.
type SegmentStatus string

const (
	SegmentPending     SegmentStatus = "pending"
	SegmentProcessing  SegmentStatus = "processing"
	SegmentCompleted   SegmentStatus = "completed"
	SegmentAccepted    SegmentStatus = "accepted"
	SegmentNeedsReview SegmentStatus = "needs_review"
	SegmentFailed      SegmentStatus = "failed"
)

var segmentTransitions = map[SegmentStatus]map[SegmentStatus]bool{
	SegmentPending:     {SegmentProcessing: true, SegmentCompleted: true, SegmentFailed: true, SegmentNeedsReview: true, SegmentAccepted: true},
	SegmentProcessing:  {SegmentCompleted: true, SegmentFailed: true, SegmentNeedsReview: true, SegmentAccepted: true, SegmentPending: true},
	SegmentCompleted:   {SegmentAccepted: true, SegmentFailed: true, SegmentNeedsReview: true, SegmentPending: true},
	SegmentNeedsReview: {SegmentPending: true, SegmentCompleted: true, SegmentFailed: true, SegmentAccepted: true},
	SegmentFailed:      {SegmentPending: true, SegmentCompleted: true, SegmentNeedsReview: true},
	SegmentAccepted:    {SegmentNeedsReview: true, SegmentPending: true},
}

// CanTransitionSegment reports whether a segment may move between two
// statuses.
func CanTransitionSegment(from, to SegmentStatus) bool {
	if from == to {
		return true
	}
	if next, ok := segmentTransitions[from]; ok {
		return next[to]
	}
	return false
}

// ApplySegmentTransition validates a segment move and returns the canonical
// error when the move is illegal.
func ApplySegmentTransition(from, to SegmentStatus) error {
	if CanTransitionSegment(from, to) {
		return nil
	}
	return fmt.Errorf("%w: segment %s -> %s", ErrInvalidTransition, from, to)
}
