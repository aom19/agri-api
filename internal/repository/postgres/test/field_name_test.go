package postgres_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"agri-api/internal/domain"
	"agri-api/internal/repository"
	"agri-api/internal/repository/postgres"
)

// T106: numele e unic printre terenurile active (indexul din migrația 000082); terenurile
// arhivate nu contează.
func TestFieldRepo_UniqueActiveName(t *testing.T) {
	db := requireDB(t)
	repo := postgres.NewFieldRepo(db)
	polygon := json.RawMessage(`{"type":"Polygon","coordinates":[[[28.8,47.0],[28.9,47.0],[28.9,47.1],[28.8,47.0]]]}`)
	nord := &domain.Field{Name: "Lot Nord", Geometry: polygon}
	if err := repo.Create(nord); err != nil {
		t.Fatal(err)
	}

	got, err := repo.ExistingNames([]string{" LOT NORD", "Lot Sud"}, "")
	if err != nil || !reflect.DeepEqual(got, []string{"Lot Nord"}) {
		t.Errorf("căutare fără majuscule: %q %v", got, err)
	}
	if got, err := repo.ExistingNames([]string{"Lot Nord"}, nord.ID); err != nil || len(got) != 0 {
		t.Errorf("terenul editat nu se găsește pe sine: %q %v", got, err)
	}

	// două salvări simultane trec de verificare; indexul o oprește pe a doua
	if err := repo.Create(&domain.Field{Name: "lot nord ", Geometry: polygon}); !errors.Is(err, repository.ErrFieldNameTaken) {
		t.Errorf("al doilea „lot nord”: %v", err)
	}
	sud := &domain.Field{Name: "Lot Sud", Geometry: polygon}
	if err := repo.Create(sud); err != nil {
		t.Fatal(err)
	}
	sud.Name = "LOT NORD"
	if err := repo.Update(sud.ID, sud); !errors.Is(err, repository.ErrFieldNameTaken) {
		t.Errorf("redenumire în „LOT NORD”: %v", err)
	}
	if err := repo.CreateMany([]domain.Field{{Name: "Lot Nord", Geometry: polygon}}); !errors.Is(err, repository.ErrFieldNameTaken) {
		t.Errorf("import cu „Lot Nord”: %v", err)
	}

	// după arhivare, numele se poate folosi din nou
	if _, err := db.Exec(`UPDATE fields SET deleted_at = NOW() WHERE id = $1`, nord.ID); err != nil {
		t.Fatal(err)
	}
	if err := repo.Create(&domain.Field{Name: "Lot Nord", Geometry: polygon}); err != nil {
		t.Errorf("numele unui teren arhivat: %v", err)
	}
}
