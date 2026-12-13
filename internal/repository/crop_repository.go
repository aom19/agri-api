package repository

import (
	"database/sql"
	"errors"

	"agri-api/internal/domain"
)

// ErrHarvestInStock: cultura de pe teren nu se schimbă cât timp recolta ei e înregistrată în stoc (T132).
var ErrHarvestInStock = errors.New("recolta culturii e înregistrată în stoc")

// FieldCropHarvest e starea recoltei unei culturi pe teren, citită sub blocare.
type FieldCropHarvest struct {
	CropID     int64
	Production *float64
	Recorded   float64
}

type CropRepository interface {
	GetSeasons() ([]domain.Season, error)
	ListSeasons(page *domain.PageRequest) ([]domain.Season, int, error)
	GetSeasonByID(id int64) (*domain.Season, error)
	GetActiveOrLatestSeason() (*domain.Season, error)
	CreateSeason(season *domain.Season) error
	UpdateSeason(id int64, season *domain.Season) error
	DeleteSeason(id int64) error

	GetCrops() ([]domain.Crop, error)
	ListCrops(page *domain.PageRequest) ([]domain.Crop, int, error)
	GetCropByID(id int64) (*domain.Crop, error)
	CreateCrop(crop *domain.Crop) error
	UpdateCrop(id int64, crop *domain.Crop) error
	DeleteCrop(id int64) error

	ListFieldCrops(filter domain.FieldCropFilter) ([]domain.FieldCrop, error)
	ListFieldCropsPage(filter domain.FieldCropFilter, page *domain.PageRequest) ([]domain.FieldCrop, int, error)
	GetFieldCropByID(id int64) (*domain.FieldCrop, error)
	CreateFieldCrop(item *domain.FieldCrop) error
	UpdateFieldCrop(id int64, item *domain.FieldCrop) error
	DeleteFieldCrop(id int64) error

	// Cultura deschisă pe teren: cel mult una; lucrările noi merg implicit la ea.
	GetOpenFieldCrop(fieldID string) (*domain.FieldCrop, error)
	CloseFieldCrop(tx *sql.Tx, id int64, input domain.FieldCropClose) error
	ReopenFieldCrop(id int64) error

	// Recolta.
	LockFieldCropHarvest(tx *sql.Tx, fieldCropID int64) (*FieldCropHarvest, error)
	EnsureHarvestResource(tx *sql.Tx, crop *domain.Crop) (int64, error)
	MarkHarvestRecorded(tx *sql.Tx, fieldCropID int64, quantity float64) error
}

type WeatherSnapshotRepository interface {
	Insert(snapshot *domain.WeatherSnapshot) (bool, error)
	GetDailyAggregates(filter domain.ReportFilter) ([]domain.WeatherDailyAggregate, error)
	GetLatestPerField() ([]domain.WeatherSnapshot, error)
	CountInPeriod(filter domain.ReportFilter) (int, int, error)
}
