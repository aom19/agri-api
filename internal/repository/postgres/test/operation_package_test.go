package postgres_test

import (
	"errors"
	"testing"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/repository/postgres"
	"agri-api/internal/usecase"
)

// T58: pachetul își păstrează pașii în ordine, numele e unic între pachetele active, iar un
// template șters rămâne vizibil în pachet, marcat.
func TestOperationPackageRepo(t *testing.T) {
	db := requireDB(t)
	mow := insertID(t, db, `INSERT INTO operation_templates (name, operation_type) VALUES ('Cosit lucernă', 'mowing') RETURNING id`)
	bale := insertID(t, db, `INSERT INTO operation_templates (name, operation_type) VALUES ('Balotat lucernă', 'baling') RETURNING id`)
	svc := usecase.NewOperationPackageService(postgres.NewOperationPackageRepo(db))

	pkg, err := svc.Create(&domain.OperationPackage{
		Name: "Lucernă, o coasă",
		Steps: []domain.OperationPackageStep{
			{TemplateID: mow, OffsetDays: 0},
			{TemplateID: bale, OffsetDays: 2},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(pkg.Steps) != 2 || pkg.Steps[0].TemplateName != "Cosit lucernă" || pkg.Steps[1].OffsetDays != 2 ||
		pkg.Steps[1].Position != 1 || pkg.Steps[1].OperationType != domain.OperationTypeBaling {
		t.Fatalf("pași citiți greșit: %+v", pkg.Steps)
	}

	if _, err := svc.Create(&domain.OperationPackage{Name: "LUCERNĂ, O COASĂ", Steps: []domain.OperationPackageStep{{TemplateID: mow}}}); !errors.Is(err, usecase.ErrOperationPackageNameUsed) {
		t.Errorf("numele repetat: %v", err)
	}

	// actualizarea înlocuiește pașii
	pkg, err = svc.Update(pkg.ID, &domain.OperationPackage{
		Name:  "Lucernă, o coasă",
		Steps: []domain.OperationPackageStep{{TemplateID: bale, OffsetDays: 1}},
	})
	if err != nil || len(pkg.Steps) != 1 || pkg.Steps[0].TemplateID != bale {
		t.Fatalf("actualizare: %+v %v", pkg, err)
	}

	if _, err := db.Exec(`UPDATE operation_templates SET deleted_at = NOW() WHERE id = $1`, bale); err != nil {
		t.Fatal(err)
	}
	items, err := svc.List()
	if err != nil || len(items) != 1 || !items[0].Steps[0].TemplateDeleted {
		t.Fatalf("template-ul șters nu e marcat: %+v %v", items, err)
	}
	if _, err := svc.Create(&domain.OperationPackage{Name: "Alt pachet", Steps: []domain.OperationPackageStep{{TemplateID: bale}}}); !errors.Is(err, usecase.ErrOperationPackageInvalid) {
		t.Errorf("pachet cu template șters: %v", err)
	}

	// după ștergere, numele se poate folosi din nou
	if err := svc.Delete(pkg.ID); err != nil {
		t.Fatal(err)
	}
	if items, _ := svc.List(); len(items) != 0 {
		t.Errorf("pachetul șters apare în listă: %+v", items)
	}
	if _, err := svc.Create(&domain.OperationPackage{Name: "Lucernă, o coasă", Steps: []domain.OperationPackageStep{{TemplateID: mow}}}); err != nil {
		t.Errorf("numele unui pachet șters: %v", err)
	}
}

// T107: pasul spune pentru ce cultură e template-ul, ca formularul să avertizeze când pe teren e
// alta; un template potrivit oricărei culturi nu are.
func TestOperationPackageRepo_StepCrop(t *testing.T) {
	db := requireDB(t)
	crop := insertID(t, db, `INSERT INTO crops (name) VALUES ('Cultura T107') RETURNING id`)
	harvest := insertID(t, db, `INSERT INTO operation_templates (name, operation_type, crop_id) VALUES ('Recoltat T107', 'harvesting', $1) RETURNING id`, crop)
	disk := insertID(t, db, `INSERT INTO operation_templates (name, operation_type) VALUES ('Discuit T107', 'disking') RETURNING id`)
	svc := usecase.NewOperationPackageService(postgres.NewOperationPackageRepo(db))

	pkg, err := svc.Create(&domain.OperationPackage{
		Name:  "Recoltat și discuit",
		Steps: []domain.OperationPackageStep{{TemplateID: harvest}, {TemplateID: disk, OffsetDays: 1}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if step := pkg.Steps[0]; step.CropID == nil || *step.CropID != crop || step.CropName != "Cultura T107" {
		t.Errorf("cultura recoltatului: %+v", step)
	}
	if step := pkg.Steps[1]; step.CropID != nil || step.CropName != "" {
		t.Errorf("discuitul e pentru orice cultură: %+v", step)
	}
}

// T58: lucrările dintr-un pachet se creează deodată, planificate, fiecare cu datele ei.
func TestFieldOperationCreateMany(t *testing.T) {
	db := requireDB(t)
	field := insertField(t, db, "Lucerna Nord")
	mow := insertID(t, db, `INSERT INTO operation_templates (name, operation_type) VALUES ('Cosit lucernă', 'mowing') RETURNING id`)
	bale := insertID(t, db, `INSERT INTO operation_templates (name, operation_type) VALUES ('Balotat lucernă', 'baling') RETURNING id`)
	svc := usecase.NewFieldOperationService(postgres.NewFieldOperationRepo(db))

	start := time.Date(2026, 6, 1, 7, 0, 0, 0, time.UTC)
	later := start.AddDate(0, 0, 2)
	items, err := svc.CreateMany([]*domain.FieldOperation{
		{FieldID: field, OperationTemplateID: &mow, PlannedStartAt: &start},
		{FieldID: field, OperationTemplateID: &bale, PlannedStartAt: &later},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].Status != "planned" || items[1].OperationType != string(domain.OperationTypeBaling) {
		t.Fatalf("lucrări create greșit: %+v", items)
	}
	if items[1].PlannedStartAt == nil || !items[1].PlannedStartAt.Equal(later) {
		t.Errorf("data lucrării a doua: %v", items[1].PlannedStartAt)
	}

	// un teren inexistent oprește tot lotul: nu rămâne nicio lucrare din el
	missing := "00000000-0000-0000-0000-000000000000"
	if _, err := svc.CreateMany([]*domain.FieldOperation{
		{FieldID: field, OperationTemplateID: &mow, PlannedStartAt: &start},
		{FieldID: missing, OperationTemplateID: &bale, PlannedStartAt: &later},
	}); err == nil {
		t.Fatal("lotul cu un teren inexistent a trecut")
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM field_operations`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Errorf("după lotul eșuat sunt %d lucrări, aștept 2", count)
	}
}
