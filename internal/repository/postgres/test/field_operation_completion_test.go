package postgres_test

import (
	"math"
	"testing"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/repository/postgres"
	"agri-api/internal/usecase"
)

// T62: combustibilul lucrărilor vine din alimentări, împărțite pe orele lucrate până la alimentarea
// următoare; ultima e provizorie; stocul scade o singură dată, la alimentare, nu și la finalizare.
func TestCompletion_FuelComesFromRefuels(t *testing.T) {
	db := requireDB(t)
	farm := domain.FarmLocation()
	today := time.Now().In(farm)
	day := func(daysAgo, hour, minute int) time.Time {
		d := today.AddDate(0, 0, -daysAgo)
		return time.Date(d.Year(), d.Month(), d.Day(), hour, minute, 0, 0, farm)
	}
	field := insertField(t, db, "Tarla Est motorină")
	tractor := insertMachine(t, db, "T1 motorină", "T1-MOT")
	fuel := insertStock(t, db, "Motorină flotă", 1000, 0, 28)
	template := insertID(t, db, `INSERT INTO operation_templates (name, operation_type) VALUES ('Discuit motorină', 'soil_preparation') RETURNING id`)
	if _, err := db.Exec(`INSERT INTO template_resources (template_id, resource_id, quantity_per_unit) VALUES ($1, $2, 10)`, template, fuel); err != nil {
		t.Fatal(err)
	}
	end := day(3, 22, 0)
	discuit := insertFieldOperation(t, db, fieldOperation{FieldID: field, TemplateID: &template, MachineID: &tractor,
		Status: "planned", PlannedStart: day(3, 7, 0), PlannedEnd: &end, AreaPlannedHa: 20})
	other := insertFieldOperation(t, db, fieldOperation{FieldID: field, OperationType: "plowing", MachineID: &tractor,
		Status: "planned", PlannedStart: day(2, 13, 0), AreaPlannedHa: 5})

	ops := postgres.NewFieldOperationRepo(db)
	refuels := usecase.NewRefuelService(db, postgres.NewRefuelRepo(db), postgres.NewStockMovementRepo(db))
	refuel := func(at time.Time, liters float64) {
		t.Helper()
		if _, err := refuels.Create(domain.RefuelInput{MachineID: tractor, ResourceID: fuel, Liters: liters, RefueledAt: &at}); err != nil {
			t.Fatal(err)
		}
	}
	work := func(op int64, from, to time.Time) {
		t.Helper()
		if err := ops.MarkStarted(op, from, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`UPDATE field_operation_sessions SET ended_at = $2 WHERE field_operation_id = $1 AND ended_at IS NULL`, op, to); err != nil {
			t.Fatal(err)
		}
	}

	// ziua 1: plin 150 L, 10 h lucrate; ziua 2: încă 80 L, apoi 07:30 – 12:00 „Am terminat”
	refuel(day(3, 6, 45), 150)
	work(discuit, day(3, 7, 30), day(3, 17, 30))
	refuel(day(2, 6, 45), 80)
	if err := ops.MarkStarted(discuit, day(2, 7, 30), nil); err != nil {
		t.Fatal(err)
	}
	svc := usecase.NewFieldOperationCompletionService(db, ops, postgres.NewStockMovementRepo(db))
	finishedAt := day(2, 12, 0)
	result, err := svc.Complete(discuit, domain.FieldOperationCompletion{ConsumeFromTemplate: true, ActualEndAt: &finishedAt}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := stockQuantity(t, db, fuel); got != 770 {
		t.Errorf("motorina scade doar la alimentări (1000 − 150 − 80), nu și la finalizare: %v", got)
	}
	op := result.Operation
	if len(result.Movements) != 0 || op.FuelUsedL == nil || *op.FuelUsedL != 230 || op.FuelProvisionalL == nil || *op.FuelProvisionalL != 80 ||
		op.FuelLPerHa == nil || *op.FuelLPerHa != 11.5 || op.FuelNormLPerHa == nil || *op.FuelNormLPerHa != 10 {
		t.Fatalf("150 L din prima alimentare + 80 L provizorii, 11,5 L/ha față de norma de 10: %+v", op)
	}

	// după-amiază, T1 lucrează 6 h pe altă lucrare; a treia alimentare închide intervalul celei de-a
	// doua: cei 80 L se împart 4,5 h / 6 h, iar Discuitul nu mai are nimic provizoriu
	work(other, day(2, 13, 0), day(2, 19, 0))
	refuel(day(1, 6, 45), 60)
	got, err := ops.GetByID(discuit)
	if err != nil {
		t.Fatal(err)
	}
	share := 80 * 4.5 / 10.5
	if got.FuelUsedL == nil || math.Abs(*got.FuelUsedL-(150+share)) > 0.01 || got.FuelProvisionalL != nil && *got.FuelProvisionalL != 0 {
		t.Errorf("Discuitul: 150 + %.2f L, fără provizoriu: %+v", share, got)
	}
	// a patra alimentare, fără lucru între ele: cei 60 L rămân nealocați
	refuel(day(1, 18, 0), 10)
	list, err := refuels.List(domain.RefuelFilter{MachineID: tractor}, nil)
	if err != nil || len(list.Items) != 4 {
		t.Fatalf("alimentările lui T1: %v, %+v", err, list)
	}
	if latest, third := list.Items[0], list.Items[1]; !latest.Provisional || latest.Unallocated || third.Provisional || !third.Unallocated ||
		list.Items[2].Provisional || list.Items[2].Unallocated {
		t.Errorf("ultima e provizorie, a treia nealocată: %+v", list.Items)
	}

	reports := postgres.NewReportRepo(db)
	filter := domain.ReportFilter{From: day(4, 0, 0), To: day(-1, 0, 0), MachineID: tractor}
	machines, err := reports.GetMachineRows(filter)
	if err != nil || len(machines) != 1 {
		t.Fatalf("raportul Flotă: %v, %+v", err, machines)
	}
	if m := machines[0]; math.Abs(m.FuelUsedL-230) > 0.01 || m.RefueledL != 300 || m.UnallocatedL != 60 {
		t.Errorf("T1: 230 L pe lucrări, 300 L alimentați, 60 L nealocați: %+v", m)
	}
	rows, err := reports.GetOperationRows(domain.ReportFilter{From: filter.From, To: filter.To, FieldID: field}, 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.ID == discuit && math.Abs(row.RealCost-(150+share)*28) > 0.05 {
			t.Errorf("costul real include motorina atribuită, la 28 lei/L: %+v", row)
		}
	}
	assertMovementsExplainStocks(t, db)
}

// Estimarea folosește aceeași normă ca finalizarea cu consume_from_template.
func TestCompletion_EstimateMatchesTemplateConsumption(t *testing.T) {
	db := requireDB(t)
	field := insertField(t, db, "Lot estimare")
	resourceID := insertStock(t, db, "Uree", 500, 0, 2)
	if _, err := db.Exec(`UPDATE resources SET category = 'fertilizer', unit = 'kg'`); err != nil {
		t.Fatal(err)
	}
	templateID := insertID(t, db, `INSERT INTO operation_templates (name, operation_type) VALUES ('Fertilizare uree', 'fertilization') RETURNING id`)
	if _, err := db.Exec(`INSERT INTO template_resources (template_id, resource_id, quantity_per_unit) VALUES ($1, $2, 1.5)`, templateID, resourceID); err != nil {
		t.Fatal(err)
	}
	opID := insertFieldOperation(t, db, fieldOperation{FieldID: field, TemplateID: &templateID, Status: "in_progress", PlannedStart: time.Now(), AreaPlannedHa: 12})

	svc := usecase.NewFieldOperationCompletionService(db, postgres.NewFieldOperationRepo(db), postgres.NewStockMovementRepo(db))
	estimate, err := svc.Estimate(opID, ptr(9.5))
	if err != nil {
		t.Fatal(err)
	}
	if len(estimate.Items) != 1 || estimate.Items[0].Quantity != 14.25 || estimate.Items[0].Unit != "kg" || estimate.Items[0].Category != "fertilizer" {
		t.Fatalf("estimare: %+v", estimate)
	}

	if _, err := svc.Complete(opID, domain.FieldOperationCompletion{ConsumeFromTemplate: true, AreaCompletedHa: ptr(9.5)}, nil); err != nil {
		t.Fatal(err)
	}
	if got := stockQuantity(t, db, resourceID); got != 500-estimate.Items[0].Quantity {
		t.Errorf("finalizarea a scăzut altă cantitate decât estimarea: stoc %.4f", got)
	}
}
