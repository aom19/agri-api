package domain

import "time"

// OperationPackage este un pachet de lucrări (T58): o listă ordonată de template-uri care se
// planifică împreună pe un teren, de ex. „Lucernă, o coasă” = Cosit → Greblat → Balotat →
// Transport baloți.
type OperationPackage struct {
	ID          int64                  `json:"id"`
	Name        string                 `json:"name"`
	Description string                 `json:"description"`
	Steps       []OperationPackageStep `json:"steps"`
	CreatedAt   time.Time              `json:"created_at"`
	UpdatedAt   time.Time              `json:"updated_at"`
}

// OperationPackageStep este o lucrare din pachet: template-ul și ziua în care începe, față de
// prima lucrare (0 = aceeași zi).
type OperationPackageStep struct {
	ID         int64 `json:"id,omitempty"`
	Position   int   `json:"position"`
	TemplateID int64 `json:"template_id"`
	OffsetDays int   `json:"offset_days"`
	// Din template, doar la citire.
	TemplateName   string        `json:"template_name,omitempty"`
	OperationType  OperationType `json:"operation_type,omitempty"`
	OperationLabel string        `json:"operation_label,omitempty"`
	// Cultura template-ului (T107); lipsește la lucrările potrivite oricărei culturi (ex. discuit).
	CropID   *int64 `json:"crop_id,omitempty"`
	CropName string `json:"crop_name,omitempty"`
	// TemplateDeleted: template-ul a fost șters după ce a intrat în pachet.
	TemplateDeleted bool `json:"template_deleted,omitempty"`
}

const (
	// MaxPackageSteps limitează lucrările dintr-un pachet.
	MaxPackageSteps = 12
	// MaxPackageOffsetDays e cea mai târzie zi de început a unei lucrări din pachet.
	MaxPackageOffsetDays = 365
)
