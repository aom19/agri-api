package usecase_test

import (
	"errors"
	"testing"
	"time"

	"agri-api/internal/auth"
	"agri-api/internal/domain"
	"agri-api/internal/usecase"

	"github.com/DATA-DOG/go-sqlmock"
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

	if err := svc.DisableUsers(23, 99); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteUser(24); err != nil {
		t.Fatal(err)
	}
	failing = true
	if err := svc.DisableUsers(25, 99); err == nil {
		t.Fatal("dezactivarea eșuată trebuie să întoarcă eroarea")
	}
	failing = false
	if err := svc.DisableUsers(26, 26); !errors.Is(err, usecase.ErrDisableOwnAccount) {
		t.Errorf("contul propriu nu se dezactivează (T131): %v", err)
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

// T115: odată cu sesiunile se închid și conexiunile de notificări live, la dezactivare, la
// conectarea în altă parte și la schimbarea rolului; o parolă greșită nu închide nimic.
func TestClosedSessionsCloseLiveConnections(t *testing.T) {
	noSessions := func() *sqlmock.Rows { return sqlmock.NewRows([]string{"access_jti"}) }
	closed := func(sub *usecase.NotificationSubscriber) bool {
		select {
		case _, open := <-sub.Ch:
			return !open
		default:
			return false
		}
	}

	authSvc, _, _, mock := newAuthService(t, nil)
	live := usecase.NewNotificationService(&notificationRepoMock{})
	authSvc.WithLiveConnections(live)
	phone, laptop, other := live.Subscribe(1), live.Subscribe(1), live.Subscribe(2)

	if _, _, err := authSvc.Login("ana@x.ro", "gresit"); err == nil || closed(phone) {
		t.Fatal("parola greșită nu închide conexiunile contului")
	}

	mock.ExpectQuery("UPDATE refresh_tokens SET revoked = TRUE").WillReturnRows(noSessions())
	authSvc.RevokeAllSessions(1)
	if !closed(phone) || !closed(laptop) || closed(other) {
		t.Error("se închid toate conexiunile contului și doar ale lui")
	}
	// conexiunea se dezabonează și ea la ieșire: canalul nu se închide de două ori
	live.Unsubscribe(phone)
	live.Unsubscribe(laptop)

	elsewhere := live.Subscribe(1)
	mock.ExpectQuery("UPDATE refresh_tokens SET revoked = TRUE").WillReturnRows(noSessions())
	mock.ExpectExec("INSERT INTO refresh_tokens").WillReturnResult(sqlmock.NewResult(1, 1))
	if _, _, err := authSvc.Login("ana@x.ro", "Parola1!"); err != nil || !closed(elsewhere) {
		t.Errorf("conectarea în altă parte închide conexiunea veche: %v", err)
	}

	db, roleMock := newSQLMock(t)
	roleMock.ExpectQuery("UPDATE refresh_tokens SET revoked = TRUE").WillReturnRows(noSessions())
	rbac := newRBACRepos().service(auth.NewJWTService("secret", time.Minute, time.Hour), auth.NewRepo(db), deadBlacklist()).
		WithLiveConnections(live)
	if err := rbac.AssignRoleToUser(2, 1); err != nil || !closed(other) {
		t.Errorf("schimbarea rolului închide conexiunea: %v", err)
	}
}
