package postgres_test

import (
	"encoding/json"
	"testing"

	"agri-api/internal/domain"
	"agri-api/internal/repository/postgres"
)

// T24 „analiza AI”: consumurile vin doar din lucrările finalizate și neșterse ale culturilor din
// sezon, iar norma se compară cu consumul real al acelorași lucrări (cele cu șablon pe hectar).

func TestAiAnalysisRepo_SeasonRows(t *testing.T) {
	db := requireDB(t)
	repo := postgres.NewAiAnalysisRepo(db)
	north := insertField(t, db, "Nord")
	previous := insertSeason(t, db, "Sezon 2025", "2025-01-01", "2025-12-31")
	season := insertSeason(t, db, "Sezon 2026", "2026-01-01", "2026-12-31")
	wheat := insertCrop(t, db, "Grâu")
	fieldCrop := insertID(t, db, `
		INSERT INTO field_crops (field_id, season_id, crop_id, planted_area_ha, production_total, status)
		VALUES ($1, $2, $3, 10, 50, 'closed') RETURNING id`, north, season, wheat)

	fuel := insertStock(t, db, "Motorină", 100000, 0, 25)
	template := insertID(t, db, `INSERT INTO operation_templates (name, unit, operation_type) VALUES ('Arat', 'ha', 'soil_preparation') RETURNING id`)
	if _, err := db.Exec(`INSERT INTO template_resources (template_id, resource_id, quantity_per_unit) VALUES ($1, $2, 100)`, template, fuel); err != nil {
		t.Fatal(err)
	}
	tractor := insertMachine(t, db, "Fendt", "TR-1")

	op := func(status string, templateID *int64, deleted bool, liters, cost float64) int64 {
		t.Helper()
		var deletedAt any
		if deleted {
			deletedAt = "2026-06-01"
		}
		id := insertID(t, db, `
			INSERT INTO field_operations (field_id, field_crop_id, operation_template_id, operation_type, status,
				planned_start_at, area_planned_ha, area_completed_ha, deleted_at)
			VALUES ($1, $2, $3, CASE WHEN $3::bigint IS NULL THEN 'soil_preparation' END, $4, '2026-04-01', 10, 10, $5)
			RETURNING id`, north, fieldCrop, templateID, status, deletedAt)
		insertCrew(t, db, id, "main", &tractor, nil)
		if _, err := db.Exec(`
			INSERT INTO stock_movements (resource_id, field_operation_id, field_crop_id, movement_type, reason, quantity_delta, resulting_quantity, total_cost)
			VALUES ($1, $2, $3, 'out', 'consumption', $4, 0, $5)`, fuel, id, fieldCrop, -liters, cost); err != nil {
			t.Fatal(err)
		}
		return id
	}
	// cu normă: 1200 L față de 100 L/ha × 10 ha; fără șablon: 50 L; anulată și ștearsă: nu contează
	op("completed", &template, false, 1200, 30000)
	op("completed", nil, false, 50, 1250)
	op("canceled", &template, false, 999, 9999)
	op("completed", &template, true, 999, 9999)

	rows, err := repo.GetSeasonRows(season)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows.FieldCrops) != 1 || rows.FieldCrops[0].AreaHa != 10 || rows.FieldCrops[0].ProductionTotal == nil || *rows.FieldCrops[0].ProductionTotal != 50 {
		t.Fatalf("culturile sezonului: %+v", rows.FieldCrops)
	}
	if len(rows.Consumption) != 1 || rows.Consumption[0].Category != domain.AiCategoryFuel || rows.Consumption[0].Unit != "L" ||
		rows.Consumption[0].Quantity != 1250 || rows.Consumption[0].CostLei != 31250 {
		t.Errorf("consumul real (ambele lucrări finalizate): %+v", rows.Consumption)
	}
	if len(rows.Norms) != 1 || rows.Norms[0].NormQuantity != 1000 || rows.Norms[0].ActualQuantity != 1200 || rows.Norms[0].ActualCostLei != 30000 {
		t.Errorf("norma față de consumul lucrării cu șablon: %+v", rows.Norms)
	}
	if len(rows.Works) != 1 || rows.Works[0].WorkType != domain.OperationTypeSoilPreparation || rows.Works[0].Count != 2 {
		t.Errorf("lucrările finalizate: %+v", rows.Works)
	}
	if len(rows.Machines) != 1 || rows.Machines[0].Name != "Fendt" {
		t.Errorf("utilajele: %+v", rows.Machines)
	}

	if got, err := repo.GetPreviousSeason(season); err != nil || got == nil || got.ID != previous {
		t.Errorf("sezonul anterior: %v, %+v", err, got)
	}
	if got, _ := repo.GetPreviousSeason(previous); got != nil {
		t.Errorf("primul sezon nu are sezon anterior: %+v", got)
	}
}

