package postgres_test

import (
	"reflect"
	"testing"

	"agri-api/internal/domain"
	"agri-api/internal/repository/postgres"
)

// T118: echipamentul adăugat primește id și păstrează toate câmpurile din formular, la fel și la
// editare. Înainte, rândul se salva, dar adăugarea întorcea eroare.
func TestImplement_CreateAndUpdateSaveAllFields(t *testing.T) {
	db := requireDB(t)
	repo := postgres.NewImplementRepo(db)
	year, width, capacity := 2022, 3.5, 1200.0

	implement := &domain.Implement{
		Name: "Plug Kuhn", Code: "T118-1", Type: domain.ImplementTypePlow, Brand: "Kuhn", Model: "Master",
		Year: &year, WorkingWidth: &width, Capacity: &capacity, Status: domain.AssetStatusMaintenance, Notes: "brăzdare noi",
	}
	if err := repo.Create(implement); err != nil || implement.ID == 0 {
		t.Fatalf("adăugare: id %d, %v", implement.ID, err)
	}
	if saved, err := repo.GetByID(implement.ID); err != nil || !reflect.DeepEqual(saved, implement) {
		t.Errorf("după adăugare: %v, am %+v, vreau %+v", err, saved, implement)
	}

	// valorile opționale se pot goli
	changed := &domain.Implement{ID: implement.ID, Name: "Plug 2", Code: "T118-2", Type: domain.ImplementTypeOther, Status: domain.AssetStatusInactive}
	if err := repo.Update(implement.ID, changed); err != nil {
		t.Fatal(err)
	}
	if saved, err := repo.GetByID(implement.ID); err != nil || !reflect.DeepEqual(saved, changed) {
		t.Errorf("după editare: %v, am %+v, vreau %+v", err, saved, changed)
	}
}
