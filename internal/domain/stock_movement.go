package domain

import "time"

// StockMovementType este direcția mișcării: intrare, ieșire sau fixarea nivelului (inventar).
type StockMovementType string

const (
	StockMovementIn         StockMovementType = "in"
	StockMovementOut        StockMovementType = "out"
	StockMovementAdjustment StockMovementType = "adjustment"
)

// StockMovementReason spune de ce s-a mișcat stocul. Direcția decurge din motiv, cu excepția
// anulărilor (o achiziție anulată e o ieșire) și a corecțiilor de recoltă.
type StockMovementReason string

const (
	ReasonPurchase    StockMovementReason = "purchase"
	ReasonSale        StockMovementReason = "sale"
	ReasonConsumption StockMovementReason = "consumption"
	// ReasonReturn (retur de la lucrare, T63) și ReasonRefuel (alimentare, T62) sunt rezervate:
	// baza le acceptă, dar nu se înregistrează încă din API.
	ReasonReturn    StockMovementReason = "return"
	ReasonRefuel    StockMovementReason = "refuel"
	ReasonHarvest   StockMovementReason = "harvest"
	ReasonInventory StockMovementReason = "inventory"
)

var stockMovementReasonLabels = map[StockMovementReason]string{
	ReasonPurchase:    "Achiziție",
	ReasonSale:        "Vânzare",
	ReasonConsumption: "Consum",
	ReasonReturn:      "Retur de la lucrare",
	ReasonRefuel:      "Alimentare",
	ReasonHarvest:     "Recoltă",
	ReasonInventory:   "Inventar",
}

// StockMovementReasons sunt toate motivele, în ordinea din interfață.
var StockMovementReasons = []StockMovementReason{
	ReasonPurchase, ReasonSale, ReasonConsumption, ReasonReturn, ReasonRefuel, ReasonHarvest, ReasonInventory,
}

func (r StockMovementReason) IsValid() bool {
	_, ok := stockMovementReasonLabels[r]
	return ok
}

func (r StockMovementReason) Label() string {
	if label, ok := stockMovementReasonLabels[r]; ok {
		return label
	}
	return string(r)
}

// Direction este direcția obișnuită a motivului (fără anulări).
func (r StockMovementReason) Direction() StockMovementType {
	switch r {
	case ReasonPurchase, ReasonReturn, ReasonHarvest:
		return StockMovementIn
	case ReasonInventory:
		return StockMovementAdjustment
	default:
		return StockMovementOut
	}
}

// HasDocumentPrice: achiziția și vânzarea își păstrează prețul din document.
func (r StockMovementReason) HasDocumentPrice() bool {
	return r == ReasonPurchase || r == ReasonSale
}

