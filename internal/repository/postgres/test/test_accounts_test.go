package postgres_test

import (
	"database/sql"
	"os"
	"testing"

	"agri-api/internal/auth"
	"agri-api/internal/repository/postgres"
)

const testAccountsFile = "../../../../seeds/test_accounts.sql"

func runTestAccounts(t *testing.T, db *sql.DB) {
	t.Helper()
	content, err := os.ReadFile(testAccountsFile)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(string(content)); err != nil {
		t.Fatalf("test_accounts.sql: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

// T67: câte un cont de test pentru fiecare rol, cu parola din seeds/README.md, gata de autentificare.
// Scriptul se poate rula de mai multe ori și readuce un cont schimbat la starea inițială.
func TestTestAccounts_OnePerRoleReadyToLogIn(t *testing.T) {
	db := requireDB(t)
	runTestAccounts(t, db)
	// un cont stricat între timp: dezactivat, cu altă parolă și alt rol
	if _, err := db.Exec(`
		UPDATE users SET deleted_at = NOW(), password_hash = '!', email_confirmed = FALSE,
			role_id = (SELECT id FROM roles WHERE code = 'viewer')
		WHERE email = 'operator1@agrierp.test'`); err != nil {
		t.Fatal(err)
	}
	runTestAccounts(t, db)

	users := postgres.NewUserRepo(db)
	want := map[string]string{
		"admin@agrierp.test":     "admin",
		"manager@agrierp.test":   "manager",
		"operator1@agrierp.test": "operator",
		"operator2@agrierp.test": "operator",
		"operator3@agrierp.test": "operator",
		"viewer@agrierp.test":    "viewer",
	}
	for email, role := range want {
		user, err := users.GetByEmail(email)
		if err != nil || user == nil {
			t.Fatalf("%s: %v", email, err)
		}
		if user.RoleCode != role || !user.EmailConfirmed || user.MustChangePassword || user.Disabled {
			t.Errorf("%s: %+v", email, user)
		}
		if !auth.CheckPasswordHash("AgriTest2026!", user.PasswordHash) {
			t.Errorf("%s: parola din seeds/README.md nu se potrivește", email)
		}
	}

	var operatorsWithName int
	if err := db.QueryRow(`
		SELECT COUNT(*) FROM users u JOIN user_profiles p ON p.user_id = u.id
		WHERE u.email LIKE 'operator_@agrierp.test' AND p.first_name <> '' AND p.last_name <> ''`).Scan(&operatorsWithName); err != nil {
		t.Fatal(err)
	}
	if operatorsWithName != 3 {
		t.Errorf("operatorii de test trebuie să aibă nume în profil: %d", operatorsWithName)
	}
}
