package usecase

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"agri-api/internal/domain"
	"agri-api/internal/repository"
)

var (
	ErrOperationPackageNotFound = errors.New("pachetul de lucrări nu a fost găsit")
	ErrOperationPackageInvalid  = errors.New("pachetul de lucrări nu e valid")
	ErrOperationPackageNameUsed = errors.New("există deja un pachet cu acest nume")
)

const (
	maxPackageNameLength        = 120
	maxPackageDescriptionLength = 1000
)

// OperationPackageService gestionează pachetele de lucrări (T58). Lucrările se creează din pachet
// prin FieldOperationService.CreateMany, cu datele calculate în formular.
type OperationPackageService struct {
	repo repository.OperationPackageRepository
}

func NewOperationPackageService(repo repository.OperationPackageRepository) *OperationPackageService {
	return &OperationPackageService{repo: repo}
}

func (s *OperationPackageService) List() ([]domain.OperationPackage, error) {
	return s.repo.List()
}

func (s *OperationPackageService) Get(id int64) (*domain.OperationPackage, error) {
	pkg, err := s.repo.GetByID(id)
	if err != nil {
		return nil, err
	}
	if pkg == nil {
		return nil, ErrOperationPackageNotFound
	}
	return pkg, nil
}

func (s *OperationPackageService) Create(pkg *domain.OperationPackage) (*domain.OperationPackage, error) {
	if err := s.validate(pkg); err != nil {
		return nil, err
	}
	if err := s.repo.Create(pkg); err != nil {
		return nil, packageSaveError(err)
	}
	return s.Get(pkg.ID)
}

func (s *OperationPackageService) Update(id int64, pkg *domain.OperationPackage) (*domain.OperationPackage, error) {
	if _, err := s.Get(id); err != nil {
		return nil, err
	}
	if err := s.validate(pkg); err != nil {
		return nil, err
	}
	pkg.ID = id
	if err := s.repo.Update(pkg); err != nil {
		return nil, packageSaveError(err)
	}
	return s.Get(id)
}

func (s *OperationPackageService) Delete(id int64) error {
	deleted, err := s.repo.Delete(id)
	if err != nil {
		return err
	}
	if !deleted {
		return ErrOperationPackageNotFound
	}
	return nil
}

func packageSaveError(err error) error {
	if errors.Is(err, repository.ErrDuplicateEntry) {
		return ErrOperationPackageNameUsed
	}
	return err
}

func invalidPackage(format string, args ...interface{}) error {
	return fmt.Errorf("%w: %s", ErrOperationPackageInvalid, fmt.Sprintf(format, args...))
}

// validate: nume, 1–12 lucrări din template-uri existente, zilele de început în ordine.
func (s *OperationPackageService) validate(pkg *domain.OperationPackage) error {
	if pkg == nil {
		return invalidPackage("datele lipsesc")
	}
	pkg.Name = strings.TrimSpace(pkg.Name)
	pkg.Description = strings.TrimSpace(pkg.Description)
	if pkg.Name == "" {
		return invalidPackage("numele e obligatoriu")
	}
	if utf8.RuneCountInString(pkg.Name) > maxPackageNameLength {
		return invalidPackage("numele are cel mult %d de caractere", maxPackageNameLength)
	}
	if utf8.RuneCountInString(pkg.Description) > maxPackageDescriptionLength {
		return invalidPackage("descrierea are cel mult %d de caractere", maxPackageDescriptionLength)
	}
	if len(pkg.Steps) == 0 {
		return invalidPackage("adaugă cel puțin o lucrare")
	}
	if len(pkg.Steps) > domain.MaxPackageSteps {
		return invalidPackage("un pachet are cel mult %d lucrări", domain.MaxPackageSteps)
	}
	ids := make([]int64, 0, len(pkg.Steps))
	for i, step := range pkg.Steps {
		if step.TemplateID <= 0 {
			return invalidPackage("lucrarea %d: alege template-ul", i+1)
		}
		if step.OffsetDays < 0 || step.OffsetDays > domain.MaxPackageOffsetDays {
			// în aplicație zilele se numără de la 1: decalajul 0 e „ziua 1”
			return invalidPackage("lucrarea %d: ziua e între 1 și %d", i+1, domain.MaxPackageOffsetDays+1)
		}
		if i > 0 && step.OffsetDays < pkg.Steps[i-1].OffsetDays {
			return invalidPackage("lucrarea %d începe înaintea lucrării de dinainte; pune lucrările în ordinea zilelor", i+1)
		}
		ids = append(ids, step.TemplateID)
	}
	active, err := s.repo.ActiveTemplates(ids)
	if err != nil {
		return err
	}
	for i, step := range pkg.Steps {
		if !active[step.TemplateID] {
			return invalidPackage("lucrarea %d: template-ul nu există sau a fost șters", i+1)
		}
	}
	return nil
}
