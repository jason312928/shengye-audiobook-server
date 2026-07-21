package database

import "encoding/json"

// Model is the shared base for every persisted entity. The type only
// exists so child models can share future hooks (e.g. updated_at
// refresh) in one place. We keep our own RFC3339Nano strings as the
// source of truth (see schema.sql) and let each model declare its own
// tags.

// Job mirrors the `jobs` table. Timestamps are RFC3339Nano strings to
// stay compatible with the existing Python worker.
//
// Note on `default` tags: the live SQLite database was originally
// created by the Python worker *before* schema.sql added DEFAULT
// clauses. The columns are still NOT NULL but lack DEFAULTs. glebarez/
// sqlite's migrator rewrites tables with a buggy `INSERT INTO __temp
// SELECT ...` whenever a declared `default` differs from the live
// schema, so we intentionally keep the model's `default` tags empty
// for columns the legacy DB did not DEFAULT. Business code always
// writes these fields explicitly, so the missing DEFAULTs are
// harmless. If/when a fresh DB is created from schema.sql, GORM's
// generated CREATE TABLE still matches the Go model (NOT NULL only).
type Job struct {
	ID                       string  `gorm:"column:id;primaryKey"`
	Status                   string  `gorm:"column:status;not null;index:idx_jobs_status_created,priority:1"`
	SourceFilename           string  `gorm:"column:source_filename;not null"`
	SourceSHA256             string  `gorm:"column:source_sha256;not null"`
	SourceKind               string  `gorm:"column:source_kind;not null"`
	Title                    string  `gorm:"column:title;not null"`
	Author                   string  `gorm:"column:author;not null"`
	Language                 string  `gorm:"column:language;not null"`
	Description              string  `gorm:"column:description;not null"`
	CoverPath                *string `gorm:"column:cover_path"`
	OptionsJSON              string  `gorm:"column:options_json;not null"`
	WorkDir                  string  `gorm:"column:work_dir;not null"`
	CreatedAt                string  `gorm:"column:created_at;not null;index:idx_jobs_status_created,priority:2"`
	UpdatedAt                string  `gorm:"column:updated_at;not null"`
	StartedAt                *string `gorm:"column:started_at"`
	FinishedAt               *string `gorm:"column:finished_at"`
	Error                    *string `gorm:"column:error"`
	RetryCount               int     `gorm:"column:retry_count;not null"`
	GeneratedDurationSeconds float64 `gorm:"column:generated_duration_seconds;not null"`
	GenerationSeconds        float64 `gorm:"column:generation_seconds;not null"`
	ModelLoadSeconds         float64 `gorm:"column:model_load_seconds;not null"`
}

// TableName overrides the inferred plural so we keep the singular
// `jobs` table that the rest of the system (Python, sqlite) expects.
func (Job) TableName() string { return "jobs" }

// Chapter mirrors the `chapters` table.
type Chapter struct {
	ID              string  `gorm:"column:id;primaryKey"`
	JobID           string  `gorm:"column:job_id;not null;uniqueIndex:uniq_chapters_job_position,priority:1"`
	Position        int     `gorm:"column:position;not null;uniqueIndex:uniq_chapters_job_position,priority:2"`
	Title           string  `gorm:"column:title;not null"`
	Href            *string `gorm:"column:href"`
	Included        int     `gorm:"column:included;not null;default:1"`
	RawPath         string  `gorm:"column:raw_path;not null"`
	NormalizedPath  string  `gorm:"column:normalized_path;not null"`
	Status          string  `gorm:"column:status;not null"`
	OutputPath      *string `gorm:"column:output_path"`
	DurationSeconds float64 `gorm:"column:duration_seconds;not null"`
}

func (Chapter) TableName() string { return "chapters" }

// Segment mirrors the `segments` table. Many fields are nullable
// because they only get filled in once the driver has run.
type Segment struct {
	ID                string   `gorm:"column:id;primaryKey"`
	JobID             string   `gorm:"column:job_id;not null;uniqueIndex:uniq_segments_job_gpos,priority:1;index:idx_segments_job_status_pos,priority:1"`
	ChapterID         string   `gorm:"column:chapter_id;not null;index:idx_segments_chapter_id"`
	Position          int      `gorm:"column:position;not null"`
	GlobalPosition    int      `gorm:"column:global_position;not null;uniqueIndex:uniq_segments_job_gpos,priority:2;index:idx_segments_job_status_pos,priority:3"`
	SourceText        string   `gorm:"column:source_text;not null"`
	ModelText         string   `gorm:"column:model_text;not null"`
	PauseAfterMS      int      `gorm:"column:pause_after_ms;not null"`
	InputHash         string   `gorm:"column:input_hash;not null;index:idx_segments_hash_status,priority:1"`
	Status            string   `gorm:"column:status;not null;index:idx_segments_job_status_pos,priority:2;index:idx_segments_hash_status,priority:2"`
	Attempts          int      `gorm:"column:attempts;not null"`
	AudioPath         *string  `gorm:"column:audio_path"`
	DurationSeconds   float64  `gorm:"column:duration_seconds;not null"`
	GenerationSeconds float64  `gorm:"column:generation_seconds;not null"`
	ValidationJSON    *string  `gorm:"column:validation_json"`
	AsrText           *string  `gorm:"column:asr_text"`
	Similarity        *float64 `gorm:"column:similarity"`
	Error             *string  `gorm:"column:error"`
	UpdatedAt         string   `gorm:"column:updated_at;not null"`
}

