// Package asr hosts the Go-side ASR (speech recognition) validation
// worker. The package mirrors internal/tts so the two stages have an
// equivalent shape:
//
//   - types.go      → Request / Result / Dispatcher / Queue / Repo
//   - local.go      → LocalDispatcher → local faster-whisper server
//   - online.go     → OnlineDispatcher → OpenAI / DashScope / generic
//   - gateway       → shared third-party JSON HTTP adapter
//   - worker.go     → worker goroutine that drains validate tasks
//   - assess.go     → character/phonetic similarity assessment
//
// The dispatcher pattern lets the worker pick between local and
// online at boot time and (with the "auto" mode) fall back when the
// online provider is unreachable.
package asr

import (
	"audiobook/backend/internal/database"
	"audiobook/backend/internal/queue"
)

// Mode is the configured ASR backend, mirroring tts.Mode.
type Mode string

const (
	// ModeLocal dispatches to the local Python faster-whisper
	// server. The server URL is in config.ASRLocalURL.
	ModeLocal Mode = "local"
	// ModeOnline dispatches to OpenAI, DashScope, or a third-party
	// provider through the generic template engine.
	ModeOnline Mode = "online"
	// ModeAuto tries online first and falls back to local on
	// retriable errors.
	ModeAuto Mode = "auto"
)

// Dispatcher is the per-task entry point used by the worker. It is
// satisfied by LocalDispatcher and OnlineDispatcher; tests can
// provide a stub.
type Dispatcher interface {
	// Transcribe returns the transcript for the given audio bytes
	// and the model name (small / medium / custom) the backend
	// actually used.
	Transcribe(audio []byte, language, model string) (TranscribeResult, error)
	// Kind returns "local" or "online" for observability.
	Kind() string
}

// TranscribeResult is the dispatcher's return value. The worker
// writes the transcript back to the segment row and feeds it to
// assess.go for similarity scoring.
type TranscribeResult struct {
	Text             string
	Language         string
	Model            string
	InferenceSeconds float64
}

// Queue mirrors tts.Queue without sharing the type so asr stays a
// leaf package.
type Queue interface {
	ClaimTask(kind, workerID string) (Task, error)
	RenewTaskLease(id, workerID string) error
	CompleteTask(id string) error
	FailTask(id, reason string, retry bool) (bool, error)
}

// Task is the small subset of database.Task the worker consumes. It
// avoids an import cycle in tests.
type Task = queue.Task

// SegmentRepository abstracts the segment + event writes the
// worker performs. The production binding is *database.DB; tests
// inject a fake.
type SegmentRepository interface {
	GetSegment(id string) (map[string]any, error)
	PatchSegment(id string, patch SegmentPatch) error
	Event(jobID *string, message, level, category string, data any) error
}

// SegmentPatch mirrors database.SegmentPatch but is local to this
// package to keep the import graph clean.
type SegmentPatch = database.SegmentPatch
