package postgres_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/repository/postgres"
	"agri-api/internal/usecase"
)

// T134: o lucrare la care se lucrează nu primește prin editare o mașină, un echipament sau un
// operator aflat pe altă lucrare în lucru, nici un utilaj inactiv. Editările care nu aduc resurse
// noi merg, iar o lucrare oprită pentru azi se verifică la următoarea pornire.
func TestUpdate_WorkingOperationCannotTakeBusyResources(t *testing.T) {
	db := requireDB(t)
	svc := usecase.NewFieldOperationService(postgres.NewFieldOperationRepo(db))
	field := insertField(t, db, "Tarla Mare")
	first, second := insertMachine(t, db, "JD 6R", "TR-01"), insertMachine(t, db, "MTZ", "TR-02")
	idle, broken := insertMachine(t, db, "Case", "TR-03"), insertMachine(t, db, "Vechi", "TR-04")
	if _, err := db.Exec(`UPDATE machines SET asset_status = 'inactive' WHERE id = $1`, broken); err != nil {
		t.Fatal(err)
	}
	ion, ana := insertOperator(t, db, "Ion"), insertOperator(t, db, "Ana")
	working := func(machine, operator int64) int64 {
		return insertFieldOperation(t, db, fieldOperation{FieldID: field, OperationType: "plowing", Status: "in_progress",
			MachineID: &machine, OperatorID: &operator, PlannedStart: time.Now().Add(-time.Hour)})
	}
	working(first, ion)
	op := working(second, ana)
	edit := func(machine, operator *int64, notes string, support ...domain.FieldOperationCrew) error {
		_, err := svc.Update(op, &domain.FieldOperation{FieldID: field, OperationType: domain.OperationTypePlowing,
			MachineID: machine, OperatorID: operator, SupportCrews: &support, Notes: notes})
		return err
	}
	saved := func() (int64, string) {
		item, err := svc.GetByID(op)
		if err != nil || item.MachineID == nil {
			t.Fatalf("lucrarea: %v", err)
		}
		return *item.MachineID, item.Notes
	}

	if err := edit(&first, &ana, "x"); !errors.Is(err, usecase.ErrFieldOperationResourceBusy) || !strings.Contains(err.Error(), "JD 6R") || !strings.Contains(err.Error(), "Tarla Mare") {
		t.Errorf("mașina ocupată: %v", err)
	}
	if err := edit(&second, &ion, "x"); !errors.Is(err, usecase.ErrFieldOperationResourceBusy) {
		t.Errorf("operatorul ocupat: %v", err)
	}
	if err := edit(&second, &ana, "x", domain.FieldOperationCrew{Role: domain.CrewRoleTransport, MachineID: &first}); !errors.Is(err, usecase.ErrFieldOperationResourceBusy) {
		t.Errorf("mașina ocupată, pe echipajul de sprijin: %v", err)
	}
	if err := edit(&broken, &ana, "x"); !errors.Is(err, usecase.ErrFieldOperationResourcesUnavailable) {
		t.Errorf("mașina inactivă: %v", err)
	}
	if machine, notes := saved(); machine != second || notes != "" {
		t.Errorf("o editare refuzată a lăsat urme: mașina %d, %q", machine, notes)
	}

	if err := edit(&second, &ana, "aceeași echipă"); err != nil {
		t.Errorf("fără schimbarea echipei: %v", err)
	}
	if err := edit(&idle, &ana, "mașină liberă"); err != nil {
		t.Errorf("mașina liberă: %v", err)
	}
	// oprită pentru azi: nu ține resursele, deci se poate replanifica pe orice mașină
	if _, err := db.Exec(`UPDATE field_operation_sessions SET ended_at = NOW() WHERE field_operation_id = $1`, op); err != nil {
		t.Fatal(err)
	}
	if err := edit(&first, &ana, "pentru mâine"); err != nil {
		t.Errorf("lucrarea oprită pentru azi: %v", err)
	}
	if _, err := svc.Start(op, nil); !errors.Is(err, usecase.ErrFieldOperationResourceBusy) {
		t.Errorf("a doua zi, pornirea verifică mașina: %v", err)
	}
}
