package usecase_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/usecase"
)

// T24: cifrele trimise modelului se calculează în Go, iar răspunsul modelului se verifică după
// regulile pe care schema nu le poate impune. Modelul e simulat: niciun test nu face cereri plătite.

func f(v float64) *float64 { return &v }

// aiSeason: grâu pe Nord (10 ha, 50 t) și Sud (5 ha, 20 t), porumb pe Est (8 ha, fără recoltă).
func aiSeasonRows() *domain.AiSeasonRows {
	return &domain.AiSeasonRows{
		FieldCrops: []domain.AiFieldCropRow{
			{FieldCropID: 1, FieldID: "nord", FieldName: "Nord", CropName: "Grâu", AreaHa: 10, ProductionTotal: f(50)},
			{FieldCropID: 2, FieldID: "sud", FieldName: "Sud", CropName: "Grâu", AreaHa: 5, ProductionTotal: f(20)},
			{FieldCropID: 3, FieldID: "est", FieldName: "Est", CropName: "Porumb", AreaHa: 8},
		},
		Consumption: []domain.AiConsumptionRow{
			{FieldCropID: 1, Category: domain.AiCategoryFuel, Unit: "L", Quantity: 1200, CostLei: 30000},
			{FieldCropID: 1, Category: domain.AiCategorySeed, Unit: "kg", Quantity: 2200, CostLei: 22000},
			{FieldCropID: 2, Category: domain.AiCategoryFuel, Unit: "L", Quantity: 400, CostLei: 10000},
			{FieldCropID: 3, Category: domain.AiCategoryFuel, Unit: "L", Quantity: 640, CostLei: 16000},
		},
		Norms: []domain.AiNormRow{
			// Nord: 1200 L reali față de 1000 L normați → 200 L peste normă × 25 lei/L = 5000 lei
			{FieldCropID: 1, Category: domain.AiCategoryFuel, Unit: "L", NormQuantity: 1000, ActualQuantity: 1200, ActualCostLei: 30000},
			// sămânța în normă: nicio economie
			{FieldCropID: 1, Category: domain.AiCategorySeed, Unit: "kg", NormQuantity: 2200, ActualQuantity: 2200, ActualCostLei: 22000},
			// Sud: sub normă
			{FieldCropID: 2, Category: domain.AiCategoryFuel, Unit: "L", NormQuantity: 500, ActualQuantity: 400, ActualCostLei: 10000},
		},
		Works: []domain.AiWorkRow{
			{FieldCropID: 1, WorkType: domain.OperationTypeSoilPreparation, Count: 2},
			{FieldCropID: 1, WorkType: domain.OperationTypeSeeding, Count: 1},
		},
		Machines:   []domain.AiMachineRow{{FieldCropID: 1, Name: "Fendt", Type: "tractor", Year: intPtr(2016), OperatingHours: f(8125)}},
		Implements: []domain.AiImplementRow{{FieldCropID: 1, Name: "Plug", Type: "plow", WorkingWidthM: f(2.4)}},
	}
}

func intPtr(v int) *int { return &v }

func aiPreviousRows() *domain.AiSeasonRows {
	return &domain.AiSeasonRows{
		FieldCrops:  []domain.AiFieldCropRow{{FieldCropID: 9, FieldID: "nord", FieldName: "Nord", CropName: "Porumb", AreaHa: 10, ProductionTotal: f(80)}},
		Consumption: []domain.AiConsumptionRow{{FieldCropID: 9, Category: domain.AiCategoryFuel, Unit: "L", Quantity: 900, CostLei: 20000}},
	}
}

func parcelByName(t *testing.T, data domain.AiAnalysisData, name string) domain.AiParcelData {
	t.Helper()
	for _, parcel := range data.Parcels {
		if parcel.Parcel == name {
			return parcel
		}
	}
	t.Fatalf("lipsește terenul %s", name)
	return domain.AiParcelData{}
}

func consumptionOf(t *testing.T, parcel domain.AiParcelData, category domain.AiConsumptionCategory) domain.AiConsumptionData {
	t.Helper()
	for _, item := range parcel.Consumption {
		if item.Category == category {
			return item
		}
	}
	t.Fatalf("%s: lipsește categoria %s", parcel.Parcel, category)
	return domain.AiConsumptionData{}
}

func eqPtr(value *float64, want float64) bool { return value != nil && *value == want }

