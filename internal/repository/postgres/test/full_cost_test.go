package postgres_test

import (
	"math"
	"testing"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/repository/postgres"
	"agri-api/internal/usecase"
)

// T77: costul complet al culturii = consumabile + motorină din alimentări + manoperă + utilaj, din
// orele lucrate și tarifele pe oră; venitul din vânzările recoltei se împarte pe terenuri după
// producție, iar profitul e venitul minus costul real.
func TestReportCrops_FullCostAndProfit(t *testing.T) {
	db := requireDB(t)
	farm := domain.FarmLocation()
	today := time.Now().In(farm)
	day := func(daysAgo, hour, minute int) time.Time {
		d := today.AddDate(0, 0, -daysAgo)
		return time.Date(d.Year(), d.Month(), d.Day(), hour, minute, 0, 0, farm)
	}
	season := insertSeason(t, db, "Sezon cost complet", day(200, 0, 0).Format("2006-01-02"), day(-100, 0, 0).Format("2006-01-02"))
	grain := insertStock(t, db, "Grâu boabe cost complet", 30000, 0, 0.9)
	crop := insertCrop(t, db, "Grâu cost complet")
	if _, err := db.Exec(`UPDATE crops SET harvest_resource_id = $2 WHERE id = $1`, crop, grain); err != nil {
		t.Fatal(err)
	}
	north, south := insertField(t, db, "Tarla Nord cost"), insertField(t, db, "Tarla Sud cost")
	fieldCrop := func(field string, production float64) int64 {
		return insertID(t, db, `INSERT INTO field_crops (field_id, season_id, crop_id, planted_area_ha, production_total)
			VALUES ($1, $2, $3, 10, $4) RETURNING id`, field, season, crop, production)
	}
	northCrop, southCrop := fieldCrop(north, 20000), fieldCrop(south, 5000)

	operator := insertOperator(t, db, "Ion Tarif")
	tractor := insertMachine(t, db, "T1 tarif", "T1-TARIF")
	if _, err := db.Exec(`UPDATE user_profiles SET hourly_rate = 50 WHERE user_id = $1`, operator); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE machines SET hourly_rate = 100 WHERE id = $1`, tractor); err != nil {
		t.Fatal(err)
	}
	fuel := insertStock(t, db, "Motorină cost complet", 1000, 0, 28)
	urea := insertStock(t, db, "Uree cost complet", 500, 0, 2)
	if _, err := db.Exec(`UPDATE resources SET category = 'fertilizer', unit = 'kg' WHERE id = $1`, urea); err != nil {
		t.Fatal(err)
	}
	template := insertID(t, db, `INSERT INTO operation_templates (name, operation_type) VALUES ('Fertilizare cost complet', 'fertilization') RETURNING id`)
	if _, err := db.Exec(`INSERT INTO template_resources (template_id, resource_id, quantity_per_unit) VALUES ($1, $2, 2)`, template, urea); err != nil {
		t.Fatal(err)
	}
	op := insertFieldOperation(t, db, fieldOperation{FieldID: north, TemplateID: &template, MachineID: &tractor, OperatorID: &operator,
		Status: "planned", PlannedStart: day(3, 7, 0), AreaPlannedHa: 10})
	if _, err := db.Exec(`UPDATE field_operations SET field_crop_id = $2 WHERE id = $1`, op, northCrop); err != nil {
		t.Fatal(err)
	}

	// 100 L la 28 lei, 10 h lucrate (manoperă 50 lei/h, utilaj 100 lei/h), 20 kg uree la 2 lei
	refuelAt := day(3, 6, 45)
	refuels := usecase.NewRefuelService(db, postgres.NewRefuelRepo(db), postgres.NewStockMovementRepo(db))
	if _, err := refuels.Create(domain.RefuelInput{MachineID: tractor, ResourceID: fuel, Liters: 100, RefueledAt: &refuelAt}); err != nil {
		t.Fatal(err)
	}
	ops := postgres.NewFieldOperationRepo(db)
	if _, err := usecase.NewWorkSessionService(db, postgres.NewWorkSessionRepo(db), ops).AddDay(op, day(3, 7, 0), day(3, 17, 0), nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := usecase.NewFieldOperationCompletionService(db, ops, postgres.NewStockMovementRepo(db)).
		Complete(op, domain.FieldOperationCompletion{ConsumeFromTemplate: true}, nil); err != nil {
		t.Fatal(err)
	}

	// vândute 10 t × 1,2 lei; o vânzare anulată nu contează
	movements := usecase.NewStockMovementService(db, postgres.NewStockMovementRepo(db))
	if _, err := movements.Create(domain.StockMovementInput{ResourceID: grain, Reason: domain.ReasonSale, Quantity: 10000, UnitPrice: ptr(1.2)}); err != nil {
		t.Fatal(err)
	}
	cancelled, err := movements.Create(domain.StockMovementInput{ResourceID: grain, Reason: domain.ReasonSale, Quantity: 1000, UnitPrice: ptr(1.3)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := movements.Reverse(cancelled.Movement.ID, "greșit", nil); err != nil {
		t.Fatal(err)
	}

	report, err := usecase.NewReportService(postgres.NewReportRepo(db)).WithCrops(postgres.NewCropRepo(db)).GetCrops(season, "")
	if err != nil {
		t.Fatal(err)
	}
	near := func(got, want float64) bool { return math.Abs(got-want) < 0.01 }
	for _, item := range report.Items {
		switch item.ID {
		case northCrop:
			if !near(item.ConsumablesCost, 40) || !near(item.FuelCost, 2800) || !near(item.LabourCost, 500) || !near(item.MachineCost, 1000) ||
				!near(item.RealCost, 4340) || item.CostPerHa == nil || !near(*item.CostPerHa, 434) {
				t.Errorf("Nord: 40 uree + 2.800 motorină + 500 manoperă + 1.000 utilaj: %+v", item)
			}
			if item.Revenue.Revenue == nil || !near(*item.Revenue.Revenue, 9600) || item.Profit == nil || !near(*item.Profit, 5260) {
				t.Errorf("Nord: 80%% din 12.000 lei, profit 5.260: %+v", item.Revenue)
			}
		case southCrop:
			if item.RealCost != 0 || item.Revenue.Revenue == nil || !near(*item.Revenue.Revenue, 2400) || !near(*item.Profit, 2400) {
				t.Errorf("Sud: fără lucrări, 20%% din venit: %+v", item)
			}
		}
	}
	if len(report.ByCrop) != 1 {
		t.Fatalf("o cultură: %+v", report.ByCrop)
	}
	stat := report.ByCrop[0]
	if !near(stat.RealCost, 4340) || !near(stat.LabourCost, 500) || stat.Revenue.Revenue == nil || !near(*stat.Revenue.Revenue, 12000) ||
		!near(*stat.Profit, 7660) {
		t.Errorf("pe cultură: cost 4.340, venit 12.000, profit 7.660: %+v", stat)
	}
	if report.Totals.Profit == nil || !near(*report.Totals.Profit, 7660) {
		t.Errorf("total: %+v", report.Totals)
	}

	// costul real din celelalte rapoarte include acum manopera și utilajul
	rows, err := postgres.NewReportRepo(db).GetOperationRows(domain.ReportFilter{From: day(5, 0, 0), To: day(-1, 0, 0), FieldID: north}, 10)
	if err != nil || len(rows) != 1 || !near(rows[0].RealCost, 4340) {
		t.Errorf("rândul lucrării în raportul Operațiuni: %v, %+v", err, rows)
	}
	// harta terenului arată și motorina din alimentări, lângă uree
	works, err := postgres.NewMapRepo(db).ListFieldWorks(north, 10)
	if err != nil || len(works) != 1 || len(works[0].Resources) != 2 {
		t.Fatalf("lucrările terenului pe hartă: %v, %+v", err, works)
	}
	for _, res := range works[0].Resources {
		if res.ResourceID == fuel && (res.Quantity != 100 || res.Cost == nil || !near(*res.Cost, 2800)) {
			t.Errorf("motorina pe hartă: %+v", res)
		}
	}
}
