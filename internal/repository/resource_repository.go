package repository

import (
	"errors"

	"agri-api/internal/domain"
)

// ErrResourceHasMovements: resursa are mișcări de stoc, deci unitatea și categoria rămân (T137).
var ErrResourceHasMovements = errors.New("resursa are mișcări de stoc")

// ErrResourceNameTaken: altă resursă are deja numele (indexul unic, T143).
var ErrResourceNameTaken = errors.New("numele resursei e deja folosit")

type ResourceRepository interface {
	GetAll() ([]domain.Resource, error)
	// List aplică filtrul în SQL; CountByCategory numără toate resursele pe categorie.
	List(filter domain.ResourceFilter) ([]domain.Resource, error)
	ListPage(filter domain.ResourceFilter, page *domain.PageRequest) ([]domain.Resource, int, error)
	CountByCategory() (*domain.CategoryCounts, error)
	// Summary calculează cifrele paginii Stocuri (valoare, sub minim, la lucrări, achizițiile lunii).
	Summary() (*domain.StockSummary, error)
	GetByID(id int64) (*domain.Resource, error)
	// Create inserează resursa cu stocul 0 și prețul mediu 0; ambele vin din mișcări (achiziții).
	Create(r *domain.Resource) error
	// Update nu schimbă cantitatea și prețul mediu: ele se modifică doar prin mișcări. Altă
	// unitate sau categorie e refuzată cu ErrResourceHasMovements după prima mișcare (T137).
	Update(id int64, r *domain.Resource) error
	Delete(id int64) error
}
