package domain

import (
	"encoding/json"
	"time"
)

// T24: analiza AI a consumurilor și costurilor. Sistemul calculează toate cifrele (AiAnalysisData),
// modelul doar le citește și întoarce concluziile structurate (AiAnalysisResult).

// AiAnalysisType este tipul analizei cerute; apare în mesajul către model.
type AiAnalysisType string

const (
	AiAnalysisOptimizeConsumption AiAnalysisType = "optimizare_consumuri"
	AiAnalysisCompareSeasons      AiAnalysisType = "comparatie_sezoane"
	AiAnalysisCompareParcels      AiAnalysisType = "comparatie_parcele"
)

func (t AiAnalysisType) IsValid() bool {
	switch t {
	case AiAnalysisOptimizeConsumption, AiAnalysisCompareSeasons, AiAnalysisCompareParcels:
		return true
	}
	return false
}

// AiAnalysisTier este nivelul ales în interfață: raport standard sau premium (alt model).
type AiAnalysisTier string

const (
	AiAnalysisTierStandard AiAnalysisTier = "standard"
	AiAnalysisTierPremium  AiAnalysisTier = "premium"
)

func (t AiAnalysisTier) IsValid() bool {
	return t == AiAnalysisTierStandard || t == AiAnalysisTierPremium
}

// AiConsumptionCategory este categoria de consum, cu numele din schema răspunsului.
type AiConsumptionCategory string

const (
	AiCategoryFuel       AiConsumptionCategory = "motorina"
	AiCategoryFertilizer AiConsumptionCategory = "fertilizant"
	AiCategorySeed       AiConsumptionCategory = "seminte"
	AiCategoryPesticide  AiConsumptionCategory = "pesticid"
	AiCategoryWater      AiConsumptionCategory = "apa"
)

// AiCategoryOfResource traduce categoria resursei (resource_types.category) în categoria analizei;
// false pentru resursele care nu sunt consumuri analizate (recoltă, altele).
func AiCategoryOfResource(category string) (AiConsumptionCategory, bool) {
	switch category {
	case "fuel":
		return AiCategoryFuel, true
	case "fertilizer":
		return AiCategoryFertilizer, true
	case "seed":
		return AiCategorySeed, true
	case "pesticide":
		return AiCategoryPesticide, true
	case "water":
		return AiCategoryWater, true
	}
	return "", false
}

// ─── Rândurile citite din baza de date ───────────────────────────────────────

// AiFieldCropRow este o cultură pe teren dintr-un sezon.
type AiFieldCropRow struct {
	FieldCropID     int64
	FieldID         string
	FieldName       string
	CropName        string
	AreaHa          float64
	ProductionTotal *float64
}

// AiConsumptionRow este consumul real dintr-o categorie pe o cultură pe teren (ieșiri din stoc
// ale lucrărilor finalizate).
type AiConsumptionRow struct {
	FieldCropID int64
	Category    AiConsumptionCategory
	Unit        string
	Quantity    float64
	CostLei     float64
}

// AiNormRow compară, pe lucrările finalizate care au norme în șablon, consumul normat
// (Σ normă/ha × suprafață) cu consumul real al acelorași lucrări.
type AiNormRow struct {
	FieldCropID    int64
	Category       AiConsumptionCategory
	Unit           string
	NormQuantity   float64
	ActualQuantity float64
	ActualCostLei  float64
}

type AiWorkRow struct {
	FieldCropID int64
	WorkType    OperationType
	Count       int
}

type AiMachineRow struct {
	FieldCropID    int64
	Name           string
	Type           string
	Year           *int
	OperatingHours *float64
}

type AiImplementRow struct {
	FieldCropID   int64
	Name          string
	Type          string
	WorkingWidthM *float64
}

// AiSeasonRows sunt toate rândurile unui sezon, din care se construiește AiAnalysisData.
type AiSeasonRows struct {
	FieldCrops  []AiFieldCropRow
	Consumption []AiConsumptionRow
	Norms       []AiNormRow
	Works       []AiWorkRow
	Machines    []AiMachineRow
	Implements  []AiImplementRow
}

// ─── Datele trimise modelului ────────────────────────────────────────────────

type AiAnalysisData struct {
	Season         string `json:"season"`
	PreviousSeason string `json:"previous_season,omitempty"`
	Currency       string `json:"currency"`
	// Suma tuturor economiilor posibile calculate de sistem.
	TotalPotentialSavings float64           `json:"total_potential_savings"`
	Parcels               []AiParcelData    `json:"parcels"`
	Crops                 []AiCropBenchmark `json:"crops"`
	Notes                 []string          `json:"notes"`
}

type AiParcelData struct {
	Parcel           string              `json:"parcel"`
	Crop             string              `json:"crop"`
	AreaHa           float64             `json:"area_ha"`
	ProductionT      *float64            `json:"production_t"`
	YieldTHa         *float64            `json:"yield_t_ha"`
	TotalCostLei     float64             `json:"total_cost_lei"`
	CostLeiPerHa     float64             `json:"cost_lei_per_ha"`
	CostLeiPerT      *float64            `json:"cost_lei_per_t"`
	Consumption      []AiConsumptionData `json:"consumption"`
	Works            []AiWorkData        `json:"works"`
	Machines         []AiMachineSummary  `json:"machines"`
	Implements       []AiImplementData   `json:"implements"`
	PreviousSeason   *AiPreviousParcel   `json:"previous_season"`
	PotentialSavings float64             `json:"potential_savings"`
}

