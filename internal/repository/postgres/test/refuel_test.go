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

// T59: alimentarea scade stocul imediat, la prețul mediu, fără nicio finalizare de lucrare;
// mișcarea are motivul „refuel” și utilajul; anularea readuce combustibilul la prețul cu care a
// ieșit. Lucrarea utilajului arată litrii alimentați azi.
func TestRefuels_StockMovementAndCancel(t *testing.T) {
	db := requireDB(t)
	movements := postgres.NewStockMovementRepo(db)
	svc := usecase.NewRefuelService(db, postgres.NewRefuelRepo(db), movements)
	stock := newStockMovementService(db)

	resourceID := insertStock(t, db, "Motorină alimentări", 1000, 900, 28)
	machineID := insertMachine(t, db, "Tractor alimentări", "T-ALIM-1")
	other := insertMachine(t, db, "Tractor fără alimentări", "T-ALIM-2")
	actor := insertOperator(t, db, "Gestionar")

	result, err := svc.Create(domain.RefuelInput{
		MachineID: machineID, ResourceID: resourceID, Liters: 150, HourMeter: ptr(1234.5), Notes: "plin", ActorID: &actor,
	})
	if err != nil {
		t.Fatal(err)
	}
	refuel := result.Refuel
	if refuel.Liters != 150 || *refuel.UnitCost != 28 || *refuel.TotalCost != 4200 || refuel.MachineName != "Tractor alimentări" {
		t.Errorf("alimentarea salvată: %+v", refuel)
	}
	if got := stockQuantity(t, db, resourceID); got != 850 {
		t.Errorf("stocul trebuia să scadă imediat la 850, e %v", got)
	}
	if !result.Movement.BelowMinimum {
		t.Error("850 L sub minimul de 900 trebuie semnalat")
	}

	// jurnalul de mișcări arată utilajul și se poate filtra după el
	journal, err := movements.List(domain.StockMovementFilter{ResourceID: resourceID, MachineID: machineID})
	if err != nil || len(journal) != 1 {
		t.Fatalf("jurnalul filtrat pe utilaj: %v, %d", err, len(journal))
	}
	if journal[0].Reason != domain.ReasonRefuel || journal[0].MachineName == nil || *journal[0].MachineName != "Tractor alimentări" {
		t.Errorf("mișcarea de alimentare: %+v", journal[0])
	}
	if none, _ := movements.List(domain.StockMovementFilter{ResourceID: resourceID, MachineID: other}); len(none) != 0 {
		t.Errorf("alt utilaj nu are mișcări: %d", len(none))
	}

	// lucrarea utilajului arată litrii de azi; fără alimentare, 0
	field := insertField(t, db, "Tarla Alimentări")
	withRefuel := insertFieldOperation(t, db, fieldOperation{FieldID: field, OperationType: "plowing", MachineID: &machineID, Status: "planned", PlannedStart: time.Now(), AreaPlannedHa: 10})
	withoutRefuel := insertFieldOperation(t, db, fieldOperation{FieldID: field, OperationType: "plowing", MachineID: &other, Status: "planned", PlannedStart: time.Now(), AreaPlannedHa: 10})
	operations := postgres.NewFieldOperationRepo(db)
	if op, err := operations.GetByID(withRefuel); err != nil || op.RefueledTodayL == nil || *op.RefueledTodayL != 150 {
		t.Errorf("lucrarea trebuia să arate 150 L azi: %v, %+v", err, op)
	}
	if op, err := operations.GetByID(withoutRefuel); err != nil || op.RefueledTodayL == nil || *op.RefueledTodayL != 0 {
		t.Errorf("fără alimentare azi, 0: %v, %+v", err, op)
	}

	// o achiziție la alt preț schimbă media, dar alimentarea își păstrează costul
	if _, err := stock.Create(domain.StockMovementInput{ResourceID: resourceID, Reason: domain.ReasonPurchase, Quantity: 1150, UnitPrice: ptr(31.0)}); err != nil {
		t.Fatal(err)
	}
	page, err := svc.List(domain.RefuelFilter{MachineID: machineID}, nil)
	if err != nil || len(page.Items) != 1 || *page.Items[0].TotalCost != 4200 {
		t.Fatalf("costul alimentării rămâne 4200: %v, %+v", err, page)
	}
	if page.Summary.Count != 1 || page.Summary.Liters != 150 || page.Summary.TotalCost != 4200 {
		t.Errorf("totalurile: %+v", page.Summary)
	}

	// anularea readuce 150 L la 28 lei, o singură dată
	if _, err := svc.Cancel(refuel.ID, &actor); err != nil {
		t.Fatal(err)
	}
	if got := stockQuantity(t, db, resourceID); got != 2150 {
		t.Errorf("după anulare stocul e %v, nu 2150", got)
	}
	if _, err := svc.Cancel(refuel.ID, &actor); !errors.Is(err, usecase.ErrInvalidRefuel) {
		t.Errorf("a doua anulare trebuie refuzată: %v", err)
	}
	if op, _ := operations.GetByID(withRefuel); op == nil || op.RefueledTodayL == nil || *op.RefueledTodayL != 0 {
		t.Errorf("alimentarea anulată nu se mai numără azi: %+v", op)
	}
	active, _ := svc.List(domain.RefuelFilter{MachineID: machineID}, nil)
	all, _ := svc.List(domain.RefuelFilter{MachineID: machineID, IncludeCancelled: true}, nil)
	if len(active.Items) != 0 || len(all.Items) != 1 || all.Items[0].CancelledAt == nil || all.Summary.Count != 0 {
		t.Errorf("anulata rămâne doar în lista completă și nu intră în totaluri: %+v / %+v", active, all)
	}
	assertMovementsExplainStocks(t, db)
}

