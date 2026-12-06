package domain

import "time"

// OperationType — lucrarea agricolă (arat, discuit, balotat...). Lista e fixă în cod: fiecare
// lucrare aparține unei grupe (OperationGroup), iar rapoartele și harta grupează după ea.
type OperationType string

// OperationGroup — grupa lucrării (Pregătire sol, Recoltare...).
type OperationGroup string

const (
	OperationGroupSoilPreparation OperationGroup = "soil_preparation"
	OperationGroupSeeding         OperationGroup = "seeding"
	OperationGroupFertilization   OperationGroup = "fertilization"
	OperationGroupCropProtection  OperationGroup = "crop_protection"
	OperationGroupMaintenance     OperationGroup = "maintenance"
	OperationGroupHarvesting      OperationGroup = "harvesting"
	OperationGroupTransport       OperationGroup = "transport"
)

const (
	// Pregătire sol. soil_preparation e codul vechi, păstrat ca lucrare generică a grupei.
	OperationTypePlowing            OperationType = "plowing"
	OperationTypeDisking            OperationType = "disking"
	OperationTypeSubsoiling         OperationType = "subsoiling"
	OperationTypeSeedbedPreparation OperationType = "seedbed_preparation"
	OperationTypeResidueChopping    OperationType = "residue_chopping"
	OperationTypeSoilPreparation    OperationType = "soil_preparation"

	OperationTypeSeeding       OperationType = "seeding"
	OperationTypeFertilization OperationType = "fertilization"

	// Protecția plantelor. spraying e codul vechi, păstrat ca lucrare generică a grupei.
	OperationTypeHerbicideApplication OperationType = "herbicide_application"
	OperationTypeCropTreatment        OperationType = "crop_treatment"
	OperationTypeSpraying             OperationType = "spraying"

	OperationTypeHoeing     OperationType = "hoeing"
	OperationTypeIrrigation OperationType = "irrigation"

	OperationTypeHarvesting OperationType = "harvesting"
	OperationTypeMowing     OperationType = "mowing"
	OperationTypeRaking     OperationType = "raking"
	OperationTypeBaling     OperationType = "baling"

	OperationTypeHarvestTransport OperationType = "harvest_transport"
	OperationTypeBaleTransport    OperationType = "bale_transport"
	OperationTypeSupplyTransport  OperationType = "supply_transport"
)

type operationTypeInfo struct {
	Group OperationGroup
	Label string
}

// OperationGroups sunt grupele, în ordinea de afișare (ordinea lucrărilor dintr-un sezon).
var OperationGroups = []OperationGroup{
	OperationGroupSoilPreparation,
	OperationGroupSeeding,
	OperationGroupFertilization,
	OperationGroupCropProtection,
	OperationGroupMaintenance,
	OperationGroupHarvesting,
	OperationGroupTransport,
}

var operationGroupLabels = map[OperationGroup]string{
	OperationGroupSoilPreparation: "Pregătire sol",
	OperationGroupSeeding:         "Semănat",
	OperationGroupFertilization:   "Fertilizare",
	OperationGroupCropProtection:  "Protecția plantelor",
	OperationGroupMaintenance:     "Întreținere",
	OperationGroupHarvesting:      "Recoltare",
	OperationGroupTransport:       "Transport",
}

// OperationTypes sunt toate lucrările, în ordinea de afișare: pe grupe, în ordinea grupelor.
var OperationTypes = []OperationType{
	OperationTypePlowing,
	OperationTypeDisking,
	OperationTypeSubsoiling,
	OperationTypeSeedbedPreparation,
	OperationTypeResidueChopping,
	OperationTypeSoilPreparation,
	OperationTypeSeeding,
	OperationTypeFertilization,
	OperationTypeHerbicideApplication,
	OperationTypeCropTreatment,
	OperationTypeSpraying,
	OperationTypeHoeing,
	OperationTypeIrrigation,
	OperationTypeHarvesting,
	OperationTypeMowing,
	OperationTypeRaking,
	OperationTypeBaling,
	OperationTypeHarvestTransport,
	OperationTypeBaleTransport,
	OperationTypeSupplyTransport,
}