type AiConsumptionData struct {
	Category   AiConsumptionCategory `json:"category"`
	Unit       string                `json:"unit"`
	Quantity   float64               `json:"quantity"`
	PerHa      float64               `json:"per_ha"`
	CostLei    float64               `json:"cost_lei"`
	CostPerHa  float64               `json:"cost_lei_per_ha"`
	NormPerHa  *float64              `json:"norm_per_ha"`
	FarmAvgHa  *float64              `json:"farm_avg_per_ha"`
	FarmBestHa *float64              `json:"farm_best_per_ha"`
	PrevHa     *float64              `json:"previous_season_per_ha"`
	// Economia calculată de sistem: (consum real − consum normat) × cost mediu pe unitate, doar
	// când consumul depășește norma. Singura sursă pentru economiile din recomandări.
	PotentialSavings float64 `json:"potential_savings"`
}

type AiWorkData struct {
	WorkType string `json:"work_type"`
	Count    int    `json:"count"`
}

type AiMachineSummary struct {
	Name           string   `json:"name"`
	Type           string   `json:"type"`
	Year           *int     `json:"year"`
	OperatingHours *float64 `json:"operating_hours"`
}

type AiImplementData struct {
	Name          string   `json:"name"`
	Type          string   `json:"type"`
	WorkingWidthM *float64 `json:"working_width_m"`
}

// AiPreviousParcel este același teren în sezonul anterior.
type AiPreviousParcel struct {
	Crop         string   `json:"crop"`
	YieldTHa     *float64 `json:"yield_t_ha"`
	CostLeiPerHa float64  `json:"cost_lei_per_ha"`
	CostLeiPerT  *float64 `json:"cost_lei_per_t"`
}

// AiCropBenchmark sunt mediile și cele mai bune valori ale fermei pe o cultură.
type AiCropBenchmark struct {
	Crop            string   `json:"crop"`
	Parcels         int      `json:"parcels"`
	AreaHa          float64  `json:"area_ha"`
	AvgYieldTHa     *float64 `json:"avg_yield_t_ha"`
	BestYieldTHa    *float64 `json:"best_yield_t_ha"`
	AvgCostLeiPerHa float64  `json:"avg_cost_lei_per_ha"`
	AvgCostLeiPerT  *float64 `json:"avg_cost_lei_per_t"`
	BestCostLeiPerT *float64 `json:"best_cost_lei_per_t"`
}

// ─── Răspunsul modelului ─────────────────────────────────────────────────────

type AiAnalysisResult struct {
	Summary         string             `json:"summary"`
	Recommendations []AiRecommendation `json:"recommendations"`
	Anomalies       []AiAnomaly        `json:"anomalies"`
	DataGaps        []string           `json:"data_gaps"`
}

type AiRecommendation struct {
	Priority            int      `json:"priority"`
	Category            string   `json:"category"`
	Parcel              *string  `json:"parcel"`
	WorkType            *string  `json:"work_type"`
	Finding             string   `json:"finding"`
	PossibleCauses      []string `json:"possible_causes"`
	Action              string   `json:"action"`
	EstimatedSavingsLei *float64 `json:"estimated_savings_lei"`
	NeedsAgronomist     bool     `json:"needs_agronomist"`
}

type AiAnomaly struct {
	Parcel string `json:"parcel"`
	Metric string `json:"metric"`
	Note   string `json:"note"`
}

// AiRecommendationCategories sunt categoriile permise în recomandări (enum-ul din schemă).
var AiRecommendationCategories = []string{
	"motorina", "fertilizant", "seminte", "pesticid", "apa", "utilaje", "organizare_lucrari", "altele",
}

// ─── Cererea către model și analiza salvată ──────────────────────────────────

// AiModelRequest este ce primește modelul: textul cererii, construit din date.
type AiModelRequest struct {
	Tier        AiAnalysisTier
	UserMessage string
}

// AiModelResponse este răspunsul modelului, cu consumul de tokeni.
type AiModelResponse struct {
	Model            string
	Result           AiAnalysisResult
	InputTokens      int64
	OutputTokens     int64
	CacheReadTokens  int64
	CacheWriteTokens int64
}

type AiAnalysis struct {
	ID               int64            `json:"id"`
	SeasonID         int64            `json:"season_id"`
	SeasonName       string           `json:"season_name"`
	AnalysisType     AiAnalysisType   `json:"analysis_type"`
	Tier             AiAnalysisTier   `json:"tier"`
	Model            string           `json:"model"`
	InputData        json.RawMessage  `json:"input_data,omitempty" swaggertype:"object"`
	Result           AiAnalysisResult `json:"result"`
	InputTokens      int64            `json:"input_tokens"`
	OutputTokens     int64            `json:"output_tokens"`
	CacheReadTokens  int64            `json:"cache_read_tokens"`
	CacheWriteTokens int64            `json:"cache_write_tokens"`
	CostUSD          *float64         `json:"cost_usd"`
	DurationMs       int64            `json:"duration_ms"`
	CreatedByName    *string          `json:"created_by_name"`
	CreatedAt        time.Time        `json:"created_at"`
}
