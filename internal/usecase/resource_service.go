package usecase

import (
	"agri-api/internal/domain"
	"agri-api/internal/repository"
	"errors"
	"fmt"
	"strings"
)

var (
	ErrResourceNotFound = errors.New("resource not found")
	// ErrResourceLocked: unitatea și categoria se fixează la prima mișcare de stoc (T137).
	ErrResourceLocked = errors.New("unitatea și categoria nu se mai pot schimba, pentru că resursa are mișcări de stoc; creează o resursă nouă")
)

// ResourceNameTakenError: altă resursă are deja numele, fără diferențe de majuscule sau spații (T143).
type ResourceNameTakenError struct{ Name string }

func (e *ResourceNameTakenError) Error() string {
	return fmt.Sprintf("Există deja o resursă cu numele „%s”.", e.Name)
}

// resourceSaveError traduce refuzurile bazei de date la salvare în erori clare.
func resourceSaveError(err error, name string) error {
	switch {
	case errors.Is(err, repository.ErrResourceHasMovements):
		return ErrResourceLocked
	case errors.Is(err, repository.ErrResourceNameTaken):
		return &ResourceNameTakenError{Name: name}
	}
	return err
}

// ResourceService gestionează resursele. Cantitatea și prețul mediu nu se editează aici: se
// modifică doar prin mișcări de stoc (achiziții, consumuri, inventar), astfel încât suma
// mișcărilor unei resurse să fie egală cu stocul ei curent.
type ResourceService struct {
	resourceRepo repository.ResourceRepository
}

func NewResourceService(resourceRepo repository.ResourceRepository) *ResourceService {
	return &ResourceService{resourceRepo: resourceRepo}
}

func (s *ResourceService) GetResources() ([]domain.Resource, error) {
	return s.resourceRepo.GetAll()
}

// ListResources filtrează în SQL după categorie și text; fără criterii e echivalent cu GetResources.
func (s *ResourceService) ListResources(filter domain.ResourceFilter) ([]domain.Resource, error) {
	return s.resourceRepo.List(filter)
}

// StockSummary dă cifrele de sus ale paginii Stocuri.
func (s *ResourceService) StockSummary() (*domain.StockSummary, error) {
	return s.resourceRepo.Summary()
}

func (s *ResourceService) ResourceCategoryCounts() (*domain.CategoryCounts, error) {
	return s.resourceRepo.CountByCategory()
}

// ListResourcesPage filtrează în SQL; cu page, doar pagina cerută și totalul.
func (s *ResourceService) ListResourcesPage(filter domain.ResourceFilter, page *domain.PageRequest) ([]domain.Resource, int, error) {
	return s.resourceRepo.ListPage(filter, page)
}

func (s *ResourceService) GetResourceByID(id int64) (*domain.Resource, error) {
	if id <= 0 {
		return nil, errors.New("invalid resource id")
	}
	return s.resourceRepo.GetByID(id)
}

// CreateResource creează resursa fără stoc: cantitatea și prețul mediu vin din prima achiziție
// (sau dintr-un inventar).
func (s *ResourceService) CreateResource(input *domain.Resource) (*domain.Resource, error) {
	if err := s.validateResourceInput(input, ""); err != nil {
		return nil, err
	}
	res := &domain.Resource{
		Name:            input.Name,
		Category:        input.Category,
		Unit:            input.Unit,
		MinimumQuantity: input.MinimumQuantity,
		Notes:           input.Notes,
	}
	if err := s.resourceRepo.Create(res); err != nil {
		return nil, resourceSaveError(err, res.Name)
	}
	return s.resourceRepo.GetByID(res.ID)
}

// UpdateResource schimbă datele resursei și pragul minim. Cantitatea nu se editează direct:
// corecțiile se fac prin mișcări (ajustare de inventar).
func (s *ResourceService) UpdateResource(id int64, input *domain.Resource) (*domain.Resource, error) {
	if id <= 0 {
		return nil, errors.New("invalid resource id")
	}
	if input == nil {
		return nil, errors.New("resource payload is required")
	}

	existing, err := s.resourceRepo.GetByID(id)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, ErrResourceNotFound
	}
	if err := s.validateResourceInput(input, existing.Unit); err != nil {
		return nil, err
	}

	existing.Name = input.Name
	existing.Category = input.Category
	existing.Unit = input.Unit
	existing.MinimumQuantity = input.MinimumQuantity
	existing.Notes = input.Notes

	if err := s.resourceRepo.Update(id, existing); err != nil {
		return nil, resourceSaveError(err, existing.Name)
	}

	return s.resourceRepo.GetByID(id)
}

func (s *ResourceService) DeleteResource(id int64) error {
	if id <= 0 {
		return errors.New("invalid resource id")
	}

	existing, err := s.resourceRepo.GetByID(id)
	if err != nil {
		return err
	}
	if existing == nil {
		return ErrResourceNotFound
	}

	return s.resourceRepo.Delete(id)
}

// validateResourceInput cere o unitate din listă; o resursă mai veche își poate păstra unitatea ei
// (currentUnit, de exemplu „sac”), chiar dacă nu e în listă.
func (s *ResourceService) validateResourceInput(input *domain.Resource, currentUnit string) error {
	if input == nil {
		return errors.New("resource payload is required")
	}
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" {
		return errors.New("name is required")
	}
	if !input.Category.IsValid() {
		return errors.New("category is invalid")
	}
	if !domain.IsValidResourceUnit(input.Unit) && (currentUnit == "" || input.Unit != currentUnit) {
		return fmt.Errorf("unit must be one of %s", strings.Join(domain.ResourceUnits, ", "))
	}
	if input.MinimumQuantity < 0 {
		return errors.New("minimum_quantity must be greater than or equal to 0")
	}
	return nil
}
