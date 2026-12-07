package postgres_test

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/repository"
	"agri-api/internal/repository/postgres"
	"agri-api/internal/usecase"
)

// T75: importul creează toate terenurile într-o tranzacție; un teren fără contur (doar nume și
// suprafață) se salvează cu geometria NULL și nu strică lucrările, rapoartele sau harta.
func TestFieldImport_WithAndWithoutPolygon(t *testing.T) {
	db := requireDB(t)
	fields := postgres.NewFieldRepo(db)
	svc := usecase.NewFieldService(fields)
	area := func(v float64) *float64 { return &v }
	cadastral := "2925501.003.01"

	polygon := json.RawMessage(`{"type":"Polygon","coordinates":[[[28.2,46.2],[28.21,46.2],[28.21,46.21],[28.2,46.2]]]}`)
	created, problems, err := svc.ImportFields([]domain.Field{
		{Name: "Tarla Est", CadastralNumber: &cadastral, AreaHa: area(20.5), Geometry: polygon},
		{Name: "Tarla fără contur", AreaHa: area(7.25)},
	})
	if err != nil || len(problems) > 0 {
		t.Fatalf("%v %+v", err, problems)
	}
	if len(created) != 2 || created[0].ID == "" || created[1].ID == "" {
		t.Fatalf("terenuri create: %+v", created)
	}
	noPolygon := created[1].ID

	got, err := fields.GetByID(noPolygon)
	if err != nil || got == nil || got.Geometry != nil || got.AreaHa == nil || *got.AreaHa != 7.25 {
		t.Fatalf("teren fără contur: %v %+v", err, got)
	}
	if out, _ := json.Marshal(got); !json.Valid(out) {
		t.Errorf("JSON invalid: %s", out)
	}

	// același număr cadastral: refuzat, fără să se salveze vreun teren
	_, problems, err = svc.ImportFields([]domain.Field{
		{Name: "Nou", AreaHa: area(1)},
		{Name: "Dublură", CadastralNumber: &cadastral, AreaHa: area(2)},
	})
	if !errors.Is(err, usecase.ErrFieldImportInvalid) || len(problems) != 1 || problems[0].Index != 1 {
		t.Errorf("cadastral folosit: %v %+v", err, problems)
	}
	if all, _ := fields.GetAll(); len(all) != 2 {
		t.Errorf("nimic salvat la un import cu probleme: %d terenuri", len(all))
	}

	// conturul se adaugă mai târziu
	withPolygon := *got
	withPolygon.Geometry = polygon
	if _, err := svc.UpdateField(noPolygon, &withPolygon); err != nil {
		t.Fatal(err)
	}
	if again, _ := fields.GetByID(noPolygon); again.Geometry == nil {
		t.Error("conturul adăugat după import")
	}
	withPolygon.Geometry = nil
	if _, err := svc.UpdateField(noPolygon, &withPolygon); err != nil {
		t.Fatal(err)
	}

	// lucrare, raport și hartă pe terenul fără contur
	op := insertFieldOperation(t, db, fieldOperation{FieldID: noPolygon, OperationType: "disking", Status: "planned",
		PlannedStart: time.Now().Add(time.Hour), AreaPlannedHa: 7})
	ops := postgres.NewFieldOperationRepo(db)
	detail, err := ops.GetByID(op)
	if err != nil || detail == nil || len(detail.FieldGeometry) != 0 {
		t.Fatalf("lucrarea pe teren fără contur: %v %+v", err, detail)
	}
	if list, _, err := ops.List(repository.FieldOperationFilter{}, nil); err != nil || len(list) != 1 {
		t.Errorf("lista de lucrări: %v %d", err, len(list))
	}
	rows, err := postgres.NewReportRepo(db).GetFieldRows(domain.ReportFilter{From: time.Now().AddDate(0, -1, 0), To: time.Now().AddDate(0, 1, 0)})
	if err != nil || len(rows) != 2 {
		t.Errorf("raportul pe terenuri: %v %d", err, len(rows))
	}
	maps := postgres.NewMapRepo(db)
	if list, err := maps.ListFields(); err != nil || len(list) != 1 {
		t.Errorf("harta arată doar terenurile cu contur: %v %d", err, len(list))
	}
}

// T84: un număr cadastral folosit deja de alt teren dă o eroare clară, nu mesajul Postgres.
func TestField_CadastralTaken(t *testing.T) {
	db := requireDB(t)
	svc := usecase.NewFieldService(postgres.NewFieldRepo(db))
	area := func(v float64) *float64 { return &v }
	first, second := "2925501.010.01", "2925501.010.02"

	if _, err := svc.CreateField(&domain.Field{Name: "Lot A", CadastralNumber: &first, AreaHa: area(5)}); err != nil {
		t.Fatal(err)
	}
	b, err := svc.CreateField(&domain.Field{Name: "Lot B", CadastralNumber: &second, AreaHa: area(6)})
	if err != nil {
		t.Fatal(err)
	}

	var taken *usecase.FieldCadastralTakenError
	if _, err := svc.CreateField(&domain.Field{Name: "Lot C", CadastralNumber: &first, AreaHa: area(7)}); !errors.As(err, &taken) || taken.Number != first {
		t.Fatalf("creare cu număr folosit: %v", err)
	}
	if _, err := svc.UpdateField(b.ID, &domain.Field{Name: "Lot B", CadastralNumber: &first, AreaHa: area(6)}); !errors.As(err, &taken) {
		t.Fatalf("editare cu număr folosit: %v", err)
	}
}
