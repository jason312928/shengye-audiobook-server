package database

import (
	"path/filepath"
	"testing"
)

func TestInitializeMigratesLegacyChapterAndSegmentDefaults(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "legacy.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	legacy := []string{
		`CREATE TABLE jobs (id TEXT PRIMARY KEY, status TEXT NOT NULL, source_filename TEXT NOT NULL, source_sha256 TEXT NOT NULL, source_kind TEXT NOT NULL, title TEXT NOT NULL, author TEXT NOT NULL, language TEXT NOT NULL, description TEXT NOT NULL, cover_path TEXT, options_json TEXT NOT NULL, work_dir TEXT NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL, started_at TEXT, finished_at TEXT, error TEXT, retry_count INTEGER NOT NULL, generated_duration_seconds REAL NOT NULL, generation_seconds REAL NOT NULL, model_load_seconds REAL NOT NULL)`,
		`CREATE TABLE chapters (id TEXT PRIMARY KEY, job_id TEXT NOT NULL REFERENCES jobs(id) ON DELETE CASCADE, position INTEGER NOT NULL, title TEXT NOT NULL, href TEXT, included INTEGER NOT NULL DEFAULT 1, raw_path TEXT NOT NULL, normalized_path TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'pending', output_path TEXT, duration_seconds REAL NOT NULL DEFAULT 0, UNIQUE(job_id, position))`,
		`CREATE TABLE segments (id TEXT PRIMARY KEY, job_id TEXT NOT NULL REFERENCES jobs(id) ON DELETE CASCADE, chapter_id TEXT NOT NULL REFERENCES chapters(id) ON DELETE CASCADE, position INTEGER NOT NULL, global_position INTEGER NOT NULL, source_text TEXT NOT NULL, model_text TEXT NOT NULL, pause_after_ms INTEGER NOT NULL DEFAULT 0, input_hash TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'pending', attempts INTEGER NOT NULL DEFAULT 0, audio_path TEXT, duration_seconds REAL NOT NULL DEFAULT 0, generation_seconds REAL NOT NULL DEFAULT 0, validation_json TEXT, asr_text TEXT, similarity REAL, error TEXT, updated_at TEXT NOT NULL, UNIQUE(job_id, global_position))`,
	}
	for _, statement := range legacy {
		if err = db.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}

	if err = db.Initialize(); err != nil {
		t.Fatalf("Initialize() must preserve and migrate the legacy schema: %v", err)
	}
	for _, table := range []string{"tasks", "drivers", "books", "schema_migrations"} {
		if !db.Migrator().HasTable(table) {
			t.Errorf("expected migrated table %q", table)
		}
	}
}