func TestAiPotentialSavings(t *testing.T) {
	cases := []struct {
		name string
		norm domain.AiNormRow
		want float64
	}{
		{"peste normă", domain.AiNormRow{NormQuantity: 1000, ActualQuantity: 1200, ActualCostLei: 30000}, 5000},
		{"exact norma", domain.AiNormRow{NormQuantity: 1000, ActualQuantity: 1000, ActualCostLei: 25000}, 0},
		{"sub normă", domain.AiNormRow{NormQuantity: 1000, ActualQuantity: 800, ActualCostLei: 20000}, 0},
		{"fără normă", domain.AiNormRow{NormQuantity: 0, ActualQuantity: 800, ActualCostLei: 20000}, 0},
		{"fără consum", domain.AiNormRow{NormQuantity: 100, ActualQuantity: 0}, 0},
		{"rotunjit la bani", domain.AiNormRow{NormQuantity: 3, ActualQuantity: 10, ActualCostLei: 10}, 7},
	}
	for _, c := range cases {
		if got := usecase.AiPotentialSavings(c.norm); got != c.want {
			t.Errorf("%s: %.2f, vreau %.2f", c.name, got, c.want)
		}
	}
}

func TestBuildAiAnalysisData(t *testing.T) {
	data := usecase.BuildAiAnalysisData(domain.Season{ID: 3, Name: "Sezon 2026"}, &domain.Season{ID: 2, Name: "Sezon 2025"}, aiSeasonRows(), aiPreviousRows())

	if data.Season != "Sezon 2026" || data.PreviousSeason != "Sezon 2025" || data.Currency != "MDL" || len(data.Notes) == 0 {
		t.Errorf("antet: %+v", data)
	}
	nord := parcelByName(t, data, "Nord")
	// 52 000 lei pe 10 ha și 50 t
	if nord.TotalCostLei != 52000 || nord.CostLeiPerHa != 5200 || !eqPtr(nord.CostLeiPerT, 1040) || !eqPtr(nord.YieldTHa, 5) {
		t.Errorf("Nord, costuri și randament: %+v", nord)
	}
	fuel := consumptionOf(t, nord, domain.AiCategoryFuel)
	if fuel.PerHa != 120 || fuel.CostPerHa != 3000 || !eqPtr(fuel.NormPerHa, 100) || fuel.PotentialSavings != 5000 {
		t.Errorf("Nord, motorină: %+v", fuel)
	}
	// media grâului: (1200 + 400) L / 15 ha; cel mai bun: Sud, 80 L/ha
	if !eqPtr(fuel.FarmAvgHa, 106.67) || !eqPtr(fuel.FarmBestHa, 80) {
		t.Errorf("Nord, media și cel mai bun: %v / %v", fuel.FarmAvgHa, fuel.FarmBestHa)
	}
	// același teren în sezonul anterior: 900 L / 10 ha, porumb 8 t/ha
	if !eqPtr(fuel.PrevHa, 90) || nord.PreviousSeason == nil || nord.PreviousSeason.Crop != "Porumb" || !eqPtr(nord.PreviousSeason.YieldTHa, 8) {
		t.Errorf("Nord, sezonul anterior: %v / %+v", fuel.PrevHa, nord.PreviousSeason)
	}
	if seed := consumptionOf(t, nord, domain.AiCategorySeed); seed.PotentialSavings != 0 {
		t.Errorf("sămânța în normă nu are economie: %+v", seed)
	}
	if len(nord.Works) != 2 || nord.Works[0].WorkType != "Altă lucrare a solului" || len(nord.Machines) != 1 || len(nord.Implements) != 1 {
		t.Errorf("Nord, lucrări și utilaje: %+v / %+v / %+v", nord.Works, nord.Machines, nord.Implements)
	}

	sud := parcelByName(t, data, "Sud")
	if sud.PotentialSavings != 0 || sud.PreviousSeason != nil {
		t.Errorf("Sud: sub normă și fără sezon anterior: %+v", sud)
	}
	// porumbul fără recoltă: fără randament și fără cost pe tonă
	est := parcelByName(t, data, "Est")
	if est.YieldTHa != nil || est.CostLeiPerT != nil || est.CostLeiPerHa != 2000 {
		t.Errorf("Est, fără recoltă: %+v", est)
	}
	if data.TotalPotentialSavings != 5000 || nord.PotentialSavings != 5000 {
		t.Errorf("total economii: %.2f (Nord %.2f), vreau 5000", data.TotalPotentialSavings, nord.PotentialSavings)
	}

	// pe cultură: grâu 15 ha, 70 t; cost 62 000 lei → 885,71 lei/t; cel mai bun cost pe tonă: Sud, 500 lei/t
	if len(data.Crops) != 2 || data.Crops[0].Crop != "Grâu" {
		t.Fatalf("culturi: %+v", data.Crops)
	}
	wheat := data.Crops[0]
	if wheat.Parcels != 2 || wheat.AreaHa != 15 || !eqPtr(wheat.AvgYieldTHa, 4.67) || !eqPtr(wheat.BestYieldTHa, 5) ||
		!eqPtr(wheat.AvgCostLeiPerT, 885.71) || !eqPtr(wheat.BestCostLeiPerT, 500) {
		t.Errorf("grâu: %+v", wheat)
	}
}

