package repository

import "agri-api/internal/domain"

type OperationTemplateRepository interface {
	GetAll() ([]domain.OperationTemplate, error)
	// List: căutare (nume, unitate, tip) și paginare opțională.
	List(filter domain.ListFilter, page *domain.PageRequest) ([]domain.OperationTemplate, int, error)
	GetByID(id int64) (*domain.OperationTemplate, error)
	Create(t *domain.OperationTemplate) error
	Update(id int64, t *domain.OperationTemplate) error
	Delete(id int64) error
	SetResources(templateID int64, resources []domain.TemplateResource) error
	SetMachineTypes(templateID int64, machineTypes []string) error
	SetImplementTypes(templateID int64, implementTypes []string) error
	// SetSupportCrews înlocuiește echipajele de sprijin propuse de template, în ordinea dată.
	SetSupportCrews(templateID int64, crews []domain.TemplateCrew) error
}
