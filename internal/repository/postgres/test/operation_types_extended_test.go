package postgres_test

import (
	"testing"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/repository"
	"agri-api/internal/repository/postgres"
)

// T54: baza primește fiecare lucrare din lista din cod, pe template și pe operațiunea fără
// template, și refuză un cod din afara listei.
func TestOperationTypes_DatabaseAcceptsEveryWork(t *testing.T) {
	db := requireDB(t)
	field := insertField(t, db, "Lot lucrări")
	for _, work := range domain.OperationTypes {
		if _, err := db.Exec(`INSERT INTO operation_templates (name, operation_type) VALUES ($1, $2)`, "Template "+string(work), work); err != nil {
			t.Errorf("template %s: %v", work, err)
		}
		if _, err := db.Exec(`INSERT INTO field_operations (field_id, operation_type, status) VALUES ($1, $2, 'planned')`, field, work); err != nil {
			t.Errorf("operațiune %s: %v", work, err)
		}
	}
	if _, err := db.Exec(`INSERT INTO operation_templates (name, operation_type) VALUES ('Mulcit', 'mulching')`); err == nil {
		t.Error("un cod din afara listei e refuzat")
	}
}

// T54, „Gata când”: un template „Balotat lucernă” apare în rapoarte la Recoltare → Balotat, iar
// filtrul pe grupă Recoltare îl prinde alături de recoltat, fără lucrările altor grupe.
func TestOperationTypes_ReportsGroupWorks(t *testing.T) {
	db := requireDB(t)
	now := time.Now().UTC()
	field := insertField(t, db, "Lot lucernă")
	baling := insertID(t, db, `INSERT INTO operation_templates (name, operation_type) VALUES ('Balotat lucernă', 'baling') RETURNING id`)
	insertFieldOperation(t, db, fieldOperation{FieldID: field, TemplateID: &baling, Status: "completed", PlannedStart: now, AreaPlannedHa: 4})
	insertFieldOperation(t, db, fieldOperation{FieldID: field, OperationType: "harvesting", Status: "planned", PlannedStart: now, AreaPlannedHa: 4})
	insertFieldOperation(t, db, fieldOperation{FieldID: field, OperationType: "plowing", Status: "planned", PlannedStart: now, AreaPlannedHa: 4})
	insertFieldOperation(t, db, fieldOperation{FieldID: field, OperationType: "seeding", Status: "planned", PlannedStart: now, AreaPlannedHa: 4})

	reports := postgres.NewReportRepo(db)
	filter := domain.ReportFilter{From: now.AddDate(0, 0, -1), To: now.AddDate(0, 0, 1)}
	byType, err := reports.GetOperationsByType(filter)
	if err != nil {
		t.Fatal(err)
	}
	// pe grupe, în ordinea sezonului: Pregătire sol, Semănat, apoi Recoltare
	groups := []domain.OperationGroup{}
	for _, row := range byType {
		groups = append(groups, row.OperationGroup)
	}
	want := []domain.OperationGroup{domain.OperationGroupSoilPreparation, domain.OperationGroupSeeding, domain.OperationGroupHarvesting, domain.OperationGroupHarvesting}
	if len(groups) != len(want) {
		t.Fatalf("rânduri: %+v", byType)
	}
	for i := range want {
		if groups[i] != want[i] {
			t.Fatalf("ordinea grupelor: %v, vreau %v", groups, want)
		}
	}
	var balingRow *domain.ReportOperationTypeStat
	for i := range byType {
		if byType[i].OperationType == domain.OperationTypeBaling {
			balingRow = &byType[i]
		}
	}
	if balingRow == nil || balingRow.OperationTypeName != "Balotat" || balingRow.OperationGroupName != "Recoltare" || balingRow.Completed != 1 {
		t.Errorf("Balotat lucernă la Recoltare → Balotat: %+v", balingRow)
	}

	filter.OperationGroup = domain.OperationGroupHarvesting
	rows, err := reports.GetOperationRows(filter, 10)
	if err != nil || len(rows) != 2 {
		t.Errorf("filtrul pe grupa Recoltare: %v, %+v", err, rows)
	}

	ops, err := postgres.NewFieldOperationRepo(db).GetAll(repository.FieldOperationFilter{OperationGroup: string(domain.OperationGroupHarvesting)})
	if err != nil || len(ops) != 2 {
		t.Errorf("lista de lucrări filtrată pe Recoltare: %v, %d rânduri", err, len(ops))
	}
}