// StockMovement este o intrare din istoricul stocului. UnitCost / TotalCost sunt costul mișcării
// în stoc (la achiziție prețul de cumpărare, la ieșiri prețul mediu din acel moment);
// DocumentUnitPrice / DocumentTotal sunt prețul din document (cumpărare sau vânzare).
type StockMovement struct {
	ID                  int64               `json:"id"`
	ResourceID          int64               `json:"resource_id"`
	ResourceName        string              `json:"resource_name"`
	Category            string              `json:"category"`
	Unit                string              `json:"unit"`
	FieldOperationID    *int64              `json:"field_operation_id,omitempty"`
	FieldOperationLabel *string             `json:"field_operation_label,omitempty"`
	FieldCropID         *int64              `json:"field_crop_id,omitempty"`
	MovementType        StockMovementType   `json:"movement_type"`
	Reason              StockMovementReason `json:"reason"`
	ReasonLabel         string              `json:"reason_label"`
	OperationDate       string              `json:"operation_date"`
	QuantityDelta       float64             `json:"quantity_delta"`
	ResultingQuantity   float64             `json:"resulting_quantity"`
	UnitCost            *float64            `json:"unit_cost,omitempty"`
	TotalCost           *float64            `json:"total_cost,omitempty"`
	// ResultingAveragePrice e prețul mediu după mișcare; lipsește la mișcările de dinainte de T50.
	ResultingAveragePrice *float64 `json:"resulting_average_price,omitempty"`
	Counterparty          string   `json:"counterparty"`
	DocumentNumber        string   `json:"document_number"`
	DocumentUnitPrice     *float64 `json:"document_unit_price,omitempty"`
	DocumentTotal         *float64 `json:"document_total,omitempty"`
	// ReversalOfID: mișcarea pe care o anulează; ReversedByID: anularea ei, dacă există.
	ReversalOfID *int64    `json:"reversal_of_id,omitempty"`
	ReversedByID *int64    `json:"reversed_by_id,omitempty"`
	Notes        string    `json:"notes"`
	ActorID      *int64    `json:"actor_id,omitempty"`
	ActorName    *string   `json:"actor_name,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

// StockMovementInput este cererea de înregistrare a unei mișcări manuale.
// Quantity e cantitatea mutată (pozitivă); la inventar, noul nivel al stocului.
type StockMovementInput struct {
	ResourceID       int64
	Reason           StockMovementReason
	FieldOperationID *int64
	// FieldCropID leagă o intrare manuală de recoltă (ex. paie) de cultura pe teren care a produs-o.
	FieldCropID *int64
	Quantity    float64
	// UnitPrice e prețul din document: obligatoriu la achiziție și vânzare.
	UnitPrice *float64
	// OperationDate e data din document (YYYY-MM-DD); fără ea, ziua de azi.
	OperationDate  string
	Counterparty   string
	DocumentNumber string
	Notes          string
	ActorID        *int64
}

type StockMovementFilter struct {
	ResourceID       int64
	FieldOperationID int64
	Reasons          []StockMovementReason
	// From / To filtrează după data operațiunii (To exclusiv).
	From  *time.Time
	To    *time.Time
	Limit int
}

// FieldOperationResourceUsage este consumul efectiv al unei resurse la finalizarea unei operațiuni.
type FieldOperationResourceUsage struct {
	ResourceID int64   `json:"resource_id"`
	Quantity   float64 `json:"quantity"`
}

// FieldOperationCompletion sunt datele reale înregistrate la finalizarea unei operațiuni.
type FieldOperationCompletion struct {
	ActualEndAt     *time.Time
	AreaCompletedHa *float64
	// FuelUsedL este combustibilul raportat; devine ieșire din stocul resursei FuelResourceID.
	FuelUsedL      *float64
	FuelResourceID *int64
	MachineHours   *float64
	Notes          string
	// Resources sunt consumurile declarate explicit. Cu ConsumeFromTemplate, ele corectează
	// (sau completează) consumul calculat din normele șablonului.
	Resources           []FieldOperationResourceUsage
	ConsumeFromTemplate bool
}

// TemplateResourceUsage este norma de consum a unei resurse dintr-un șablon de operațiune.
type TemplateResourceUsage struct {
	ResourceID      int64
	ResourceName    string
	Category        string
	Unit            string
	QuantityPerUnit float64
	PricePerUnit    float64
}

// ConsumptionEstimateItem este consumul estimat al unei resurse: normă × suprafață.
type ConsumptionEstimateItem struct {
	ResourceID      int64   `json:"resource_id"`
	ResourceName    string  `json:"resource_name"`
	Category        string  `json:"category"`
	Unit            string  `json:"unit"`
	QuantityPerUnit float64 `json:"quantity_per_unit"`
	Quantity        float64 `json:"quantity"`
}

// FuelStock este o resursă de combustibil, din al cărei stoc se poate scădea combustibilul raportat.
type FuelStock struct {
	ResourceID   int64   `json:"resource_id"`
	ResourceName string  `json:"resource_name"`
	Unit         string  `json:"unit"`
	Quantity     float64 `json:"quantity"`
}

// ConsumptionEstimate este previzualizarea consumului la finalizare. Calculul e același
// cu cel aplicat la finalizarea cu consume_from_template.
type ConsumptionEstimate struct {
	AreaHa        float64                   `json:"area_ha"`
	Items         []ConsumptionEstimateItem `json:"items"`
	FuelResources []FuelStock               `json:"fuel_resources"`
}
