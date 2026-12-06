package postgres_test

import (
	"errors"
	"testing"
	"time"

	"agri-api/internal/repository"
	"agri-api/internal/repository/postgres"
	"agri-api/internal/usecase"
)

// T78: calendarul cere lucrările care ating săptămâna (și cele începute înainte, pe mai multe
// zile) și mută o lucrare planificată pe altă zi fără să atingă restul datelor ei.
func TestPlanningCalendar_WeekAndReschedule(t *testing.T) {
	db := requireDB(t)
	repo := postgres.NewFieldOperationRepo(db)
	service := usecase.NewFieldOperationService(repo)

	zone, _ := time.LoadLocation("Europe/Chisinau")
	at := func(day, hour int) time.Time { return time.Date(2032, 4, day, hour, 0, 0, 0, zone) }
	weekStart, weekEnd := at(12, 0), at(19, 0) // luni 12 – duminică 18 aprilie 2032
	field := insertField(t, db, "Tarla calendar")
	ion := insertOperator(t, db, "Ion Calendar")
	tractor := insertMachine(t, db, "Tractor calendar", "T-CAL-1")

	endInWeek := at(13, 18)
	spanning := insertFieldOperation(t, db, fieldOperation{FieldID: field, OperationType: "disking", Status: "planned",
		PlannedStart: at(9, 7), PlannedEnd: &endInWeek, AreaPlannedHa: 30})
	inside := insertFieldOperation(t, db, fieldOperation{FieldID: field, OperationType: "seeding", Status: "planned",
		PlannedStart: at(15, 7), AreaPlannedHa: 20, MachineID: &tractor, OperatorID: &ion})
	endBefore := at(11, 18)
	insertFieldOperation(t, db, fieldOperation{FieldID: field, OperationType: "plowing", Status: "planned",
		PlannedStart: at(8, 7), PlannedEnd: &endBefore, AreaPlannedHa: 10})
	insertFieldOperation(t, db, fieldOperation{FieldID: field, OperationType: "plowing", Status: "planned",
		PlannedStart: at(19, 7), AreaPlannedHa: 10})
	running := insertFieldOperation(t, db, fieldOperation{FieldID: field, OperationType: "disking", Status: "in_progress",
		PlannedStart: at(14, 7), AreaPlannedHa: 10})

	week, err := service.GetAll(repository.FieldOperationFilter{ActiveFrom: &weekStart, ActiveTo: &weekEnd,
		Statuses: []string{"planned", "in_progress"}, Sort: repository.FieldOperationSortPlannedAsc})
	if err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for _, op := range week {
		ids = append(ids, op.ID)
	}
	if len(ids) != 3 || ids[0] != spanning || ids[1] != running || ids[2] != inside {
		t.Fatalf("săptămâna: cea începută înainte, cea în lucru și cea din săptămână: %v", ids)
	}

	// mutată de joi pe vineri, aceleași ore; echipajul rămâne
	if _, err := db.Exec(`UPDATE field_operations SET overdue_notified_at = NOW() WHERE id = $1`, inside); err != nil {
		t.Fatal(err)
	}
	friday, fridayEnd := at(16, 7), at(16, 15)
	moved, err := service.Reschedule(inside, friday, &fridayEnd)
	if err != nil {
		t.Fatal(err)
	}
	if !moved.PlannedStartAt.Equal(friday) || !moved.PlannedEndAt.Equal(fridayEnd) || moved.OperatorID == nil || *moved.OperatorID != ion {
		t.Errorf("mutată pe vineri cu echipajul ei: %+v", moved)
	}
	var notified *time.Time
	if err := db.QueryRow(`SELECT overdue_notified_at FROM field_operations WHERE id = $1`, inside).Scan(&notified); err != nil || notified != nil {
		t.Errorf("sfârșitul nou repornește avertismentul de depășire: %v %v", notified, err)
	}

	if _, err := service.Reschedule(running, friday, nil); !errors.Is(err, usecase.ErrFieldOperationNotPlanned) {
		t.Errorf("o lucrare în lucru nu se mută: %v", err)
	}
	if _, err := service.Reschedule(inside, friday, &endBefore); !errors.Is(err, usecase.ErrFieldOperationBadDates) {
		t.Errorf("sfârșit înaintea începutului: %v", err)
	}
	if _, err := service.Reschedule(999999, friday, nil); !errors.Is(err, usecase.ErrFieldOperationNotFound) {
		t.Errorf("lucrare inexistentă: %v", err)
	}
}
