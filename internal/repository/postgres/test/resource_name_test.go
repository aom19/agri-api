package postgres_test

import (
	"errors"
	"testing"

	"agri-api/internal/domain"
	"agri-api/internal/repository"
	"agri-api/internal/repository/postgres"
)

// T143: numele resursei e unic, fără diferențe de majuscule sau spații (indexul din migrația 000085).
func TestResourceRepo_UniqueName(t *testing.T) {
	db := requireDB(t)
	repo := postgres.NewResourceRepo(db)
	create := func(name string) (int64, error) {
		res := &domain.Resource{Name: name, Category: domain.ResourceCategoryFuel, Unit: "L"}
		err := repo.Create(res)
		return res.ID, err
	}
	if _, err := create("Motorină T143"); err != nil {
		t.Fatal(err)
	}
	if _, err := create(" motorină t143 "); !errors.Is(err, repository.ErrResourceNameTaken) {
		t.Errorf("al doilea nume la fel: %v", err)
	}
	other, err := create("Benzină T143")
	if err != nil {
		t.Fatal(err)
	}
	rename := func(name string) error {
		return repo.Update(other, &domain.Resource{Name: name, Category: domain.ResourceCategoryFuel, Unit: "L"})
	}
	if err := rename("MOTORINĂ T143"); !errors.Is(err, repository.ErrResourceNameTaken) {
		t.Errorf("redenumire: %v", err)
	}
	if err := rename("benzină T143"); err != nil {
		t.Errorf("aceeași resursă, altă majusculă: %v", err)
	}
}

// Recolta primită de o cultură nouă nu se oprește la un nume ocupat și nu se amestecă cu a altei culturi.
func TestCropRepo_HarvestResourceName(t *testing.T) {
	db := requireDB(t)
	repo := postgres.NewCropRepo(db)
	crop := func(name string) *domain.Crop {
		return &domain.Crop{ID: insertID(t, db, `INSERT INTO crops (name, yield_unit) VALUES ($1, 't') RETURNING id`, name), Name: name, YieldUnit: "t"}
	}
	ensure := func(c *domain.Crop) (int64, string) {
		t.Helper()
		tx, err := db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback() }()
		id, err := repo.EnsureHarvestResource(tx, c)
		if err != nil {
			t.Fatal(err)
		}
		var name string
		if err := tx.QueryRow(`SELECT name FROM resources WHERE id = $1`, id).Scan(&name); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		return id, name
	}

	// făcută de mână, nefolosită de altă cultură: se preia
	manual := insertID(t, db, `INSERT INTO resources (name, category, unit) VALUES ('recoltă mei T143', 'harvest', 't') RETURNING id`)
	first := crop("Mei T143")
	if id, _ := ensure(first); id != manual {
		t.Errorf("resursa existentă se preia: %d, nu %d", id, manual)
	}
	if id, _ := ensure(first); id != manual {
		t.Errorf("a doua oară, aceeași resursă: %d", id)
	}
	// altă cultură, cu numele scris altfel, are stocul ei
	if id, name := ensure(crop("MEI T143")); id == manual || name != "Recoltă MEI T143 2" {
		t.Errorf("a doua cultură: %d %q", id, name)
	}
	// altă unitate: nu se amestecă
	insertID(t, db, `INSERT INTO resources (name, category, unit) VALUES ('Recoltă In T143', 'harvest', 'kg') RETURNING id`)
	if _, name := ensure(crop("In T143")); name != "Recoltă In T143 2" {
		t.Errorf("altă unitate: %q", name)
	}
	if _, name := ensure(crop("Hrișcă T143")); name != "Recoltă Hrișcă T143" {
		t.Errorf("nume liber: %q", name)
	}
}