func aiResult(recs ...domain.AiRecommendation) domain.AiAnalysisResult {
	return domain.AiAnalysisResult{Summary: "  Rezumat.  ", Recommendations: recs}
}

func TestNormalizeAiResult(t *testing.T) {
	data := usecase.BuildAiAnalysisData(domain.Season{Name: "S"}, nil, aiSeasonRows(), nil)
	empty := " "
	result := usecase.NormalizeAiResult(aiResult(
		domain.AiRecommendation{Priority: 1, Category: "utilaje", Finding: "fără economie"},
		domain.AiRecommendation{Priority: 2, Category: "motorina", EstimatedSavingsLei: f(5000), Parcel: &empty},
		// economie inventată: nu există în date
		domain.AiRecommendation{Priority: 3, Category: "seminte", EstimatedSavingsLei: f(1234)},
		domain.AiRecommendation{Priority: 4, Category: "nu-exista"},
		domain.AiRecommendation{Priority: 5, Category: "apa"},
		domain.AiRecommendation{Priority: 6, Category: "pesticid"},
	), data)

	if len(result.Recommendations) != 5 {
		t.Fatalf("cel mult 5 recomandări, am %d", len(result.Recommendations))
	}
	first := result.Recommendations[0]
	if first.Category != "motorina" || !eqPtr(first.EstimatedSavingsLei, 5000) || first.Parcel != nil {
		t.Errorf("prima trebuie să fie economia calculată, cu terenul gol eliminat: %+v", first)
	}
	for i, rec := range result.Recommendations {
		if rec.Priority != i+1 {
			t.Errorf("prioritatea %d: %d", i, rec.Priority)
		}
		if rec.Category == "seminte" && rec.EstimatedSavingsLei != nil {
			t.Errorf("economia inventată trebuie ștearsă: %+v", rec)
		}
		if rec.Category == "nu-exista" {
			t.Error("o categorie necunoscută devine „altele”")
		}
		if rec.PossibleCauses == nil {
			t.Error("possible_causes nu poate fi null")
		}
	}
	// fără economie: ordinea dată de model se păstrează (utilaje, semințe, altele, apă)
	if result.Recommendations[1].Category != "utilaje" || result.Recommendations[3].Category != "altele" {
		t.Errorf("ordinea celor fără economie: %+v", result.Recommendations)
	}
	if result.Summary != "Rezumat." || result.Anomalies == nil || result.DataGaps == nil {
		t.Errorf("rezumat și liste: %+v", result)
	}
}

func TestAiCostUSD(t *testing.T) {
	// Opus 5.5: 10 000 tokeni intrare × 4 $ + 5 000 ieșire × 20 $ + 2 000 citiți din cache × 0,20 $ (pe 1M)
	if cost := usecase.AiCostUSD("claude-opus-5-5", 10000, 5000, 2000, 0); !eqPtr(cost, 0.1404) {
		t.Errorf("Opus 5.5: %v", cost)
	}
	if cost := usecase.AiCostUSD("claude-sonnet-5-5", 10000, 5000, 0, 1000); !eqPtr(cost, 0.0725) {
		t.Errorf("Sonnet 5.5: %v", cost)
	}
	if cost := usecase.AiCostUSD("model-necunoscut", 1, 1, 0, 0); cost != nil {
		t.Errorf("un model fără preț nu are cost: %v", *cost)
	}
}

func newAiService(repo *aiAnalysisRepoMock, model *aiModelMock) *usecase.AiAnalysisService {
	seasons := &cropRepoMock{getSeasonByID: func(id int64) (*domain.Season, error) {
		if id == 3 {
			return &domain.Season{ID: 3, Name: "Sezon 2026"}, nil
		}
		return nil, nil
	}}
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	return usecase.NewAiAnalysisService(repo, seasons, model).WithClock(func() time.Time {
		now = now.Add(1500 * time.Millisecond)
		return now
	})
}

