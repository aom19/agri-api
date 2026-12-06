package postgres_test

import (
	"errors"
	"testing"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/dto"
	"agri-api/internal/repository"
	"agri-api/internal/repository/postgres"
	"agri-api/internal/usecase"
)

// T60: o lucrare de 3 zile are 3 zile de lucru, progresul crește în fiecare seară și nu apare ca
// depășită peste noapte; ziua uitată deschisă se închide singură și e „de verificat”.
func TestWorkSessions_ThreeDayOperation(t *testing.T) {
	db := requireDB(t)
	if _, err := db.Exec(`UPDATE farm_settings SET work_day_start = '07:00', work_hours_per_day = 8 WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	ops := postgres.NewFieldOperationRepo(db)
	clock := time.Time{}
	svc := usecase.NewWorkSessionService(db, postgres.NewWorkSessionRepo(db), ops).
		WithClock(func() time.Time { return clock })

	farm := domain.FarmLocation()
	day := func(d, hour, minute int) time.Time { return time.Date(2026, 11, d, hour, minute, 0, 0, farm) }

	field := insertField(t, db, "Tarla Est sesiuni")
	tractor := insertMachine(t, db, "Tractor sesiuni", "T-SES-1")
	ion := insertOperator(t, db, "Ion Sesiuni")
	end := day(4, 15, 0)
	op := insertFieldOperation(t, db, fieldOperation{
		FieldID: field, OperationType: "disking", MachineID: &tractor, OperatorID: &ion,
		Status: "planned", PlannedStart: day(2, 7, 0), PlannedEnd: &end, AreaPlannedHa: 30,
	})
	other := insertFieldOperation(t, db, fieldOperation{
		FieldID: field, OperationType: "plowing", MachineID: &tractor, Status: "planned", PlannedStart: day(3, 7, 0),
	})

	got, err := ops.GetByID(op)
	if err != nil {
		t.Fatal(err)
	}
	if got.PlannedWorkHours == nil || *got.PlannedWorkHours != 24 || *got.PlannedWorkDays != 3 || !got.MultiDay || got.WorkHoursPerDay != 8 {
		t.Fatalf("planificarea pe 3 zile: %+v", got)
	}

	// ziua 1: 07:30–15:30, 40%
	if err := ops.MarkStarted(op, day(2, 7, 30), &ion); err != nil {
		t.Fatal(err)
	}
	busy, _ := ops.InProgressConflicts(repository.FieldOperationConflictQuery{ExcludeID: other, MachineIDs: []int64{tractor}})
	if len(busy) != 1 {
		t.Errorf("cât se lucrează, tractorul e ocupat: %+v", busy)
	}
	clock = day(2, 15, 30)
	after, err := svc.Stop(op, 40, &ion, &ion)
	if err != nil {
		t.Fatal(err)
	}
	if after.Status != "in_progress" || after.ProgressPercent != 40 || after.AreaCompletedHa == nil || *after.AreaCompletedHa != 12 ||
		after.OpenSessionStartedAt != nil || after.WorkedHours != 8 {
		t.Errorf("seara zilei 1: %+v", after)
	}
	// oprită pentru azi, lucrarea nu ține tractorul ocupat
	if busy, _ := ops.InProgressConflicts(repository.FieldOperationConflictQuery{ExcludeID: other, MachineIDs: []int64{tractor}}); len(busy) != 0 {
		t.Errorf("oprită pentru azi, tractorul e liber: %+v", busy)
	}
	// peste noapte nu e depășită: 8 h lucrate din 24
	if overdue, _ := ops.GetOverdueInProgress(day(3, 3, 0)); containsOverdue(overdue, op) {
		t.Error("lucrarea nu e depășită peste noapte")
	}
	if after.OverdueHours != 0 {
		t.Errorf("fără depășire: %v", after.OverdueHours)
	}

	// ziua 2: 07:00–15:00, 70%; progresul nu scade și 100% înseamnă „Am terminat”
	if err := ops.MarkStarted(op, day(3, 7, 0), &ion); err != nil {
		t.Fatal(err)
	}
	clock = day(3, 15, 0)
	if _, err := svc.Stop(op, 30, &ion, &ion); !errors.Is(err, usecase.ErrInvalidWorkSession) {
		t.Errorf("progresul nu scade: %v", err)
	}
	if _, err := svc.Stop(op, 100, &ion, &ion); !errors.Is(err, usecase.ErrInvalidWorkSession) {
		t.Errorf("100%% e finalizare: %v", err)
	}
	if _, err := svc.Stop(op, 70, &ion, &ion); err != nil {
		t.Fatal(err)
	}

	// ziua 3: pornește, uită să oprească; la 16:00 încă e deschisă, la 17:30 se închide la 15:00
	if err := ops.MarkStarted(op, day(4, 7, 0), &ion); err != nil {
		t.Fatal(err)
	}
	clock = day(4, 16, 0)
	if closed, err := svc.AutoClose(); err != nil || containsSession(closed, op) {
		t.Errorf("în cele două ore de după program ziua rămâne deschisă: %v, %+v", err, closed)
	}
	clock = day(4, 17, 30)
	closed, err := svc.AutoClose()
	if err != nil || !containsSession(closed, op) {
		t.Fatalf("ziua uitată se închide: %v, %+v", err, closed)
	}
	sessions, err := svc.List(op, nil)
	if err != nil || len(sessions) != 3 {
		t.Fatalf("3 zile de lucru: %v, %+v", err, sessions)
	}
	if *sessions[0].ProgressPercent != 40 || *sessions[1].ProgressPercent != 70 || sessions[0].Hours != 8 {
		t.Errorf("progresul pe zile: %+v", sessions)
	}
	last := sessions[2]
	if !last.AutoClosed || !last.NeedsReview || !last.EndedAt.Equal(day(4, 15, 0)) || last.Hours != 8 {
		t.Errorf("ziua închisă singură: %+v", last)
	}
	got, _ = ops.GetByID(op)
	if got.SessionsToReview != 1 || got.WorkedHours != 24 || got.OverdueHours != 0 {
		t.Errorf("după trei zile: %+v", got)
	}

	// managerul corectează: a lucrat până la 17:00 → 26 h din 24, depășită cu 2 h
	if _, err := svc.Review(op, last.ID, day(4, 7, 0), day(4, 15, 0).Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	clock = day(5, 9, 0)
	if _, err := svc.Review(op, last.ID, day(4, 7, 0), day(4, 17, 0)); err != nil {
		t.Fatal(err)
	}
	got, _ = ops.GetByID(op)
	if got.SessionsToReview != 0 || got.WorkedHours != 26 || got.OverdueHours != 2 {
		t.Errorf("după corectare: %+v", got)
	}
	overdue, err := ops.GetOverdueInProgress(day(5, 9, 0))
	if err != nil || !containsOverdue(overdue, op) {
		t.Errorf("depășită din orele lucrate: %v, %+v", err, overdue)
	}
	if _, err := svc.Review(op, last.ID, day(4, 17, 0), day(4, 7, 0)); !errors.Is(err, usecase.ErrInvalidWorkSession) {
		t.Errorf("sfârșit înainte de început: %v", err)
	}

	// „Am terminat”: 100%, fără zi deschisă
	if err := ops.MarkStarted(op, day(5, 7, 0), &ion); err != nil {
		t.Fatal(err)
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := ops.Complete(tx, op, domain.FieldOperationCompletion{}, day(5, 10, 0)); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	got, _ = ops.GetByID(op)
	if got.Status != "completed" || got.ProgressPercent != 100 || got.OpenSessionStartedAt != nil || got.WorkedHours != 29 {
		t.Errorf("finalizată: %+v", got)
	}
	// T63: „Am terminat” = toată suprafața, nu cele 21 ha (70%) de la ultima oprire
	if got.AreaCompletedHa == nil || *got.AreaCompletedHa != 30 {
		t.Errorf("suprafața la finalizare: %v", got.AreaCompletedHa)
	}
}

// Un operator cu program de 10 h: lucrarea de 07:00–17:00 încape într-o zi.
func TestWorkSessions_OperatorSchedule(t *testing.T) {
	db := requireDB(t)
	if _, err := db.Exec(`UPDATE farm_settings SET work_day_start = '07:00', work_hours_per_day = 8 WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	ops := postgres.NewFieldOperationRepo(db)
	farm := domain.FarmLocation()
	field := insertField(t, db, "Tarla program")
	ana := insertOperator(t, db, "Ana Program")
	start := time.Date(2026, 11, 9, 7, 0, 0, 0, farm)
	end := start.Add(10 * time.Hour)
	op := insertFieldOperation(t, db, fieldOperation{FieldID: field, OperationType: "plowing", OperatorID: &ana,
		Status: "planned", PlannedStart: start, PlannedEnd: &end})

	got, _ := ops.GetByID(op)
	if !got.MultiDay || got.WorkHoursPerDay != 8 {
		t.Errorf("10 h la un program de 8 h: pe mai multe zile: %+v", got)
	}
	if _, err := db.Exec(`UPDATE user_profiles SET work_hours_per_day = 10 WHERE user_id = $1`, ana); err != nil {
		t.Fatal(err)
	}
	got, _ = ops.GetByID(op)
	if got.MultiDay || got.WorkHoursPerDay != 10 || *got.PlannedWorkHours != 10 {
		t.Errorf("la un program de 10 h încape într-o zi: %+v", got)
	}
}

// Planificată 07:00–22:00 la un program de 8 h: ziua nu se închide singură la 15:00, ci la 22:00.
func TestWorkSessions_AutoCloseAtPlannedEnd(t *testing.T) {
	db := requireDB(t)
	if _, err := db.Exec(`UPDATE farm_settings SET work_day_start = '07:00', work_hours_per_day = 8 WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	ops := postgres.NewFieldOperationRepo(db)
	clock := time.Time{}
	svc := usecase.NewWorkSessionService(db, postgres.NewWorkSessionRepo(db), ops).
		WithClock(func() time.Time { return clock })
	farm := domain.FarmLocation()
	at := func(hour, minute int) time.Time { return time.Date(2026, 11, 16, hour, minute, 0, 0, farm) }

	field := insertField(t, db, "Tarla seară")
	ion := insertOperator(t, db, "Ion Seară")
	end := at(22, 0)
	op := insertFieldOperation(t, db, fieldOperation{FieldID: field, OperationType: "disking", OperatorID: &ion,
		Status: "planned", PlannedStart: at(7, 0), PlannedEnd: &end})
	if err := ops.MarkStarted(op, at(7, 30), &ion); err != nil {
		t.Fatal(err)
	}

	clock = at(17, 30)
	if closed, err := svc.AutoClose(); err != nil || containsSession(closed, op) {
		t.Errorf("la 17:30 încă se lucrează după planificare: %v, %+v", err, closed)
	}
	if _, err := svc.Stop(op, 60, &ion, &ion); err != nil {
		t.Fatal(err)
	}
	sessions, err := svc.List(op, nil)
	if err != nil || len(sessions) != 1 || sessions[0].AutoClosed || sessions[0].Hours != 10 {
		t.Errorf("ziua oprită de mână, 10 h: %v, %+v", err, sessions)
	}
}

func containsOverdue(items []dto.OverdueFieldOperation, id int64) bool {
	for _, item := range items {
		if item.ID == id {
			return true
		}
	}
	return false
}

func containsSession(items []domain.OpenWorkSession, operationID int64) bool {
	for _, item := range items {
		if item.FieldOperationID == operationID {
			return true
		}
	}
	return false
}
