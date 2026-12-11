package repository

import (
	"errors"

	"agri-api/internal/domain"
)

type FieldRepository interface {
	Create(field *domain.Field) error
	GetAll() ([]domain.Field, error)
	// List: filtre, ordine și paginare opțională; întoarce și totalul și suprafața totală filtrată.
	List(filter domain.FieldFilter, page *domain.PageRequest) ([]domain.Field, int, float64, error)
	GetByID(id string) (*domain.Field, error)
	Update(id string, field *domain.Field) error
	Delete(id string) error
	// CreateMany creează terenurile într-o singură tranzacție (importul, T75).
	CreateMany(fields []domain.Field) error
	// ExistingCadastralNumbers întoarce numerele cadastrale din listă folosite de terenuri existente.
	ExistingCadastralNumbers(numbers []string) ([]string, error)
	// ExistingNames întoarce numele terenurilor active care se potrivesc cu cele date, fără
	// diferențe de majuscule sau spații la capete (T106); exceptID e terenul editat ("" la creare).
	ExistingNames(names []string, exceptID string) ([]string, error)
}

// ErrFieldNameTaken: alt teren activ are deja numele (indexul unic, la două salvări simultane).
var ErrFieldNameTaken = errors.New("numele terenului e deja folosit")
