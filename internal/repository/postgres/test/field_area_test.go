package postgres_test

import (
	"testing"

	"agri-api/internal/repository/postgres"
)

// T105: FieldAreaHa e limita suprafeței unei lucrări; terenul fără suprafață sau inexistent nu are.
func TestFieldOperationRepo_FieldAreaHa(t *testing.T) {
	db := requireDB(t)
	repo := postgres.NewFieldOperationRepo(db)
	field := insertField(t, db, "Lot de 10 ha")
	if area, err := repo.FieldAreaHa(field); err != nil || area == nil || *area != 10 {
		t.Errorf("terenul are 10 ha: %v %v", area, err)
	}
	if _, err := db.Exec(`UPDATE fields SET area_ha = NULL WHERE id = $1`, field); err != nil {
		t.Fatal(err)
	}
	if area, err := repo.FieldAreaHa(field); err != nil || area != nil {
		t.Errorf("fără suprafață: %v %v", area, err)
	}
	if area, err := repo.FieldAreaHa("00000000-0000-0000-0000-000000000000"); err != nil || area != nil {
		t.Errorf("teren inexistent: %v %v", area, err)
	}
}
