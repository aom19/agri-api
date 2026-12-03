package usecase

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/repository"
)

// T24: analiza AI a consumurilor și costurilor. Toate cifrele se calculează aici; modelul primește
// datele gata calculate și întoarce doar concluziile, verificate apoi de NormalizeAiResult.

var (
	ErrAiInvalidRequest  = errors.New("cerere de analiză invalidă")
	ErrAiSeasonNotFound  = errors.New("sezonul nu există")
	ErrAiNoData          = errors.New("sezonul nu are culturi pe terenuri de analizat")
	ErrAiAnalysisMissing = errors.New("analiza nu există")
	// Erorile modelului (întoarse, împachetate, de implementarea AiAnalysisModel).
	ErrAiUnavailable = errors.New("serviciul AI nu e disponibil")
	ErrAiRateLimited = errors.New("prea multe cereri către serviciul AI")
	ErrAiRefused     = errors.New("modelul AI a refuzat cererea")
	ErrAiIncomplete  = errors.New("răspunsul modelului AI e incomplet sau invalid")
)

// AiAnalysisModel trimite cererea către modelul AI și întoarce răspunsul structurat.
type AiAnalysisModel interface {
	Analyze(ctx context.Context, request domain.AiModelRequest) (*domain.AiModelResponse, error)
}

// AiSeasonSource găsește sezonul analizat (implementat de repository-ul culturilor).
type AiSeasonSource interface {
	GetSeasonByID(id int64) (*domain.Season, error)
}

type AiAnalysisService struct {
	repo    repository.AiAnalysisRepository
	seasons AiSeasonSource
	model   AiAnalysisModel
	now     func() time.Time
}

func NewAiAnalysisService(repo repository.AiAnalysisRepository, seasons AiSeasonSource, model AiAnalysisModel) *AiAnalysisService {
	return &AiAnalysisService{repo: repo, seasons: seasons, model: model, now: time.Now}
}

// WithClock fixează momentul „acum” (teste).
func (s *AiAnalysisService) WithClock(now func() time.Time) *AiAnalysisService {
	s.now = now
	return s
}

// ─── Prețuri ─────────────────────────────────────────────────────────────────

// aiModelPrice este prețul unui model, în dolari pe milion de tokeni.
type aiModelPrice struct{ input, output, cacheRead, cacheWrite float64 }

// aiModelPrices sunt prețurile modelelor folosite (scrierea în cache costă 1,25 × input, pe 5 minute).
var aiModelPrices = map[string]aiModelPrice{
	"claude-opus-5-5":   {input: 4, output: 20, cacheRead: 0.20, cacheWrite: 5},
	"claude-sonnet-5-5": {input: 2, output: 10, cacheRead: 0.10, cacheWrite: 2.5},
}

// AiCostUSD este costul unei cereri; nil pentru un model fără preț cunoscut (de exemplu un model
// de rezervă care a răspuns în locul celui cerut).
func AiCostUSD(model string, inputTokens, outputTokens, cacheReadTokens, cacheWriteTokens int64) *float64 {
	price, ok := aiModelPrices[model]
	if !ok {
		return nil
	}
	cost := (float64(inputTokens)*price.input + float64(outputTokens)*price.output +
		float64(cacheReadTokens)*price.cacheRead + float64(cacheWriteTokens)*price.cacheWrite) / 1_000_000
	cost = math.Round(cost*10000) / 10000
	return &cost
}

// ─── Datele trimise modelului ────────────────────────────────────────────────

func round2(value float64) float64 {
	return math.Round(value*100) / 100
}

func ratio(value, by float64) float64 {
	if by <= 0 {
		return 0
	}
	return round2(value / by)
}

func ratioPtr(value, by float64) *float64 {
	if by <= 0 {
		return nil
	}
	result := round2(value / by)
	return &result
}

type aiConsumptionKey struct {
	category domain.AiConsumptionCategory
	unit     string
}

// aiParcelTotals sunt consumurile și costul unei culturi pe teren, înainte de rotunjire.
type aiParcelTotals struct {
	row         domain.AiFieldCropRow
	consumption map[aiConsumptionKey]domain.AiConsumptionRow
	norms       map[aiConsumptionKey]domain.AiNormRow
	costLei     float64
}

