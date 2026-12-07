package usecase_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"agri-api/internal/domain"
	"agri-api/internal/repository"
	"agri-api/internal/usecase"
)

const validPolygon = `{"type":"Polygon","coordinates":[[[28.1,46.2],[28.2,46.2],[28.2,46.3],[28.1,46.2]]]}`

func TestFieldService_Validation(t *testing.T) {
	svc := usecase.NewFieldService(&fieldRepoMock{})

	cases := map[string]*domain.Field{
		"nil":                      nil,
		"nume lipsă":               {Geometry: json.RawMessage(validPolygon)},
		"suprafață negativă":       {Name: "A", AreaHa: ptr(-1.0), Geometry: json.RawMessage(validPolygon)},
		"cadastral gol":            {Name: "A", CadastralNumber: ptr("  "), Geometry: json.RawMessage(validPolygon)},
		"geometrie invalidă":       {Name: "A", Geometry: json.RawMessage(`nu-e-json`)},
		"tip greșit":               {Name: "A", Geometry: json.RawMessage(`{"type":"Point","coordinates":[]}`)},
		"prea puține puncte":       {Name: "A", Geometry: json.RawMessage(`{"type":"Polygon","coordinates":[[[1,1],[2,2],[1,1]]]}`)},
		"coordonată incompletă":    {Name: "A", Geometry: json.RawMessage(`{"type":"Polygon","coordinates":[[[1],[2,2],[3,3],[1]]]}`)},
		"coordonate în afara":      {Name: "A", Geometry: json.RawMessage(`{"type":"Polygon","coordinates":[[[200,1],[2,2],[3,3],[200,1]]]}`)},
		"inel neînchis":            {Name: "A", Geometry: json.RawMessage(`{"type":"Polygon","coordinates":[[[1,1],[2,2],[3,3],[4,4]]]}`)},
		"fără contur și suprafață": {Name: "A"},
		"contur null, suprafață 0": {Name: "A", AreaHa: ptr(0.0), Geometry: json.RawMessage(`null`)},
	}
	for name, in := range cases {
		if _, err := svc.CreateField(in); err == nil {
			t.Errorf("%s: mă așteptam la eroare de validare", name)
		}
	}
}

func TestFieldService_CRUD(t *testing.T) {
	existing := &domain.Field{ID: "f1", Name: "Vechi", Geometry: json.RawMessage(validPolygon)}
	repo := &fieldRepoMock{
		create: func(f *domain.Field) error { f.ID = "f2"; return nil },
		getByID: func(id string) (*domain.Field, error) {
			if id == "f1" {
				return existing, nil
			}
			return nil, nil
		},
		getAll: func() ([]domain.Field, error) { return []domain.Field{*existing}, nil },
	}
	svc := usecase.NewFieldService(repo)

	created, err := svc.CreateField(&domain.Field{Name: "Lot", AreaHa: ptr(12.5), Geometry: json.RawMessage(validPolygon)})
	if err != nil || created.ID != "f2" || *created.AreaHa != 12.5 {
		t.Fatalf("CreateField: %v, %+v", err, created)
	}

	if _, err := svc.GetFieldByID(""); err == nil {
		t.Error("id gol trebuie să dea eroare")
	}
	if f, err := svc.GetFieldByID("f1"); err != nil || f.Name != "Vechi" {
		t.Errorf("GetFieldByID: %v", err)
	}
	if all, err := svc.GetFields(); err != nil || len(all) != 1 {
		t.Errorf("GetFields: %v", err)
	}

	input := &domain.Field{Name: "Nou", Geometry: json.RawMessage(validPolygon)}
	if _, err := svc.UpdateField("", input); err == nil {
		t.Error("update cu id gol trebuie să dea eroare")
	}
	if _, err := svc.UpdateField("f1", &domain.Field{}); err == nil {
		t.Error("update cu payload invalid trebuie să dea eroare")
	}
	if _, err := svc.UpdateField("missing", input); err == nil {
		t.Error("update pe teren inexistent trebuie să dea eroare")
	}
	updated, err := svc.UpdateField("f1", input)
	if err != nil || updated.Name != "Nou" {
		t.Fatalf("UpdateField: %v, %+v", err, updated)
	}

	if err := svc.DeleteField(""); err == nil {
		t.Error("delete cu id gol trebuie să dea eroare")
	}
	if err := svc.DeleteField("f1"); err != nil {
		t.Errorf("DeleteField: %v", err)
	}

	boom := errors.New("db down")
	repo.create = func(*domain.Field) error { return boom }
	if _, err := svc.CreateField(input); !errors.Is(err, boom) {
		t.Error("eroarea de creare trebuie propagată")
	}
	repo.update = func(string, *domain.Field) error { return boom }
	if _, err := svc.UpdateField("f1", input); !errors.Is(err, boom) {
		t.Error("eroarea de actualizare trebuie propagată")
	}
	repo.getByID = func(string) (*domain.Field, error) { return nil, boom }
	if _, err := svc.UpdateField("f1", input); !errors.Is(err, boom) {
		t.Error("eroarea de citire trebuie propagată")
	}
}