func TestRefuels_Validation(t *testing.T) {
	db := requireDB(t)
	svc := usecase.NewRefuelService(db, postgres.NewRefuelRepo(db), postgres.NewStockMovementRepo(db))
	fuel := insertStock(t, db, "Motorină validare", 100, 0, 30)
	machine := insertMachine(t, db, "Tractor validare", "T-VAL-1")
	electric := insertID(t, db, `INSERT INTO machines (name, code, type, fuel_type) VALUES ('Dronă', 'DR-VAL', 'drone', 'electric') RETURNING id`)
	fertilizer := insertID(t, db, `INSERT INTO resources (name, category, unit, quantity) VALUES ('Uree validare', 'fertilizer', 'kg', 100) RETURNING id`)

	cases := []struct {
		name  string
		input domain.RefuelInput
	}{
		{"fără litri", domain.RefuelInput{MachineID: machine, ResourceID: fuel}},
		{"prea mult", domain.RefuelInput{MachineID: machine, ResourceID: fuel, Liters: 5000}},
		{"stoc insuficient", domain.RefuelInput{MachineID: machine, ResourceID: fuel, Liters: 150}},
		{"electric", domain.RefuelInput{MachineID: electric, ResourceID: fuel, Liters: 10}},
		{"nu e combustibil", domain.RefuelInput{MachineID: machine, ResourceID: fertilizer, Liters: 10}},
		{"utilaj inexistent", domain.RefuelInput{MachineID: 999999, ResourceID: fuel, Liters: 10}},
		{"în viitor", domain.RefuelInput{MachineID: machine, ResourceID: fuel, Liters: 10, RefueledAt: ptr(time.Now().Add(time.Hour))}},
		{"prea veche", domain.RefuelInput{MachineID: machine, ResourceID: fuel, Liters: 10, RefueledAt: ptr(time.Now().AddDate(0, -2, 0))}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := svc.Create(tc.input); !errors.Is(err, usecase.ErrInvalidRefuel) {
				t.Errorf("trebuia refuzată: %v", err)
			}
		})
	}
	if got := stockQuantity(t, db, fuel); got != 100 {
		t.Errorf("alimentările refuzate nu ating stocul: %v", got)
	}

	// o alimentare de ieri, uitată, se poate trece; data mișcării e ziua alimentării
	yesterday := time.Now().AddDate(0, 0, -1)
	result, err := svc.Create(domain.RefuelInput{MachineID: machine, ResourceID: fuel, Liters: 40, RefueledAt: &yesterday})
	if err != nil {
		t.Fatal(err)
	}
	if result.Movement.Movement.OperationDate != yesterday.In(time.FixedZone("", 0)).Format("2006-01-02") &&
		result.Movement.Movement.OperationDate != yesterday.Format("2006-01-02") {
		t.Errorf("data mișcării trebuia să fie ziua alimentării: %s", result.Movement.Movement.OperationDate)
	}
}

