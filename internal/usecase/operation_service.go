package usecase

import (
	"agri-api/internal/domain"
	"agri-api/internal/repository"
	"errors"
	"fmt"
)

var (
	ErrOperationTemplateNotFound = errors.New("operation template not found")
	ErrTemplateNameRequired      = errors.New("template name is required")
	ErrTemplateUnitRequired      = errors.New("template unit is required")
	ErrInvalidOperationType      = errors.New("invalid operation_type")
	ErrInvalidTemplateCrew       = errors.New("invalid template crew")
	ErrInvalidWeatherLimits      = errors.New("Pragurile de vreme sunt invalide: ploaia și vântul nu pot fi negative, iar minima nu poate trece de maximă")
)

// TemplateCrewError explică de ce un echipaj de sprijin al template-ului e refuzat.
type TemplateCrewError struct{ Message string }

func (e *TemplateCrewError) Error() string        { return e.Message }
func (e *TemplateCrewError) Is(target error) bool { return target == ErrInvalidTemplateCrew }

// validateSupportCrews verifică rolul, tipurile și intervalul de echipaje propuse.
func validateSupportCrews(crews []domain.TemplateCrew) error {
	for i, crew := range crews {
		position := i + 1
		if !crew.Role.IsSupport() {
			return &TemplateCrewError{fmt.Sprintf("Echipajul %d: rolul trebuie să fie transport sau aprovizionare", position)}
		}
		for _, machineType := range crew.MachineTypes {
			if !domain.MachineType(machineType).IsValid() {
				return &TemplateCrewError{fmt.Sprintf("Echipajul %d: tip de utilaj necunoscut: %s", position, machineType)}
			}
		}
		for _, implementType := range crew.ImplementTypes {
			if !domain.ImplementType(implementType).IsValid() {
				return &TemplateCrewError{fmt.Sprintf("Echipajul %d: tip de echipament necunoscut: %s", position, implementType)}
			}
		}
		if crew.MinCount < 0 || crew.MaxCount < 1 || crew.MaxCount > domain.MaxTemplateCrewCount || crew.MinCount > crew.MaxCount {
			return &TemplateCrewError{fmt.Sprintf("Echipajul %d: numărul trebuie să fie între 0 și %d, cu minimul cel mult cât maximul",
				position, domain.MaxTemplateCrewCount)}
		}
	}
	if len(crews) > domain.MaxSupportCrews {
		return &TemplateCrewError{fmt.Sprintf("Cel mult %d echipaje de sprijin", domain.MaxSupportCrews)}
	}
	return nil
}

type OperationService struct {
	templateRepo repository.OperationTemplateRepository
}

func NewOperationService(templateRepo repository.OperationTemplateRepository) *OperationService {
	return &OperationService{templateRepo: templateRepo}
}

// ─── OperationTemplate CRUD ──────────────────────────────────────────────────

func (s *OperationService) GetAllTemplates() ([]domain.OperationTemplate, error) {
	return s.templateRepo.GetAll()
}

// ListTemplates întoarce template-urile filtrate și, cu page, doar pagina cerută și totalul.
func (s *OperationService) ListTemplates(filter domain.ListFilter, page *domain.PageRequest) ([]domain.OperationTemplate, int, error) {
	return s.templateRepo.List(filter, page)
}

func (s *OperationService) GetTemplateByID(id int64) (*domain.OperationTemplate, error) {
	t, err := s.templateRepo.GetByID(id)
	if err != nil {
		return nil, err
	}
	if t == nil {
		return nil, ErrOperationTemplateNotFound
	}
	return t, nil
}

