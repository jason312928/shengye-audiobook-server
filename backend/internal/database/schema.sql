-- Audiobook single source of schema truth.
-- Controller (Go) owns DDL; Python worker reads this file as a reference only
-- and never executes CREATE TABLE itself.

CREATE TABLE IF NOT EXISTS jobs (
  id                          TEXT PRIMARY KEY,
  status                      TEXT NOT NULL,
  source_filename             TEXT NOT NULL,
  source_sha256               TEXT NOT NULL,
  source_kind                 TEXT NOT NULL,
  title                       TEXT NOT NULL,
  author                      TEXT NOT NULL DEFAULT '',
  language                    TEXT NOT NULL DEFAULT 'auto',
  description                 TEXT NOT NULL DEFAULT '',
  cover_path                  TEXT,
  options_json                TEXT NOT NULL,
  work_dir                    TEXT NOT NULL,
  created_at                  TEXT NOT NULL,
  updated_at                  TEXT NOT NULL,
  started_at                  TEXT,
  finished_at                 TEXT,
  error                       TEXT,
  retry_count                 INTEGER NOT NULL DEFAULT 0,
  generated_duration_seconds  REAL    NOT NULL DEFAULT 0,
  generation_seconds          REAL    NOT NULL DEFAULT 0,
  model_load_seconds          REAL    NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_jobs_status_created ON jobs(status, created_at);

CREATE TABLE IF NOT EXISTS chapters (
  id                TEXT PRIMARY KEY,
  job_id            TEXT NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
  position          INTEGER NOT NULL,
  title             TEXT NOT NULL,
  href              TEXT,
  included          INTEGER NOT NULL DEFAULT 1,
  raw_path          TEXT NOT NULL,
  normalized_path   TEXT NOT NULL,
  status            TEXT NOT NULL DEFAULT 'pending',
  output_path       TEXT,
  duration_seconds  REAL    NOT NULL DEFAULT 0,
  UNIQUE(job_id, position)
);
CREATE INDEX IF NOT EXISTS idx_chapters_job_id ON chapters(job_id);

CREATE TABLE IF NOT EXISTS segments (
  id                  TEXT PRIMARY KEY,
  job_id              TEXT NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
  chapter_id          TEXT NOT NULL REFERENCES chapters(id) ON DELETE CASCADE,
  position            INTEGER NOT NULL,
  global_position     INTEGER NOT NULL,
  source_text         TEXT NOT NULL,
  model_text          TEXT NOT NULL,
  pause_after_ms      INTEGER NOT NULL DEFAULT 0,
  input_hash          TEXT NOT NULL,
  status              TEXT NOT NULL DEFAULT 'pending',
  attempts            INTEGER NOT NULL DEFAULT 0,
  audio_path          TEXT,
  duration_seconds    REAL    NOT NULL DEFAULT 0,
  generation_seconds  REAL    NOT NULL DEFAULT 0,
  validation_json     TEXT,
  asr_text            TEXT,
  similarity          REAL,
  error               TEXT,
  updated_at          TEXT NOT NULL,
  UNIQUE(job_id, global_position)
);
CREATE INDEX IF NOT EXISTS idx_segments_job_status_pos ON segments(job_id, status, global_position);
CREATE INDEX IF NOT EXISTS idx_segments_hash_status   ON segments(input_hash, status);
CREATE INDEX IF NOT EXISTS idx_segments_chapter_id    ON segments(chapter_id);

CREATE TABLE IF NOT EXISTS outputs (
  id                TEXT PRIMARY KEY,
  job_id            TEXT NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
  format            TEXT NOT NULL,
  path              TEXT NOT NULL,
  size_bytes        INTEGER NOT NULL,
  duration_seconds  REAL    NOT NULL,
  codec             TEXT NOT NULL,
  bitrate           INTEGER,
  sample_rate       INTEGER,
  channels          INTEGER,
  chapter_count     INTEGER NOT NULL,
  report_path       TEXT,
  created_at        TEXT NOT NULL,
  UNIQUE(job_id, format)
);

CREATE TABLE IF NOT EXISTS events (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  job_id      TEXT REFERENCES jobs(id) ON DELETE CASCADE,
  level       TEXT NOT NULL,
  category    TEXT NOT NULL,
  message     TEXT NOT NULL,
  data_json   TEXT,
  created_at  TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_events_job_id ON events(job_id, id);

CREATE TABLE IF NOT EXISTS voices (
  id                    TEXT PRIMARY KEY,
  name                  TEXT NOT NULL,
  mode                  TEXT NOT NULL,
  speaker               TEXT,
  reference_audio_path  TEXT,
  reference_text        TEXT,
  language              TEXT NOT NULL DEFAULT 'auto',
  notes                 TEXT NOT NULL DEFAULT '',
  validation_json       TEXT,
  created_at            TEXT NOT NULL,
  updated_at            TEXT NOT NULL
);

-- Tasks table: unified work queue consumed by every driver type.
-- Replaces the implicit "claim next segment" polling contract.
CREATE TABLE IF NOT EXISTS tasks (
  id            TEXT PRIMARY KEY,
  job_id        TEXT NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
  kind          TEXT NOT NULL,            -- generate | validate_small | validate_medium | assemble
  subject_id    TEXT NOT NULL,            -- segment_id or job_id
  depends_on    TEXT REFERENCES tasks(id) ON DELETE SET NULL,
  payload_json  TEXT NOT NULL,
  priority      INTEGER NOT NULL DEFAULT 100,
  status        TEXT NOT NULL DEFAULT 'ready',  -- ready | claimed | done | failed | cancelled
  claimed_by    TEXT,
  claimed_at    TEXT,
  lease_until   TEXT,
  attempts      INTEGER NOT NULL DEFAULT 0,
  last_error    TEXT,
  created_at    TEXT NOT NULL,
  updated_at    TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_tasks_ready  ON tasks(status, priority DESC, created_at) WHERE status = 'ready';
CREATE INDEX IF NOT EXISTS idx_tasks_lease  ON tasks(lease_until) WHERE status = 'claimed';
CREATE INDEX IF NOT EXISTS idx_tasks_job    ON tasks(job_id, kind);
CREATE INDEX IF NOT EXISTS idx_tasks_subject ON tasks(subject_id, kind);

-- Bookshelf: persists uploaded books so the user can upload once and reuse across jobs.
CREATE TABLE IF NOT EXISTS books (
  id                TEXT PRIMARY KEY,
  title             TEXT NOT NULL,
  author            TEXT NOT NULL DEFAULT '',
  language          TEXT NOT NULL DEFAULT 'auto',
  description       TEXT NOT NULL DEFAULT '',
  source_filename   TEXT NOT NULL,
  source_sha256     TEXT NOT NULL,
  source_kind       TEXT NOT NULL,
  cover_path        TEXT,
  file_path         TEXT NOT NULL,
  chapters_json     TEXT NOT NULL,
  warnings_json     TEXT NOT NULL DEFAULT '[]',
  created_at        TEXT NOT NULL,
  updated_at        TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_books_created ON books(created_at);

CREATE TABLE IF NOT EXISTS model_profiles (
  id                TEXT PRIMARY KEY,
  name              TEXT NOT NULL,
  kind              TEXT NOT NULL,
  role              TEXT NOT NULL,
  provider          TEXT NOT NULL,
  model             TEXT NOT NULL,
  api_url           TEXT NOT NULL DEFAULT '',
  api_key           TEXT NOT NULL DEFAULT '',
  fallback_local    INTEGER NOT NULL DEFAULT 0,
  local_model       TEXT NOT NULL DEFAULT '',
  local_url         TEXT NOT NULL DEFAULT '',
  request_template  TEXT NOT NULL DEFAULT '',
  response_path     TEXT NOT NULL DEFAULT '',
  extra_headers     TEXT NOT NULL DEFAULT '',
  active            INTEGER NOT NULL DEFAULT 0,
  created_at        TEXT NOT NULL,
  updated_at        TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_model_profiles_active ON model_profiles(kind, role, active);

CREATE TABLE IF NOT EXISTS model_catalog_state (
  id          INTEGER PRIMARY KEY,
  migrated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS runtime_config (
  id           INTEGER PRIMARY KEY,
  payload_json TEXT NOT NULL,
  migrated_at  TEXT NOT NULL,
  updated_at   TEXT NOT NULL
);

-- Schema version tracking; Controller bumps this on every DDL change.
CREATE TABLE IF NOT EXISTS schema_migrations (
  version     INTEGER PRIMARY KEY,
  applied_at  TEXT NOT NULL,
  description TEXT
);