func aiParcelTotalsOf(rows *domain.AiSeasonRows) []*aiParcelTotals {
	byID := map[int64]*aiParcelTotals{}
	parcels := make([]*aiParcelTotals, 0, len(rows.FieldCrops))
	for _, row := range rows.FieldCrops {
		parcel := &aiParcelTotals{
			row:         row,
			consumption: map[aiConsumptionKey]domain.AiConsumptionRow{},
			norms:       map[aiConsumptionKey]domain.AiNormRow{},
		}
		byID[row.FieldCropID] = parcel
		parcels = append(parcels, parcel)
	}
	for _, item := range rows.Consumption {
		if parcel := byID[item.FieldCropID]; parcel != nil {
			parcel.consumption[aiConsumptionKey{item.Category, item.Unit}] = item
			parcel.costLei += item.CostLei
		}
	}
	for _, item := range rows.Norms {
		if parcel := byID[item.FieldCropID]; parcel != nil {
			parcel.norms[aiConsumptionKey{item.Category, item.Unit}] = item
		}
	}
	return parcels
}

func (p *aiParcelTotals) yield() *float64 {
	if p.row.ProductionTotal == nil || *p.row.ProductionTotal <= 0 {
		return nil
	}
	return ratioPtr(*p.row.ProductionTotal, p.row.AreaHa)
}

func (p *aiParcelTotals) costPerT() *float64 {
	if p.row.ProductionTotal == nil {
		return nil
	}
	return ratioPtr(p.costLei, *p.row.ProductionTotal)
}

// AiPotentialSavings este economia posibilă pe o categorie: consumul peste normă (pe lucrările cu
// normă) × costul mediu real pe unitate. Zero când consumul nu depășește norma.
func AiPotentialSavings(norm domain.AiNormRow) float64 {
	excess := norm.ActualQuantity - norm.NormQuantity
	if norm.NormQuantity <= 0 || excess <= 0 || norm.ActualQuantity <= 0 {
		return 0
	}
	return round2(excess * norm.ActualCostLei / norm.ActualQuantity)
}

var aiCategoryOrder = map[domain.AiConsumptionCategory]int{
	domain.AiCategoryFuel: 0, domain.AiCategoryFertilizer: 1, domain.AiCategorySeed: 2,
	domain.AiCategoryPesticide: 3, domain.AiCategoryWater: 4,
}

