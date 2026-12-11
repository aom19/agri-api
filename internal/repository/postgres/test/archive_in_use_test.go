package postgres_test

import (
	"errors"
	"testing"
	"time"

	"agri-api/internal/repository"
	"agri-api/internal/repository/postgres"
)

// T99: un utilaj sau un echipament din lucrări planificate sau în lucru (în orice echipaj) nu se
// arhivează: lucrările ar rămâne cu o resursă care nu mai pornește. Lucrările finalizate, anulate
// sau șterse nu opresc arhivarea.
func TestArchive_MachineAndImplementInActiveOperations(t *testing.T) {
	db := requireDB(t)
	field := insertField(t, db, "Lot arhivare")
	archived := func(table string, id int64) bool {
		t.Helper()
		var yes bool
		if err := db.QueryRow(`SELECT deleted_at IS NOT NULL FROM `+table+` WHERE id = $1`, id).Scan(&yes); err != nil {
			t.Fatal(err)
		}
		return yes
	}
	op := func(status string, machineID *int64) int64 {
		return insertFieldOperation(t, db, fieldOperation{FieldID: field, OperationType: "plowing", Status: status,
			PlannedStart: time.Now(), AreaPlannedHa: 2, MachineID: machineID})
	}
	machines := postgres.NewMachineRepo(db)
	implements := postgres.NewImplementRepo(db)

	// tractorul e principal pe o lucrare planificată și de transport pe una în lucru
	tractor := insertMachine(t, db, "Tractor folosit", "TR-ARH-1")
	op("planned", &tractor)
	harvest := op("in_progress", nil)
	insertCrew(t, db, harvest, "transport", &tractor, nil)
	err := machines.Delete(tractor)
	var inUse *repository.InUseError
	if !errors.As(err, &inUse) || archived("machines", tractor) {
		t.Fatalf("tractorul din lucrări active rămâne: %v", err)
	}
	if want := "Utilajul e folosit în 2 lucrări planificate sau în lucru. Mută-le pe alt utilaj sau marchează-l inactiv."; err.Error() != want {
		t.Errorf("mesaj:\n got %q\nwant %q", err.Error(), want)
	}

	// doar în istoric (finalizată, anulată, ștearsă): se arhivează
	old := insertMachine(t, db, "Tractor vechi", "TR-ARH-2")
	op("completed", &old)
	op("canceled", &old)
	deleted := op("planned", &old)
	if _, err := db.Exec(`UPDATE field_operations SET deleted_at = NOW() WHERE id = $1`, deleted); err != nil {
		t.Fatal(err)
	}
	if err := machines.Delete(old); err != nil || !archived("machines", old) {
		t.Errorf("tractorul doar cu istoric se arhivează: %v", err)
	}
	if err := machines.Delete(old); err != nil {
		t.Errorf("a doua arhivare nu face nimic: %v", err)
	}

	// echipamentul, pe o singură lucrare planificată
	plug := insertID(t, db, `INSERT INTO implements (name, code, type) VALUES ('Plug folosit', 'IMP-ARH-1', 'plow') RETURNING id`)
	planned := op("planned", nil)
	insertID(t, db, `INSERT INTO field_operation_crews (field_operation_id, role, implement_id, position) VALUES ($1, 'main', $2, 0) RETURNING id`, planned, plug)
	err = implements.Delete(plug)
	if !errors.As(err, &inUse) || archived("implements", plug) {
		t.Fatalf("echipamentul din lucrarea planificată rămâne: %v", err)
	}
	if want := "Echipamentul e folosit în 1 lucrare planificată sau în lucru. Mută-o pe alt echipament sau marchează-l inactiv."; err.Error() != want {
		t.Errorf("mesaj:\n got %q\nwant %q", err.Error(), want)
	}
	if _, err := db.Exec(`UPDATE field_operations SET status = 'canceled' WHERE id = $1`, planned); err != nil {
		t.Fatal(err)
	}
	if err := implements.Delete(plug); err != nil || !archived("implements", plug) {
		t.Errorf("după anularea lucrării, echipamentul se arhivează: %v", err)
	}
}

// T99: un teren cu lucrări planificate sau în lucru ori cu o cultură deschisă nu se arhivează.
func TestArchive_FieldWithActiveOperationsOrOpenCrop(t *testing.T) {
	db := requireDB(t)
	fields := postgres.NewFieldRepo(db)
	archived := func(id string) bool {
		t.Helper()
		var yes bool
		if err := db.QueryRow(`SELECT deleted_at IS NOT NULL FROM fields WHERE id = $1`, id).Scan(&yes); err != nil {
			t.Fatal(err)
		}
		return yes
	}
	fieldCrop, _ := insertFieldCrop(t, db, "Grâu arhivare", "Lot cu cultură", 0)
	var field string
	if err := db.QueryRow(`SELECT field_id FROM field_crops WHERE id = $1`, fieldCrop).Scan(&field); err != nil {
		t.Fatal(err)
	}
	insertFieldOperation(t, db, fieldOperation{FieldID: field, OperationType: "plowing", Status: "planned", PlannedStart: time.Now(), AreaPlannedHa: 2})

	cases := []struct {
		name string
		prep string
		want string
	}{
		{"lucrare și cultură", ``, "Terenul are 1 lucrare planificată sau în lucru și 1 cultură deschisă. Înainte de ștergere, finalizează sau anulează lucrările și închide culturile."},
		{"doar cultura", `UPDATE field_operations SET status = 'canceled' WHERE field_id = $1`, "Terenul are 1 cultură deschisă. Înainte de ștergere, închide culturile."},
	}
	for _, c := range cases {
		if c.prep != "" {
			if _, err := db.Exec(c.prep, field); err != nil {
				t.Fatal(err)
			}
		}
		err := fields.Delete(field)
		var inUse *repository.InUseError
		if !errors.As(err, &inUse) || archived(field) {
			t.Fatalf("%s: terenul rămâne: %v", c.name, err)
		}
		if err.Error() != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, err.Error(), c.want)
		}
	}

	// cultura închisă: terenul se arhivează
	if _, err := db.Exec(`UPDATE field_crops SET status = 'closed', closed_at = NOW() WHERE id = $1`, fieldCrop); err != nil {
		t.Fatal(err)
	}
	if err := fields.Delete(field); err != nil || !archived(field) {
		t.Errorf("terenul fără lucrări active și cu cultura închisă se arhivează: %v", err)
	}
}

// Lucrarea salvată chiar în timpul arhivării: arhivarea o așteaptă și o numără.
func TestArchive_WaitsForOperationBeingSaved(t *testing.T) {
	db := requireDB(t)
	field := insertField(t, db, "Lot paralel")
	tractor := insertMachine(t, db, "Tractor paralel", "TR-ARH-P")

	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	var opID int64
	if err := tx.QueryRow(`INSERT INTO field_operations (field_id, operation_type, status, planned_start_at) VALUES ($1, 'plowing', 'planned', NOW()) RETURNING id`, field).Scan(&opID); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`INSERT INTO field_operation_crews (field_operation_id, role, machine_id, position) VALUES ($1, 'main', $2, 0)`, opID, tractor); err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() { done <- postgres.NewMachineRepo(db).Delete(tractor) }()
	select {
	case err := <-done:
		t.Fatalf("arhivarea trebuie să aștepte lucrarea care se salvează: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	var inUse *repository.InUseError
	select {
	case err := <-done:
		if !errors.As(err, &inUse) {
			t.Fatalf("după salvarea lucrării, tractorul e folosit: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("arhivarea a rămas blocată")
	}
}
