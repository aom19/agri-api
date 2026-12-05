package usecase

import (
	"agri-api/internal/domain"
	"agri-api/internal/repository"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

var (
	ErrResourceNotFound = errors.New("resource not found")
)

// ResourceService gestionează resursele și stocul lor. Cantitatea se modifică doar prin mișcări,
// astfel încât suma mișcărilor unei resurse să fie egală cu stocul ei curent.
type ResourceService struct {
	db           *sql.DB
	resourceRepo repository.ResourceRepository
	movements    repository.StockMovementRepository
}

func NewResourceService(
	db *sql.DB,
	resourceRepo repository.ResourceRepository,
	movements repository.StockMovementRepository,
) *ResourceService {
	return &ResourceService{
		db:           db,
		resourceRepo: resourceRepo,
		movements:    movements,
	}
}

func (s *ResourceService) GetResources() ([]domain.Resource, error) {
	return s.resourceRepo.GetAll()
}

// ListResources filtrează în SQL după categorie și text; fără criterii e echivalent cu GetResources.
func (s *ResourceService) ListResources(filter domain.ResourceFilter) ([]domain.Resource, error) {
	return s.resourceRepo.List(filter)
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

// CreateResource creează resursa cu stocul ei. Cantitatea inițială, dacă există, se înregistrează
// ca ajustare de inventar, în aceeași tranzacție.
func (s *ResourceService) CreateResource(input *domain.Resource, actorID *int64) (*domain.Resource, error) {
	if err := s.validateResourceInput(input); err != nil {
		return nil, err
	}
	if input.Quantity < 0 {
		return nil, errors.New("quantity must be greater than or equal to 0")
	}

	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	res := &domain.Resource{
		Name:            input.Name,
		Category:        input.Category,
		Unit:            input.Unit,
		PricePerUnit:    input.PricePerUnit,
		MinimumQuantity: input.MinimumQuantity,
		Notes:           input.Notes,
	}
	if err := s.resourceRepo.Create(tx, res); err != nil {
		return nil, err
	}
	if input.Quantity > 0 {
		lock, err := s.movements.LockStock(tx, res.ID)
		if err != nil {
			return nil, err
		}
		if lock == nil {
			return nil, ErrResourceNotFound
		}
		movement, err := buildMovement(lock, domain.StockMovementAdjustment, input.Quantity, nil, nil, "Stoc inițial", actorID)
		if err != nil {
			return nil, err
		}
		if err := s.movements.ApplyMovement(tx, movement); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	return s.resourceRepo.GetByID(res.ID)
}

// UpdateResource schimbă datele resursei și pragul minim. Cantitatea nu se editează direct:
// corecțiile se fac prin mișcări (ajustare de inventar).
func (s *ResourceService) UpdateResource(id int64, input *domain.Resource) (*domain.Resource, error) {
	if id <= 0 {
		return nil, errors.New("invalid resource id")
	}
	if err := s.validateResourceInput(input); err != nil {
		return nil, err
	}

	existing, err := s.resourceRepo.GetByID(id)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, ErrResourceNotFound
	}

	existing.Name = input.Name
	existing.Category = input.Category
	existing.Unit = input.Unit
	existing.PricePerUnit = input.PricePerUnit
	existing.MinimumQuantity = input.MinimumQuantity
	existing.Notes = input.Notes

	if err := s.resourceRepo.Update(id, existing); err != nil {
		return nil, err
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

func (s *ResourceService) validateResourceInput(input *domain.Resource) error {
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
	if !domain.IsValidResourceUnit(input.Unit) {
		return fmt.Errorf("unit must be one of %s", strings.Join(domain.ResourceUnits, ", "))
	}
	if input.PricePerUnit < 0 {
		return errors.New("price_per_unit must be greater than or equal to 0")
	}
	if input.MinimumQuantity < 0 {
		return errors.New("minimum_quantity must be greater than or equal to 0")
	}
	return nil
}