// T61: orele de pe bord sunt opționale, nu scad față de alimentarea anterioară și țin la zi
// contorul utilajului; o alimentare trecută mai târziu nu-l dă înapoi.
func TestRefuels_HourMeter(t *testing.T) {
	db := requireDB(t)
	svc := usecase.NewRefuelService(db, postgres.NewRefuelRepo(db), postgres.NewStockMovementRepo(db))
	fuel := insertStock(t, db, "Motorină contor", 1000, 0, 30)
	machine := insertMachine(t, db, "Tractor contor", "T-CNT-1")
	meter := func() float64 {
		var hours float64
		if err := db.QueryRow(`SELECT COALESCE(operating_hours, 0) FROM machines WHERE id = $1`, machine).Scan(&hours); err != nil {
			t.Fatal(err)
		}
		return hours
	}
	create := func(at time.Time, hours *float64) error {
		_, err := svc.Create(domain.RefuelInput{MachineID: machine, ResourceID: fuel, Liters: 20, RefueledAt: &at, HourMeter: hours})
		return err
	}
	now := time.Now()
	if err := create(now.Add(-48*time.Hour), ptr(1200.0)); err != nil {
		t.Fatal(err)
	}
	if err := create(now.Add(-time.Hour), ptr(1215.0)); err != nil {
		t.Fatal(err)
	}
	if got := meter(); got != 1215 {
		t.Errorf("contorul utilajului e ultima citire: %v", got)
	}
	if err := create(now, ptr(1100.0)); !errors.Is(err, usecase.ErrInvalidRefuel) {
		t.Errorf("citirea mai mică decât cea anterioară e refuzată: %v", err)
	}
	if err := create(now.Add(-24*time.Hour), ptr(1220.0)); !errors.Is(err, usecase.ErrInvalidRefuel) {
		t.Errorf("o alimentare de ieri nu poate avea mai mult decât cea de azi: %v", err)
	}
	if err := create(now.Add(-24*time.Hour), ptr(1207.0)); err != nil {
		t.Fatal(err)
	}
	if got := meter(); got != 1215 {
		t.Errorf("alimentarea trecută mai târziu nu dă contorul înapoi: %v", got)
	}
	if err := create(now, nil); err != nil {
		t.Errorf("fără ore de pe bord: %v", err)
	}
}

