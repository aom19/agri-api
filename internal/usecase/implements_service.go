package usecase

import (
	"agri-api/internal/domain"
	"agri-api/internal/repository"
	"errors"
	"fmt"
)

// ImplementService conține logica de business pentru gestionarea utilajelor agricole
type ImplementService struct {
	implementRepo repository.ImplementRepository
}

// NewImplementService creează o nouă instanță a serviciului cu repository-ul injectat
func NewImplementService(implementRepo repository.ImplementRepository) *ImplementService {
	return &ImplementService{implementRepo: implementRepo}
}

// toate utilajele agricole
func (implementService *ImplementService) GetImplements() ([]domain.Implement, error) {
	return implementService.implementRepo.GetAll()
}

// ListImplements întoarce echipamentele filtrate și, cu page, doar pagina cerută și totalul.
func (implementService *ImplementService) ListImplements(filter domain.ListFilter, page *domain.PageRequest) ([]domain.Implement, int, error) {
	return implementService.implementRepo.List(filter, page)
}

// utilajul agricol by ID
func (implementService *ImplementService) GetImplementByID(id int64) (*domain.Implement, error) {
	implement, err := implementService.implementRepo.GetByID(id)
	if err != nil {
		return nil, err
	}
	return implement, nil
}

// ErrImplementInvalid: datele echipamentului nu sunt valide (400, nu eroare de server).
var ErrImplementInvalid = errors.New("date invalide")

func validateImplement(implement *domain.Implement) error {
	if implement.Name == "" || implement.Code == "" || implement.Type == "" || implement.Status == "" {
		return fmt.Errorf("%w: numele, codul, tipul și statusul sunt obligatorii", ErrImplementInvalid)
	}
	if !implement.Type.IsValid() {
		return fmt.Errorf("%w: tipul echipamentului nu este valid", ErrImplementInvalid)
	}
	if !implement.Status.IsValid() {
		return fmt.Errorf("%w: statusul echipamentului nu este valid", ErrImplementInvalid)
	}
	return nil
}

// creează un utilaj agricol nou; fără status, e activ
func (implementService *ImplementService) CreateImplement(implement *domain.Implement) (*domain.Implement, error) {
	if implement.Status == "" {
		implement.Status = domain.AssetStatusActive
	}
	if err := validateImplement(implement); err != nil {
		return nil, err
	}
	err := implementService.implementRepo.Create(implement)
	if err != nil {
		return nil, err
	}
	//returnează implementul creat si eroare nil
	return implement, nil
}

// actualizează un utilaj agricol existent
func (implementService *ImplementService) UpdateImplement(id int64, implement *domain.Implement) (*domain.Implement, error) {
	if err := validateImplement(implement); err != nil {
		return nil, err
	}

	err := implementService.implementRepo.Update(id, implement)
	if err != nil {
		return nil, err
	}
	implement.ID = id
	return implement, nil
}

// sterge un utilaj agricol existent
func (implementService *ImplementService) DeleteImplement(id int64) error {
	return implementService.implementRepo.Delete(id)
}

// activeaza
func (implementService *ImplementService) ActivateImplement(id int64) error {
	return implementService.implementRepo.Activate(id)
}

// dezactiveaza
func (implementService *ImplementService) DeactivateImplement(id int64) error {
	return implementService.implementRepo.Deactivate(id)
}