func TestAiAnalysisService_Generate(t *testing.T) {
	repo := &aiAnalysisRepoMock{
		rows:     map[int64]*domain.AiSeasonRows{3: aiSeasonRows(), 2: aiPreviousRows()},
		previous: &domain.Season{ID: 2, Name: "Sezon 2025"},
	}
	model := &aiModelMock{response: &domain.AiModelResponse{
		Model:        "claude-sonnet-5-5",
		Result:       aiResult(domain.AiRecommendation{Category: "motorina", EstimatedSavingsLei: f(999)}),
		InputTokens:  10000,
		OutputTokens: 5000,
	}}
	user := int64(17)

	analysis, err := newAiService(repo, model).Generate(context.Background(), 3, domain.AiAnalysisOptimizeConsumption, domain.AiAnalysisTierStandard, &user)
	if err != nil {
		t.Fatal(err)
	}
	if model.request.Tier != domain.AiAnalysisTierStandard {
		t.Errorf("nivelul ajunge la model: %s", model.request.Tier)
	}
	msg := model.request.UserMessage
	if !strings.Contains(msg, "sezonul Sezon 2026") || !strings.Contains(msg, "Tip analiză: optimizare_consumuri") || !strings.Contains(msg, "<date>") {
		t.Errorf("mesajul către model: %s", msg[:min(len(msg), 300)])
	}
	var sent domain.AiAnalysisData
	if err := json.Unmarshal(analysis.InputData, &sent); err != nil || sent.PreviousSeason != "Sezon 2025" || sent.TotalPotentialSavings != 5000 {
		t.Errorf("datele salvate sunt cele trimise: %v, %+v", err, sent)
	}
	if repo.created != analysis || repo.creator == nil || *repo.creator != 17 {
		t.Errorf("analiza se salvează cu autorul: %+v", repo.creator)
	}
	if analysis.Result.Recommendations[0].EstimatedSavingsLei != nil {
		t.Error("economia care nu e în date se elimină înainte de salvare")
	}
	if !eqPtr(analysis.CostUSD, 0.07) || analysis.Model != "claude-sonnet-5-5" || analysis.DurationMs != 1500 {
		t.Errorf("cost, model, durată: %v %s %d", analysis.CostUSD, analysis.Model, analysis.DurationMs)
	}
}

func TestAiAnalysisService_GenerateErrors(t *testing.T) {
	refused := fmt.Errorf("%w (general_harms)", usecase.ErrAiRefused)
	cases := []struct {
		name     string
		seasonID int64
		kind     domain.AiAnalysisType
		tier     domain.AiAnalysisTier
		rows     *domain.AiSeasonRows
		modelErr error
		want     error
	}{
		{"fără sezon", 0, domain.AiAnalysisCompareParcels, domain.AiAnalysisTierPremium, aiSeasonRows(), nil, usecase.ErrAiInvalidRequest},
		{"tip necunoscut", 3, "altceva", domain.AiAnalysisTierPremium, aiSeasonRows(), nil, usecase.ErrAiInvalidRequest},
		{"nivel necunoscut", 3, domain.AiAnalysisCompareParcels, "gold", aiSeasonRows(), nil, usecase.ErrAiInvalidRequest},
		{"sezon inexistent", 99, domain.AiAnalysisCompareParcels, domain.AiAnalysisTierPremium, aiSeasonRows(), nil, usecase.ErrAiSeasonNotFound},
		{"sezon fără culturi", 3, domain.AiAnalysisCompareParcels, domain.AiAnalysisTierPremium, &domain.AiSeasonRows{}, nil, usecase.ErrAiNoData},
		{"eroarea modelului", 3, domain.AiAnalysisCompareSeasons, domain.AiAnalysisTierPremium, aiSeasonRows(), refused, usecase.ErrAiRefused},
	}
	for _, c := range cases {
		repo := &aiAnalysisRepoMock{rows: map[int64]*domain.AiSeasonRows{3: c.rows}}
		model := &aiModelMock{err: c.modelErr, response: &domain.AiModelResponse{}}
		_, err := newAiService(repo, model).Generate(context.Background(), c.seasonID, c.kind, c.tier, nil)
		if !errors.Is(err, c.want) {
			t.Errorf("%s: %v, vreau %v", c.name, err, c.want)
		}
		if repo.created != nil {
			t.Errorf("%s: o analiză eșuată nu se salvează", c.name)
		}
		if c.want != usecase.ErrAiRefused && model.request != nil {
			t.Errorf("%s: cererea invalidă nu ajunge la model (nu se plătește)", c.name)
		}
	}
}

func TestAiAnalysisService_Get(t *testing.T) {
	svc := newAiService(&aiAnalysisRepoMock{}, &aiModelMock{})
	if _, err := svc.Get(42); !errors.Is(err, usecase.ErrAiAnalysisMissing) {
		t.Errorf("analiză inexistentă: %v", err)
	}
}
