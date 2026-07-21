package modelcatalog

import (
	"path/filepath"
	"testing"

	"audiobook/backend/internal/config"
	"audiobook/backend/internal/database"
)

func TestMigrateEffectiveDashScopeConfig(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "catalog.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = db.Initialize(); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		TTSBackend: "online", TTSOnlineBackend: "dashscope",
		TTSAPIURL: "https://dashscope.example/v1", TTSAPIModel: "qwen3-tts-flash",
		ASREnabled: false,
	}
	if err = MigrateLegacy(db, cfg); err != nil {
		t.Fatal(err)
	}
	rows, err := db.ListModelProfiles()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Provider != "dashscope" || rows[0].Model != "qwen3-tts-flash" || !rows[0].Active {
		t.Fatalf("unexpected migrated catalogue: %+v", rows)
	}
	resolved, err := ApplyActive(cfg, rows)
	if err != nil {
		t.Fatal(err)
	}
	if resolved.TTSBackend != "online" || resolved.TTSAPIModel != "qwen3-tts-flash" || resolved.ASREnabled {
		t.Fatalf("unexpected resolved config: %+v", resolved)
	}
	// The migration marker must prevent repopulation after intentional deletes.
	if err = db.Model(&database.ModelProfile{}).Where("id = ?", rows[0].ID).Update("active", false).Error; err != nil {
		t.Fatal(err)
	}
	if err = db.DeleteModelProfile(rows[0].ID); err != nil {
		t.Fatal(err)
	}
	if err = MigrateLegacy(db, cfg); err != nil {
		t.Fatal(err)
	}
	rows, err = db.ListModelProfiles()
	if err != nil || len(rows) != 0 {
		t.Fatalf("catalogue was repopulated: %+v %v", rows, err)
	}
}
