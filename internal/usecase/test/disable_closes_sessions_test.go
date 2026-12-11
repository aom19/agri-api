package usecase_test

import (
	"errors"
	"testing"

	"agri-api/internal/domain"
	"agri-api/internal/usecase"
)

// revokerSpy reține conturile ale căror sesiuni au fost închise.
type revokerSpy struct{ closed []int64 }

func (r *revokerSpy) RevokeAllSessions(userID int64) { r.closed = append(r.closed, userID) }

// T100: dezactivarea (sau arhivarea) unui cont îi închide imediat toate sesiunile; reactivarea
// nu atinge nimic, iar o dezactivare eșuată nu deconectează pe nimeni.
func TestUserService_DisableClosesSessions(t *testing.T) {
	failing := false
	users := &userRepoMock{
		getByID: func(id int64) (*domain.User, error) { return &domain.User{ID: id}, nil },
		disable: func(int64) error {
			if failing {
				return errors.New("db down")
			}
			return nil
		},
	}
	spy := &revokerSpy{}
	svc := usecase.NewUserService(users, &roleRepoMock{}).WithSessionRevoker(spy)

	if err := svc.DisableUsers(23); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteUser(24); err != nil {
		t.Fatal(err)
	}
	failing = true
	if err := svc.DisableUsers(25); err == nil {
		t.Fatal("dezactivarea eșuată trebuie să întoarcă eroarea")
	}
	if len(spy.closed) != 2 || spy.closed[0] != 23 || spy.closed[1] != 24 {
		t.Errorf("sesiunile închise: %v (vreau 23 și 24)", spy.closed)
	}
}

func TestOperatorService_DisableClosesSessions(t *testing.T) {
	operators := &operatorRepoMock{
		getByID: func(id int64) (*domain.Operator, error) { return &domain.Operator{ID: id}, nil },
	}
	spy := &revokerSpy{}
	svc := usecase.NewOperatorService(operators).WithSessionRevoker(spy)

	if _, err := svc.DisableOperator(21); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteOperator(22); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.EnableOperator(21); err != nil {
		t.Fatal(err)
	}
	if len(spy.closed) != 2 || spy.closed[0] != 21 || spy.closed[1] != 22 {
		t.Errorf("sesiunile închise: %v (vreau 21 și 22, nu și la reactivare)", spy.closed)
	}
}
