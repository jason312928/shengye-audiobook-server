// Package asr hosts the Go-side ASR (speech recognition) validation
// worker. The package mirrors internal/tts so the two stages have an
// equivalent shape:
//
//   - types.go      → Request / Result / Dispatcher / Queue / Repo
//   - local.go      → LocalDispatcher → local faster-whisper server
//   - online.go     → OnlineDispatcher → third-party HTTP templates
//   - generic.go    → generic template engine (shared with tts via
//                     internal/httptpl)
//   - worker.go     → worker goroutine that drains validate tasks
//   - assess.go     → character/phonetic similarity assessment
//
// The dispatcher pattern lets the worker pick between local and
// online at boot time and (with the "auto" mode) fall back when the
// online provider is unreachable.
package asr

// Mode is the configured ASR backend, mirroring tts.Mode.
type Mode string

const (
	// ModeLocal dispatches to the local Python faster-whisper
	// server. The server URL is in config.ASRLocalURL.
	ModeLocal Mode = "local"
	// ModeOnline dispatches to a third-party HTTP ASR provider via
	// the generic template engine. No first-party provider
	// (openai / dashscope) is implemented here yet; users supply
	// their own request body template and response JSONPath so
	// any OpenAI-Whisper-compatible gateway works out of the box.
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
	ClaimTask(kind, driverID string) (Task, error)
	CompleteTask(id string) error
	FailTask(id, reason string, retry bool) error
}

// Task is the small subset of database.Task the worker consumes. It
// avoids an import cycle in tests.
type Task struct {
	ID        string
	JobID     string
	Kind      string
	SubjectID string
	Payload   map[string]any
}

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
