package domain

import "time"

type FieldOperationStatus string

const (
	FieldOperationStatusPlanned    FieldOperationStatus = "planned"
	FieldOperationStatusInProgress FieldOperationStatus = "in_progress"
	FieldOperationStatusCompleted  FieldOperationStatus = "completed"
	FieldOperationStatusCanceled   FieldOperationStatus = "canceled"
)

type FieldOperation struct {
	ID      int64  `json:"id"`
	FieldID string `json:"field_id"`
	// OperationType este tipul propriu, reținut doar fără template; cu template, tipul vine din el.
	OperationType       OperationType `json:"operation_type,omitempty"`
	OperationTemplateID *int64        `json:"operation_template_id,omitempty"`
	// MachineID, ImplementID și OperatorID sunt echipajul principal, cel care face lucrarea.
	MachineID   *int64 `json:"machine_id,omitempty"`
	ImplementID *int64 `json:"implement_id,omitempty"`
	OperatorID  *int64 `json:"operator_id,omitempty"`
	// SupportCrews sunt echipajele de sprijin (transport, aprovizionare). nil = neschimbate la
	// editare; o listă goală le șterge.
	SupportCrews   *[]FieldOperationCrew `json:"-"`
	PlannedStartAt *time.Time            `json:"planned_start_at,omitempty"`
	PlannedEndAt   *time.Time            `json:"planned_end_at,omitempty"`
	AreaPlannedHa  *float64              `json:"area_planned_ha,omitempty"`
	Notes          string                `json:"notes"`
	Status         FieldOperationStatus  `json:"status"`
	FieldCropID    *int64                `json:"field_crop_id,omitempty"`
	// FieldCropNone cere explicit o lucrare fără cultură. Fără el, FieldCropID nil înseamnă
	// „cultura deschisă a terenului”.
	FieldCropNone   bool       `json:"-"`
	ActualStartAt   *time.Time `json:"actual_start_at,omitempty"`
	ActualEndAt     *time.Time `json:"actual_end_at,omitempty"`
	AreaCompletedHa *float64   `json:"area_completed_ha,omitempty"`
	FuelUsedL       *float64   `json:"fuel_used_l,omitempty"`
	MachineHours    *float64   `json:"machine_hours,omitempty"`
	CompletionNotes string     `json:"completion_notes"`

	Auditfields
}

// CrewRole este rolul unui echipaj în lucrare.
type CrewRole string

const (
	// CrewRoleMain este echipajul care face lucrarea; doar el (sau managerul) o pornește și o finalizează.
	CrewRoleMain CrewRole = "main"
	// CrewRoleTransport duce recolta sau baloții de pe teren (ex. tractor cu remorcă lângă combină).
	CrewRoleTransport CrewRole = "transport"
	// CrewRoleSupply aduce materialele pe teren (ex. sămânța la semănătoare).
	CrewRoleSupply CrewRole = "supply"
)

// IsSupport spune dacă rolul e al unui echipaj de sprijin (nu principal).
func (r CrewRole) IsSupport() bool {
	return r == CrewRoleTransport || r == CrewRoleSupply
}

// Label este numele rolului afișat în mesaje.
func (r CrewRole) Label() string {
	switch r {
	case CrewRoleMain:
		return "principal"
	case CrewRoleTransport:
		return "transport"
	case CrewRoleSupply:
		return "aprovizionare"
	}
	return string(r)
}

// MaxSupportCrews limitează echipajele de sprijin ale unei lucrări.
const MaxSupportCrews = 10

// FieldOperationCrew este un echipaj al lucrării: un utilaj, eventual cu echipament, și un operator.
type FieldOperationCrew struct {
	ID          int64    `json:"id,omitempty"`
	Role        CrewRole `json:"role"`
	MachineID   *int64   `json:"machine_id,omitempty"`
	ImplementID *int64   `json:"implement_id,omitempty"`
	OperatorID  *int64   `json:"operator_id,omitempty"`
}

// IsEmpty spune dacă echipajul nu are nici utilaj, nici echipament, nici operator.
func (c FieldOperationCrew) IsEmpty() bool {
	return c.MachineID == nil && c.ImplementID == nil && c.OperatorID == nil
}

// AssetCompatibility descrie ce tipuri de mașini și echipamente acceptă template-ul unei
// operațiuni (listă goală = orice tip) și ce tip au mașina și echipamentul alese (gol = neales).
type AssetCompatibility struct {
	TemplateMachineTypes   []string
	TemplateImplementTypes []string
	MachineType            string
	ImplementType          string
}
