package usecase_test

import (
	"errors"
	"testing"

	"agri-api/internal/domain"
	"agri-api/internal/dto"
	"agri-api/internal/usecase"
)

// T97: din formular statusul se schimbă doar între planificată și anulată. Pornirea și finalizarea
// au acțiunile lor (care scad stocul și înregistrează orele); altfel lucrarea ar apărea finalizată
// fără consum.
func TestFieldOperationService_FormCannotStartOrComplete(t *testing.T) {
	input := func(status domain.FieldOperationStatus) *domain.FieldOperation {
		return &domain.FieldOperation{FieldID: "f", OperationType: domain.OperationTypePlowing, Status: status}
	}

	created := 0
	svc := usecase.NewFieldOperationService(&fieldOperationRepoMock{
		create: func(*domain.FieldOperation) error { created++; return nil },
	})
	for _, status := range []domain.FieldOperationStatus{
		domain.FieldOperationStatusInProgress, domain.FieldOperationStatusCompleted, domain.FieldOperationStatusCanceled,
	} {
		if _, err := svc.Create(input(status)); !errors.Is(err, usecase.ErrFieldOperationStatusChange) {
			t.Errorf("creare cu %s: %v", status, err)
		}
	}
	for _, status := range []domain.FieldOperationStatus{"", domain.FieldOperationStatusPlanned} {
		if _, err := svc.Create(input(status)); err != nil {
			t.Errorf("creare cu %q: %v", status, err)
		}
	}
	if created != 2 {
		t.Errorf("doar lucrările planificate se salvează: %d", created)
	}

	cases := []struct {
		current string
		next    domain.FieldOperationStatus
		allowed bool
	}{
		{"planned", domain.FieldOperationStatusInProgress, false},
		{"planned", domain.FieldOperationStatusCompleted, false},
		{"planned", domain.FieldOperationStatusCanceled, true},
		{"canceled", domain.FieldOperationStatusPlanned, true},
		{"in_progress", domain.FieldOperationStatusCompleted, false},
		{"in_progress", domain.FieldOperationStatusPlanned, false},
		{"in_progress", domain.FieldOperationStatusCanceled, false},
		{"completed", domain.FieldOperationStatusPlanned, false},
		{"completed", domain.FieldOperationStatusInProgress, false},
		// statusul neschimbat (sau lipsă) lasă editarea celorlalte câmpuri
		{"in_progress", domain.FieldOperationStatusInProgress, true},
		{"completed", domain.FieldOperationStatusCompleted, true},
		{"completed", "", true},
	}
	for _, c := range cases {
		updated := false
		current := readyOperation()
		current.Status = c.current
		svc := usecase.NewFieldOperationService(&fieldOperationRepoMock{
			getByID: func(int64) (*dto.FieldOperationResponse, error) { return current, nil },
			update:  func(int64, *domain.FieldOperation) error { updated = true; return nil },
		})
		_, err := svc.Update(1, input(c.next))
		if c.allowed && (err != nil || !updated) {
			t.Errorf("%s → %q trebuie permis: %v", c.current, c.next, err)
		}
		if !c.allowed && (!errors.Is(err, usecase.ErrFieldOperationStatusChange) || updated) {
			t.Errorf("%s → %q trebuie refuzat: %v (salvat=%v)", c.current, c.next, err, updated)
		}
	}
}