func (Segment) TableName() string { return "segments" }

// Output mirrors the `outputs` table. UNIQUE(job_id, format) is the
// primary key conflict target in AddOutput.
type Output struct {
	ID              string  `gorm:"column:id;primaryKey"`
	JobID           string  `gorm:"column:job_id;not null;uniqueIndex:uniq_outputs_job_format,priority:1"`
	Format          string  `gorm:"column:format;not null;uniqueIndex:uniq_outputs_job_format,priority:2"`
	Path            string  `gorm:"column:path;not null"`
	SizeBytes       int64   `gorm:"column:size_bytes;not null"`
	DurationSeconds float64 `gorm:"column:duration_seconds;not null"`
	Codec           string  `gorm:"column:codec;not null"`
	Bitrate         *int    `gorm:"column:bitrate"`
	SampleRate      *int    `gorm:"column:sample_rate"`
	Channels        *int    `gorm:"column:channels"`
	ChapterCount    int     `gorm:"column:chapter_count;not null"`
	ReportPath      *string `gorm:"column:report_path"`
	CreatedAt       string  `gorm:"column:created_at;not null"`
}

func (Output) TableName() string { return "outputs" }

// Event mirrors the `events` table. id is the auto-increment surrogate
// key written by SQLite.
type Event struct {
	ID        int64   `gorm:"column:id;primaryKey;autoIncrement"`
	JobID     *string `gorm:"column:job_id;index:idx_events_job_id,priority:1"`
	Level     string  `gorm:"column:level;not null"`
	Category  string  `gorm:"column:category;not null"`
	Message   string  `gorm:"column:message;not null"`
	DataJSON  *string `gorm:"column:data_json"`
	CreatedAt string  `gorm:"column:created_at;not null;index:idx_events_job_id,priority:2"`
}

func (Event) TableName() string { return "events" }

// Voice mirrors the `voices` table. Mode is always 'clone' today but
// kept as a column for forward-compat.
type Voice struct {
	ID                 string  `gorm:"column:id;primaryKey"`
	Name               string  `gorm:"column:name;not null"`
	Mode               string  `gorm:"column:mode;not null"`
	Speaker            *string `gorm:"column:speaker"`
	ReferenceAudioPath *string `gorm:"column:reference_audio_path"`
	ReferenceText      *string `gorm:"column:reference_text"`
	Language           string  `gorm:"column:language;not null;default:'auto'"`
	Notes              string  `gorm:"column:notes;not null;default:''"`
	ValidationJSON     *string `gorm:"column:validation_json"`
	CreatedAt          string  `gorm:"column:created_at;not null"`
	UpdatedAt          string  `gorm:"column:updated_at;not null"`
}

func (Voice) TableName() string { return "voices" }

// Task mirrors the `tasks` queue table. Status and priority carry the
// partial indexes defined in schema.sql.
type Task struct {
	ID          string  `gorm:"column:id;primaryKey"`
	JobID       string  `gorm:"column:job_id;not null;index:idx_tasks_job,priority:1"`
	Kind        string  `gorm:"column:kind;not null;index:idx_tasks_job,priority:2;index:idx_tasks_subject,priority:2"`
	SubjectID   string  `gorm:"column:subject_id;not null;index:idx_tasks_subject,priority:1"`
	DependsOn   *string `gorm:"column:depends_on"`
	PayloadJSON string  `gorm:"column:payload_json;not null"`
	Priority    int     `gorm:"column:priority;not null;default:100"`
	Status      string  `gorm:"column:status;not null;default:'ready'"`
	ClaimedBy   *string `gorm:"column:claimed_by"`
	ClaimedAt   *string `gorm:"column:claimed_at"`
	LeaseUntil  *string `gorm:"column:lease_until"`
	Attempts    int     `gorm:"column:attempts;not null;default:0"`
	LastError   *string `gorm:"column:last_error"`
	CreatedAt   string  `gorm:"column:created_at;not null"`
	UpdatedAt   string  `gorm:"column:updated_at;not null"`
}

func (Task) TableName() string { return "tasks" }