// BuildAiAnalysisData calculează datele trimise modelului: pe fiecare cultură pe teren, consumul
// pe hectar față de normă, media și cel mai bun teren al fermei (aceeași cultură) și sezonul
// anterior, plus economiile posibile.
func BuildAiAnalysisData(season domain.Season, previous *domain.Season, rows, previousRows *domain.AiSeasonRows) domain.AiAnalysisData {
	parcels := aiParcelTotalsOf(rows)

	// media și cel mai bun consum pe hectar al fermei, pe cultură și categorie
	type benchmark struct {
		quantity, area float64
		best           *float64
	}
	benchmarks := map[string]map[aiConsumptionKey]*benchmark{}
	for _, parcel := range parcels {
		if parcel.row.AreaHa <= 0 {
			continue
		}
		byKey := benchmarks[parcel.row.CropName]
		if byKey == nil {
			byKey = map[aiConsumptionKey]*benchmark{}
			benchmarks[parcel.row.CropName] = byKey
		}
		for key, item := range parcel.consumption {
			if item.Quantity <= 0 {
				continue
			}
			entry := byKey[key]
			if entry == nil {
				entry = &benchmark{}
				byKey[key] = entry
			}
			entry.quantity += item.Quantity
			entry.area += parcel.row.AreaHa
			perHa := item.Quantity / parcel.row.AreaHa
			if entry.best == nil || perHa < *entry.best {
				entry.best = &perHa
			}
		}
	}

	// același teren în sezonul anterior
	previousByField := map[string]*aiParcelTotals{}
	if previousRows != nil {
		for _, parcel := range aiParcelTotalsOf(previousRows) {
			if _, ok := previousByField[parcel.row.FieldID]; !ok {
				previousByField[parcel.row.FieldID] = parcel
			}
		}
	}

	data := domain.AiAnalysisData{
		Season:   season.Name,
		Currency: "MDL",
		Parcels:  make([]domain.AiParcelData, 0, len(parcels)),
		Crops:    []domain.AiCropBenchmark{},
		Notes: []string{
			"Costurile includ doar resursele consumate din stoc (motorină, fertilizant, semințe, pesticide, apă) la lucrările finalizate; nu includ manopera, amortizarea utilajelor, arenda sau serviciile.",
			"norm_per_ha vine din șabloanele lucrărilor: norma pe hectar × suprafața lucrată, împărțită la suprafața culturii.",
			"potential_savings = (consum real − consum normat) × costul mediu real pe unitate, calculat doar pe lucrările care au normă și doar când consumul depășește norma.",
			"farm_avg_per_ha și farm_best_per_ha compară terenurile cu aceeași cultură din același sezon.",
		},
	}
	if previous != nil {
		data.PreviousSeason = previous.Name
	}

	for _, parcel := range parcels {
		area := parcel.row.AreaHa
		item := domain.AiParcelData{
			Parcel:       parcel.row.FieldName,
			Crop:         parcel.row.CropName,
			AreaHa:       round2(area),
			YieldTHa:     parcel.yield(),
			TotalCostLei: round2(parcel.costLei),
			CostLeiPerHa: ratio(parcel.costLei, area),
			CostLeiPerT:  parcel.costPerT(),
			Consumption:  []domain.AiConsumptionData{},
			Works:        []domain.AiWorkData{},
			Machines:     []domain.AiMachineSummary{},
			Implements:   []domain.AiImplementData{},
		}
		if parcel.row.ProductionTotal != nil {
			production := round2(*parcel.row.ProductionTotal)
			item.ProductionT = &production
		}

		keys := map[aiConsumptionKey]bool{}
		for key := range parcel.consumption {
			keys[key] = true
		}
		for key := range parcel.norms {
			keys[key] = true
		}
		previousParcel := previousByField[parcel.row.FieldID]
		for key := range keys {
			actual := parcel.consumption[key]
			consumption := domain.AiConsumptionData{
				Category:  key.category,
				Unit:      key.unit,
				Quantity:  round2(actual.Quantity),
				PerHa:     ratio(actual.Quantity, area),
				CostLei:   round2(actual.CostLei),
				CostPerHa: ratio(actual.CostLei, area),
			}
			if norm, ok := parcel.norms[key]; ok {
				consumption.NormPerHa = ratioPtr(norm.NormQuantity, area)
				consumption.PotentialSavings = AiPotentialSavings(norm)
			}
			if entry := benchmarks[parcel.row.CropName][key]; entry != nil {
				consumption.FarmAvgHa = ratioPtr(entry.quantity, entry.area)
				best := round2(*entry.best)
				consumption.FarmBestHa = &best
			}
			if previousParcel != nil {
				if previousActual, ok := previousParcel.consumption[key]; ok {
					consumption.PrevHa = ratioPtr(previousActual.Quantity, previousParcel.row.AreaHa)
				}
			}
			item.PotentialSavings += consumption.PotentialSavings
			item.Consumption = append(item.Consumption, consumption)
		}
		sort.Slice(item.Consumption, func(i, j int) bool {
			a, b := item.Consumption[i], item.Consumption[j]
			if aiCategoryOrder[a.Category] != aiCategoryOrder[b.Category] {
				return aiCategoryOrder[a.Category] < aiCategoryOrder[b.Category]
			}
			return a.Unit < b.Unit
		})
		item.PotentialSavings = round2(item.PotentialSavings)
		data.TotalPotentialSavings += item.PotentialSavings

		if previousParcel != nil {
			item.PreviousSeason = &domain.AiPreviousParcel{
				Crop:         previousParcel.row.CropName,
				YieldTHa:     previousParcel.yield(),
				CostLeiPerHa: ratio(previousParcel.costLei, previousParcel.row.AreaHa),
				CostLeiPerT:  previousParcel.costPerT(),
			}
		}
		data.Parcels = append(data.Parcels, item)
	}
	data.TotalPotentialSavings = round2(data.TotalPotentialSavings)

	// lucrări, utilaje și echipamente, pe cultura pe teren
	index := map[int64]int{}
	for i, parcel := range parcels {
		index[parcel.row.FieldCropID] = i
	}
	for _, work := range rows.Works {
		if i, ok := index[work.FieldCropID]; ok {
			data.Parcels[i].Works = append(data.Parcels[i].Works, domain.AiWorkData{WorkType: work.WorkType.Label(), Count: work.Count})
		}
	}
	for _, machine := range rows.Machines {
		if i, ok := index[machine.FieldCropID]; ok {
			data.Parcels[i].Machines = append(data.Parcels[i].Machines, domain.AiMachineSummary{
				Name: machine.Name, Type: machine.Type, Year: machine.Year, OperatingHours: machine.OperatingHours,
			})
		}
	}
	for _, implement := range rows.Implements {
		if i, ok := index[implement.FieldCropID]; ok {
			data.Parcels[i].Implements = append(data.Parcels[i].Implements, domain.AiImplementData{
				Name: implement.Name, Type: implement.Type, WorkingWidthM: implement.WorkingWidthM,
			})
		}
	}

	data.Crops = aiCropBenchmarks(parcels)
	return data
}

