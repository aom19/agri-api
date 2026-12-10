package postgres_test

import (
	"testing"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/repository/postgres"
)

// T94: o lucrare nouă fără suprafață planificată o primește pe a terenului; cea trimisă rămâne.
// Fără ea, estimarea și consumul din stoc la finalizare (normă × suprafață) ar fi 0.
func TestFieldOperationCreateDefaultsAreaToField(t *testing.T) {
	db := requireDB(t)
	repo := postgres.NewFieldOperationRepo(db)
	field := insertField(t, db, "Tarla Suprafață") // 10 ha
	start := time.Now().UTC().Add(72 * time.Hour)

	create := func(area *float64) *float64 {
		t.Helper()
		op := &domain.FieldOperation{
			FieldID: field, OperationType: "plowing", Status: domain.FieldOperationStatusPlanned,
			PlannedStartAt: &start, AreaPlannedHa: area,
		}
		if err := repo.Create(op); err != nil {
			t.Fatal(err)
		}
		saved, err := repo.GetByID(op.ID)
		if err != nil {
			t.Fatal(err)
		}
		return saved.AreaPlannedHa
	}

	if got := create(nil); got == nil || *got != 10 {
		t.Errorf("fără suprafață: aștept 10 ha din teren, am %v", got)
	}
	partial := 4.5
	if got := create(&partial); got == nil || *got != 4.5 {
		t.Errorf("cu suprafață: aștept 4.5 ha, am %v", got)
	}
}
