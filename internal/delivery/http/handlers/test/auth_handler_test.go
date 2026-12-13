package handlers_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"agri-api/internal/auth"
	"agri-api/internal/delivery/http/handlers"
	"agri-api/internal/domain"
	"agri-api/internal/repository"
	"agri-api/internal/usecase"

	"github.com/gin-gonic/gin"
)

// userRepoStub implementează doar metodele folosite la înregistrare; restul ar da panică.
type userRepoStub struct {
	repository.UserRepository
	created *domain.User
	phones  []string
	// contul dezactivat găsit la login, dacă e cazul
	disabled *domain.User
}

func (m *userRepoStub) GetByEmail(string) (*domain.User, error) { return nil, nil }
func (m *userRepoStub) GetByPhone(phone string) (*domain.User, error) {
	m.phones = append(m.phones, phone)
	return nil, nil
}
func (m *userRepoStub) GetDisabledByEmail(string) (*domain.User, error) { return m.disabled, nil }
func (m *userRepoStub) GetDisabledByPhone(string) (*domain.User, error) { return m.disabled, nil }
func (m *userRepoStub) Create(u *domain.User) error {
	u.ID = 1
	m.created = u
	return nil
}

type roleRepoStub struct {
	repository.RoleRepository
	requested []string
}

func (m *roleRepoStub) GetByCode(code string) (*domain.Role, error) {
	m.requested = append(m.requested, code)
	return &domain.Role{ID: 99, Code: code, Name: code}, nil
}

func TestAuthHandler_Register_IgnoresRole(t *testing.T) {
	users, roles := &userRepoStub{}, &roleRepoStub{}
	// fără serviciu de e-mail: contul se creează, apoi trimiterea confirmării eșuează
	svc := usecase.NewAuthService(users, roles, nil, nil, nil, nil, "")
	r := gin.New()
	r.POST("/register", handlers.NewAuthHandler(svc).Register)

	rec := do(t, r, http.MethodPost, "/register", `{"email":"oricine@exemplu.com","password":"parola123","role":"admin"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("mă așteptam la 400 (e-mail neconfigurat), nu %d: %s", rec.Code, rec.Body)
	}
	if users.created == nil {
		t.Fatal("contul nu a fost creat")
	}
	if users.created.RoleCode != "viewer" {
		t.Errorf("rolul din cerere nu trebuie folosit: contul a primit %q", users.created.RoleCode)
	}
	if len(roles.requested) != 1 || roles.requested[0] != "viewer" {
		t.Errorf("roluri cerute: %v", roles.requested)
	}
}

// T68: login-ul primește e-mailul sau telefonul; cu telefonul caută după telefon și spune
// „Telefon sau parolă incorectă”; fără niciunul, cererea e invalidă.
func TestAuthHandler_Login_WithPhone(t *testing.T) {
	users := &userRepoStub{}
	svc := usecase.NewAuthService(users, &roleRepoStub{}, nil, nil, nil, nil, "")
	r := gin.New()
	r.POST("/login", handlers.NewAuthHandler(svc).Login)

	rec := do(t, r, http.MethodPost, "/login", `{"phone":"0744 555 666","password":"Provizoriu1"}`)
	if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), "Telefon sau parolă incorectă") {
		t.Errorf("telefon necunoscut: %d %s", rec.Code, rec.Body)
	}
	if len(users.phones) != 1 || users.phones[0] != "0744 555 666" {
		t.Errorf("căutat după telefon: %v", users.phones)
	}
	if rec := do(t, r, http.MethodPost, "/login", `{"password":"Provizoriu1"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("fără e-mail și telefon: %d", rec.Code)
	}
	if rec := do(t, r, http.MethodPost, "/login", `{"email":"nu-e-email","password":"x"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("e-mail invalid: %d", rec.Code)
	}
}

// T112: contul dezactivat primește motivul și codul după care interfața îl recunoaște.
func TestAuthHandler_Login_DisabledAccount(t *testing.T) {
	hash, err := auth.HashPassword("Parola1!")
	if err != nil {
		t.Fatal(err)
	}
	svc := usecase.NewAuthService(&userRepoStub{disabled: &domain.User{ID: 4, PasswordHash: hash}}, &roleRepoStub{}, nil, nil, nil, nil, "")
	r := gin.New()
	r.POST("/login", handlers.NewAuthHandler(svc).Login)

	rec := do(t, r, http.MethodPost, "/login", `{"email":"plecat@x.ro","password":"Parola1!"}`)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), `"code":"account_disabled"`) ||
		!strings.Contains(rec.Body.String(), "Contul tău a fost dezactivat. Contactează administratorul.") {
		t.Errorf("cont dezactivat: %d %s", rec.Code, rec.Body)
	}
	rec = do(t, r, http.MethodPost, "/login", `{"email":"plecat@x.ro","password":"gresit"}`)
	if rec.Code != http.StatusUnauthorized || strings.Contains(rec.Body.String(), "dezactivat") {
		t.Errorf("parolă greșită: %d %s", rec.Code, rec.Body)
	}
}

type blockedAttempts struct{}

func (blockedAttempts) Attempt(context.Context, string) (time.Duration, error) {
	return 90*time.Second + 400*time.Millisecond, nil
}
func (blockedAttempts) Reset(context.Context, string) error { return nil }

// T139: peste limita de parole greșite, răspunsul e 429 și spune cât mai e de așteptat.
func TestAuthHandler_Login_TooManyAttempts(t *testing.T) {
	svc := usecase.NewAuthService(&userRepoStub{}, &roleRepoStub{}, nil, nil, nil, nil, "").WithLoginAttempts(blockedAttempts{})
	r := gin.New()
	r.POST("/login", handlers.NewAuthHandler(svc).Login)

	for _, body := range []string{`{"email":"ana@x.ro","password":"Parola1!"}`, `{"phone":"0744 555 666","password":"Parola1!"}`} {
		rec := do(t, r, http.MethodPost, "/login", body)
		if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") != "91" ||
			!strings.Contains(rec.Body.String(), "Încearcă din nou peste 2 minute") || !strings.Contains(rec.Body.String(), `"retry_after":91`) {
			t.Errorf("peste limită: %d %v %s", rec.Code, rec.Header(), rec.Body)
		}
	}
}
