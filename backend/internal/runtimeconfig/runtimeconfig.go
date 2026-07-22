package runtimeconfig

import (
	"encoding/json"
	"errors"
	"fmt"

	"audiobook/backend/internal/config"
	"audiobook/backend/internal/database"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const singletonID = 1

// LoadOrMigrate returns database-owned runtime settings. On first boot it
// imports the effective legacy configuration (including environment overrides)
// and immediately stores a routing-free snapshot; model routing is migrated by
// MigrateLegacy and overlaid afterwards.
func LoadOrMigrate(db *database.DB, legacy config.Config) (config.Config, error) {
	var row database.RuntimeConfig
	err := db.First(&row, "id = ?", singletonID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		if err = Save(db, legacy); err != nil {
			return config.Config{}, err
		}
		return legacy, nil
	}
	if err != nil {
		return config.Config{}, err
	}
	var cfg config.Config
	if err = json.Unmarshal([]byte(row.PayloadJSON), &cfg); err != nil {
		return config.Config{}, fmt.Errorf("decode runtime config: %w", err)
	}
	// Bootstrap fields must describe the process before SQLite can be opened;
	// they therefore remain owned by the tiny YAML/env layer.
	cfg.Host, cfg.Port = legacy.Host, legacy.Port
	cfg.DataDir, cfg.DatabasePath = legacy.DataDir, legacy.DatabasePath
	cfg.StaticDir = legacy.StaticDir
	cfg.SetConfigPath(legacy.ConfigPath())
	return cfg, nil
}

func Save(db *database.DB, cfg config.Config) error {
	persisted := withoutModelRouting(cfg)
	payload, err := json.Marshal(persisted)
	if err != nil {
		return fmt.Errorf("encode runtime config: %w", err)
	}
	ts := database.Now()
	row := database.RuntimeConfig{ID: singletonID, PayloadJSON: string(payload), MigratedAt: ts, UpdatedAt: ts}
	return db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		DoUpdates: clause.Assignments(map[string]any{"payload_json": row.PayloadJSON, "updated_at": ts}),
	}).Create(&row).Error
}

func withoutModelRouting(cfg config.Config) config.Config {
	cfg.Host, cfg.Port = "", 0
	cfg.DataDir, cfg.DatabasePath, cfg.StaticDir = "", "", ""
	cfg.TTSBackend, cfg.TTSOnlineBackend = "", ""
	cfg.TTSModelPreset, cfg.TTSModelClone, cfg.TTSModelDesign = "", "", ""
	cfg.TTSAPIURL, cfg.TTSAPIKey, cfg.TTSAPIModel = "", "", ""
	cfg.TTSAPIRequestTemplate, cfg.TTSAPIResponsePath, cfg.TTSAPIExtraHeaders = "", "", ""
	cfg.TTSLocalURL = ""
	cfg.ASREnabled, cfg.ASRBackend, cfg.ASROnlineBackend = false, "", ""
	cfg.ASRModel, cfg.ASRModelMedium = "", ""
	cfg.ASRAPIURL, cfg.ASRAPIKey, cfg.ASRAPIModel = "", "", ""
	cfg.ASRAPIRequestTemplate, cfg.ASRAPIResponsePath, cfg.ASRAPIExtraHeaders = "", "", ""
	cfg.ASRLocalURL = ""
	return cfg
}