func (s *OperationService) CreateTemplate(input *domain.OperationTemplate) (*domain.OperationTemplate, error) {
	if input.Name == "" {
		return nil, ErrTemplateNameRequired
	}
	if input.Unit == "" {
		return nil, ErrTemplateUnitRequired
	}
	if !input.OperationType.IsValid() {
		return nil, ErrInvalidOperationType
	}
	if err := validateSupportCrews(input.SupportCrews); err != nil {
		return nil, err
	}
	if err := validateWeatherLimits(input.WeatherLimits); err != nil {
		return nil, err
	}

	t := &domain.OperationTemplate{
		OperationType: input.OperationType,
		Name:          input.Name,
		Description:   input.Description,
		Unit:          input.Unit,
		CropID:        input.CropID,
		WeatherLimits: input.WeatherLimits,
	}
	if err := s.templateRepo.Create(t); err != nil {
		return nil, err
	}

	// Set related data if provided
	if len(input.Resources) > 0 {
		if err := s.templateRepo.SetResources(t.ID, input.Resources); err != nil {
			return nil, err
		}
	}
	if len(input.MachineTypes) > 0 {
		if err := s.templateRepo.SetMachineTypes(t.ID, input.MachineTypes); err != nil {
			return nil, err
		}
	}
	if len(input.ImplementTypes) > 0 {
		if err := s.templateRepo.SetImplementTypes(t.ID, input.ImplementTypes); err != nil {
			return nil, err
		}
	}
	if len(input.SupportCrews) > 0 {
		if err := s.templateRepo.SetSupportCrews(t.ID, input.SupportCrews); err != nil {
			return nil, err
		}
	}

	return s.templateRepo.GetByID(t.ID)
}

func (s *OperationService) UpdateTemplate(id int64, input *domain.OperationTemplate) (*domain.OperationTemplate, error) {
	existing, err := s.templateRepo.GetByID(id)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, ErrOperationTemplateNotFound
	}

	if input.Name == "" {
		return nil, ErrTemplateNameRequired
	}
	if input.Unit == "" {
		return nil, ErrTemplateUnitRequired
	}
	if !input.OperationType.IsValid() {
		return nil, ErrInvalidOperationType
	}
	if err := validateSupportCrews(input.SupportCrews); err != nil {
		return nil, err
	}
	if err := validateWeatherLimits(input.WeatherLimits); err != nil {
		return nil, err
	}

	t := &domain.OperationTemplate{
		OperationType: input.OperationType,
		Name:          input.Name,
		Description:   input.Description,
		Unit:          input.Unit,
		CropID:        input.CropID,
		WeatherLimits: input.WeatherLimits,
	}
	if err := s.templateRepo.Update(id, t); err != nil {
		return nil, err
	}

	// Update related data
	if input.Resources != nil {
		if err := s.templateRepo.SetResources(id, input.Resources); err != nil {
			return nil, err
		}
	}
	if input.MachineTypes != nil {
		if err := s.templateRepo.SetMachineTypes(id, input.MachineTypes); err != nil {
			return nil, err
		}
	}
	if input.ImplementTypes != nil {
		if err := s.templateRepo.SetImplementTypes(id, input.ImplementTypes); err != nil {
			return nil, err
		}
	}
	if input.SupportCrews != nil {
		if err := s.templateRepo.SetSupportCrews(id, input.SupportCrews); err != nil {
			return nil, err
		}
	}

	return s.templateRepo.GetByID(id)
}

func (s *OperationService) DeleteTemplate(id int64) error {
	existing, err := s.templateRepo.GetByID(id)
	if err != nil {
		return err
	}
	if existing == nil {
		return ErrOperationTemplateNotFound
	}
	return s.templateRepo.Delete(id)
}

// validateWeatherLimits refuză praguri fără sens (T80).
func validateWeatherLimits(limits domain.WeatherLimits) error {
	if (limits.MaxPrecipitationMM != nil && *limits.MaxPrecipitationMM < 0) ||
		(limits.MaxWindKmh != nil && *limits.MaxWindKmh < 0) ||
		(limits.MinTemperatureC != nil && limits.MaxTemperatureC != nil && *limits.MinTemperatureC > *limits.MaxTemperatureC) {
		return ErrInvalidWeatherLimits
	}
	return nil
}