// T75: un teren fără contur se salvează cu suprafața și geometria NULL.
func TestFieldService_WithoutPolygon(t *testing.T) {
	var saved *domain.Field
	svc := usecase.NewFieldService(&fieldRepoMock{create: func(f *domain.Field) error { saved = f; return nil }})
	if _, err := svc.CreateField(&domain.Field{Name: " Tarla Nouă ", AreaHa: ptr(12.5), Geometry: json.RawMessage(`null`)}); err != nil {
		t.Fatal(err)
	}
	if saved.Geometry != nil || saved.Name != "Tarla Nouă" {
		t.Errorf("fără contur: %+v", saved)
	}
}

// T75: importul salvează toate terenurile sau niciunul și spune ce rând are ce problemă.
func TestFieldService_ImportFields(t *testing.T) {
	var stored []domain.Field
	repo := &fieldRepoMock{
		existingCadastral: []string{"2925501"},
		createMany: func(fields []domain.Field) error {
			for i := range fields {
				fields[i].ID = fmt.Sprintf("f%d", i+1)
			}
			stored = fields
			return nil
		},
	}
	svc := usecase.NewFieldService(repo)

	created, problems, err := svc.ImportFields([]domain.Field{
		{Name: "Parcela 1", CadastralNumber: ptr(" 100 "), Geometry: json.RawMessage(validPolygon)},
		{Name: "Parcela 2", AreaHa: ptr(7.5)},
	})
	if err != nil || len(problems) > 0 {
		t.Fatalf("%v %v", err, problems)
	}
	if len(created) != 2 || created[0].ID != "f1" || *created[0].CadastralNumber != "100" || created[1].Geometry != nil {
		t.Errorf("terenuri create: %+v", created)
	}

	stored = nil
	_, problems, err = svc.ImportFields([]domain.Field{
		{Name: "Bun", Geometry: json.RawMessage(validPolygon)},
		{Name: "Fără nimic"},
		{Name: "A", CadastralNumber: ptr("200"), Geometry: json.RawMessage(validPolygon)},
		{Name: "B", CadastralNumber: ptr("200"), Geometry: json.RawMessage(validPolygon)},
		{Name: "C", CadastralNumber: ptr("2925501"), AreaHa: ptr(3.0)},
	})
	if !errors.Is(err, usecase.ErrFieldImportInvalid) || stored != nil {
		t.Fatalf("cu probleme nu se salvează nimic: %v", err)
	}
	got := map[int]string{}
	for _, p := range problems {
		got[p.Index] = p.Message
	}
	if len(got) != 3 || got[1] == "" || !strings.Contains(got[3], "de două ori") || !strings.Contains(got[4], "aparține deja") {
		t.Errorf("probleme: %+v", problems)
	}

	if _, _, err := svc.ImportFields(nil); !errors.Is(err, usecase.ErrFieldImportInvalid) {
		t.Errorf("listă goală: %v", err)
	}
	if _, _, err := svc.ImportFields(make([]domain.Field, usecase.MaxFieldImport+1)); !errors.Is(err, usecase.ErrFieldImportInvalid) {
		t.Errorf("prea multe: %v", err)
	}
}

// T84: un număr cadastral deja folosit dă un mesaj clar, nu eroarea Postgres.
func TestFieldService_CadastralTaken(t *testing.T) {
	existing := &domain.Field{ID: "f1", Name: "Vechi", AreaHa: ptr(3.0)}
	repo := &fieldRepoMock{
		create:  func(*domain.Field) error { return repository.ErrDuplicateEntry },
		update:  func(string, *domain.Field) error { return repository.ErrDuplicateEntry },
		getByID: func(string) (*domain.Field, error) { return existing, nil },
	}
	svc := usecase.NewFieldService(repo)
	var taken *usecase.FieldCadastralTakenError

	_, err := svc.CreateField(&domain.Field{Name: "Lot", AreaHa: ptr(2.0), CadastralNumber: ptr("2925501.003")})
	if !errors.As(err, &taken) || err.Error() != "Există deja un teren cu numărul cadastral 2925501.003." {
		t.Fatalf("CreateField: %v", err)
	}
	_, err = svc.UpdateField("f1", &domain.Field{Name: "Lot", AreaHa: ptr(2.0), CadastralNumber: ptr("2925501.004")})
	if !errors.As(err, &taken) || taken.Number != "2925501.004" {
		t.Fatalf("UpdateField: %v", err)
	}

	// alte erori trec neschimbate
	other := errors.New("altceva")
	repo.create = func(*domain.Field) error { return other }
	if _, err := svc.CreateField(&domain.Field{Name: "Lot", AreaHa: ptr(2.0), CadastralNumber: ptr("1")}); !errors.Is(err, other) {
		t.Fatalf("eroarea altă: %v", err)
	}
}
