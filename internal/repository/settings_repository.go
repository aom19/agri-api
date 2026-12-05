package repository

import "agri-api/internal/domain"

// SettingsRepository citește și scrie rândul unic din farm_settings (T74).
type SettingsRepository interface {
	// Get întoarce setările salvate, fără locațiile efective (le calculează usecase.SettingsService).
	Get() (*domain.FarmSettings, error)
	Update(input domain.FarmSettingsInput, updatedBy *int64) error
}