// aiCropBenchmarks sunt mediile (ponderate cu suprafața sau producția) și cele mai bune valori pe cultură.
func aiCropBenchmarks(parcels []*aiParcelTotals) []domain.AiCropBenchmark {
	type totals struct {
		parcels                                int
		area, cost, productionArea, production float64
		producedCost                           float64
		bestYield, bestCostPerT                *float64
	}
	byCrop := map[string]*totals{}
	names := []string{}
	for _, parcel := range parcels {
		entry := byCrop[parcel.row.CropName]
		if entry == nil {
			entry = &totals{}
			byCrop[parcel.row.CropName] = entry
			names = append(names, parcel.row.CropName)
		}
		entry.parcels++
		entry.area += parcel.row.AreaHa
		entry.cost += parcel.costLei
		if yield := parcel.yield(); yield != nil {
			entry.productionArea += parcel.row.AreaHa
			entry.production += *parcel.row.ProductionTotal
			entry.producedCost += parcel.costLei
			if entry.bestYield == nil || *yield > *entry.bestYield {
				entry.bestYield = yield
			}
			if costPerT := parcel.costPerT(); costPerT != nil && (entry.bestCostPerT == nil || *costPerT < *entry.bestCostPerT) {
				entry.bestCostPerT = costPerT
			}
		}
	}
	sort.Strings(names)
	result := make([]domain.AiCropBenchmark, 0, len(names))
	for _, name := range names {
		entry := byCrop[name]
		result = append(result, domain.AiCropBenchmark{
			Crop:            name,
			Parcels:         entry.parcels,
			AreaHa:          round2(entry.area),
			AvgYieldTHa:     ratioPtr(entry.production, entry.productionArea),
			BestYieldTHa:    entry.bestYield,
			AvgCostLeiPerHa: ratio(entry.cost, entry.area),
			AvgCostLeiPerT:  ratioPtr(entry.producedCost, entry.production),
			BestCostLeiPerT: entry.bestCostPerT,
		})
	}
	return result
}

// AiUserMessage este mesajul către model, cu datele calculate.
func AiUserMessage(seasonName string, analysisType domain.AiAnalysisType, payload []byte) string {
	return fmt.Sprintf("Analizează datele de mai jos pentru sezonul %s și propune optimizări.\nTip analiză: %s\n\n<date>\n%s\n</date>",
		seasonName, analysisType, payload)
}

// ─── Verificarea răspunsului ─────────────────────────────────────────────────

const aiMaxRecommendations = 5

// aiSavingsValues sunt toate economiile calculate de sistem, singurele care pot apărea în răspuns.
func aiSavingsValues(data domain.AiAnalysisData) []float64 {
	values := []float64{}
	if data.TotalPotentialSavings > 0 {
		values = append(values, data.TotalPotentialSavings)
	}
	for _, parcel := range data.Parcels {
		if parcel.PotentialSavings > 0 {
			values = append(values, parcel.PotentialSavings)
		}
		for _, consumption := range parcel.Consumption {
			if consumption.PotentialSavings > 0 {
				values = append(values, consumption.PotentialSavings)
			}
		}
	}
	return values
}

func trimmedPtr(value *string) *string {
	if value == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*value)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

