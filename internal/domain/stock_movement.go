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
	ID                  int64   `json:"id"`
	ResourceID          int64   `json:"resource_id"`
	ResourceName        string  `json:"resource_name"`
	Category            string  `json:"category"`
	Unit                string  `json:"unit"`
	FieldOperationID    *int64  `json:"field_operation_id,omitempty"`
	FieldOperationLabel *string `json:"field_operation_label,omitempty"`
	FieldCropID         *int64  `json:"field_crop_id,omitempty"`
	// OperatorID / MachineID: operatorul și utilajul lucrării de la care vine mișcarea.
	OperatorID        *int64              `json:"operator_id,omitempty"`
	OperatorName      *string             `json:"operator_name,omitempty"`
	MachineID         *int64              `json:"machine_id,omitempty"`
	MachineName       *string             `json:"machine_name,omitempty"`
	MovementType      StockMovementType   `json:"movement_type"`
	Reason            StockMovementReason `json:"reason"`
	ReasonLabel       string              `json:"reason_label"`
	OperationDate     string              `json:"operation_date"`
	QuantityDelta     float64             `json:"quantity_delta"`
	ResultingQuantity float64             `json:"resulting_quantity"`
	UnitCost          *float64            `json:"unit_cost,omitempty"`
	TotalCost         *float64            `json:"total_cost,omitempty"`
	// ResultingAveragePrice e prețul mediu după mișcare; lipsește la mișcările de dinainte de T50.
	ResultingAveragePrice *float64 `json:"resulting_average_price,omitempty"`
	// PreviousAveragePrice e prețul mediu dinaintea mișcării (pentru „7,20 → 7,40” la achiziții).
	PreviousAveragePrice *float64 `json:"previous_average_price,omitempty"`
	Counterparty         string   `json:"counterparty"`
	DocumentNumber       string   `json:"document_number"`
	DocumentUnitPrice    *float64 `json:"document_unit_price,omitempty"`
	DocumentTotal        *float64 `json:"document_total,omitempty"`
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

// StockMovementBatchInput este un document cu mai multe produse (o factură de achiziție sau de
// vânzare): data, partenerul și numărul documentului sunt comune, fiecare linie e o resursă.
type StockMovementBatchInput struct {
	Reason         StockMovementReason
	OperationDate  string
	Counterparty   string
	DocumentNumber string
	Notes          string
	ActorID        *int64
	Lines          []StockMovementBatchLine
}

// StockMovementBatchLine e un produs de pe document.
type StockMovementBatchLine struct {
	ResourceID int64
	Quantity   float64
	UnitPrice  *float64
	Notes      string
}

type StockMovementFilter struct {
	ResourceID       int64
	ResourceIDs      []int64
	FieldOperationID int64
	Reasons          []StockMovementReason
	Category         string
	// OperatorID / MachineID: operatorul și utilajul lucrării legate de mișcare.
	OperatorID   int64
	MachineID    int64
	Counterparty string
	// ActorID: cine a înregistrat mișcarea.
	ActorID int64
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
	// CrewHours corectează orele utilajelor din echipajele de sprijin (implicit, orele lucrării).
	CrewHours []CrewHours
}

// CrewHours sunt orele de lucru ale utilajului unui echipaj de sprijin.
type CrewHours struct {
	CrewID       int64   `json:"crew_id"`
	MachineHours float64 `json:"machine_hours"`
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

// StockMovementSummary sunt totalurile mișcărilor care trec de filtru. Valorile sunt costul în
// stoc (InValue pentru intrări, OutValue pentru ieșiri); DocumentTotal e suma din documente
// (cumpărare sau vânzare; anulările au totalul negativ). Cantitățile se adună doar când toate
// mișcările au aceeași unitate (Units are un singur element).
type StockMovementSummary struct {
	Count                int      `json:"count"`
	Units                []string `json:"units"`
	InQuantity           float64  `json:"in_quantity"`
	OutQuantity          float64  `json:"out_quantity"`
	InValue              float64  `json:"in_value"`
	OutValue             float64  `json:"out_value"`
	DocumentTotal        float64  `json:"document_total"`
	DocumentCount        int      `json:"document_count"`
	TopCounterparty      string   `json:"top_counterparty"`
	TopCounterpartyTotal float64  `json:"top_counterparty_total"`
}

// StockMovementFilterOptions sunt valorile deja folosite, pentru filtrele de partener și autor.
type StockMovementFilterOptions struct {
	Counterparties []string      `json:"counterparties"`
	Actors         []NamedOption `json:"actors"`
}

// NamedOption e o opțiune de filtru: id și nume.
type NamedOption struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// StockHistoryPoint e starea stocului după o mișcare, pentru graficele resursei.
type StockHistoryPoint struct {
	At            time.Time           `json:"at"`
	OperationDate string              `json:"operation_date"`
	Reason        StockMovementReason `json:"reason"`
	QuantityDelta float64             `json:"quantity_delta"`
	Quantity      float64             `json:"quantity"`
	AveragePrice  *float64            `json:"average_price,omitempty"`
	// PurchasePrice: prețul de cumpărare, doar la achiziții (nu la anularea lor).
	PurchasePrice *float64 `json:"purchase_price,omitempty"`
}

// StockHistory e istoricul resursei într-o perioadă: starea de la început (Opening, nil dacă
// nu exista nicio mișcare înainte) și punctele din perioadă, în ordine cronologică.
type StockHistory struct {
	Opening   *StockHistoryPoint  `json:"opening,omitempty"`
	Points    []StockHistoryPoint `json:"points"`
	Truncated bool                `json:"truncated"`
}
