package postgres_test

import (
	"reflect"
	"testing"

	"agri-api/internal/repository/postgres"
)

// T101: NonOperators întoarce conturile care nu au rolul operator (și id-urile inexistente).
func TestFieldOperationRepo_NonOperators(t *testing.T) {
	db := requireDB(t)
	operator := insertOperator(t, db, "Ion Operator")
	manager := insertID(t, db, `
		INSERT INTO users (email, password_hash, role_id)
		VALUES ('sef@test.local', 'x', (SELECT id FROM roles WHERE code = 'manager')) RETURNING id`)
	if _, err := db.Exec(`INSERT INTO user_profiles (user_id, first_name, last_name) VALUES ($1, 'Mihai', 'Șef')`, manager); err != nil {
		t.Fatal(err)
	}
	repo := postgres.NewFieldOperationRepo(db)

	if got, err := repo.NonOperators([]int64{operator}); err != nil || len(got) != 0 {
		t.Errorf("operatorul e acceptat: %v %v", got, err)
	}
	got, err := repo.NonOperators([]int64{operator, manager, 999999})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"Mihai Șef", "utilizatorul #999999"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	if got, err := repo.NonOperators(nil); err != nil || got != nil {
		t.Errorf("fără operatori, nicio interogare: %v %v", got, err)
	}
}
