package postgres_test

import (
	"testing"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/repository/postgres"
	"agri-api/internal/usecase"
)

// T129: „Consum real” înseamnă lucrări și alimentări. Vânzările, inventarul și mișcările anulate nu
// intră, iar perioada se aplică pe data operațiunii, nu pe cea a înregistrării.
func TestReportStocks_RealConsumption(t *testing.T) {
	db := requireDB(t)
	repo := postgres.NewReportRepo(db)
	month := func(m time.Month) domain.ReportFilter {
		from := time.Date(2026, m, 1, 0, 0, 0, 0, time.UTC)
		return domain.ReportFilter{From: from, To: from.AddDate(0, 1, 0)}
	}
	november, december := month(time.November), month(time.December)

	fuel := insertStock(t, db, "Motorină consum", 1000, 0, 20)
	field := insertField(t, db, "Lot consum")
	otherField := insertField(t, db, "Lot fără consum")
	// planificată în octombrie, consumul e din noiembrie
	operation := insertFieldOperation(t, db, fieldOperation{FieldID: field, OperationType: "plowing", Status: "completed",
		PlannedStart: time.Date(2026, 10, 28, 6, 0, 0, 0, time.UTC), AreaPlannedHa: 10})

	// toate sunt înregistrate azi (created_at), cu data operațiunii dată
	move := func(direction, reason, day string, delta, cost float64, operationID, reversalOf *int64) int64 {
		return insertID(t, db, `
			INSERT INTO stock_movements (resource_id, movement_type, reason, operation_date, quantity_delta,
				resulting_quantity, total_cost, field_operation_id, reversal_of_id)
			VALUES ($1, $2, $3, $4, $5, 0, $6, $7, $8) RETURNING id`,
			fuel, direction, reason, day, delta, cost, operationID, reversalOf)
	}
	check := func(step string, filter domain.ReportFilter, quantity, cost float64) {
		t.Helper()
		rows, err := repo.GetRealConsumption(filter)
		if err != nil {
			t.Fatal(err)
		}
		if quantity == 0 {
			if len(rows) != 0 {
				t.Errorf("%s: nu trebuia niciun consum, am %+v", step, rows)
			}
			return
		}
		if len(rows) != 1 || rows[0].Quantity != quantity || rows[0].Cost != cost {
			t.Errorf("%s: aștept %v L și %v lei, am %+v", step, quantity, cost, rows)
		}
	}

	move("out", "consumption", "2026-11-01", -100, 2000, &operation, nil)
	move("out", "refuel", "2026-11-30", -50, 1000, nil, nil)
	check("lucrare și alimentare, inclusiv prima și ultima zi", november, 150, 3000)
	check("luna în care au fost introduse nu primește nimic", december, 0, 0)

	move("out", "sale", "2026-11-12", -300, 6000, nil, nil)
	check("vânzarea nu e consum", november, 150, 3000)

	move("in", "return", "2026-11-13", 10, 200, nil, nil)
	check("returul scade consumul", november, 140, 2800)

	// alimentată în noiembrie, anulată în decembrie: dispare din noiembrie și nu scade din decembrie
	refuel := move("out", "refuel", "2026-11-20", -40, 800, nil, nil)
	check("alimentarea neanulată se numără", november, 180, 3600)
	move("in", "refuel", "2026-12-02", 40, 800, nil, &refuel)
	check("alimentarea anulată dispare", november, 140, 2800)
	check("anularea nu dă consum negativ", december, 0, 0)

	// filtrul pe teren: lucrarea contează după data consumului, nu după cea planificată
	byField := november
	byField.FieldID = field
	check("filtru pe teren", byField, 100, 2000)
	byField.FieldID = otherField
	check("alt teren", byField, 0, 0)

	totals, err := repo.GetMovementTotals(november)
	if err != nil {
		t.Fatal(err)
	}
	if *totals != (domain.ReportMovementTotals{InCount: 1, InValue: 200, OutCount: 3, OutValue: 9000}) {
		t.Errorf("totalurile din noiembrie: %+v", totals)
	}
	totals, err = repo.GetMovementTotals(december)
	if err != nil {
		t.Fatal(err)
	}
	if *totals != (domain.ReportMovementTotals{}) {
		t.Errorf("anularea unei alimentări nu e o recepție: %+v", totals)
	}
}

// T129: același lucru pe fluxul real, prin serviciul de alimentări.
func TestReportStocks_CancelledRefuelRestoresConsumption(t *testing.T) {
	db := requireDB(t)
	repo := postgres.NewReportRepo(db)
	refuels := usecase.NewRefuelService(db, postgres.NewRefuelRepo(db), postgres.NewStockMovementRepo(db))
	fuel := insertStock(t, db, "Motorină anulată", 500, 0, 20)
	machine := insertMachine(t, db, "Tractor anulat", "T-ANUL")
	actor := insertOperator(t, db, "Gestionar anulări")
	now := time.Now().UTC()
	filter := domain.ReportFilter{From: now.AddDate(0, 0, -7), To: now.AddDate(0, 0, 7)}

	consumed := func() float64 {
		t.Helper()
		rows, err := repo.GetRealConsumption(filter)
		if err != nil {
			t.Fatal(err)
		}
		total := 0.0
		for _, row := range rows {
			total += row.Quantity
		}
		return total
	}
	create := func(liters float64) int64 {
		t.Helper()
		result, err := refuels.Create(domain.RefuelInput{MachineID: machine, ResourceID: fuel, Liters: liters, ActorID: &actor})
		if err != nil {
			t.Fatal(err)
		}
		return result.Refuel.ID
	}

	create(30)
	wrong := create(50)
	if got := consumed(); got != 80 {
		t.Errorf("două alimentări: aștept 80 L, am %v", got)
	}
	if _, err := refuels.Cancel(wrong, &actor); err != nil {
		t.Fatal(err)
	}
	if got := consumed(); got != 30 {
		t.Errorf("după anulare: aștept 30 L, am %v", got)
	}
}
