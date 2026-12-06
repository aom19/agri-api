package postgres_test

import (
	"errors"
	"math"
	"testing"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/repository/postgres"
	"agri-api/internal/usecase"
)

// T72: o lucrare de două zile, cu alimentări, introdusă în urmă de manager, dă aceleași cifre ca
// una trăită în timp real: zile de lucru, ore, progres, motorină din alimentări, data consumului.
func TestPastDays_OperationEnteredAfterTheFact(t *testing.T) {
	db := requireDB(t)
	farm := domain.FarmLocation()
	today := time.Now().In(farm)
	day := func(daysAgo, hour, minute int) time.Time {
		d := today.AddDate(0, 0, -daysAgo)
		return time.Date(d.Year(), d.Month(), d.Day(), hour, minute, 0, 0, farm)
	}
	field := insertField(t, db, "Tarla în urmă")
	tractor := insertMachine(t, db, "T1 în urmă", "T1-URMA")
	fuel := insertStock(t, db, "Motorină în urmă", 1000, 0, 28)
	urea := insertStock(t, db, "Uree în urmă", 500, 0, 2)
	if _, err := db.Exec(`UPDATE resources SET category = 'fertilizer', unit = 'kg' WHERE id = $1`, urea); err != nil {
		t.Fatal(err)
	}
	template := insertID(t, db, `INSERT INTO operation_templates (name, operation_type) VALUES ('Fertilizare în urmă', 'fertilization') RETURNING id`)
	if _, err := db.Exec(`INSERT INTO template_resources (template_id, resource_id, quantity_per_unit) VALUES ($1, $2, 2)`, template, urea); err != nil {
		t.Fatal(err)
	}
	op := insertFieldOperation(t, db, fieldOperation{FieldID: field, TemplateID: &template, MachineID: &tractor,
		Status: "planned", PlannedStart: day(5, 7, 0), AreaPlannedHa: 20})

	ops := postgres.NewFieldOperationRepo(db)
	sessions := usecase.NewWorkSessionService(db, postgres.NewWorkSessionRepo(db), ops)
	refuels := usecase.NewRefuelService(db, postgres.NewRefuelRepo(db), postgres.NewStockMovementRepo(db))
	progress := func(p int) *int { return &p }

	// ziua 1 (acum 4 zile): 07:00–17:00, gata 40%
	if _, err := sessions.AddDay(op, day(4, 7, 0), day(4, 17, 0), progress(40), nil); err != nil {
		t.Fatal(err)
	}
	got, _ := ops.GetByID(op)
	if got.Status != "in_progress" || got.ProgressPercent != 40 || got.ActualStartAt == nil || !got.ActualStartAt.Equal(day(4, 7, 0)) ||
		got.AreaCompletedHa == nil || *got.AreaCompletedHa != 8 {
		t.Fatalf("după ziua 1 adăugată în urmă: %+v", got)
	}
	invalid := []struct {
		name     string
		from, to time.Time
		progress *int
	}{
		{"suprapusă", day(4, 16, 0), day(4, 19, 0), nil},
		{"progres mai mic decât în ziua de dinainte", day(3, 7, 0), day(3, 12, 0), progress(30)},
		{"progres mai mare decât în ziua de după", day(5, 7, 0), day(5, 12, 0), progress(50)},
		{"100%", day(3, 7, 0), day(3, 12, 0), progress(100)},
		{"în viitor", day(-1, 7, 0), day(-1, 12, 0), nil},
		{"peste 24 h", day(3, 7, 0), day(2, 8, 0), nil},
	}
	for _, tc := range invalid {
		if _, err := sessions.AddDay(op, tc.from, tc.to, tc.progress, nil); !errors.Is(err, usecase.ErrInvalidWorkSession) {
			t.Errorf("%s: %v", tc.name, err)
		}
	}

	// alimentările: una trecută în urmă, alta trecută acum și mutată la ora corectă
	at := day(4, 6, 45)
	if _, err := refuels.Create(domain.RefuelInput{MachineID: tractor, ResourceID: fuel, Liters: 150, RefueledAt: &at, HourMeter: ptr(1000.0)}); err != nil {
		t.Fatal(err)
	}
	late, err := refuels.Create(domain.RefuelInput{MachineID: tractor, ResourceID: fuel, Liters: 80})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := refuels.Correct(late.Refuel.ID, domain.RefuelCorrection{RefueledAt: day(3, 6, 45), HourMeter: ptr(999.0)}); err == nil {
		t.Error("orele de pe bord nu scad față de alimentarea anterioară")
	}
	corrected, err := refuels.Correct(late.Refuel.ID, domain.RefuelCorrection{RefueledAt: day(3, 6, 45), HourMeter: ptr(1010.0)})
	if err != nil || !corrected.Refuel.RefueledAt.Equal(day(3, 6, 45)) {
		t.Fatalf("alimentarea mutată la ora corectă: %v, %+v", err, corrected)
	}
	var movementDate string
	if err := db.QueryRow(`SELECT operation_date::text FROM stock_movements WHERE id = $1`, late.Refuel.StockMovementID).Scan(&movementDate); err != nil ||
		movementDate != day(3, 0, 0).Format("2006-01-02") {
		t.Errorf("mișcarea de stoc primește data alimentării: %v, %s", err, movementDate)
	}

	// ziua 2 (acum 3 zile): 07:30–12:00, apoi finalizarea fără zi deschisă
	if _, err := sessions.AddDay(op, day(3, 7, 30), day(3, 12, 0), progress(70), nil); err != nil {
		t.Fatal(err)
	}
	svc := usecase.NewFieldOperationCompletionService(db, ops, postgres.NewStockMovementRepo(db))
	result, err := svc.Complete(op, domain.FieldOperationCompletion{ConsumeFromTemplate: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	done := result.Operation
	if done.ActualEndAt == nil || !done.ActualEndAt.Equal(day(3, 12, 0)) || done.WorkedHours != 14.5 ||
		done.AreaCompletedHa == nil || *done.AreaCompletedHa != 20 {
		t.Errorf("finalizată la sfârșitul ultimei zile, 14,5 h, 20 ha: %+v", done)
	}
	if done.FuelUsedL == nil || math.Abs(*done.FuelUsedL-230) > 0.01 || done.FuelProvisionalL == nil || *done.FuelProvisionalL != 80 {
		t.Errorf("motorina din alimentările trecute în urmă: %+v", done)
	}
	if len(result.Movements) != 1 || result.Movements[0].OperationDate != day(3, 0, 0).Format("2006-01-02") {
		t.Errorf("consumul de uree are data finalizării: %+v", result.Movements)
	}
	if got := stockQuantity(t, db, urea); got != 460 {
		t.Errorf("uree: 500 − 2 × 20 = %v", got)
	}

	// corectarea unei zile nu poate s-o suprapună peste alta
	list, err := sessions.List(op, nil)
	if err != nil || len(list) != 2 {
		t.Fatalf("două zile de lucru: %v, %+v", err, list)
	}
	if _, err := sessions.Review(op, list[1].ID, day(4, 16, 0), day(3, 12, 0)); !errors.Is(err, usecase.ErrInvalidWorkSession) {
		t.Errorf("corectare suprapusă: %v", err)
	}
	assertMovementsExplainStocks(t, db)
}
