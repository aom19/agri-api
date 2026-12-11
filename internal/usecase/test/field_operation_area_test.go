package usecase_test

import (
	"errors"
	"testing"

	"agri-api/internal/domain"
	"agri-api/internal/dto"
	"agri-api/internal/usecase"
)

// T105: suprafața planificată și cea realizată nu depășesc terenul (aici 5 ha).
func TestFieldOperation_AreaWithinField(t *testing.T) {
	repo := &fieldOperationRepoMock{
		fieldAreaHa: func(fieldID string) (*float64, error) {
			if fieldID == "fara-suprafata" {
				return nil, nil
			}
			return ptr(5.0), nil
		},
	}
	svc := usecase.NewFieldOperationService(repo)
	plan := func(fieldID string, area float64) error {
		_, err := svc.Create(&domain.FieldOperation{FieldID: fieldID, OperationType: domain.OperationTypePlowing, AreaPlannedHa: &area})
		return err
	}

	err := plan("f", 500)
	if !errors.Is(err, usecase.ErrFieldOperationAreaTooLarge) {
		t.Fatalf("500 ha pe 5 ha: %v", err)
	}
	if want := "suprafața lucrării nu poate depăși suprafața terenului: suprafața planificată (500 ha) e mai mare decât terenul (5 ha)"; err.Error() != want {
		t.Errorf("mesaj:\n got %q\nwant %q", err.Error(), want)
	}
	for _, area := range []float64{5, 5.004, 2.5} {
		if err := plan("f", area); err != nil {
			t.Errorf("%v ha pe 5 ha trebuie acceptat: %v", area, err)
		}
	}
	if err := plan("fara-suprafata", 500); err != nil {
		t.Errorf("terenul fără suprafață nu are limită: %v", err)
	}

	// la finalizare, suprafața realizată
	repo.getByID = func(int64) (*dto.FieldOperationResponse, error) {
		op := inProgressOperation()
		op.FieldID = "f"
		return op, nil
	}
	completion := usecase.NewFieldOperationCompletionService(nil, repo, &stockMovementRepoMock{})
	_, err = completion.Complete(1, domain.FieldOperationCompletion{AreaCompletedHa: ptr(5.5)}, nil)
	if !errors.Is(err, usecase.ErrFieldOperationNotCompletable) || !errors.Is(err, usecase.ErrFieldOperationAreaTooLarge) {
		t.Fatalf("5,5 ha realizate pe 5 ha: %v", err)
	}
	if want := "operațiunea nu poate fi finalizată: suprafața lucrării nu poate depăși suprafața terenului: suprafața realizată (5,5 ha) e mai mare decât terenul (5 ha)"; err.Error() != want {
		t.Errorf("mesaj:\n got %q\nwant %q", err.Error(), want)
	}
}