var operationTypeInfos = map[OperationType]operationTypeInfo{
	OperationTypePlowing:              {OperationGroupSoilPreparation, "Arat"},
	OperationTypeDisking:              {OperationGroupSoilPreparation, "Discuit"},
	OperationTypeSubsoiling:           {OperationGroupSoilPreparation, "Scarificat"},
	OperationTypeSeedbedPreparation:   {OperationGroupSoilPreparation, "Pregătit pat germinativ"},
	OperationTypeResidueChopping:      {OperationGroupSoilPreparation, "Tocat resturi"},
	OperationTypeSoilPreparation:      {OperationGroupSoilPreparation, "Altă lucrare a solului"},
	OperationTypeSeeding:              {OperationGroupSeeding, "Semănat"},
	OperationTypeFertilization:        {OperationGroupFertilization, "Fertilizat"},
	OperationTypeHerbicideApplication: {OperationGroupCropProtection, "Erbicidat"},
	OperationTypeCropTreatment:        {OperationGroupCropProtection, "Tratament (fungicid, insecticid)"},
	OperationTypeSpraying:             {OperationGroupCropProtection, "Altă stropire"},
	OperationTypeHoeing:               {OperationGroupMaintenance, "Prășit"},
	OperationTypeIrrigation:           {OperationGroupMaintenance, "Irigat"},
	OperationTypeHarvesting:           {OperationGroupHarvesting, "Recoltat"},
	OperationTypeMowing:               {OperationGroupHarvesting, "Cosit"},
	OperationTypeRaking:               {OperationGroupHarvesting, "Greblat"},
	OperationTypeBaling:               {OperationGroupHarvesting, "Balotat"},
	OperationTypeHarvestTransport:     {OperationGroupTransport, "Transport recoltă"},
	OperationTypeBaleTransport:        {OperationGroupTransport, "Transport baloți"},
	OperationTypeSupplyTransport:      {OperationGroupTransport, "Aprovizionare"},
}

func (t OperationType) IsValid() bool {
	_, ok := operationTypeInfos[t]
	return ok
}

// Label este numele afișat al lucrării; un cod necunoscut rămâne codul lui.
func (t OperationType) Label() string {
	if info, ok := operationTypeInfos[t]; ok {
		return info.Label
	}
	return string(t)
}

// Group este grupa lucrării; un cod necunoscut nu are grupă ("").
func (t OperationType) Group() OperationGroup {
	return operationTypeInfos[t].Group
}

func (g OperationGroup) IsValid() bool {
	_, ok := operationGroupLabels[g]
	return ok
}

// Label este numele afișat al grupei; o grupă necunoscută rămâne codul ei.
func (g OperationGroup) Label() string {
	if label, ok := operationGroupLabels[g]; ok {
		return label
	}
	return string(g)
}

// Types sunt lucrările grupei, în ordinea de afișare.
func (g OperationGroup) Types() []OperationType {
	types := []OperationType{}
	for _, t := range OperationTypes {
		if t.Group() == g {
			types = append(types, t)
		}
	}
	return types
}

// Order este poziția grupei în OperationGroups; o grupă necunoscută vine la sfârșit.
func (g OperationGroup) Order() int {
	for i, group := range OperationGroups {
		if group == g {
			return i
		}
	}
	return len(OperationGroups)
}

type OperationTemplate struct {
	ID            int64         `json:"id"`
	OperationType OperationType `json:"operation_type"`
	Name          string        `json:"name"`
	Description   string        `json:"description,omitempty"`
	Unit          string        `json:"unit"`
	CropID        *int64        `json:"crop_id,omitempty"`
	CropName      *string       `json:"crop_name,omitempty"`
	CreatedAt     time.Time     `json:"created_at"`
	UpdatedAt     time.Time     `json:"updated_at"`
	DeletedAt     *time.Time    `json:"-"`

	Resources      []TemplateResource `json:"resources,omitempty"`
	MachineTypes   []string           `json:"machine_types,omitempty"`
	ImplementTypes []string           `json:"implement_types,omitempty"`
	// SupportCrews sunt echipajele de sprijin propuse la crearea lucrării (T56); echipajul
	// principal e dat de MachineTypes și ImplementTypes.
	SupportCrews []TemplateCrew `json:"support_crews"`
	// WeatherLimits sunt pragurile de vreme pentru lucrare (T80).
	WeatherLimits WeatherLimits `json:"weather_limits"`
}

// MaxTemplateCrewCount limitează câte echipaje de același fel propune un template.
const MaxTemplateCrewCount = 10

// TemplateCrew este un echipaj de sprijin propus de template: rolul, tipurile acceptate (listă
// goală = orice) și câte echipaje de acest fel are de obicei lucrarea (MinCount–MaxCount).
type TemplateCrew struct {
	ID             int64    `json:"id,omitempty"`
	Role           CrewRole `json:"role"`
	MachineTypes   []string `json:"machine_types"`
	ImplementTypes []string `json:"implement_types"`
	MinCount       int      `json:"min_count"`
	MaxCount       int      `json:"max_count"`
}

type TemplateResource struct {
	ID              int64     `json:"id"`
	TemplateID      int64     `json:"template_id"`
	ResourceID      int64     `json:"resource_id"`
	QuantityPerUnit float64   `json:"quantity_per_unit"`
	Notes           string    `json:"notes,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`

	Resource *Resource `json:"resource,omitempty"`
}