func TestAiAnalysisRepo_SaveAndRead(t *testing.T) {
	db := requireDB(t)
	repo := postgres.NewAiAnalysisRepo(db)
	season := insertSeason(t, db, "Sezon 2026", "2026-01-01", "2026-12-31")
	author := insertOperator(t, db, "Ana")
	cost, savings, parcel := 0.07, 5000.0, "Nord"

	analysis := &domain.AiAnalysis{
		SeasonID:     season,
		AnalysisType: domain.AiAnalysisOptimizeConsumption,
		Tier:         domain.AiAnalysisTierStandard,
		Model:        "claude-sonnet-5-5",
		InputData:    json.RawMessage(`{"season":"Sezon 2026"}`),
		Result: domain.AiAnalysisResult{
			Summary: "Motorina pe Nord depășește norma.",
			Recommendations: []domain.AiRecommendation{{
				Priority: 1, Category: "motorina", Parcel: &parcel, Finding: "120 L/ha față de 100 L/ha",
				PossibleCauses: []string{"utilaj vechi"}, Action: "Verifică tractorul", EstimatedSavingsLei: &savings,
			}},
			Anomalies: []domain.AiAnomaly{},
			DataGaps:  []string{"starea tehnică a utilajului"},
		},
		InputTokens: 10000, OutputTokens: 5000, CostUSD: &cost, DurationMs: 1500,
	}
	if err := repo.Create(analysis, &author); err != nil {
		t.Fatal(err)
	}
	if analysis.ID == 0 || analysis.CreatedAt.IsZero() {
		t.Fatalf("id și data creării: %+v", analysis)
	}

	list, err := repo.List(season)
	if err != nil || len(list) != 1 {
		t.Fatalf("lista: %v, %+v", err, list)
	}
	if list[0].InputData != nil || list[0].SeasonName != "Sezon 2026" || list[0].CreatedByName == nil || *list[0].CreatedByName != "Ana" {
		t.Errorf("lista, fără datele trimise, cu sezonul și autorul: %+v", list[0])
	}
	if other, _ := repo.List(season + 100); len(other) != 0 {
		t.Errorf("filtrul pe sezon: %+v", other)
	}

	got, err := repo.GetByID(analysis.ID)
	if err != nil || got == nil {
		t.Fatalf("analiza: %v", err)
	}
	rec := got.Result.Recommendations[0]
	if string(got.InputData) != `{"season": "Sezon 2026"}` || got.CostUSD == nil || *got.CostUSD != 0.07 ||
		rec.EstimatedSavingsLei == nil || *rec.EstimatedSavingsLei != 5000 || *rec.Parcel != "Nord" || got.Result.DataGaps[0] != "starea tehnică a utilajului" {
		t.Errorf("analiza citită înapoi: %s / %+v", got.InputData, got)
	}
	if missing, err := repo.GetByID(analysis.ID + 1); err != nil || missing != nil {
		t.Errorf("analiză inexistentă: %v, %+v", err, missing)
	}
}
