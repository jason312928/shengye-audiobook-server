// Package tts hosts the Go-side TTS worker. The worker claims
// `generate` tasks from the queue, renders the audio using either an
// online HTTP API (DashScope / OpenAI) or a local Python model
// server, and writes the result back to the database.
//
// There is no longer an HTTP boundary between the Go controller and a
// Python "driver" process — the Python model server only exposes a
// narrow /synthesize endpoint and holds at most one model in memory.
package tts

// Mode is the configured TTS backend.
type Mode string

const (
	// ModeOnline dispatches to a remote HTTP API (DashScope or
	// OpenAI-compatible). No local Python process is required.
	ModeOnline Mode = "online"
	// ModeLocal dispatches to the local Python Qwen3-TTS model
	// server. The server URL is in config.TTSLocalURL.
	ModeLocal Mode = "local"
	// ModeAuto tries online first and falls back to local on
	// retriable errors.
	ModeAuto Mode = "auto"
)

// Dispatcher is the per-task entry point used by the worker. It is
// satisfied by OnlineDispatcher and LocalDispatcher; tests can
// provide a stub.
type Dispatcher interface {
	// Render produces FLAC audio bytes for the given request and
	// returns the sample rate and generation time in seconds.
	Render(req Request) (Result, error)
	// Kind returns "online" or "local" for observability.
	Kind() string
}

// Request carries everything the dispatcher needs to render one
// segment. It is intentionally flat so the worker → dispatcher
// boundary stays trivial.
type Request struct {
	JobID             string
	SegmentID         string
	GlobalPosition    int
	Text              string
	Language          string
	VoiceMode         string // preset | clone | design
	Speaker           string
	VoiceID           string
	VoiceDesign       string
	ReferenceAudio    []byte // raw FLAC bytes for clone mode
	ReferenceText     string
	Seed              int
	Temperature       *float64
	TopP              *float64
	TopK              *int
	RepetitionPenalty *float64
	WorkDir           string
	JobIDForToken     string // used to derive the voice_token in the local server
}

// Result is the dispatcher's return value. The worker writes the
// audio to disk at WorkDir/segments/<position>.flac and updates the
// segment row.
type Result struct {
	Audio             []byte
	SampleRate        int
	GenerationSeconds float64
	Validation        map[string]any // free-form JSON for the validation_json column
}

// Worker is the long-lived goroutine that drains `generate` tasks.
// One worker per process is the default because:
//   - local mode serialises GPU inference on a single model
//   - online mode is rate-limited by the API, not by CPU
//
// The struct itself lives in worker.go (where the goroutine and
// lifecycle are wired). The constructors and dependencies are kept
// here so the package surfaces a clean, narrow API.

// Queue is the subset of queue.Manager the worker uses. Defined as
// an interface so tests can swap in a fake without standing up a
// SQLite database.
type Queue interface {
	ClaimTask(kind, driverID string) (Task, error)
	CompleteTask(id string) error
	FailTask(id, reason string, retry bool) error
}

// SegmentRepository abstracts the segment + voice + event writes the
// worker performs. The production binding is *database.DB; tests
// inject a fake.
type SegmentRepository interface {
	GetSegment(id string) (map[string]any, error)
	GetVoice(id string) (map[string]any, error)
	GetJob(id string) (JobInfo, error)
	PatchSegment(id string, patch SegmentPatch) error
	Event(jobID *string, message, level, category string, data any) error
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

// JobInfo is a compact projection of database.JobDetail.
type JobInfo struct {
	ID      string
	WorkDir string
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
