package postgres_test

import (
	"database/sql"
	"testing"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/repository/postgres"
	"agri-api/internal/usecase"
)

// reportFixture: două mașini, trei operatori și operațiuni care acoperă fiecare caz numărat de rapoarte.
type reportFixture struct {
	filter                    domain.ReportFilter
	machine1, machine2        int64
	operator1, operator2, op3 int64
}

func seedReportData(t *testing.T, db *sql.DB) reportFixture {
	t.Helper()
	if _, err := db.Exec(`UPDATE farm_settings SET work_day_start = '07:00', work_hours_per_day = 8 WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	from, to := now.AddDate(0, 0, -30), now.AddDate(0, 0, 1)
	day := func(offset int) time.Time { return now.AddDate(0, 0, offset) }

	f := reportFixture{filter: domain.ReportFilter{From: from, To: to}}
	field := insertField(t, db, "Lot raport")
	f.machine1 = insertMachine(t, db, "Tractor A", "TR-A")
	f.machine2 = insertMachine(t, db, "Tractor B", "TR-B")
	f.operator1 = insertOperator(t, db, "Ana")
	f.operator2 = insertOperator(t, db, "Bogdan")
	f.op3 = insertOperator(t, db, "Cristi") // fără operațiuni: apare în raport cu zero

	base := fieldOperation{FieldID: field, OperationType: "soil_preparation"}
	with := func(change func(*fieldOperation)) fieldOperation {
		op := base
		change(&op)
		return op
	}
	// mașina 1, operatorul 1: finalizată la timp
	insertFieldOperation(t, db, with(func(op *fieldOperation) {
		op.MachineID, op.OperatorID, op.Status = &f.machine1, &f.operator1, "completed"
		op.PlannedStart, op.PlannedEnd, op.ActualEnd = day(-10), ptr(day(-8)), ptr(day(-9))
		op.AreaPlannedHa, op.FuelUsedL, op.MachineHours = 10, ptr(50.0), ptr(5.0)
	}))
	// mașina 1, operatorul 1: în lucru, cu sfârșitul planificat depășit (întârziată)
	insertFieldOperation(t, db, with(func(op *fieldOperation) {
		op.MachineID, op.OperatorID, op.Status = &f.machine1, &f.operator1, "in_progress"
		op.PlannedStart, op.PlannedEnd, op.AreaPlannedHa = day(-5), ptr(day(-2)), 4
	}))
	// mașina 1, operatorul 2: planificată în viitor
	insertFieldOperation(t, db, with(func(op *fieldOperation) {
		op.MachineID, op.OperatorID, op.Status = &f.machine1, &f.operator2, "planned"
		op.PlannedStart, op.PlannedEnd, op.AreaPlannedHa = day(-1), ptr(day(3)), 6
	}))
	// mașina 2, operatorul 2: finalizată cu întârziere
	insertFieldOperation(t, db, with(func(op *fieldOperation) {
		op.MachineID, op.OperatorID, op.Status = &f.machine2, &f.operator2, "completed"
		op.PlannedStart, op.PlannedEnd, op.ActualEnd = day(-20), ptr(day(-19)), ptr(day(-15))
		op.AreaPlannedHa, op.FuelUsedL, op.MachineHours = 3, ptr(10.0), ptr(1.0)
	}))
	// excluse din raport: înainte de perioadă și ștearsă
	insertFieldOperation(t, db, with(func(op *fieldOperation) {
		op.MachineID, op.OperatorID, op.Status = &f.machine1, &f.operator1, "completed"
		op.PlannedStart, op.AreaPlannedHa, op.FuelUsedL = day(-60), 100, ptr(999.0)
	}))
	insertFieldOperation(t, db, with(func(op *fieldOperation) {
		op.MachineID, op.OperatorID, op.Status = &f.machine1, &f.operator1, "in_progress"
		op.PlannedStart, op.AreaPlannedHa, op.Deleted = day(-3), 100, true
	}))
	// planificată după perioadă: nu intră în cifrele perioadei, dar e o alocare activă
	insertFieldOperation(t, db, with(func(op *fieldOperation) {
		op.MachineID, op.OperatorID, op.Status = &f.machine2, &f.op3, "planned"
		op.PlannedStart, op.AreaPlannedHa = day(5), 7
	}))
	return f
}

func TestReportFleet_MachineRows(t *testing.T) {
	db := requireDB(t)
	f := seedReportData(t, db)
	repo := postgres.NewReportRepo(db)

	rows, err := repo.GetMachineRows(f.filter)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("mă așteptam la 2 mașini, am %d", len(rows))
	}
	// ordonate după numărul de operațiuni
	m1, m2 := rows[0], rows[1]
	// orele: 5 tastate (lucrare veche, fără zile de lucru) + lucrarea în lucru, cu ziua deschisă de
	// 5 zile: nu e o zi reală, deci 6 zile × 8 h (T61, varianta C)
	if m1.ID != f.machine1 || m1.OperationsCount != 3 || m1.PlannedAreaHa != 20 || m1.FuelUsedL != 50 || m1.HoursInPeriod != 53 {
		t.Errorf("mașina 1: %+v", m1)
	}
	if m2.ID != f.machine2 || m2.OperationsCount != 1 || m2.PlannedAreaHa != 3 || m2.FuelUsedL != 10 || m2.HoursInPeriod != 1 {
		t.Errorf("mașina 2: %+v", m2)
	}
	// alocări active = operațiuni planned/in_progress neșterse, indiferent de perioadă (ca în dashboard)
	if m1.ActiveAssignments != 2 || m2.ActiveAssignments != 1 {
		t.Errorf("alocări active: mașina 1 = %d (aștept 2), mașina 2 = %d (aștept 1)", m1.ActiveAssignments, m2.ActiveAssignments)
	}

	filtered, err := repo.GetMachineRows(domain.ReportFilter{From: f.filter.From, To: f.filter.To, MachineID: f.machine2})
	if err != nil {
		t.Fatal(err)
	}
	if len(filtered) != 1 || filtered[0].ID != f.machine2 {
		t.Errorf("filtrul pe mașină: %+v", filtered)
	}
}

func TestReportOperators_OperatorRows(t *testing.T) {
	db := requireDB(t)
	f := seedReportData(t, db)

	rows, err := postgres.NewReportRepo(db).GetOperatorRows(f.filter)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[int64]domain.ReportOperatorRow{}
	for _, row := range rows {
		byID[row.ID] = row
	}
	if len(rows) != 3 {
		t.Fatalf("mă așteptam la 3 operatori (inclusiv cel fără operațiuni), am %d", len(rows))
	}

	o1 := byID[f.operator1]
	if o1.OperationsCount != 2 || o1.CompletedCount != 1 || o1.InProgressCount != 1 || o1.PlannedCount != 0 ||
		o1.OnTimeCount != 1 || o1.OverdueCount != 1 || o1.PlannedAreaHa != 14 || o1.HoursWorked != 53 {
		t.Errorf("operatorul 1: %+v", o1)
	}
	o2 := byID[f.operator2]
	if o2.OperationsCount != 2 || o2.CompletedCount != 1 || o2.PlannedCount != 1 ||
		o2.OnTimeCount != 0 || o2.OverdueCount != 0 || o2.PlannedAreaHa != 9 || o2.HoursWorked != 1 {
		t.Errorf("operatorul 2 (o finalizare întârziată, o planificare în termen): %+v", o2)
	}
	o3 := byID[f.op3]
	if o3.OperationsCount != 0 || o3.PlannedAreaHa != 0 {
		t.Errorf("operatorul fără operațiuni: %+v", o3)
	}
	// operatorul 3 nu are operațiuni în perioadă, dar are una planificată după ea
	if o1.ActiveAssignments != 1 || o2.ActiveAssignments != 1 || o3.ActiveAssignments != 1 {
		t.Errorf("alocări active: operator 1 = %d, operator 2 = %d, operator 3 = %d (aștept 1 la fiecare)",
			o1.ActiveAssignments, o2.ActiveAssignments, o3.ActiveAssignments)
	}
	// operatorii cu același număr de operațiuni sunt ordonați după nume
	if rows[0].ID != f.operator1 || rows[1].ID != f.operator2 || rows[2].ID != f.op3 {
		t.Errorf("ordinea operatorilor: %v, %v, %v", rows[0].Name, rows[1].Name, rows[2].Name)
	}
}

// T61: orele din rapoarte vin din zilele de lucru, fără să le tasteze cineva: operatorul principal
// și cel de sprijin primesc orele lucrării, utilajul de sprijin pe cele corectate; orele de pe bord
// vin din citirile de la alimentări.
func TestReportHours_FromWorkSessions(t *testing.T) {
	db := requireDB(t)
	repo := postgres.NewReportRepo(db)
	farm := domain.FarmLocation()
	now := time.Now().In(farm)
	at := func(daysAgo, hour, minute int) time.Time {
		d := now.AddDate(0, 0, -daysAgo)
		return time.Date(d.Year(), d.Month(), d.Day(), hour, minute, 0, 0, farm)
	}
	filter := domain.ReportFilter{From: at(10, 0, 0), To: at(-1, 0, 0)}

	field := insertField(t, db, "Tarla ore")
	tractor := insertMachine(t, db, "Tractor ore", "T-ORE-1")
	trailer := insertMachine(t, db, "Tractor remorcă ore", "T-ORE-2")
	ion := insertOperator(t, db, "Ion Ore")
	vasile := insertOperator(t, db, "Vasile Ore")
	end := at(3, 22, 0)
	op := insertFieldOperation(t, db, fieldOperation{FieldID: field, OperationType: "disking", MachineID: &tractor,
		OperatorID: &ion, Status: "completed", PlannedStart: at(3, 7, 0), PlannedEnd: &end, AreaPlannedHa: 20})
	supply := insertCrew(t, db, op, "supply", &trailer, &vasile)
	for _, s := range [][2]time.Time{{at(3, 7, 30), at(3, 17, 30)}, {at(2, 7, 30), at(2, 12, 0)}} {
		if _, err := db.Exec(`INSERT INTO field_operation_sessions (field_operation_id, started_at, ended_at) VALUES ($1, $2, $3)`,
			op, s[0], s[1]); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`UPDATE field_operation_crews SET machine_hours = 6 WHERE id = $1`, supply); err != nil {
		t.Fatal(err)
	}

	operators, err := repo.GetOperatorRows(domain.ReportFilter{From: filter.From, To: filter.To, OperatorID: ion})
	if err != nil || len(operators) != 1 || operators[0].HoursWorked != 14.5 {
		t.Errorf("Ion: 10 h + 4 h 30 din zilele de lucru: %v, %+v", err, operators)
	}
	operators, err = repo.GetOperatorRows(domain.ReportFilter{From: filter.From, To: filter.To, OperatorID: vasile})
	if err != nil || len(operators) != 1 || operators[0].HoursWorked != 14.5 {
		t.Errorf("Vasile, la aprovizionare, are orele lucrării: %v, %+v", err, operators)
	}

	// orele de pe bord: două citiri la tractor, una singură la remorcă
	svc := usecase.NewRefuelService(db, postgres.NewRefuelRepo(db), postgres.NewStockMovementRepo(db))
	fuel := insertStock(t, db, "Motorină ore", 1000, 0, 28)
	for _, r := range []struct {
		machine int64
		at      time.Time
		meter   float64
	}{{tractor, at(3, 6, 45), 1000}, {tractor, at(2, 6, 45), 1012.5}, {trailer, at(3, 6, 50), 500}} {
		refueledAt := r.at
		if _, err := svc.Create(domain.RefuelInput{MachineID: r.machine, ResourceID: fuel, Liters: 50, RefueledAt: &refueledAt, HourMeter: ptr(r.meter)}); err != nil {
			t.Fatal(err)
		}
	}
	machines, err := repo.GetMachineRows(filter)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[int64]domain.ReportMachineRow{}
	for _, row := range machines {
		byID[row.ID] = row
	}
	if m := byID[tractor]; m.HoursInPeriod != 14.5 || m.MeterHours == nil || *m.MeterHours != 12.5 {
		t.Errorf("tractorul: 14,5 h din zile, 12,5 h pe bord: %+v", m)
	}
	if m := byID[trailer]; m.HoursInPeriod != 6 || m.MeterHours != nil {
		t.Errorf("remorca: 6 h corectate, fără două citiri: %+v", m)
	}

	// la finalizare, contorul crește doar cu orele de după ultima citire de bord
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	ops := postgres.NewFieldOperationRepo(db)
	if hours, err := ops.WorkedHoursSinceMeter(tx, op, tractor); err != nil || hours != 4.5 {
		t.Errorf("tractorul, citit înainte de ziua 2: %v, %v", err, hours)
	}
	if hours, err := ops.WorkedHoursSinceMeter(tx, op, trailer); err != nil || hours != 14.5 {
		t.Errorf("remorca, citită înainte de ziua 1: %v, %v", err, hours)
	}
	other := insertMachine(t, db, "Tractor fără citiri", "T-ORE-3")
	if hours, err := ops.WorkedHoursSinceMeter(tx, op, other); err != nil || hours != 14.5 {
		t.Errorf("fără citiri, toate orele: %v, %v", err, hours)
	}
}
