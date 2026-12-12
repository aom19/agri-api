package postgres_test

import (
	"errors"
	"testing"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/repository"
	"agri-api/internal/repository/postgres"
)

// T116: terenul nu poate fi micșorat sub o lucrare planificată sau în lucru ori sub cultura
// deschisă; istoricul nu blochează, iar celelalte modificări merg ca înainte.
func TestFieldRepo_UpdateKeepsRoomForActiveWork(t *testing.T) {
	db := requireDB(t)
	repo := postgres.NewFieldRepo(db)
	id := insertField(t, db, "Lot de 10 ha")
	day := time.Date(2026, 12, 20, 23, 0, 0, 0, time.UTC) // 21.12 la fermă
	addOperation := func(status string, area float64, deleted bool) int64 {
		return insertFieldOperation(t, db, fieldOperation{
			FieldID: id, OperationType: "plowing", Status: status, PlannedStart: day, AreaPlannedHa: area, Deleted: deleted})
	}
	update := func(name string, area *float64) error {
		field, err := repo.GetByID(id)
		if err != nil || field == nil {
			t.Fatalf("citire: %v %v", field, err)
		}
		field.Name, field.AreaHa = name, area
		return repo.Update(id, field)
	}
	ha := func(v float64) *float64 { return &v }
	expectArea := func(want float64) {
		t.Helper()
		if f, err := repo.GetByID(id); err != nil || f.AreaHa == nil || *f.AreaHa != want {
			t.Errorf("vreau %v ha salvate: %+v %v", want, f, err)
		}
	}
	expectRefused := func(err error, message string) {
		t.Helper()
		var inUse *repository.InUseError
		if !errors.As(err, &inUse) || err.Error() != message {
			t.Errorf("vreau %q, am %v", message, err)
		}
	}

	// istoricul și lucrările șterse nu blochează
	addOperation("completed", 10, false)
	addOperation("canceled", 10, false)
	addOperation("planned", 10, true)
	if err := update("Lot", ha(9)); err != nil {
		t.Fatalf("doar istoric: %v", err)
	}

	planned := addOperation("planned", 8.5, false)
	expectRefused(update("Alt nume", ha(5)),
		"Terenul nu poate avea 5 ha. Are pe o suprafață mai mare: 1 lucrare planificată sau în lucru (Arat din 21.12.2026, 8,5 ha). Micșorează întâi suprafața ei.")
	expectArea(9)
	if f, _ := repo.GetByID(id); f.Name != "Lot" {
		t.Errorf("o modificare refuzată nu salvează nimic: %q", f.Name)
	}
	if err := update("Lot", ha(8.5)); err != nil {
		t.Errorf("exact cât lucrarea: %v", err)
	}

	inProgress := addOperation("in_progress", 6, false)
	if _, err := db.Exec(`UPDATE field_operations SET area_planned_ha = 7 WHERE id = $1`, planned); err != nil {
		t.Fatal(err)
	}
	if err := update("Lot", ha(7)); err != nil {
		t.Errorf("exact cât cea mai mare lucrare: %v", err)
	}
	if err := update("Lot", ha(5.5)); err == nil {
		t.Error("lucrarea în lucru blochează și ea")
	}

	// un teren deja prea mic se poate redenumi și mări, nu și micșora mai mult
	if _, err := db.Exec(`UPDATE fields SET area_ha = 4 WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if err := update("Lot redenumit", ha(4)); err != nil {
		t.Errorf("redenumirea: %v", err)
	}
	if err := update("Lot", ha(5)); err != nil {
		t.Errorf("mărirea: %v", err)
	}
	if err := update("Lot", nil); err != nil {
		t.Errorf("fără suprafață nu e limită: %v", err)
	}
	if err := update("Lot", ha(5)); err == nil {
		t.Error("suprafața completată din nou se verifică")
	}
	if err := update("Lot", ha(20)); err != nil {
		t.Error(err)
	}

	// cultura deschisă și lista scurtată
	addOperation("planned", 6, false)
	addOperation("planned", 6, false)
	season := insertSeason(t, db, "Sezon T116", "2026-01-01", "2026-12-31")
	crop := insertID(t, db, `INSERT INTO field_crops (field_id, season_id, crop_id, planted_area_ha) VALUES ($1, $2, $3, 6) RETURNING id`,
		id, season, insertCrop(t, db, "Grâu"))
	if err := update("Lot", ha(5)); err == nil || err.Error() !=
		"Terenul nu poate avea 5 ha. Are pe o suprafață mai mare: 4 lucrări planificate sau în lucru (Arat din 21.12.2026, 7 ha; Arat din 21.12.2026, 6 ha; Arat din 21.12.2026, 6 ha; și încă 1) și cultura deschisă Grâu (6 ha). Micșorează întâi suprafața lor." {
		t.Errorf("mesajul complet: %v", err)
	}
	if _, err := db.Exec(`UPDATE field_operations SET status = 'completed' WHERE field_id = $1 AND id >= $2`, id, min(planned, inProgress)); err != nil {
		t.Fatal(err)
	}
	expectRefused(update("Lot", ha(5)), "Terenul nu poate avea 5 ha. Are pe o suprafață mai mare: cultura deschisă Grâu (6 ha). Micșorează întâi suprafața ei.")
	if _, err := db.Exec(`UPDATE field_crops SET status = 'closed', closed_at = '2026-10-01' WHERE id = $1`, crop); err != nil {
		t.Fatal(err)
	}
	if err := update("Lot", ha(5)); err != nil {
		t.Errorf("cultura închisă nu blochează: %v", err)
	}
	expectArea(5)

	if err := repo.Update("00000000-0000-0000-0000-000000000000", &domain.Field{Name: "x", AreaHa: ha(1)}); err != nil {
		t.Errorf("teren inexistent: %v", err)
	}
}
