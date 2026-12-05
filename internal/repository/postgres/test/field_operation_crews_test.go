package postgres_test

import (
	"errors"
	"strconv"
	"testing"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/dto"
	"agri-api/internal/repository"
	"agri-api/internal/repository/postgres"
)

// T55: o recoltare cu o combină și două tractoare de transport este o singură lucrare; toți cei
// trei operatori o văd în lista lor, iar fiecare echipaj își păstrează id-ul la editare.
func TestFieldOperationCrews_HarvestWithTransport(t *testing.T) {
	db := requireDB(t)
	repo := postgres.NewFieldOperationRepo(db)
	field := insertField(t, db, "Tarla Recoltare")
	combine := insertMachine(t, db, "Claas Lexion", "CB-T55")
	tractor1, tractor2 := insertMachine(t, db, "Fendt 724", "TR-T55-1"), insertMachine(t, db, "JD 6R", "TR-T55-2")
	ion, ana, vasile := insertOperator(t, db, "IonT55"), insertOperator(t, db, "AnaT55"), insertOperator(t, db, "VasileT55")
	start := time.Now().UTC().Truncate(time.Hour).Add(72 * time.Hour)

	op := &domain.FieldOperation{
		FieldID: field, OperationType: domain.OperationTypeHarvesting, Status: domain.FieldOperationStatusPlanned,
		MachineID: &combine, OperatorID: &ion, PlannedStartAt: &start, PlannedEndAt: ptr(start.Add(8 * time.Hour)),
		SupportCrews: &[]domain.FieldOperationCrew{
			{Role: domain.CrewRoleTransport, MachineID: &tractor1, OperatorID: &ana},
			{Role: domain.CrewRoleTransport, MachineID: &tractor2, OperatorID: &vasile},
		},
	}
	if err := repo.Create(op); err != nil {
		t.Fatal(err)
	}
	saved, err := repo.GetByID(op.ID)
	if err != nil || saved == nil {
		t.Fatalf("GetByID: %v", err)
	}
	if saved.MachineID == nil || *saved.MachineID != combine || saved.OperatorName == nil || *saved.OperatorName != "IonT55" {
		t.Errorf("echipajul principal: %+v", saved)
	}
	if len(saved.SupportCrews) != 2 || saved.SupportCrews[0].Role != "transport" ||
		saved.SupportCrews[0].MachineName == nil || *saved.SupportCrews[0].MachineName != "Fendt 724" ||
		saved.SupportCrews[1].OperatorName == nil || *saved.SupportCrews[1].OperatorName != "VasileT55" {
		t.Fatalf("echipajele de sprijin: %+v", saved.SupportCrews)
	}

	// „lucrările mele”: fiecare operator, din oricare echipaj, vede aceeași lucrare
	for _, operator := range []int64{ion, ana, vasile} {
		list, err := repo.GetAll(repository.FieldOperationFilter{AssignedUserID: operator})
		if err != nil || len(list) != 1 || list[0].ID != op.ID {
			t.Errorf("operatorul %d: %v, %d lucrări", operator, err, len(list))
		}
		if got, err := repo.GetByIDForAssignedUser(op.ID, operator); err != nil || got == nil {
			t.Errorf("operatorul %d nu vede lucrarea: %v", operator, err)
		}
	}
	// filtrul pe utilaj caută și în echipajele de sprijin; căutarea găsește numele lor
	if list, _ := repo.GetAll(repository.FieldOperationFilter{MachineID: strconv.FormatInt(tractor2, 10)}); len(list) != 1 {
		t.Errorf("filtru pe tractorul de transport: %d", len(list))
	}
	if list, _ := repo.GetAll(repository.FieldOperationFilter{Search: "VasileT55"}); len(list) != 1 {
		t.Errorf("căutare după operatorul de transport: %d", len(list))
	}

	// orele corectate rămân la echipaj când lucrarea e editată cu id-ul lui
	firstCrew := saved.SupportCrews[0].ID
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.SetCrewHours(tx, op.ID, firstCrew, 5.5); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	op.SupportCrews = &[]domain.FieldOperationCrew{
		{ID: firstCrew, Role: domain.CrewRoleTransport, MachineID: &tractor1, OperatorID: &ana},
	}
	if err := repo.Update(op.ID, op); err != nil {
		t.Fatal(err)
	}
	saved, _ = repo.GetByID(op.ID)
	if len(saved.SupportCrews) != 1 || saved.SupportCrews[0].ID != firstCrew ||
		saved.SupportCrews[0].MachineHours == nil || *saved.SupportCrews[0].MachineHours != 5.5 {
		t.Errorf("după editare: %+v", saved.SupportCrews)
	}
	if got, _ := repo.GetByIDForAssignedUser(op.ID, vasile); got != nil {
		t.Error("Vasile a fost scos din lucrare, nu o mai vede")
	}
	// fără echipaje trimise (nil), editarea le păstrează
	op.SupportCrews = nil
	if err := repo.Update(op.ID, op); err != nil {
		t.Fatal(err)
	}
	if saved, _ = repo.GetByID(op.ID); len(saved.SupportCrews) != 1 {
		t.Errorf("nil păstrează echipajele: %+v", saved.SupportCrews)
	}

	// aceeași resursă în două echipaje: eroare clară, nimic salvat
	op.SupportCrews = &[]domain.FieldOperationCrew{{Role: domain.CrewRoleTransport, MachineID: &combine}}
	if err := repo.Update(op.ID, op); !errors.Is(err, repository.ErrCrewDuplicate) {
		t.Errorf("combina de două ori: %v", err)
	}
	if saved, _ = repo.GetByID(op.ID); len(saved.SupportCrews) != 1 || saved.SupportCrews[0].ID != firstCrew {
		t.Errorf("tranzacția trebuie anulată: %+v", saved.SupportCrews)
	}
}

