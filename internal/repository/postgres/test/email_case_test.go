package postgres_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agri-api/internal/auth"
	"agri-api/internal/domain"
	"agri-api/internal/repository/postgres"
	"agri-api/internal/usecase"

	"github.com/redis/go-redis/v9"
)

// T140: adresa de e-mail e aceeași oricum ar fi scrisă: la creare, editare, autentificare și
// resetarea parolei.
func TestUsers_EmailIgnoresCase(t *testing.T) {
	db := requireDB(t)
	repo := postgres.NewUserRepo(db)
	users := usecase.NewUserService(repo, postgres.NewRBACRepo(db))
	operators := usecase.NewOperatorService(postgres.NewOperatorRepo(db))
	blacklist := auth.NewBlacklist(redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", MaxRetries: -1, DialTimeout: 100 * time.Millisecond}))
	logins := usecase.NewAuthService(repo, nil, auth.NewJWTService("secret", 15*time.Minute, time.Hour), auth.NewRepo(db), blacklist, nil, "")
	viewer := insertID(t, db, `SELECT id FROM roles WHERE code = 'viewer'`)

	ana, err := users.CreateUser(" Ana.Pop@Ferma.ro ", "Parola1!", viewer, true)
	if err != nil {
		t.Fatal(err)
	}
	if ana.Email != "ana.pop@ferma.ro" {
		t.Errorf("adresa se salvează cu litere mici, fără spații: %q", ana.Email)
	}
	for _, email := range []string{"ana.pop@ferma.ro", "Ana.pop@ferma.ro", "ANA.POP@FERMA.RO "} {
		if _, err := logins.LoginWithResult(email, "Parola1!"); err != nil {
			t.Errorf("autentificarea cu %q: %v", email, err)
		}
	}
	if found, err := repo.GetByEmail("ANA.pop@ferma.ro"); err != nil || found == nil || found.ID != ana.ID {
		t.Errorf("resetarea parolei găsește contul oricum ar fi scrisă adresa: %v %+v", err, found)
	}

	// a doua adresă la fel e refuzată, pe toate căile
	if _, err := users.CreateUser("ANA.POP@ferma.ro", "Parola1!", viewer, true); err == nil {
		t.Error("al doilea cont cu aceeași adresă trebuie refuzat")
	}
	if _, err := operators.CreateOperator(&domain.Operator{FirstName: "Ana", Email: "Ana.Pop@ferma.ro"}); !errors.Is(err, usecase.ErrOperatorInvalid) {
		t.Errorf("operator cu aceeași adresă: %v", err)
	}
	other, err := users.CreateUser("altul@ferma.ro", "Parola1!", viewer, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := users.UpdateUser(other.ID, "Ana.Pop@ferma.ro", viewer, true, ""); err == nil {
		t.Error("editarea nu poate lua adresa altui cont")
	}
	if updated, err := users.UpdateUser(other.ID, "Altul.Nou@Ferma.ro", viewer, true, ""); err != nil || updated.Email != "altul.nou@ferma.ro" {
		t.Errorf("adresa nouă se salvează cu litere mici: %v %+v", err, updated)
	}
	if _, err := db.Exec(`INSERT INTO users (email, password_hash, role_id) VALUES ('Ana.Pop@FERMA.ro', 'x', $1)`, viewer); err == nil || !strings.Contains(err.Error(), "users_email_lower_unique") {
		t.Errorf("baza refuză dublura și fără aplicație: %v", err)
	}

	// contul dezactivat își află starea oricum ar scrie adresa
	if err := repo.Disable(ana.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := logins.LoginWithResult("Ana.Pop@ferma.ro", "Parola1!"); !errors.Is(err, usecase.ErrAccountDisabled) {
		t.Errorf("cont dezactivat: %v", err)
	}
}

// Migrația aduce adresele vechi la litere mici, iar la dubluri se oprește și le arată.
func TestUsers_EmailCaseMigration(t *testing.T) {
	db := requireDB(t)
	const migration = "000084_users_email_case_insensitive"
	viewer := insertID(t, db, `SELECT id FROM roles WHERE code = 'viewer'`)
	runMigrationFile(t, db, migration+".down.sql")
	old := insertID(t, db, `INSERT INTO users (email, password_hash, role_id) VALUES ('Vechi@Ferma.ro', 'x', $1) RETURNING id`, viewer)
	twin := insertID(t, db, `INSERT INTO users (email, password_hash, role_id) VALUES ('vechi@ferma.ro', 'x', $1) RETURNING id`, viewer)

	script, err := os.ReadFile(filepath.Join(migrationsDir, migration+".up.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(string(script)); err == nil || !strings.Contains(err.Error(), "Vechi@Ferma.ro") || !strings.Contains(err.Error(), "vechi@ferma.ro") {
		t.Errorf("dublurile opresc migrația și apar în mesaj: %v", err)
	}
	if _, err := db.Exec(`DELETE FROM users WHERE id = $1`, twin); err != nil {
		t.Fatal(err)
	}
	runMigrationFile(t, db, migration+".up.sql")
	var email string
	if err := db.QueryRow(`SELECT email FROM users WHERE id = $1`, old).Scan(&email); err != nil || email != "vechi@ferma.ro" {
		t.Errorf("adresa veche trebuia adusă la litere mici: %q, %v", email, err)
	}
}
