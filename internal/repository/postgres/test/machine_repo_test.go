package postgres_test

import (
	"testing"

	"agri-api/internal/domain"
	"agri-api/internal/repository/postgres"
)

// T86: adăugarea unui utilaj salvează și costul pe oră (interogarea avea un parametru lipsă).
func TestMachine_CreateWithAndWithoutHourlyRate(t *testing.T) {
	db := requireDB(t)
	repo := postgres.NewMachineRepo(db)
	rate := 185.5

	withRate := &domain.Machine{Name: "Fendt 724", Code: "T86-1", Type: "tractor", Status: domain.AssetStatusActive, HourlyRate: &rate}
	if err := repo.Create(withRate); err != nil || withRate.ID == 0 {
		t.Fatalf("utilaj cu cost pe oră: %v", err)
	}
	saved, err := repo.GetByID(withRate.ID)
	if err != nil || saved == nil || saved.HourlyRate == nil || *saved.HourlyRate != rate {
		t.Fatalf("costul pe oră nu s-a salvat: %v, %+v", err, saved)
	}

	withoutRate := &domain.Machine{Name: "Claas Lexion", Code: "T86-2", Type: "combine", Status: domain.AssetStatusActive}
	if err := repo.Create(withoutRate); err != nil {
		t.Fatalf("utilaj fără cost pe oră: %v", err)
	}
	saved, err = repo.GetByID(withoutRate.ID)
	if err != nil || saved == nil || saved.HourlyRate != nil {
		t.Fatalf("costul pe oră trebuia să rămână gol: %v, %+v", err, saved)
	}
}

// T117: tariful pe oră se schimbă și se golește la editare.
func TestMachine_UpdateHourlyRate(t *testing.T) {
	db := requireDB(t)
	repo := postgres.NewMachineRepo(db)
	machine := &domain.Machine{Name: "Fendt 724", Code: "T117-1", Type: "tractor", Status: domain.AssetStatusActive}
	if err := repo.Create(machine); err != nil {
		t.Fatal(err)
	}

	rate := 400.25
	for _, want := range []*float64{&rate, nil} {
		machine.HourlyRate = want
		if err := repo.Update(machine.ID, machine); err != nil {
			t.Fatal(err)
		}
		saved, err := repo.GetByID(machine.ID)
		if err != nil || saved == nil {
			t.Fatalf("citire: %v", err)
		}
		if (saved.HourlyRate == nil) != (want == nil) || (want != nil && *saved.HourlyRate != *want) {
			t.Errorf("tariful: am %v, vreau %v", saved.HourlyRate, want)
		}
	}
}