// NormalizeAiResult aplică regulile pe care schema nu le poate impune: cel mult 5 recomandări,
// economiile doar dintre cele calculate de sistem (altfel null), categorii din listă și ordinea
// după economie, descrescător, cu recomandările fără economie la final.
func NormalizeAiResult(result domain.AiAnalysisResult, data domain.AiAnalysisData) domain.AiAnalysisResult {
	allowed := aiSavingsValues(data)
	categories := map[string]bool{}
	for _, category := range domain.AiRecommendationCategories {
		categories[category] = true
	}

	recommendations := make([]domain.AiRecommendation, 0, len(result.Recommendations))
	for _, rec := range result.Recommendations {
		if !categories[rec.Category] {
			rec.Category = "altele"
		}
		rec.Parcel = trimmedPtr(rec.Parcel)
		rec.WorkType = trimmedPtr(rec.WorkType)
		if rec.EstimatedSavingsLei != nil {
			matched := false
			for _, value := range allowed {
				if math.Abs(value-*rec.EstimatedSavingsLei) < 0.01 {
					matched = true
					break
				}
			}
			if !matched {
				rec.EstimatedSavingsLei = nil
			}
		}
		if rec.PossibleCauses == nil {
			rec.PossibleCauses = []string{}
		}
		recommendations = append(recommendations, rec)
	}
	sort.SliceStable(recommendations, func(i, j int) bool {
		a, b := recommendations[i].EstimatedSavingsLei, recommendations[j].EstimatedSavingsLei
		switch {
		case a != nil && b != nil:
			return *a > *b
		case a != nil:
			return true
		case b != nil:
			return false
		}
		return recommendations[i].Priority < recommendations[j].Priority
	})
	if len(recommendations) > aiMaxRecommendations {
		recommendations = recommendations[:aiMaxRecommendations]
	}
	for i := range recommendations {
		recommendations[i].Priority = i + 1
	}

	result.Summary = strings.TrimSpace(result.Summary)
	result.Recommendations = recommendations
	if result.Anomalies == nil {
		result.Anomalies = []domain.AiAnomaly{}
	}
	if result.DataGaps == nil {
		result.DataGaps = []string{}
	}
	return result
}

// ─── Operații ────────────────────────────────────────────────────────────────

// Generate calculează datele sezonului, cere analiza modelului, o verifică și o salvează.
func (s *AiAnalysisService) Generate(ctx context.Context, seasonID int64, analysisType domain.AiAnalysisType, tier domain.AiAnalysisTier, userID *int64) (*domain.AiAnalysis, error) {
	if seasonID <= 0 {
		return nil, fmt.Errorf("%w: alege un sezon", ErrAiInvalidRequest)
	}
	if !analysisType.IsValid() {
		return nil, fmt.Errorf("%w: tip de analiză necunoscut", ErrAiInvalidRequest)
	}
	if !tier.IsValid() {
		return nil, fmt.Errorf("%w: nivelul raportului e standard sau premium", ErrAiInvalidRequest)
	}
	season, err := s.seasons.GetSeasonByID(seasonID)
	if err != nil {
		return nil, err
	}
	if season == nil {
		return nil, ErrAiSeasonNotFound
	}
	rows, err := s.repo.GetSeasonRows(season.ID)
	if err != nil {
		return nil, err
	}
	if len(rows.FieldCrops) == 0 {
		return nil, ErrAiNoData
	}
	previous, err := s.repo.GetPreviousSeason(season.ID)
	if err != nil {
		return nil, err
	}
	var previousRows *domain.AiSeasonRows
	if previous != nil {
		if previousRows, err = s.repo.GetSeasonRows(previous.ID); err != nil {
			return nil, err
		}
	}

	data := BuildAiAnalysisData(*season, previous, rows, previousRows)
	payload, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return nil, err
	}

	started := s.now()
	response, err := s.model.Analyze(ctx, domain.AiModelRequest{
		Tier:        tier,
		UserMessage: AiUserMessage(season.Name, analysisType, payload),
	})
	if err != nil {
		return nil, err
	}

	analysis := &domain.AiAnalysis{
		SeasonID:         season.ID,
		SeasonName:       season.Name,
		AnalysisType:     analysisType,
		Tier:             tier,
		Model:            response.Model,
		InputData:        payload,
		Result:           NormalizeAiResult(response.Result, data),
		InputTokens:      response.InputTokens,
		OutputTokens:     response.OutputTokens,
		CacheReadTokens:  response.CacheReadTokens,
		CacheWriteTokens: response.CacheWriteTokens,
		CostUSD:          AiCostUSD(response.Model, response.InputTokens, response.OutputTokens, response.CacheReadTokens, response.CacheWriteTokens),
		DurationMs:       s.now().Sub(started).Milliseconds(),
	}
	if err := s.repo.Create(analysis, userID); err != nil {
		return nil, err
	}
	return analysis, nil
}

func (s *AiAnalysisService) List(seasonID int64) ([]domain.AiAnalysis, error) {
	return s.repo.List(seasonID)
}

func (s *AiAnalysisService) Get(id int64) (*domain.AiAnalysis, error) {
	analysis, err := s.repo.GetByID(id)
	if err != nil {
		return nil, err
	}
	if analysis == nil {
		return nil, ErrAiAnalysisMissing
	}
	return analysis, nil
}
