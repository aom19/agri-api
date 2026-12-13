package usecase_test

import (
	"errors"
	"testing"
	"time"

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
		current.Status, current.FieldID, current.OperationType = c.current, "f", "plowing"
		svc := usecase.NewFieldOperationService(&fieldOperationRepoMock{
			getByID: func(int64) (*dto.FieldOperationResponse, error) { return current, nil },
			update:  func(int64, *domain.FieldOperation) error { updated = true; return nil },
			updateNotes: func(int64, domain.FieldOperationStatus, domain.FieldOperationStatus, string) error {
				updated = true
				return nil
			},
		})
		_, err := svc.Update(1, unchangedInput(current, c.next))
		if c.allowed && (err != nil || !updated) {
			t.Errorf("%s → %q trebuie permis: %v", c.current, c.next, err)
		}
		if !c.allowed && (!errors.Is(err, usecase.ErrFieldOperationStatusChange) || updated) {
			t.Errorf("%s → %q trebuie refuzat: %v (salvat=%v)", c.current, c.next, err, updated)
		}
	}
}

// unchangedInput e formularul unei lucrări salvate, trimis fără nicio modificare.
func unchangedInput(op *dto.FieldOperationResponse, status domain.FieldOperationStatus) *domain.FieldOperation {
	return &domain.FieldOperation{
		FieldID: op.FieldID, OperationType: domain.OperationType(op.OperationType), OperationTemplateID: op.OperationTemplateID,
		MachineID: op.MachineID, ImplementID: op.ImplementID, OperatorID: op.OperatorID,
		PlannedStartAt: op.PlannedStartAt, PlannedEndAt: op.PlannedEndAt, AreaPlannedHa: op.AreaPlannedHa,
		FieldCropID: op.FieldCropID, Status: status,
	}
}

// T133: la o lucrare finalizată sau anulată se schimbă doar notele; restul e deja în stoc, în orele
// utilajelor și în rapoarte.
func TestFieldOperationService_ClosedOperationKeepsItsData(t *testing.T) {
	start := time.Date(2026, 5, 4, 8, 0, 42, 0, time.UTC)
	crew := dto.FieldOperationCrewResponse{ID: 9, Role: "transport", MachineID: ptr(int64(21)), OperatorID: ptr(int64(22))}
	closed := func(status string) *dto.FieldOperationResponse {
		return &dto.FieldOperationResponse{
			ID: 1, FieldID: "f", OperationType: "plowing", OperationTemplateID: ptr(int64(3)), Status: status,
			MachineID: ptr(int64(11)), OperatorID: ptr(int64(12)), AreaPlannedHa: ptr(5.25), FieldCropID: ptr(int64(6)),
			PlannedStartAt: &start, SupportCrews: []dto.FieldOperationCrewResponse{crew},
		}
	}
	changes := map[string]func(*domain.FieldOperation){
		"terenul":           func(in *domain.FieldOperation) { in.FieldID = "altul" },
		"tipul":             func(in *domain.FieldOperation) { in.OperationTemplateID, in.OperationType = nil, "sowing" },
		"template-ul":       func(in *domain.FieldOperation) { in.OperationTemplateID = ptr(int64(4)) },
		"suprafața":         func(in *domain.FieldOperation) { in.AreaPlannedHa = ptr(4.0) },
		"suprafața ștearsă": func(in *domain.FieldOperation) { in.AreaPlannedHa = nil },
		"mașina":            func(in *domain.FieldOperation) { in.MachineID = nil },
		"echipamentul":      func(in *domain.FieldOperation) { in.ImplementID = ptr(int64(5)) },
		"operatorul":        func(in *domain.FieldOperation) { in.OperatorID = ptr(int64(13)) },
		"sprijinul":         func(in *domain.FieldOperation) { in.SupportCrews = &[]domain.FieldOperationCrew{} },
		"data":              func(in *domain.FieldOperation) { later := start.Add(time.Hour); in.PlannedStartAt = &later },
		"cultura":           func(in *domain.FieldOperation) { in.FieldCropID = ptr(int64(7)) },
		"fără cultură":      func(in *domain.FieldOperation) { in.FieldCropID, in.FieldCropNone = nil, true },
	}
	for _, status := range []string{"completed", "canceled"} {
		var saved []string
		svc := usecase.NewFieldOperationService(&fieldOperationRepoMock{
			getByID: func(int64) (*dto.FieldOperationResponse, error) { return closed(status), nil },
			update:  func(int64, *domain.FieldOperation) error { t.Errorf("%s: salvare completă", status); return nil },
			updateNotes: func(_ int64, from, to domain.FieldOperationStatus, notes string) error {
				saved = append(saved, string(from)+">"+string(to)+":"+notes)
				return nil
			},
		})
		for name, change := range changes {
			in := unchangedInput(closed(status), domain.FieldOperationStatus(status))
			change(in)
			if _, err := svc.Update(1, in); !errors.Is(err, usecase.ErrFieldOperationClosed) {
				t.Errorf("%s, %s schimbat: %v", status, name, err)
			}
		}
		if len(saved) != 0 {
			t.Fatalf("%s: o cerere refuzată a salvat ceva: %v", status, saved)
		}
		// formularul trimite ora la minut și echipajele de sprijin întregi
		in := unchangedInput(closed(status), domain.FieldOperationStatus(status))
		minute := start.Truncate(time.Minute)
		in.PlannedStartAt, in.Notes = &minute, "  notă nouă "
		in.SupportCrews = &[]domain.FieldOperationCrew{{ID: 9, Role: domain.CrewRoleTransport, MachineID: ptr(int64(21)), OperatorID: ptr(int64(22))}}
		if _, err := svc.Update(1, in); err != nil || len(saved) != 1 || saved[0] != status+">"+status+":notă nouă" {
			t.Errorf("%s: notele trebuie salvate: %v, %v", status, err, saved)
		}
	}
}
