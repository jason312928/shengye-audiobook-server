package runtimeconfig

import (
	"path/filepath"
	"strings"
	"testing"

	"audiobook/backend/internal/config"
	"audiobook/backend/internal/database"
)

func TestLoadOrMigrateMovesRuntimeSettingsToDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runtime.sqlite3")
	db, err := database.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = db.Initialize(); err != nil {
		t.Fatal(err)
	}
	legacy := config.Config{
		DatabasePath: path, MaxRetries: 4, TTSWorkerCount: 3,
		TTSBackend: "online", TTSOnlineBackend: "dashscope",
		TTSAPIModel: "qwen3-tts-flash", TTSAPIKey: "secret-not-duplicated",
	}
	first, err := LoadOrMigrate(db, legacy)
	if err != nil {
		t.Fatal(err)
	}
	if first.TTSAPIModel != "qwen3-tts-flash" {
		t.Fatalf("first migration lost effective config: %+v", first)
	}

	var row database.RuntimeConfig
	if err = db.First(&row, "id = 1").Error; err != nil {
		t.Fatal(err)
	}
	if strings.Contains(row.PayloadJSON, "qwen3-tts-flash") || strings.Contains(row.PayloadJSON, "secret-not-duplicated") {
		t.Fatal("model routing was duplicated into runtime_config")
	}
	loaded, err := LoadOrMigrate(db, config.Config{DatabasePath: path})
	if err != nil {
		t.Fatal(err)
	}
	if loaded.MaxRetries != 4 || loaded.TTSWorkerCount != 3 || loaded.TTSBackend != "" {
		t.Fatalf("unexpected database runtime config: %+v", loaded)
	}
}