// Payload renders the JSON payload as a generic map. The legacy API
// exposed this as a method on the value type, so we keep it for
// compatibility.
func (t Task) Payload() map[string]any {
	if t.PayloadJSON == "" {
		return map[string]any{}
	}
	var out map[string]any
	_ = json.Unmarshal([]byte(t.PayloadJSON), &out)
	return out
}

// Book mirrors the `books` table — a persisted uploaded book on the shelf.
type Book struct {
	ID             string  `gorm:"column:id;primaryKey"`
	Title          string  `gorm:"column:title;not null"`
	Author         string  `gorm:"column:author;not null;default:''"`
	Language       string  `gorm:"column:language;not null;default:'auto'"`
	Description    string  `gorm:"column:description;not null;default:''"`
	SourceFilename string  `gorm:"column:source_filename;not null"`
	SourceSHA256   string  `gorm:"column:source_sha256;not null"`
	SourceKind     string  `gorm:"column:source_kind;not null"`
	CoverPath      *string `gorm:"column:cover_path"`
	FilePath       string  `gorm:"column:file_path;not null"`
	ChaptersJSON   string  `gorm:"column:chapters_json;not null"`
	WarningsJSON   string  `gorm:"column:warnings_json;not null;default:'[]'"`
	CreatedAt      string  `gorm:"column:created_at;not null"`
	UpdatedAt      string  `gorm:"column:updated_at;not null"`
}

func (Book) TableName() string { return "books" }

// ModelProfile is the database-backed model catalogue. Active is persisted so
// the UI and controller boot path share one source of truth.
type ModelProfile struct {
	ID              string `gorm:"column:id;primaryKey" json:"id"`
	Name            string `gorm:"column:name;not null" json:"name"`
	Kind            string `gorm:"column:kind;not null;index:idx_model_profiles_active,priority:1" json:"kind"`
	Role            string `gorm:"column:role;not null;index:idx_model_profiles_active,priority:2" json:"role"`
	Provider        string `gorm:"column:provider;not null" json:"provider"`
	Model           string `gorm:"column:model;not null" json:"model"`
	APIURL          string `gorm:"column:api_url;not null" json:"api_url"`
	APIKey          string `gorm:"column:api_key;not null" json:"api_key"`
	FallbackLocal   bool   `gorm:"column:fallback_local;not null" json:"fallback_local"`
	LocalModel      string `gorm:"column:local_model;not null" json:"local_model"`
	LocalURL        string `gorm:"column:local_url;not null" json:"local_url"`
	RequestTemplate string `gorm:"column:request_template;not null" json:"request_template"`
	ResponsePath    string `gorm:"column:response_path;not null" json:"response_path"`
	ExtraHeaders    string `gorm:"column:extra_headers;not null" json:"extra_headers"`
	Active          bool   `gorm:"column:active;not null;index:idx_model_profiles_active,priority:3" json:"active"`
	CreatedAt       string `gorm:"column:created_at;not null" json:"created_at"`
	UpdatedAt       string `gorm:"column:updated_at;not null" json:"updated_at"`
}

func (ModelProfile) TableName() string { return "model_profiles" }

// ModelCatalogState prevents an intentionally emptied catalogue from being
// repopulated by the one-time legacy config migration on the next restart.
type ModelCatalogState struct {
	ID         int    `gorm:"column:id;primaryKey"`
	MigratedAt string `gorm:"column:migrated_at;not null"`
}

func (ModelCatalogState) TableName() string { return "model_catalog_state" }

// RuntimeConfig stores non-bootstrap controller settings as one versioned JSON
// document. A singleton keeps updates atomic and lets the schema evolve with
// Config's backward-compatible JSON decoder.
type RuntimeConfig struct {
	ID          int    `gorm:"column:id;primaryKey"`
	PayloadJSON string `gorm:"column:payload_json;not null"`
	MigratedAt  string `gorm:"column:migrated_at;not null"`
	UpdatedAt   string `gorm:"column:updated_at;not null"`
}

func (RuntimeConfig) TableName() string { return "runtime_config" }

// SchemaMigration mirrors the `schema_migrations` table.
type SchemaMigration struct {
	Version     int     `gorm:"column:version;primaryKey"`
	AppliedAt   string  `gorm:"column:applied_at;not null"`
	Description *string `gorm:"column:description"`
}

func (SchemaMigration) TableName() string { return "schema_migrations" }

// AllModels is the set GORM's AutoMigrate walks. Order matters only
// for foreign-key targets without their own rows (none today).
func AllModels() []any {
	return []any{
		&Job{},
		&Chapter{},
		&Segment{},
		&Output{},
		&Event{},
		&Voice{},
		&Task{},
		&Book{},
		&ModelProfile{},
		&ModelCatalogState{},
		&RuntimeConfig{},
		&SchemaMigration{},
	}
}
