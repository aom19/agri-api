package postgres_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/repository/postgres"
	"agri-api/internal/usecase"

	"github.com/lib/pq"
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

// T135: două porniri trimise în aceeași clipă cu aceeași mașină, același echipament sau același
// operator (chiar pe roluri diferite) lasă mereu o singură lucrare pornită; cealaltă primește
// mesajul obișnuit că resursa e ocupată.
func TestStart_SimultaneousStartsLeaveOneWorking(t *testing.T) {
	db := requireDB(t)
	svc := usecase.NewFieldOperationService(postgres.NewFieldOperationRepo(db))
	field := insertField(t, db, "Tarla Mare")
	shared, sharedTrailer := insertMachine(t, db, "JD 6R", "TR-01"), insertMachine(t, db, "MTZ", "TR-02")
	implement := insertID(t, db, `INSERT INTO implements (name, code, type, status) VALUES ('Plug', 'PL-01', 'plow', 'active') RETURNING id`)
	operator := insertOperator(t, db, "Ion")

	crews := map[string][2]domain.FieldOperation{
		"mașina":       {{MachineID: &shared}, {MachineID: &shared}},
		"echipamentul": {{ImplementID: &implement}, {ImplementID: &implement}},
		"operatorul":   {{OperatorID: &operator}, {OperatorID: &operator}},
		// resurse comune în ordine inversă: verificările nu se blochează reciproc
		"principal și sprijin": {
			{MachineID: &shared, SupportCrews: &[]domain.FieldOperationCrew{{Role: domain.CrewRoleTransport, MachineID: &sharedTrailer}}},
			{MachineID: &sharedTrailer, SupportCrews: &[]domain.FieldOperationCrew{{Role: domain.CrewRoleTransport, MachineID: &shared}}},
		},
	}
	for name, pair := range crews {
		for round := 0; round < 10; round++ {
			var ids [2]int64
			for i, crew := range pair {
				crew.FieldID, crew.OperationType = field, domain.OperationTypePlowing
				created, err := svc.Create(&crew)
				if err != nil {
					t.Fatal(err)
				}
				ids[i] = created.ID
			}
			start, errs := make(chan struct{}), make(chan error, 2)
			for _, id := range ids {
				go func() {
					<-start
					_, err := svc.Start(id, nil)
					errs <- err
				}()
			}
			close(start)
			started := 0
			for range ids {
				if err := <-errs; err == nil {
					started++
				} else if !errors.Is(err, usecase.ErrFieldOperationResourceBusy) || !strings.Contains(err.Error(), "aflată în lucru") {
					t.Errorf("%s: cealaltă pornire primește mesajul obișnuit: %v", name, err)
				}
			}
			var working int
			if err := db.QueryRow(`SELECT COUNT(*) FROM field_operations WHERE status = 'in_progress' AND id = ANY($1)`, pq.Array(ids[:])).Scan(&working); err != nil {
				t.Fatal(err)
			}
			if started != 1 || working != 1 {
				t.Fatalf("%s, runda %d: %d porniri acceptate, %d lucrări în lucru", name, round, started, working)
			}
			if _, err := db.Exec(`UPDATE field_operation_sessions SET ended_at = NOW() WHERE ended_at IS NULL`); err != nil {
				t.Fatal(err)
			}
		}
	}
}