// T136: orele mașinii sunt mereu ultima citire valabilă de pe bord plus orele lucrate după ea.
// Anularea sau corectarea unei citiri greșite nu lasă orele greșite și nu pierde orele lucrate.
func TestRefuels_MeterFollowsValidReadings(t *testing.T) {
	db := requireDB(t)
	svc := usecase.NewRefuelService(db, postgres.NewRefuelRepo(db), postgres.NewStockMovementRepo(db))
	completion := usecase.NewFieldOperationCompletionService(db, postgres.NewFieldOperationRepo(db), postgres.NewStockMovementRepo(db))
	fuel := insertStock(t, db, "Motorină ore", 10000, 0, 30)
	field := insertField(t, db, "Tarla Ore")
	now := time.Now().Truncate(time.Minute)

	newMachine := func(t *testing.T, code string, hours *float64) int64 {
		t.Helper()
		return insertID(t, db, `INSERT INTO machines (name, code, type, operating_hours) VALUES ($1, $1, 'tractor', $2) RETURNING id`, code, hours)
	}
	meter := func(t *testing.T, machine int64, want *float64, when string) {
		t.Helper()
		var got *float64
		if err := db.QueryRow(`SELECT operating_hours::float8 FROM machines WHERE id = $1`, machine).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if (got == nil) != (want == nil) || (got != nil && math.Abs(*got-*want) > 0.001) {
			show := func(v *float64) interface{} {
				if v == nil {
					return "fără ore"
				}
				return *v
			}
			t.Errorf("%s: orele mașinii sunt %v, trebuia %v", when, show(got), show(want))
		}
	}
	refuel := func(t *testing.T, machine int64, at time.Time, hours *float64) int64 {
		t.Helper()
		result, err := svc.Create(domain.RefuelInput{MachineID: machine, ResourceID: fuel, Liters: 20, RefueledAt: &at, HourMeter: hours})
		if err != nil {
			t.Fatal(err)
		}
		return result.Refuel.ID
	}
	cancel := func(t *testing.T, id int64) {
		t.Helper()
		if _, err := svc.Cancel(id, nil); err != nil {
			t.Fatal(err)
		}
	}
	// work finalizează o lucrare cu o zi de lucru între cele două momente
	work := func(t *testing.T, machine int64, from, to time.Time) {
		t.Helper()
		operation := insertFieldOperation(t, db, fieldOperation{FieldID: field, OperationType: "plowing", MachineID: &machine, Status: "in_progress", PlannedStart: from, AreaPlannedHa: 5})
		if _, err := db.Exec(`UPDATE field_operations SET actual_start_at = $2 WHERE id = $1`, operation, from); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`UPDATE field_operation_sessions SET ended_at = $2 WHERE field_operation_id = $1`, operation, to); err != nil {
			t.Fatal(err)
		}
		if _, err := completion.Complete(operation, domain.FieldOperationCompletion{}, nil); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("prima citire anulată, mașină fără ore", func(t *testing.T) {
		machine := newMachine(t, "T136-1", nil)
		wrong := refuel(t, machine, now.Add(-10*time.Hour), ptr(99999.0))
		meter(t, machine, ptr(99999.0), "după alimentare")
		cancel(t, wrong)
		meter(t, machine, nil, "după anulare")

		again := refuel(t, machine, now.Add(-10*time.Hour), ptr(99999.0))
		work(t, machine, now.Add(-6*time.Hour), now.Add(-2*time.Hour))
		cancel(t, again)
		meter(t, machine, ptr(4.0), "anulare după 4 ore lucrate")
	})

	t.Run("prima citire anulată, mașină cu ore", func(t *testing.T) {
		machine := newMachine(t, "T136-2", ptr(2000.0))
		work(t, machine, now.Add(-30*time.Hour), now.Add(-25*time.Hour))
		meter(t, machine, ptr(2005.0), "înainte de alimentare")
		wrong := refuel(t, machine, now.Add(-10*time.Hour), ptr(20050.0))
		// lucrarea a început înaintea alimentării: la finalizare contează doar 3 ore din 5
		work(t, machine, now.Add(-12*time.Hour), now.Add(-7*time.Hour))
		meter(t, machine, ptr(20053.0), "după lucrare")
		cancel(t, wrong)
		meter(t, machine, ptr(2010.0), "după anulare")
	})

	t.Run("revine la citirea anterioară", func(t *testing.T) {
		machine := newMachine(t, "T136-3", nil)
		refuel(t, machine, now.Add(-40*time.Hour), ptr(1000.0))
		work(t, machine, now.Add(-30*time.Hour), now.Add(-22*time.Hour))
		wrong := refuel(t, machine, now.Add(-20*time.Hour), ptr(1900.0))
		work(t, machine, now.Add(-10*time.Hour), now.Add(-8*time.Hour))
		meter(t, machine, ptr(1902.0), "cu citirea greșită")
		cancel(t, wrong)
		meter(t, machine, ptr(1010.0), "după anulare")
	})

	t.Run("anularea unei citiri mai vechi sau fără ore nu schimbă nimic", func(t *testing.T) {
		machine := newMachine(t, "T136-4", nil)
		old := refuel(t, machine, now.Add(-40*time.Hour), ptr(1000.0))
		refuel(t, machine, now.Add(-20*time.Hour), ptr(1008.0))
		without := refuel(t, machine, now.Add(-5*time.Hour), nil)
		cancel(t, old)
		cancel(t, without)
		meter(t, machine, ptr(1008.0), "după anulări")
	})

	t.Run("alimentare trecută mai târziu", func(t *testing.T) {
		machine := newMachine(t, "T136-5", ptr(500.0))
		work(t, machine, now.Add(-10*time.Hour), now.Add(-4*time.Hour))
		late := refuel(t, machine, now.Add(-20*time.Hour), ptr(510.0))
		meter(t, machine, ptr(516.0), "citirea de ieri plus orele de azi")
		cancel(t, late)
		meter(t, machine, ptr(506.0), "după anulare")
	})

	t.Run("corectare", func(t *testing.T) {
		machine := newMachine(t, "T136-6", nil)
		refuel(t, machine, now.Add(-40*time.Hour), ptr(1000.0))
		work(t, machine, now.Add(-30*time.Hour), now.Add(-27*time.Hour))
		last := refuel(t, machine, now.Add(-20*time.Hour), ptr(10035.0))
		correct := func(at time.Time, hours *float64) {
			t.Helper()
			if _, err := svc.Correct(last, domain.RefuelCorrection{RefueledAt: at, HourMeter: hours}); err != nil {
				t.Fatal(err)
			}
		}
		correct(now.Add(-20*time.Hour), ptr(1003.5))
		meter(t, machine, ptr(1003.5), "cifra corectată")
		correct(now.Add(-28*time.Hour), ptr(1003.5))
		meter(t, machine, ptr(1004.5), "mutată înainte de ultima oră lucrată")
		correct(now.Add(-20*time.Hour), nil)
		meter(t, machine, ptr(1003.0), "fără citire")
	})
}
