package postgres_test

import (
	"errors"
	"testing"
	"time"

	"agri-api/internal/auth"
	"agri-api/internal/domain"
	"agri-api/internal/repository/postgres"
	"agri-api/internal/usecase"

	"github.com/redis/go-redis/v9"
)

// recordingRevoker închide sesiunile ca AuthService și reține access token-urile găsite.
type recordingRevoker struct {
	repo *auth.Repo
	jtis []string
}

func (r *recordingRevoker) RevokeAllSessions(userID int64) {
	jtis, _ := r.repo.RevokeAllUserSessions(userID)
	r.jtis = append(r.jtis, jtis...)
}

// T68: operatorul fără e-mail, creat de manager doar cu nume, telefon și parolă provizorie, intră cu
// telefonul scris oricum și e obligat să-și schimbe parola; numărul aparține unui singur cont.
func TestPhoneLogin_OperatorWithOnlyNameAndPhone(t *testing.T) {
	db := requireDB(t)
	operators := usecase.NewOperatorService(postgres.NewOperatorRepo(db))
	jwt := auth.NewJWTService("secret", 15*time.Minute, time.Hour)
	// Redis indisponibil: blacklist-ul access token-urilor nu contează aici
	blacklist := auth.NewBlacklist(redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", MaxRetries: -1, DialTimeout: 100 * time.Millisecond}))
	refreshTokens := auth.NewRepo(db)
	logins := usecase.NewAuthService(postgres.NewUserRepo(db), nil, jwt, refreshTokens, blacklist, nil, "")

	gheorghe, err := operators.CreateOperator(&domain.Operator{FirstName: "Gheorghe", LastName: "Lungu",
		Phone: "+40 744 555 666", TemporaryPassword: "Provizoriu1"})
	if err != nil {
		t.Fatal(err)
	}
	if gheorghe.Email != "" || !gheorghe.CanLogIn || !gheorghe.MustChangePassword {
		t.Errorf("operator fără e-mail, gata de intrare, cu parolă provizorie: %+v", gheorghe)
	}

	// același număr, scris în alte forme
	var session *usecase.LoginResult
	for _, phone := range []string{"+40 744 555 666", "0744555666", "0040 744 555 666", "0744-555-666"} {
		result, err := logins.LoginByPhone(phone, "Provizoriu1")
		if err != nil {
			t.Fatalf("%s: %v", phone, err)
		}
		if !result.MustChangePassword {
			t.Errorf("%s: parola provizorie trebuie schimbată la prima intrare", phone)
		}
		session = result
	}
	if _, err := logins.LoginByPhone("0744555666", "altaParola1"); err == nil {
		t.Error("parolă greșită acceptată")
	}
	if _, err := logins.LoginByPhone("0744555667", "Provizoriu1"); err == nil {
		t.Error("alt număr acceptat")
	}

	// un alt operator nu poate primi același număr
	if _, err := operators.CreateOperator(&domain.Operator{FirstName: "Alt", Phone: "0744 555 666"}); !errors.Is(err, usecase.ErrOperatorInvalid) {
		t.Errorf("număr dublat: %v", err)
	}

	// o parolă provizorie nouă închide sesiunea deschisă
	revoker := &recordingRevoker{repo: refreshTokens}
	if _, err := operators.WithSessionRevoker(revoker).SetTemporaryPassword(gheorghe.ID, "Provizoriu2"); err != nil {
		t.Fatal(err)
	}
	// access token-ul deschis trebuie găsit, altfel nu poate fi blocat și mai merge 15 minute (T130)
	if jti, _ := jwt.ExtractJTI(session.AccessToken); len(revoker.jtis) != 1 || revoker.jtis[0] != jti {
		t.Errorf("access token-urile de blocat: %v, vreau [%s]", revoker.jtis, jti)
	}
	if _, _, err := refreshTokens.ConsumeRefreshToken(session.RefreshToken); err == nil {
		t.Error("sesiunea veche trebuie închisă")
	}
	if _, err := logins.LoginByPhone("0744555666", "Provizoriu2"); err != nil {
		t.Errorf("parola nouă: %v", err)
	}

	// după schimbarea parolei nu mai e provizorie
	if _, err := logins.ChangePasswordWithSession(gheorghe.ID, "Provizoriu2", "ParolaMea2026!"); err != nil {
		t.Fatal(err)
	}
	result, err := logins.LoginByPhone("0744555666", "ParolaMea2026!")
	if err != nil || result.MustChangePassword {
		t.Errorf("parola proprie: %v %+v", err, result)
	}

	// dezactivat: nu mai intră și află de ce (T112), dar numai cu parola lui
	if _, err := operators.WithSessionRevoker(logins).DisableOperator(gheorghe.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := logins.LoginByPhone("+40 744 555 666", "ParolaMea2026!"); !errors.Is(err, usecase.ErrAccountDisabled) {
		t.Errorf("operator dezactivat: %v", err)
	}
	if _, err := logins.LoginByPhone("0744555666", "altaParola1"); err == nil || errors.Is(err, usecase.ErrAccountDisabled) {
		t.Errorf("operator dezactivat, parolă greșită: %v", err)
	}
	if _, _, err := logins.Refresh(result.RefreshToken, ""); !errors.Is(err, usecase.ErrAccountDisabled) {
		t.Errorf("sesiunea operatorului dezactivat: %v", err)
	}

	// reactivat: sesiunea veche rămâne închisă, dar nu mai e „cont dezactivat”
	if _, err := operators.EnableOperator(gheorghe.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := logins.Refresh(result.RefreshToken, ""); err == nil || errors.Is(err, usecase.ErrAccountDisabled) {
		t.Errorf("sesiune veche după reactivare: %v", err)
	}
	if _, err := logins.LoginByPhone("0744555666", "ParolaMea2026!"); err != nil {
		t.Errorf("operator reactivat: %v", err)
	}

	// fără parolă provizorie contul nu se poate folosi; fără telefon nu primește parolă
	nicolae, err := operators.CreateOperator(&domain.Operator{FirstName: "Nicolae", Phone: "069 100 777"})
	if err != nil {
		t.Fatal(err)
	}
	if nicolae.CanLogIn {
		t.Error("fără parolă nu poate intra")
	}
	if _, err := logins.LoginByPhone("+373 69 100 777", ""); err == nil {
		t.Error("cont fără parolă acceptat")
	}
	andrei, err := operators.CreateOperator(&domain.Operator{FirstName: "Andrei"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := operators.SetTemporaryPassword(andrei.ID, "Provizoriu1"); !errors.Is(err, usecase.ErrOperatorInvalid) {
		t.Errorf("fără telefon și e-mail: %v", err)
	}
	if _, err := operators.SetTemporaryPassword(nicolae.ID, "scurt"); !errors.Is(err, usecase.ErrOperatorInvalid) {
		t.Errorf("parolă prea scurtă: %v", err)
	}

	// adresa tehnică a operatorului fără e-mail nu e un login
	var placeholder string
	if err := db.QueryRow(`SELECT email FROM users WHERE id = $1`, nicolae.ID).Scan(&placeholder); err != nil {
		t.Fatal(err)
	}
	if _, err := operators.SetTemporaryPassword(nicolae.ID, "Provizoriu1"); err != nil {
		t.Fatal(err)
	}
	if _, err := logins.LoginWithResult(placeholder, "Provizoriu1"); err == nil {
		t.Error("adresa tehnică acceptată ca e-mail")
	}
	if _, err := logins.LoginByPhone("+373 69 100 777", "Provizoriu1"); err != nil {
		t.Errorf("număr moldovenesc: %v", err)
	}
}