// Suprapunerile țin cont de toate echipajele: tractorul de transport al unei recoltări e ocupat
// și pentru alte lucrări din același interval.
func TestFieldOperationCrews_ConflictsAcrossCrews(t *testing.T) {
	db := requireDB(t)
	repo := postgres.NewFieldOperationRepo(db)
	field := insertField(t, db, "Tarla Conflict Echipaje")
	combine, tractor := insertMachine(t, db, "Combina C", "CB-T55-C"), insertMachine(t, db, "Tractor C", "TR-T55-C")
	ion, ana := insertOperator(t, db, "IonC55"), insertOperator(t, db, "AnaC55")
	day := time.Now().UTC().Truncate(time.Hour).Add(96 * time.Hour)

	harvest := insertFieldOperation(t, db, fieldOperation{
		FieldID: field, OperationType: "harvesting", Status: "planned", MachineID: &combine, OperatorID: &ion,
		PlannedStart: day, PlannedEnd: ptr(day.Add(6 * time.Hour)), AreaPlannedHa: 20,
	})
	insertCrew(t, db, harvest, "transport", &tractor, &ana)
	plowing := insertFieldOperation(t, db, fieldOperation{
		FieldID: field, OperationType: "plowing", Status: "planned", MachineID: &tractor,
		PlannedStart: day.Add(2 * time.Hour), PlannedEnd: ptr(day.Add(4 * time.Hour)), AreaPlannedHa: 5,
	})

	saved, err := repo.GetByID(plowing)
	if err != nil {
		t.Fatal(err)
	}
	if len(saved.Conflicts) != 1 || saved.Conflicts[0].OperationID != harvest ||
		len(saved.Conflicts[0].Shared) != 1 || saved.Conflicts[0].Shared[0] != (dto.SharedResource{Kind: "machine", Name: "Tractor C"}) {
		t.Errorf("arătul se suprapune cu transportul recoltării: %+v", saved.Conflicts)
	}

	// în formular: Ana (doar transport) e ocupată în intervalul recoltării
	got, err := repo.FindConflicts(repository.FieldOperationConflictQuery{
		OperatorIDs: []int64{ana}, StartAt: day.Add(time.Hour), EndAt: ptr(day.Add(2 * time.Hour)),
	})
	if err != nil || len(got) != 1 || got[0].OperationID != harvest || got[0].Resources[0] != dto.ConflictResourceOperator {
		t.Errorf("Ana pe transport: %v, %+v", err, got)
	}

	// pornirea: recoltarea în lucru blochează tractorul pentru orice altă lucrare
	if _, err := db.Exec(`UPDATE field_operations SET status = 'in_progress' WHERE id = $1`, harvest); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO field_operation_sessions (field_operation_id, started_at) VALUES ($1, NOW() - INTERVAL '3 hours')`, harvest); err != nil {
		t.Fatal(err)
	}
	busy, err := repo.InProgressConflicts(repository.FieldOperationConflictQuery{ExcludeID: plowing, MachineIDs: []int64{tractor}})
	if err != nil || len(busy) != 1 || busy[0].OperationID != harvest {
		t.Errorf("tractorul e pe recoltare: %v, %+v", err, busy)
	}

	// monitorul de depășire anunță toți operatorii lucrării
	if _, err := db.Exec(`UPDATE field_operations SET planned_end_at = NOW() - INTERVAL '1 hour', planned_start_at = NOW() - INTERVAL '3 hours' WHERE id = $1`, harvest); err != nil {
		t.Fatal(err)
	}
	overdue, err := repo.GetOverdueInProgress(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range overdue {
		if item.ID == harvest {
			found = true
			if len(item.OperatorUserIDs) != 2 || item.OperatorUserIDs[0] != ion || item.OperatorUserIDs[1] != ana {
				t.Errorf("destinatarii depășirii: %v", item.OperatorUserIDs)
			}
		}
	}
	if !found {
		t.Error("recoltarea depășită lipsește")
	}
}

// Rapoartele Flotă și Operatori: lucrările și orele se numără în oricare echipaj; suprafața și
// combustibilul rămân ale echipajului principal.
func TestFieldOperationCrews_Reports(t *testing.T) {
	db := requireDB(t)
	repo := postgres.NewReportRepo(db)
	field := insertField(t, db, "Tarla Raport Echipaje")
	combine, tractor := insertMachine(t, db, "Combina R", "CB-T55-R"), insertMachine(t, db, "Tractor R", "TR-T55-R")
	ion, ana := insertOperator(t, db, "IonR55"), insertOperator(t, db, "AnaR55")
	end := time.Date(2026, 7, 10, 18, 0, 0, 0, time.UTC)

	harvest := insertFieldOperation(t, db, fieldOperation{
		FieldID: field, OperationType: "harvesting", Status: "completed", MachineID: &combine, OperatorID: &ion,
		PlannedStart: end.Add(-10 * time.Hour), PlannedEnd: &end, ActualEnd: &end, AreaPlannedHa: 30,
		MachineHours: ptr(9.0), FuelUsedL: ptr(120.0),
	})
	transport := insertCrew(t, db, harvest, "transport", &tractor, &ana)
	if _, err := db.Exec(`UPDATE field_operation_crews SET machine_hours = 7 WHERE id = $1`, transport); err != nil {
		t.Fatal(err)
	}
	filter := domain.ReportFilter{From: time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC), FieldID: field}

	machines, err := repo.GetMachineRows(filter)
	if err != nil {
		t.Fatal(err)
	}
	byMachine := map[int64]domain.ReportMachineRow{}
	for _, row := range machines {
		byMachine[row.ID] = row
	}
	if row := byMachine[combine]; row.OperationsCount != 1 || row.PlannedAreaHa != 30 || row.FuelUsedL != 120 || row.HoursInPeriod != 9 {
		t.Errorf("combina: %+v", row)
	}
	if row := byMachine[tractor]; row.OperationsCount != 1 || row.PlannedAreaHa != 0 || row.FuelUsedL != 0 || row.HoursInPeriod != 7 {
		t.Errorf("tractorul de transport: %+v", row)
	}

	operators, err := repo.GetOperatorRows(filter)
	if err != nil {
		t.Fatal(err)
	}
	byOperator := map[int64]domain.ReportOperatorRow{}
	for _, row := range operators {
		byOperator[row.ID] = row
	}
	if row := byOperator[ion]; row.OperationsCount != 1 || row.CompletedCount != 1 || row.PlannedAreaHa != 30 {
		t.Errorf("Ion (principal): %+v", row)
	}
	if row := byOperator[ana]; row.OperationsCount != 1 || row.CompletedCount != 1 || row.PlannedAreaHa != 0 {
		t.Errorf("Ana (transport): %+v", row)
	}

	// filtrul pe operator: lucrarea apare și pentru operatorul de transport
	metrics, err := repo.GetOperationsMetrics(domain.ReportFilter{From: filter.From, To: filter.To, OperatorID: ana})
	if err != nil || metrics.OperationsTotal != 1 || metrics.MachinesUsed != 2 || metrics.OperatorsUsed != 2 {
		t.Errorf("metrici pentru Ana: %v, %+v", err, metrics)
	}
}

// Migrația 068: utilajul, echipamentul și operatorul de pe lucrare devin echipajul ei principal;
// o lucrare fără niciunul nu primește echipaj. Down le pune înapoi pe lucrare.
func TestFieldOperationCrews_MigrationMovesMainCrew(t *testing.T) {
	db := requireDB(t)
	const migration = "000068_field_operation_crews"
	runMigrationFile(t, db, migration+".down.sql")
	applied := false
	t.Cleanup(func() {
		if !applied {
			runMigrationFile(t, db, migration+".up.sql")
		}
	})

	field := insertField(t, db, "Tarla Migrare Echipaje")
	machine, operator := insertMachine(t, db, "Tractor M", "TR-T55-M"), insertOperator(t, db, "IonM55")
	withCrew := insertID(t, db, `
		INSERT INTO field_operations (field_id, operation_type, status, machine_id, operator_id)
		VALUES ($1, 'plowing', 'planned', $2, $3) RETURNING id`, field, machine, operator)
	withoutCrew := insertID(t, db, `
		INSERT INTO field_operations (field_id, operation_type, status) VALUES ($1, 'plowing', 'planned') RETURNING id`, field)

	runMigrationFile(t, db, migration+".up.sql")
	applied = true

	var role string
	var gotMachine, gotOperator int64
	if err := db.QueryRow(`SELECT role, machine_id, operator_id FROM field_operation_crews WHERE field_operation_id = $1`, withCrew).
		Scan(&role, &gotMachine, &gotOperator); err != nil {
		t.Fatal(err)
	}
	if role != "main" || gotMachine != machine || gotOperator != operator {
		t.Errorf("echipajul principal: %s %d %d", role, gotMachine, gotOperator)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM field_operation_crews WHERE field_operation_id = $1`, withoutCrew).Scan(&count); err != nil || count != 0 {
		t.Errorf("lucrarea fără resurse nu are echipaj: %v, %d", err, count)
	}
	var column int
	if err := db.QueryRow(`SELECT COUNT(*) FROM information_schema.columns WHERE table_name = 'field_operations' AND column_name IN ('machine_id', 'implement_id', 'operator_id')`).Scan(&column); err != nil || column != 0 {
		t.Errorf("coloanele vechi trebuie să dispară: %v, %d", err, column)
	}
}
