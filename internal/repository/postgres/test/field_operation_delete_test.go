package postgres_test

import (
	"errors"
	"testing"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/repository"
	"agri-api/internal/repository/postgres"
	"agri-api/internal/usecase"
)

// T98: ștergerea verifică statusul și consumul în aceeași actualizare: o lucrare pornită,
// finalizată sau cu mișcări de stoc rămâne, iar stocul și rapoartele rămân în acord.
func TestFieldOperationDelete_OnlyWithoutActivity(t *testing.T) {
	db := requireDB(t)
	field := insertField(t, db, "Lot ștergere")
	ops := postgres.NewFieldOperationRepo(db)
	op := func(status string) int64 {
		return insertFieldOperation(t, db, fieldOperation{FieldID: field, OperationType: "plowing", Status: status, PlannedStart: time.Now(), AreaPlannedHa: 2})
	}
	isDeleted := func(id int64) bool {
		t.Helper()
		var deleted bool
		if err := db.QueryRow(`SELECT deleted_at IS NOT NULL FROM field_operations WHERE id = $1`, id).Scan(&deleted); err != nil {
			t.Fatal(err)
		}
		return deleted
	}

	planned, canceled := op("planned"), op("canceled")
	for _, id := range []int64{planned, canceled} {
		if err := ops.Delete(id); err != nil || !isDeleted(id) {
			t.Errorf("lucrarea #%d neîncepută se șterge: %v", id, err)
		}
	}
	if err := ops.Delete(planned); !errors.Is(err, repository.ErrFieldOperationNotDeletable) {
		t.Errorf("a doua ștergere nu mai găsește nimic: %v", err)
	}
	for _, status := range []string{"in_progress", "completed"} {
		id := op(status)
		if err := ops.Delete(id); !errors.Is(err, repository.ErrFieldOperationNotDeletable) || isDeleted(id) {
			t.Errorf("lucrarea %s rămâne: %v", status, err)
		}
	}

	// o lucrare finalizată cu consum, readusă la „anulată” direct în bază: consumul o ține
	npk := insertStock(t, db, "NPK ștergere", 100, 0, 12)
	if _, err := db.Exec(`UPDATE resources SET category = 'fertilizer', unit = 'kg' WHERE id = $1`, npk); err != nil {
		t.Fatal(err)
	}
	withStock := op("in_progress")
	svc := usecase.NewFieldOperationCompletionService(db, ops, postgres.NewStockMovementRepo(db))
	if _, err := svc.Complete(withStock, domain.FieldOperationCompletion{Resources: []domain.FieldOperationResourceUsage{{ResourceID: npk, Quantity: 18}}}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE field_operations SET status = 'canceled' WHERE id = $1`, withStock); err != nil {
		t.Fatal(err)
	}
	if err := ops.Delete(withStock); !errors.Is(err, repository.ErrFieldOperationNotDeletable) || isDeleted(withStock) {
		t.Errorf("lucrarea cu consum din stoc rămâne: %v", err)
	}
	assertMovementsExplainStocks(t, db)
}
