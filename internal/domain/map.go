package domain

import (
	"encoding/json"
	"time"
)

// Harta (/map) întoarce terenurile ca GeoJSON FeatureCollection: geometria e cea salvată pe teren,
// iar proprietățile sunt calculate în backend, ca frontend-ul doar să le afișeze.

// GeoJSONFeature este tipul fix al unui feature GeoJSON.
const GeoJSONFeature = "Feature"

// GeoJSONFeatureCollection este tipul fix al colecției.
const GeoJSONFeatureCollection = "FeatureCollection"

// MapCropFeature și MapWorkFeature sunt terenuri ca feature GeoJSON; geometria (Polygon) e
// trimisă exact cum e salvată pe teren (jsonb).
type MapCropFeature struct {
	Type       string            `json:"type"`
	Geometry   json.RawMessage   `json:"geometry" swaggertype:"object"`
	Properties MapCropProperties `json:"properties"`
}

type MapWorkFeature struct {
	Type       string            `json:"type"`
	Geometry   json.RawMessage   `json:"geometry" swaggertype:"object"`
	Properties MapWorkProperties `json:"properties"`
}

// MapField este un teren cu geometrie, punctul de plecare al ambelor hărți.
type MapField struct {
	ID       string
	Name     string
	AreaHa   *float64
	Geometry json.RawMessage
}

// ─── Harta culturilor ────────────────────────────────────────────────────────

// MapFieldCrop este cultura curentă a unui teren într-un sezon.
type MapFieldCrop struct {
	FieldID   string
	CropID    int64
	CropName  string
	Color     *string
	PlantedAt *time.Time
}

// MapLastWork este ultima lucrare începută sau finalizată pe un teren.
type MapLastWork struct {
	FieldID string
	Type    OperationType
	Date    time.Time
}

type MapCropProperties struct {
	FieldID          string         `json:"field_id"`
	Name             string         `json:"name"`
	AreaHa           *float64       `json:"area_ha"`
	CropID           *int64         `json:"crop_id"`
	CropName         *string        `json:"crop_name"`
	Color            *string        `json:"color"`
	SeededAt         *string        `json:"seeded_at"`
	DaysSinceSeeding *int           `json:"days_since_seeding"`
	LastWorkType     *OperationType `json:"last_work_type"`
	LastWorkLabel    *string        `json:"last_work_label"`
	LastWorkDate     *time.Time     `json:"last_work_date"`
}

// MapCropSummary este un rând din legenda hărții culturilor.
type MapCropSummary struct {
	CropID      int64   `json:"crop_id"`
	CropName    string  `json:"crop_name"`
	Color       string  `json:"color"`
	FieldsCount int     `json:"fields_count"`
	TotalAreaHa float64 `json:"total_area_ha"`
}

// MapCropsResponse este FeatureCollection-ul hărții culturilor; `season` și `summary` sunt membri
// suplimentari, permiși de GeoJSON (RFC 7946, 6.1).
type MapCropsResponse struct {
	Type     string           `json:"type"`
	Season   *Season          `json:"season"`
	Features []MapCropFeature `json:"features"`
	Summary  []MapCropSummary `json:"summary"`
	// Terenurile fără cultură în sezon (gri pe hartă).
	FieldsWithoutCrop       int     `json:"fields_without_crop"`
	FieldsWithoutCropAreaHa float64 `json:"fields_without_crop_area_ha"`
}

// ─── Harta lucrărilor: etapa curentă a fiecărui teren ──────────────────────

// MapStageStatus spune dacă etapa terenului e o lucrare în desfășurare sau ultima finalizată.
type MapStageStatus string

const (
	MapStageInProgress MapStageStatus = "in_progress"
	MapStageDone       MapStageStatus = "done"
	MapStageNone       MapStageStatus = "none"
)

// MapStageOperation este o lucrare care poate da etapa terenului: cea în desfășurare (cea mai
// recent începută), ultima finalizată și următoarea planificată.
type MapStageOperation struct {
	FieldID string
	Status  FieldOperationStatus
	Type    OperationType
	// Data relevantă: începutul (în lucru, planificată) sau sfârșitul (finalizată).
	Date time.Time
}

type MapWorkProperties struct {
	FieldID string   `json:"field_id"`
	Name    string   `json:"name"`
	AreaHa  *float64 `json:"area_ha"`
	// Etapa = tipul operațiunii în desfășurare sau, altfel, al ultimei finalizate.
	Stage       *OperationType `json:"stage"`
	StageLabel  *string        `json:"stage_label"`
	StageColor  *string        `json:"stage_color"`
	StageStatus MapStageStatus `json:"stage_status"`
	StageDate   *time.Time     `json:"stage_date"`
	// Zile de la începutul lucrării în desfășurare sau de la finalizarea ultimei lucrări.
	DaysInStage   *int           `json:"days_in_stage"`
	NextWorkType  *OperationType `json:"next_work_type"`
	NextWorkLabel *string        `json:"next_work_label"`
	NextWorkDate  *time.Time     `json:"next_work_date"`
}

// MapStageSummary este un rând din legenda hărții lucrărilor: o lucrare, cu grupa ei.
type MapStageSummary struct {
	Stage           OperationType  `json:"stage"`
	Label           string         `json:"label"`
	Group           OperationGroup `json:"group"`
	GroupLabel      string         `json:"group_label"`
	Color           string         `json:"color"`
	FieldsCount     int            `json:"fields_count"`
	InProgressCount int            `json:"in_progress_count"`
	TotalAreaHa     float64        `json:"total_area_ha"`
}

type MapWorksResponse struct {
	Type     string            `json:"type"`
	Features []MapWorkFeature  `json:"features"`
	Summary  []MapStageSummary `json:"summary"`
	// Terenurile fără nicio lucrare începută sau finalizată (gri pe hartă).
	FieldsWithoutWorks       int     `json:"fields_without_works"`
	FieldsWithoutWorksAreaHa float64 `json:"fields_without_works_area_ha"`
}

// ─── Lucrările unui teren (panoul lateral) ───────────────────────────────────

type MapWorkResource struct {
	ResourceID   int64    `json:"resource_id"`
	ResourceName string   `json:"resource_name"`
	Quantity     float64  `json:"quantity"`
	Unit         string   `json:"unit"`
	Cost         *float64 `json:"cost"`
}

type MapFieldWork struct {
	ID            int64                `json:"id"`
	Type          OperationType        `json:"type"`
	TypeLabel     string               `json:"type_label"`
	TemplateName  *string              `json:"template_name"`
	Status        FieldOperationStatus `json:"status"`
	PlannedStart  *time.Time           `json:"planned_start_at"`
	PlannedEnd    *time.Time           `json:"planned_end_at"`
	ActualStart   *time.Time           `json:"actual_start_at"`
	ActualEnd     *time.Time           `json:"actual_end_at"`
	MachineName   *string              `json:"machine_name"`
	ImplementName *string              `json:"implement_name"`
	OperatorName  *string              `json:"operator_name"`
	Resources     []MapWorkResource    `json:"resources"`
	TotalCost     float64              `json:"total_cost"`
}

// MapFieldWorksResponse sunt ultimele lucrări ale unui teren (cele mai recente întâi).
type MapFieldWorksResponse struct {
	FieldID   string         `json:"field_id"`
	FieldName string         `json:"field_name"`
	Works     []MapFieldWork `json:"works"`
	TotalCost float64        `json:"total_cost"`
}
