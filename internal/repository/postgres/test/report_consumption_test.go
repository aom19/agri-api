package postgres_test

import (
	"math"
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

	// cu un filtru, motorina scăzută la finalizare ține de luna lucrării, ca în Sumar (T145)
	byField := november
	byField.FieldID = field
	check("filtru pe teren, luna consumului", byField, 0, 0)
	byField = month(time.October)
	byField.FieldID = field
	check("filtru pe teren, luna lucrării", byField, 100, 2000)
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

// T145: cu un filtru, motorina din Stocuri vine din împărțirea alimentărilor pe lucrări, pe fiecare
// combustibil, și e aceeași cu „Combustibil consumat” din Sumar. Materialele rămân după data consumului.
func TestReportStocks_FilteredConsumptionHasRefuels(t *testing.T) {
	db := requireDB(t)
	repo := postgres.NewReportRepo(db)
	at := func(day, hour int) time.Time { return time.Date(2026, 5, day, hour, 0, 0, 0, time.UTC) }
	diesel := insertStock(t, db, "Motorină T145", 1000, 0, 20)
	bio := insertStock(t, db, "Biodiesel T145", 1000, 0, 25)
	urea := insertID(t, db, `INSERT INTO resources (name, category, unit, quantity) VALUES ('Uree T145', 'fertilizer', 'kg', 500) RETURNING id`)
	fieldA, fieldB := insertField(t, db, "Lot A T145"), insertField(t, db, "Lot B T145")
	tractor, idle := insertMachine(t, db, "Tractor T145", "T145-1"), insertMachine(t, db, "Tractor oprit T145", "T145-2")
	ion := insertOperator(t, db, "Ion145")

	refuel := func(machine, resource int64, when time.Time, liters, cost float64) {
		movement := insertID(t, db, `INSERT INTO stock_movements (resource_id, movement_type, reason, operation_date, quantity_delta, resulting_quantity, total_cost)
			VALUES ($1, 'out', 'refuel', $2::timestamptz::date, -$3::numeric, 0, $4) RETURNING id`, resource, when, liters, cost)
		insertID(t, db, `INSERT INTO machine_refuels (machine_id, resource_id, liters, refueled_at, stock_movement_id) VALUES ($1, $2, $3, $4, $5) RETURNING id`,
			machine, resource, liters, when, movement)
	}
	work := func(field, kind string, from time.Time, hours int) int64 {
		end := from.Add(time.Duration(hours) * time.Hour)
		op := insertFieldOperation(t, db, fieldOperation{FieldID: field, OperationType: kind, MachineID: &tractor, OperatorID: &ion,
			Status: "completed", PlannedStart: from, PlannedEnd: &end, ActualEnd: &end, AreaPlannedHa: 5})
		if _, err := db.Exec(`INSERT INTO field_operation_sessions (field_operation_id, started_at, ended_at) VALUES ($1, $2, $3)`, op, from, end); err != nil {
			t.Fatal(err)
		}
		return op
	}

	// 100 L de motorină pe 3 h la A și 1 h la B; apoi 60 L de biodiesel doar la A
	refuel(tractor, diesel, at(1, 6), 100, 2000)
	opA := work(fieldA, "plowing", at(1, 8), 3)
	work(fieldB, "disking", at(1, 14), 1)
	refuel(tractor, bio, at(2, 6), 60, 1500)
	work(fieldA, "disking", at(2, 8), 2)
	refuel(idle, diesel, at(3, 6), 500, 10000) // fără lucrare: doar în totalul fără filtru
	if _, err := db.Exec(`INSERT INTO stock_movements (resource_id, movement_type, reason, operation_date, quantity_delta, resulting_quantity, total_cost, field_operation_id)
		VALUES ($1, 'out', 'consumption', '2026-05-01', -40, 0, 80, $2)`, urea, opA); err != nil {
		t.Fatal(err)
	}
	// lucrare veche, cu motorina scăzută la finalizare: se numără o singură dată
	old := insertFieldOperation(t, db, fieldOperation{FieldID: fieldB, OperationType: "harvesting", Status: "completed", PlannedStart: at(10, 8), AreaPlannedHa: 5})
	if _, err := db.Exec(`INSERT INTO stock_movements (resource_id, movement_type, reason, operation_date, quantity_delta, resulting_quantity, total_cost, field_operation_id)
		VALUES ($1, 'out', 'consumption', '2026-05-10', -30, 0, 600, $2)`, diesel, old); err != nil {
		t.Fatal(err)
	}

	type want map[int64][2]float64 // litri (kg) și lei
	may := domain.ReportFilter{From: at(1, 0), To: at(31, 0)}
	with := func(change func(*domain.ReportFilter)) domain.ReportFilter { f := may; change(&f); return f }
	near := func(a, b float64) bool { return math.Abs(a-b) < 0.001 }
	for name, c := range map[string]struct {
		filter domain.ReportFilter
		want   want
	}{
		"fără filtru": {may, want{diesel: {630, 12600}, bio: {60, 1500}, urea: {40, 80}}},
		"teren A":     {with(func(f *domain.ReportFilter) { f.FieldID = fieldA }), want{diesel: {75, 1500}, bio: {60, 1500}, urea: {40, 80}}},
		"teren B":     {with(func(f *domain.ReportFilter) { f.FieldID = fieldB }), want{diesel: {55, 1100}}},
		"tractor":     {with(func(f *domain.ReportFilter) { f.MachineID = tractor }), want{diesel: {100, 2000}, bio: {60, 1500}, urea: {40, 80}}},
		"fără lucru":  {with(func(f *domain.ReportFilter) { f.MachineID = idle }), want{}},
		"operator":    {with(func(f *domain.ReportFilter) { f.OperatorID = ion }), want{diesel: {100, 2000}, bio: {60, 1500}, urea: {40, 80}}},
		"tip":         {with(func(f *domain.ReportFilter) { f.OperationType = "disking" }), want{diesel: {25, 500}, bio: {60, 1500}}},
		"altă lună":   {domain.ReportFilter{From: at(31, 0), To: at(31, 0).AddDate(0, 1, 0), FieldID: fieldA}, want{}},
	} {
		rows, err := repo.GetRealConsumption(c.filter)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(rows) != len(c.want) {
			t.Errorf("%s: %d resurse, trebuia %d: %+v", name, len(rows), len(c.want), rows)
		}
		liters := 0.0
		for _, row := range rows {
			if expected := c.want[row.ResourceID]; !near(row.Quantity, expected[0]) || !near(row.Cost, expected[1]) {
				t.Errorf("%s, %s: %v la %v lei, trebuia %v", name, row.ResourceName, row.Quantity, row.Cost, expected)
			}
			if row.Category == "fuel" {
				liters += row.Quantity
			}
		}
		if c.filter == may {
			continue // fără filtru intră și alimentările fără lucrare
		}
		metrics, err := repo.GetOperationsMetrics(c.filter)
		if err != nil {
			t.Fatal(err)
		}
		if !near(liters, metrics.FuelUsedL) {
			t.Errorf("%s: %v L în Stocuri, %v L în Sumar", name, liters, metrics.FuelUsedL)
		}
	}
}
