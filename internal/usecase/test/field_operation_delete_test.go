package usecase_test

import (
	"errors"
	"testing"

	"agri-api/internal/dto"
	"agri-api/internal/repository"
	"agri-api/internal/usecase"
)

// T98: doar lucrările planificate sau anulate se pot șterge. Una pornită sau finalizată are ore,
// consum din stoc și cost în rapoarte; ștergerea ei ar lăsa stocul scăzut fără lucrare.
func TestFieldOperationService_DeleteOnlyUnstarted(t *testing.T) {
	for status, allowed := range map[string]bool{"planned": true, "canceled": true, "in_progress": false, "completed": false} {
		deleted := false
		current := readyOperation()
		current.Status = status
		svc := usecase.NewFieldOperationService(&fieldOperationRepoMock{
			getByID: func(int64) (*dto.FieldOperationResponse, error) { return current, nil },
			delete:  func(int64) error { deleted = true; return nil },
		})
		err := svc.Delete(1)
		if allowed && (err != nil || !deleted) {
			t.Errorf("%s: ștergerea trebuie permisă: %v", status, err)
		}
		if !allowed && (!errors.Is(err, usecase.ErrFieldOperationNotDeletable) || deleted) {
			t.Errorf("%s: ștergerea trebuie refuzată: %v (ștearsă=%v)", status, err, deleted)
		}
	}
}

// Între citire și ștergere lucrarea a fost finalizată (sau a primit consum): baza de date refuză;
// dacă între timp a șters-o altcineva, răspunsul e „nu există”.
func TestFieldOperationService_DeleteRefusedByDatabase(t *testing.T) {
	reads := 0
	var afterRefusal *dto.FieldOperationResponse
	svc := usecase.NewFieldOperationService(&fieldOperationRepoMock{
		getByID: func(int64) (*dto.FieldOperationResponse, error) {
			reads++
			if reads == 1 {
				return readyOperation(), nil
			}
			return afterRefusal, nil
		},
		delete: func(int64) error { return repository.ErrFieldOperationNotDeletable },
	})
	afterRefusal = readyOperation()
	afterRefusal.Status = "completed"
	if err := svc.Delete(1); !errors.Is(err, usecase.ErrFieldOperationNotDeletable) {
		t.Errorf("finalizată între timp: %v", err)
	}
	reads, afterRefusal = 0, nil
	if err := svc.Delete(1); !errors.Is(err, usecase.ErrFieldOperationNotFound) {
		t.Errorf("ștearsă între timp de altcineva: %v", err)
	}
}
