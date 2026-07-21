package database

import (
	"errors"
	"fmt"

	"gorm.io/gorm"
)

func (d *DB) ListModelProfiles() ([]ModelProfile, error) {
	var rows []ModelProfile
	err := d.DB.Order("kind, role, created_at").Find(&rows).Error
	return rows, err
}

func (d *DB) CreateModelProfile(profile *ModelProfile) error {
	if profile.ID == "" {
		profile.ID = NewID()
	}
	ts := now()
	profile.CreatedAt, profile.UpdatedAt = ts, ts
	return d.DB.Create(profile).Error
}

func (d *DB) UpdateModelProfile(profile ModelProfile) error {
	profile.UpdatedAt = now()
	updates := map[string]any{
		"name": profile.Name, "kind": profile.Kind, "role": profile.Role,
		"provider": profile.Provider, "model": profile.Model,
		"api_url": profile.APIURL, "api_key": profile.APIKey,
		"fallback_local": profile.FallbackLocal, "local_model": profile.LocalModel,
		"local_url": profile.LocalURL, "request_template": profile.RequestTemplate,
		"response_path": profile.ResponsePath, "extra_headers": profile.ExtraHeaders,
		"updated_at": profile.UpdatedAt,
	}
	res := d.DB.Model(&ModelProfile{}).Where("id = ?", profile.ID).Updates(updates)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (d *DB) DeleteModelProfile(id string) error {
	var profile ModelProfile
	if err := d.DB.First(&profile, "id = ?", id).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if profile.Active {
		return fmt.Errorf("%w: 请先启用同用途的其他模型，再删除当前模型", ErrConflict)
	}
	res := d.DB.Delete(&ModelProfile{}, "id = ?", id)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// ActivateModelProfile makes a single route authoritative for each capability.
// This mirrors the current dispatcher graph: one TTS route and one ASR route
// are constructed at controller startup.
func (d *DB) ActivateModelProfile(id string) error {
	return d.DB.Transaction(func(tx *gorm.DB) error {
		var profile ModelProfile
		if err := tx.First(&profile, "id = ?", id).Error; errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if err := tx.Model(&ModelProfile{}).Where("kind = ?", profile.Kind).Update("active", false).Error; err != nil {
			return err
		}
		return tx.Model(&ModelProfile{}).Where("id = ?", id).Updates(map[string]any{
			"active": true, "updated_at": now(),
		}).Error
	})
}
