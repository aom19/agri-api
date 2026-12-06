package postgres_test

import (
	"errors"
	"testing"
	"time"

	"agri-api/internal/repository/postgres"
	"agri-api/internal/usecase"
)

// T71: fără semnal, telefonul păstrează „Încep” și „Opresc pentru azi” și le trimite la reconectare
// cu ora reală a apăsării; ziua închisă singură între timp primește ora reală și nu mai e de verificat.
func TestPressTime_ActionsSentAfterReconnect(t *testing.T) {
	db := requireDB(t)
	ops := postgres.NewFieldOperationRepo(db)
	starts := usecase.NewFieldOperationService(ops)
	sessions := usecase.NewWorkSessionService(db, postgres.NewWorkSessionRepo(db), ops)

	now := time.Now().Truncate(time.Second)
	field := insertField(t, db, "Tarla fără semnal")
	tractor := insertMachine(t, db, "Tractor fără semnal", "T-OFF-1")
	ion := insertOperator(t, db, "Ion Fără Semnal")
	op := insertFieldOperation(t, db, fieldOperation{FieldID: field, OperationType: "disking", MachineID: &tractor,
		OperatorID: &ion, Status: "planned", PlannedStart: now.Add(-30 * time.Hour), AreaPlannedHa: 20})

	session := func() (started, ended time.Time, auto, review bool) {
		t.Helper()
		var end *time.Time
		if err := db.QueryRow(`SELECT started_at, ended_at, auto_closed, needs_review FROM field_operation_sessions
			WHERE field_operation_id = $1 ORDER BY started_at DESC LIMIT 1`, op).Scan(&started, &end, &auto, &review); err != nil {
			t.Fatal(err)
		}
		if end != nil {
			ended = *end
		}
		return
	}

	// ieri: pornită la 07:00 fără semnal, trimisă la 07:40
	pressed := now.Add(-26 * time.Hour)
	if _, err := starts.StartForAssignedUserAt(op, ion, &pressed); err != nil {
		t.Fatal(err)
	}
	if started, _, _, _ := session(); !started.Equal(pressed) {
		t.Errorf("ziua începe la apăsare: %v, nu %v", started, pressed)
	}
	got, _ := ops.GetByID(op)
	if got.ActualStartAt == nil || !got.ActualStartAt.Equal(pressed) {
		t.Errorf("pornirea reală e apăsarea: %v", got.ActualStartAt)
	}

	// monitorul a închis ziua la sfârșitul programului; „Opresc” apăsat mai devreme ajunge abia acum
	autoEnd := pressed.Add(12 * time.Hour)
	if _, err := db.Exec(`UPDATE field_operation_sessions SET ended_at = $2, auto_closed = TRUE, needs_review = TRUE
		WHERE field_operation_id = $1`, op, autoEnd); err != nil {
		t.Fatal(err)
	}
	stopped := pressed.Add(9 * time.Hour)
	if _, err := sessions.StopAt(op, 45, &stopped, &ion, &ion); err != nil {
		t.Fatal(err)
	}
	if _, ended, auto, review := session(); !ended.Equal(stopped) || auto || review {
		t.Errorf("ora reală de oprire, nu mai e de verificat: %v auto=%v review=%v", ended, auto, review)
	}

	// azi: o pornire cu ora dinaintea zilei de ieri nu se suprapune peste ea
	early := pressed.Add(2 * time.Hour)
	if _, err := starts.StartAt(op, &ion, &early); err != nil {
		t.Fatal(err)
	}
	if started, _, _, _ := session(); !started.Equal(stopped) {
		t.Errorf("ziua nouă începe după cea de ieri: %v", started)
	}
	stop := now.Add(-time.Minute)
	if _, err := sessions.StopAt(op, 70, &stop, &ion, &ion); err != nil {
		t.Fatal(err)
	}

	// ora din viitor sau mai veche de 3 zile e refuzată
	future := now.Add(time.Hour)
	if _, err := starts.StartAt(op, &ion, &future); !errors.Is(err, usecase.ErrInvalidWorkSession) {
		t.Errorf("ora din viitor: %v", err)
	}
	old := now.Add(-usecase.MaxPressDelay - time.Hour)
	if _, err := sessions.StopAt(op, 80, &old, &ion, &ion); !errors.Is(err, usecase.ErrInvalidWorkSession) {
		t.Errorf("apăsare prea veche: %v", err)
	}
}
