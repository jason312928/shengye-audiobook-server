package domain

type GenerationOptions struct {
	VoiceMode          string   `json:"voice_mode"`
	Speaker            string   `json:"speaker"`
	VoiceID            *string  `json:"voice_id"`
	VoiceDesign        *string  `json:"voice_design"`
	Language           string   `json:"language"`
	Quality            string   `json:"quality"`
	OutputFormats      []string `json:"output_formats"`
	Bitrate            string   `json:"bitrate"`
	Temperature        *float64 `json:"temperature"`
	TopP               *float64 `json:"top_p"`
	TopK               *int     `json:"top_k"`
	RepetitionPenalty  *float64 `json:"repetition_penalty"`
	Seed               int      `json:"seed"`
	SegmentTargetChars int      `json:"segment_target_chars"`
	SegmentMaxChars    int      `json:"segment_max_chars"`
	PauseSentenceMS    int      `json:"pause_sentence_ms"`
	PauseParagraphMS   int      `json:"pause_paragraph_ms"`
	PauseChapterMS     int      `json:"pause_chapter_ms"`
}

func DefaultOptions() GenerationOptions {
	return GenerationOptions{VoiceMode: "preset", Speaker: "Vivian", Language: "auto", Quality: "standard", OutputFormats: []string{"m4a", "m4b"}, Bitrate: "96k", Seed: 42, SegmentTargetChars: 280, SegmentMaxChars: 420, PauseSentenceMS: 260, PauseParagraphMS: 620, PauseChapterMS: 1200}
}

type Chapter struct {
	Position       int     `json:"position"`
	Title          string  `json:"title"`
	Href           *string `json:"href,omitempty"`
	RawText        string  `json:"text"`
	NormalizedText string  `json:"-"`
	Included       bool    `json:"included"`
}
type Book struct {
	Title          string    `json:"title"`
	Author         string    `json:"author"`
	Language       string    `json:"language"`
	Description    string    `json:"description,omitempty"`
	Cover          []byte    `json:"-"`
	CoverExtension string    `json:"-"`
	Chapters       []Chapter `json:"chapters"`
	Warnings       []string  `json:"warnings"`
}
type SegmentDraft struct {
	Position     int
	Text         string
	PauseAfterMS int
}

type JobSummary struct {
	ID                       string   `json:"id"`
	Status                   string   `json:"status"`
	Title                    string   `json:"title"`
	Author                   string   `json:"author"`
	Language                 string   `json:"language"`
	CreatedAt                string   `json:"created_at"`
	UpdatedAt                string   `json:"updated_at"`
	Progress                 float64  `json:"progress"`
	CompletedSegments        int      `json:"completed_segments"`
	TotalSegments            int      `json:"total_segments"`
	CurrentChapter           *string  `json:"current_chapter,omitempty"`
	GeneratedDurationSeconds float64  `json:"generated_duration_seconds"`
	RealtimeFactor           *float64 `json:"realtime_factor,omitempty"`
	Error                    *string  `json:"error,omitempty"`
}
type JobDetail struct {
	JobSummary
	Options                   GenerationOptions `json:"options"`
	SourceFilename            string            `json:"source_filename"`
	Chapters                  []map[string]any  `json:"chapters"`
	Outputs                   []map[string]any  `json:"outputs"`
	RecentEvents              []map[string]any  `json:"recent_events"`
	RetryCount                int               `json:"retry_count"`
	StartedAt                 *string           `json:"started_at,omitempty"`
	FinishedAt                *string           `json:"finished_at,omitempty"`
	EstimatedRemainingSeconds *float64          `json:"estimated_remaining_seconds,omitempty"`
	WorkDir                   string            `json:"-"`
}
