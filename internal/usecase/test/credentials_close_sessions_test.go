package usecase_test

import (
	"errors"
	"reflect"
	"testing"

	"agri-api/internal/domain"
	"agri-api/internal/usecase"
)

// T130: un rol nou sau o parolă nouă pusă de administrator închide sesiunile contului; o editare care
// nu le schimbă nu deconectează pe nimeni.
func TestUserService_RoleOrPasswordChangeClosesSessions(t *testing.T) {
	const manager, viewer = int64(1), int64(2)
	boom := errors.New("db down")

	cases := []struct {
		name          string
		role          int64
		password      string
		updateErr     error
		passwordErr   error
		wantErr, want bool
	}{
		{name: "doar e-mailul", role: manager},
		{name: "rol schimbat", role: viewer, want: true},
		{name: "parolă schimbată", role: manager, password: "Parola2!", want: true},
		{name: "rol și parolă", role: viewer, password: "Parola2!", want: true},
		{name: "salvarea eșuează", role: viewer, updateErr: boom, wantErr: true},
		{name: "doar parola eșuează", role: manager, password: "Parola2!", passwordErr: boom, wantErr: true},
		{name: "rolul s-a salvat, parola nu", role: viewer, password: "Parola2!", passwordErr: boom, wantErr: true, want: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			users := &userRepoMock{
				getByID:        func(id int64) (*domain.User, error) { return &domain.User{ID: id, RoleID: manager}, nil },
				getByEmail:     func(string) (*domain.User, error) { return nil, nil },
				update:         func(*domain.User) error { return tc.updateErr },
				updatePassword: func(int64, string) error { return tc.passwordErr },
			}
			roles := &roleRepoMock{getByID: func(id int64) (*domain.Role, error) { return &domain.Role{ID: id}, nil }}
			spy := &revokerSpy{}
			svc := usecase.NewUserService(users, roles).WithSessionRevoker(spy)

			_, err := svc.UpdateUser(7, "nou@x.ro", tc.role, true, tc.password)
			if (err != nil) != tc.wantErr {
				t.Fatalf("eroare: %v (așteptată: %v)", err, tc.wantErr)
			}
			if closed := len(spy.closed) > 0; closed != tc.want {
				t.Errorf("sesiuni închise: %v (așteptat: %v)", spy.closed, tc.want)
			}
			for _, id := range spy.closed {
				if id != 7 {
					t.Errorf("s-au închis sesiunile altui cont: %d", id)
				}
			}
		})
	}
}

// T130: parola provizorie închide sesiunile operatorului; una refuzată, nu.
func TestOperatorService_TemporaryPasswordClosesSessions(t *testing.T) {
	operators := &operatorRepoMock{
		getByID: func(id int64) (*domain.Operator, error) { return &domain.Operator{ID: id, Phone: "069100200"}, nil },
	}
	spy := &revokerSpy{}
	svc := usecase.NewOperatorService(operators).WithSessionRevoker(spy)

	if _, err := svc.SetTemporaryPassword(21, "scurt"); err == nil {
		t.Fatal("parola prea scurtă trebuie refuzată")
	}
	if _, err := svc.SetTemporaryPassword(22, "Provizoriu1"); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(spy.closed, []int64{22}) {
		t.Errorf("sesiunile închise: %v (vreau doar 22)", spy.closed)
	}
}
