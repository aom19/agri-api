package postgres_test

import (
	"errors"
	"testing"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/dto"
	"agri-api/internal/repository"
	"agri-api/internal/repository/postgres"
	"agri-api/internal/usecase"
)

// T96: finalizarea trimisă de mai multe ori deodată (operatorul și managerul, două telefoane, o
// reîncercare pe semnal slab). Două tranzacții care finalizează aceeași lucrare: a doua așteaptă
// commit-ul primei și apoi nu mai găsește lucrarea activă.
func TestCompletion_SecondTransactionWaitsAndIsRefused(t *testing.T) {
	db := requireDB(t)
	field := insertField(t, db, "Lot două tranzacții")
	op := insertFieldOperation(t, db, fieldOperation{FieldID: field, OperationType: "plowing", Status: "in_progress",
		PlannedStart: time.Now().Add(-2 * time.Hour), AreaPlannedHa: 2})
	ops := postgres.NewFieldOperationRepo(db)

	first, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = first.Rollback() }()
	if err := ops.Complete(first, op, domain.FieldOperationCompletion{}, time.Now()); err != nil {
		t.Fatal(err)
	}

	second := make(chan error, 1)
	go func() {
		tx, err := db.Begin()
		if err != nil {
			second <- err
			return
		}
		defer func() { _ = tx.Rollback() }()
		second <- ops.Complete(tx, op, domain.FieldOperationCompletion{}, time.Now())
	}()
	select {
	case err := <-second:
		t.Fatalf("a doua finalizare trebuie să aștepte prima: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	if err := first.Commit(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-second:
		if !errors.Is(err, repository.ErrFieldOperationNotActive) {
			t.Fatalf("a doua finalizare găsește lucrarea deja finalizată: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a doua finalizare a rămas blocată")
	}
}

// staleReads întoarce, la prima citire, lucrarea așa cum era înainte de finalizarea altei cereri:
// cererea a citit-o „în lucru” chiar înainte ca prima finalizare să se salveze.
type staleReads struct {
	repository.FieldOperationRepository
	snapshot *dto.FieldOperationResponse
	reads    int
}

func (s *staleReads) GetByID(id int64) (*dto.FieldOperationResponse, error) {
	s.reads++
	if s.reads == 1 {
		return s.snapshot, nil
	}
	return s.FieldOperationRepository.GetByID(id)
}

// T96: o finalizare care a citit lucrarea înainte ca alta s-o finalizeze nu mai scade nimic din
// stoc și primește mesajul că lucrarea e deja finalizată.
func TestCompletion_StaleCompleteConsumesNothing(t *testing.T) {
	db := requireDB(t)
	field := insertField(t, db, "Lot finalizare dublă")
	npk := insertStock(t, db, "NPK 16:16:16", 500, 0, 12)
	if _, err := db.Exec(`UPDATE resources SET category = 'fertilizer', unit = 'kg' WHERE id = $1`, npk); err != nil {
		t.Fatal(err)
	}
	template := insertID(t, db, `INSERT INTO operation_templates (name, operation_type) VALUES ('Fertilizare NPK', 'fertilization') RETURNING id`)
	if _, err := db.Exec(`INSERT INTO template_resources (template_id, resource_id, quantity_per_unit) VALUES ($1, $2, 9)`, template, npk); err != nil {
		t.Fatal(err)
	}
	op := insertFieldOperation(t, db, fieldOperation{FieldID: field, TemplateID: &template, Status: "in_progress",
		PlannedStart: time.Now().Add(-2 * time.Hour), AreaPlannedHa: 2})

	ops := postgres.NewFieldOperationRepo(db)
	movements := postgres.NewStockMovementRepo(db)
	before, err := ops.GetByID(op)
	if err != nil {
		t.Fatal(err)
	}
	completion := domain.FieldOperationCompletion{ConsumeFromTemplate: true}
	if _, err := usecase.NewFieldOperationCompletionService(db, ops, movements).Complete(op, completion, nil); err != nil {
		t.Fatal(err)
	}

	late := usecase.NewFieldOperationCompletionService(db, &staleReads{FieldOperationRepository: ops, snapshot: before}, movements)
	_, err = late.Complete(op, completion, nil)
	if !errors.Is(err, usecase.ErrFieldOperationNotCompletable) || err.Error() != "operațiunea nu poate fi finalizată: este deja finalizată" {
		t.Fatalf("finalizarea întârziată află că lucrarea e deja finalizată: %v", err)
	}
	if got := stockQuantity(t, db, npk); got != 500-18 {
		t.Errorf("NPK se scade o singură dată (2 ha × 9 kg): stoc %v", got)
	}
	var consumptions, sessions int
	if err := db.QueryRow(`SELECT COUNT(*) FROM stock_movements WHERE field_operation_id = $1 AND reason = 'consumption'`, op).Scan(&consumptions); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM field_operation_sessions WHERE field_operation_id = $1`, op).Scan(&sessions); err != nil {
		t.Fatal(err)
	}
	if consumptions != 1 || sessions != 1 {
		t.Errorf("o singură mișcare de consum și o singură zi de lucru: %d, %d", consumptions, sessions)
	}

	// o pornire întârziată (de pe telefon, după finalizare) nu readuce lucrarea în lucru
	if err := ops.MarkStarted(op, time.Now(), nil); !errors.Is(err, repository.ErrFieldOperationNotActive) {
		t.Errorf("pornirea unei lucrări finalizate: %v", err)
	}
	got, err := ops.GetByID(op)
	if err != nil || got.Status != string(domain.FieldOperationStatusCompleted) || got.OpenSessionStartedAt != nil {
		t.Fatalf("lucrarea rămâne finalizată, fără zi de lucru deschisă: %v %+v", err, got)
	}
	assertMovementsExplainStocks(t, db)
}

// T96: o lucrare anulată între citire și finalizare nu se mai finalizează și nu consumă nimic.
func TestCompletion_CanceledMeanwhileConsumesNothing(t *testing.T) {
	db := requireDB(t)
	field := insertField(t, db, "Lot anulat între timp")
	op := insertFieldOperation(t, db, fieldOperation{FieldID: field, OperationType: "plowing", Status: "canceled", PlannedStart: time.Now(), AreaPlannedHa: 3})

	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	ops := postgres.NewFieldOperationRepo(db)
	if err := ops.Complete(tx, op, domain.FieldOperationCompletion{}, time.Now()); !errors.Is(err, repository.ErrFieldOperationNotActive) {
		t.Fatalf("finalizarea unei lucrări anulate: %v", err)
	}
	if err := ops.MarkStarted(op, time.Now(), nil); !errors.Is(err, repository.ErrFieldOperationNotActive) {
		t.Errorf("pornirea unei lucrări anulate: %v", err)
	}
}
