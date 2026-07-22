package runtimeconfig

import (
	"context"
	"fmt"
	"strings"

	"audiobook/backend/internal/config"
	"audiobook/backend/internal/database"

	"gorm.io/gorm"
)

// MigrateLegacy imports the effective legacy configuration exactly once. The
// effective Config already includes environment overrides, so a DashScope
// deployment is migrated as DashScope rather than as YAML's local defaults.
func MigrateLegacy(db *database.DB, cfg config.Config) error {
	return db.WithTx(context.Background(), func(tx *gorm.DB) error {
		var count int64
		if err := tx.Model(&database.ModelCatalogState{}).Where("id = 1").Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return nil
		}
		for _, profile := range legacyProfiles(cfg) {
			if err := tx.Create(&profile).Error; err != nil {
				return err
			}
		}
		return tx.Create(&database.ModelCatalogState{ID: 1, MigratedAt: database.Now()}).Error
	})
}

func legacyProfiles(cfg config.Config) []database.ModelProfile {
	profiles := make([]database.ModelProfile, 0, 5)
	appendProfile := func(profile database.ModelProfile) {
		profile.ID = database.NewID()
		profile.Active = true
		profile.CreatedAt, profile.UpdatedAt = database.Now(), database.Now()
		profiles = append(profiles, profile)
	}
	if cfg.TTSBackend == "online" || cfg.TTSBackend == "auto" {
		appendProfile(database.ModelProfile{
			Name: providerName(cfg.TTSOnlineBackend, "TTS"), Kind: "tts", Role: "preset",
			Provider: cfg.TTSOnlineBackend, Model: cfg.TTSAPIModel,
			APIURL: cfg.TTSAPIURL, APIKey: cfg.TTSAPIKey,
			FallbackLocal: cfg.TTSBackend == "auto", LocalModel: cfg.TTSModelPreset, LocalURL: cfg.TTSLocalURL,
			RequestTemplate: cfg.TTSAPIRequestTemplate, ResponsePath: cfg.TTSAPIResponsePath,
			ExtraHeaders: cfg.TTSAPIExtraHeaders,
		})
	} else if cfg.TTSBackend == "local" {
		for _, item := range []struct{ role, name, model string }{
			{"preset", "TTS 预设声音", cfg.TTSModelPreset},
			{"clone", "TTS 声音克隆", cfg.TTSModelClone},
			{"design", "TTS 声音设计", cfg.TTSModelDesign},
		} {
			appendProfile(database.ModelProfile{Name: item.name, Kind: "tts", Role: item.role, Provider: "local", Model: item.model, LocalURL: cfg.TTSLocalURL})
		}
	}
	if !cfg.ASREnabled {
		return profiles
	}
	if cfg.ASRBackend == "online" || cfg.ASRBackend == "auto" {
		appendProfile(database.ModelProfile{
			Name: providerName(cfg.ASROnlineBackend, "ASR"), Kind: "asr", Role: "small",
			Provider: cfg.ASROnlineBackend, Model: cfg.ASRAPIModel,
			APIURL: cfg.ASRAPIURL, APIKey: cfg.ASRAPIKey,
			FallbackLocal: cfg.ASRBackend == "auto", LocalModel: cfg.ASRModel, LocalURL: cfg.ASRLocalURL,
			RequestTemplate: cfg.ASRAPIRequestTemplate, ResponsePath: cfg.ASRAPIResponsePath,
			ExtraHeaders: cfg.ASRAPIExtraHeaders,
		})
	} else if cfg.ASRBackend == "local" {
		appendProfile(database.ModelProfile{Name: "ASR 快速复核", Kind: "asr", Role: "small", Provider: "local", Model: cfg.ASRModel, LocalURL: cfg.ASRLocalURL})
		appendProfile(database.ModelProfile{Name: "ASR 深度复核", Kind: "asr", Role: "medium", Provider: "local", Model: cfg.ASRModelMedium, LocalURL: cfg.ASRLocalURL})
	}
	return profiles
}

func providerName(provider, kind string) string {
	if provider == "dashscope" {
		return "DashScope " + kind
	}
	if provider == "openai" {
		return "OpenAI " + kind
	}
	return strings.ToUpper(provider) + " " + kind
}

// ApplyActive projects database state onto the existing dispatcher Config.
// This keeps the mature workers intact while removing model routing from YAML.
func ApplyActive(cfg config.Config, profiles []database.ModelProfile) (config.Config, error) {
	cfg.TTSBackend = ""
	cfg.ASREnabled = false
	for _, profile := range profiles {
		if !profile.Active {
			continue
		}
		if profile.Kind == "tts" {
			applyTTS(&cfg, profile)
		} else if profile.Kind == "asr" {
			applyASR(&cfg, profile)
		}
	}
	if cfg.TTSBackend == "" {
		return cfg, fmt.Errorf("数据库中没有启用的 TTS 模型")
	}
	return cfg, nil
}

func applyTTS(cfg *config.Config, p database.ModelProfile) {
	if p.Provider == "local" {
		cfg.TTSBackend = "local"
		if p.LocalURL != "" {
			cfg.TTSLocalURL = p.LocalURL
		}
		switch p.Role {
		case "preset":
			cfg.TTSModelPreset = p.Model
		case "clone":
			cfg.TTSModelClone = p.Model
		case "design":
			cfg.TTSModelDesign = p.Model
		}
		return
	}
	cfg.TTSBackend = "online"
	if p.FallbackLocal {
		cfg.TTSBackend = "auto"
	}
	cfg.TTSOnlineBackend, cfg.TTSAPIURL, cfg.TTSAPIKey, cfg.TTSAPIModel = p.Provider, p.APIURL, p.APIKey, p.Model
	cfg.TTSAPIRequestTemplate, cfg.TTSAPIResponsePath, cfg.TTSAPIExtraHeaders = p.RequestTemplate, p.ResponsePath, p.ExtraHeaders
	if p.LocalURL != "" {
		cfg.TTSLocalURL = p.LocalURL
	}
	if p.FallbackLocal && p.LocalModel != "" {
		switch p.Role {
		case "preset":
			cfg.TTSModelPreset = p.LocalModel
		case "clone":
			cfg.TTSModelClone = p.LocalModel
		case "design":
			cfg.TTSModelDesign = p.LocalModel
		}
	}
}

func applyASR(cfg *config.Config, p database.ModelProfile) {
	cfg.ASREnabled = true
	if p.Provider == "local" {
		cfg.ASRBackend = "local"
		if p.LocalURL != "" {
			cfg.ASRLocalURL = p.LocalURL
		}
		if p.Role == "medium" {
			cfg.ASRModelMedium = p.Model
		} else {
			cfg.ASRModel = p.Model
		}
		return
	}
	cfg.ASRBackend = "online"
	if p.FallbackLocal {
		cfg.ASRBackend = "auto"
	}
	cfg.ASROnlineBackend, cfg.ASRAPIURL, cfg.ASRAPIKey, cfg.ASRAPIModel = p.Provider, p.APIURL, p.APIKey, p.Model
	cfg.ASRAPIRequestTemplate, cfg.ASRAPIResponsePath, cfg.ASRAPIExtraHeaders = p.RequestTemplate, p.ResponsePath, p.ExtraHeaders
	if p.LocalURL != "" {
		cfg.ASRLocalURL = p.LocalURL
	}
	if p.FallbackLocal && p.LocalModel != "" {
		if p.Role == "medium" {
			cfg.ASRModelMedium = p.LocalModel
		} else {
			cfg.ASRModel = p.LocalModel
		}
	}
}
