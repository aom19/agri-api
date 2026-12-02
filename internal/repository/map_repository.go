package repository

import (
	"time"

	"agri-api/internal/domain"
)

// MapRepository citește datele hărții (/map). Stările, zilele și sumarul se calculează în
// usecase.MapService; repository-ul întoarce doar rândurile.
type MapRepository interface {
	// ListFields întoarce terenurile active care au geometrie.
	ListFields() ([]domain.MapField, error)
	// GetField întoarce un teren activ; nil dacă nu există.
	GetField(id string) (*domain.MapField, error)
	// ListSeasonFieldCrops întoarce cultura curentă a fiecărui teren din sezon.
	ListSeasonFieldCrops(seasonID int64) ([]domain.MapFieldCrop, error)
	// ListLastWorks întoarce ultima lucrare începută sau finalizată pe fiecare teren, până la
	// `until` (exclusiv) când e dat: pentru un sezon încheiat, ultima lucrare din sezon.
	ListLastWorks(until *time.Time) ([]domain.MapLastWork, error)
	// ListStageOperations întoarce, pentru fiecare teren, lucrarea în desfășurare începută cel mai
	// recent, ultima finalizată și următoarea planificată (cel mult una din fiecare).
	ListStageOperations() ([]domain.MapStageOperation, error)
	// ListFieldWorks întoarce ultimele `limit` lucrări neanulate ale terenului, cu resursele consumate.
	ListFieldWorks(fieldID string, limit int) ([]domain.MapFieldWork, error)
}
