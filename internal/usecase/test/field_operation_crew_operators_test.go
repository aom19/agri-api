package usecase_test

import (
	"errors"
	"testing"

	"agri-api/internal/domain"
	"agri-api/internal/dto"
	"agri-api/internal/usecase"
)

// T101: în echipaje (principal și de sprijin) intră doar conturile cu rolul operator. La editare
// se verifică doar operatorii adăugați acum, ca o lucrare veche să rămână editabilă.
func TestFieldOperationService_CrewOperatorsMustBeOperators(t *testing.T) {
	var asked [][]int64
	repo := &fieldOperationRepoMock{
		nonOperators: func(ids []int64) ([]string, error) {
			asked = append(asked, ids)
			for _, id := range ids {
				if id == 18 {
					return []string{"Mihai Manager"}, nil
				}
			}
			return nil, nil
		},
	}
	svc := usecase.NewFieldOperationService(repo)

	// managerul pus ca operator de transport
	input := &domain.FieldOperation{
		FieldID: "f", OperationType: domain.OperationTypeHarvesting, OperatorID: ptr(int64(7)),
		SupportCrews: &[]domain.FieldOperationCrew{{Role: domain.CrewRoleTransport, OperatorID: ptr(int64(18))}},
	}
	_, err := svc.Create(input)
	if !errors.Is(err, usecase.ErrFieldOperationNotOperator) {
		t.Fatalf("managerul în echipaj trebuie refuzat: %v", err)
	}
	if want := "în echipaje se pot pune doar utilizatori cu rolul de operator; nu sunt operatori: Mihai Manager"; err.Error() != want {
		t.Errorf("mesaj:\n got %q\nwant %q", err.Error(), want)
	}

	// doar operatori: merge
	input.SupportCrews = &[]domain.FieldOperationCrew{{Role: domain.CrewRoleTransport, OperatorID: ptr(int64(8))}}
	if _, err := svc.Create(input); err != nil {
		t.Errorf("operatorii sunt acceptați: %v", err)
	}

	// la editare, operatorul deja salvat nu se mai verifică, doar cel nou
	current := readyOperation()
	current.OperatorID = ptr(int64(18))
	repo.getByID = func(int64) (*dto.FieldOperationResponse, error) { return current, nil }
	asked = nil
	edit := &domain.FieldOperation{FieldID: "f", OperationType: domain.OperationTypeHarvesting, OperatorID: ptr(int64(18)),
		SupportCrews: &[]domain.FieldOperationCrew{{Role: domain.CrewRoleTransport, OperatorID: ptr(int64(9))}}}
	if _, err := svc.Update(1, edit); err != nil {
		t.Errorf("editarea unei lucrări vechi merge: %v", err)
	}
	if len(asked) != 1 || len(asked[0]) != 1 || asked[0][0] != 9 {
		t.Errorf("se verifică doar operatorul adăugat (9): %v", asked)
	}
}
