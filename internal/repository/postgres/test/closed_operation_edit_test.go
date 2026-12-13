package postgres_test

import (
	"errors"
	"testing"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/repository"
	"agri-api/internal/repository/postgres"
)

// T133: un formular deschis înainte de pornire sau de finalizare nu readuce lucrarea la statusul
// vechi și nu-i schimbă datele; la una finalizată se salvează doar notele.
func TestUpdate_StaleFormDoesNotReopenTheOperation(t *testing.T) {
	db := requireDB(t)
	ops := postgres.NewFieldOperationRepo(db)
	field, other := insertField(t, db, "Lot 1"), insertField(t, db, "Lot 2")
	op := insertFieldOperation(t, db, fieldOperation{FieldID: field, OperationType: "plowing", Status: "planned", PlannedStart: time.Now()})
	form := func(status domain.FieldOperationStatus) *domain.FieldOperation {
		return &domain.FieldOperation{FieldID: other, OperationType: domain.OperationTypePlowing, Status: status}
	}
	state := func() (string, string, string) {
		item, err := ops.GetByID(op)
		if err != nil || item == nil {
			t.Fatalf("lucrarea: %v", err)
		}
		return item.Status, item.FieldID, item.Notes
	}

	if err := ops.MarkStarted(op, time.Now(), nil); err != nil {
		t.Fatal(err)
	}
	for _, status := range []domain.FieldOperationStatus{domain.FieldOperationStatusPlanned, domain.FieldOperationStatusCanceled} {
		if err := ops.Update(op, form(status)); !errors.Is(err, repository.ErrFieldOperationStatusChanged) {
			t.Errorf("formular vechi (%s) peste o lucrare pornită: %v", status, err)
		}
	}
	if status, fieldID, _ := state(); status != "in_progress" || fieldID != field {
		t.Errorf("lucrarea pornită s-a schimbat: %s, %s", status, fieldID)
	}

	if err := ops.UpdateStatus(op, domain.FieldOperationStatusCompleted); err != nil {
		t.Fatal(err)
	}
	if err := ops.Update(op, form(domain.FieldOperationStatusInProgress)); !errors.Is(err, repository.ErrFieldOperationStatusChanged) {
		t.Errorf("formular vechi peste o lucrare finalizată: %v", err)
	}
	if err := ops.UpdateNotes(op, domain.FieldOperationStatusCanceled, domain.FieldOperationStatusPlanned, "x"); !errors.Is(err, repository.ErrFieldOperationStatusChanged) {
		t.Errorf("reactivarea unei lucrări finalizate: %v", err)
	}
	if err := ops.UpdateNotes(op, domain.FieldOperationStatusCompleted, domain.FieldOperationStatusCompleted, "notă"); err != nil {
		t.Fatal(err)
	}
	if status, fieldID, notes := state(); status != "completed" || fieldID != field || notes != "notă" {
		t.Errorf("după notă: %s, %s, %q", status, fieldID, notes)
	}
}
