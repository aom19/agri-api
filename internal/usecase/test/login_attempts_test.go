package usecase_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/usecase"

	"github.com/DATA-DOG/go-sqlmock"
)

// attemptsFake oprește autentificarea după max încercări pe aceeași cheie.
type attemptsFake struct {
	max    int
	counts map[string]int
	err    error
}

func (f *attemptsFake) Attempt(_ context.Context, key string) (time.Duration, error) {
	if f.err != nil {
		return 0, f.err
	}
	f.counts[key]++
	if f.counts[key] > f.max {
		return 4*time.Minute + 10*time.Second, nil
	}
	return 0, nil
}

func (f *attemptsFake) Reset(_ context.Context, key string) error {
	delete(f.counts, key)
	return nil
}

// T139: după prea multe parole greșite, nici parola corectă nu mai intră până trece pauza.
func TestAuthService_LoginAttemptsAreLimited(t *testing.T) {
	svc, users, _, mock := newAuthService(t, nil)
	fake := &attemptsFake{max: 3, counts: map[string]int{}}
	svc.WithLoginAttempts(fake)
	users.getByPhone = func(string) (*domain.User, error) {
		return &domain.User{ID: 1, Email: "ana@x.ro", PasswordHash: passwordHash(t), EmailConfirmed: true, RoleID: 1}, nil
	}
	blocked := func(err error) bool {
		var tooMany *usecase.TooManyLoginAttemptsError
		return errors.As(err, &tooMany) && strings.Contains(err.Error(), "peste 5 minute")
	}

	// e-mailul și telefonul aceluiași cont împart limita
	for i := 0; i < 2; i++ {
		if _, err := svc.LoginWithResult("ana@x.ro", "gresit"); err == nil || blocked(err) {
			t.Fatalf("încercarea %d trebuie refuzată obișnuit: %v", i+1, err)
		}
	}
	if _, err := svc.LoginByPhone("0744 555 666", "gresit"); err == nil || blocked(err) {
		t.Fatalf("a treia încercare, cu telefonul: %v", err)
	}
	if _, err := svc.LoginWithResult("ana@x.ro", "Parola1!"); !blocked(err) {
		t.Errorf("în pauză nu intră nici parola corectă: %v", err)
	}
	if _, err := svc.LoginByPhone("0744 555 666", "Parola1!"); !blocked(err) {
		t.Errorf("nici cu telefonul: %v", err)
	}

	// alt cont nu e afectat; un cont inexistent are aceeași limită, deci nu se deosebește
	if _, err := svc.LoginWithResult("nou@x.ro", "Parola1!"); !errors.Is(err, usecase.ErrEmailNotConfirmed) {
		t.Errorf("alt cont: %v", err)
	}
	for i := 0; i < 3; i++ {
		_, _ = svc.LoginWithResult("necunoscut@x.ro", "x")
	}
	if _, err := svc.LoginWithResult(" Necunoscut@x.ro", "x"); !blocked(err) {
		t.Errorf("cont inexistent: %v", err)
	}
	for key := range fake.counts {
		if strings.Contains(key, "@") {
			t.Errorf("textul scris la autentificare nu se păstrează în clar: %s", key)
		}
	}

	// după pauză, o autentificare reușită șterge numărătoarea
	fake.counts = map[string]int{}
	_, _ = svc.LoginWithResult("ana@x.ro", "gresit")
	mock.ExpectQuery("UPDATE refresh_tokens SET revoked = TRUE").WillReturnRows(sqlmock.NewRows([]string{"access_jti"}))
	mock.ExpectExec("INSERT INTO refresh_tokens").WillReturnResult(sqlmock.NewResult(1, 1))
	if _, err := svc.LoginWithResult("ana@x.ro", "Parola1!"); err != nil {
		t.Fatal(err)
	}
	if len(fake.counts) != 0 {
		t.Errorf("numărătoarea trebuia ștearsă: %v", fake.counts)
	}

	// fără Redis, autentificarea merge în continuare
	fake.err = errors.New("redis down")
	if _, err := svc.LoginWithResult("ana@x.ro", "gresit"); err == nil || blocked(err) {
		t.Errorf("fără Redis: %v", err)
	}
}
