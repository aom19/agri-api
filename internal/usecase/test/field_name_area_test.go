package usecase_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"agri-api/internal/domain"
	"agri-api/internal/repository"
	"agri-api/internal/usecase"
)

// T106: numele e unic printre terenurile active, fără diferențe de majuscule sau spații.
func TestFieldService_UniqueName(t *testing.T) {
	var asked []string
	var except string
	repo := &fieldRepoMock{
		getByID: func(id string) (*domain.Field, error) {
			return &domain.Field{ID: id, Name: "Lot Nord", Geometry: json.RawMessage(validPolygon)}, nil
		},
		existingNames: func(names []string, exceptID string) ([]string, error) {
			asked, except = names, exceptID
			for _, name := range names {
				if strings.EqualFold(strings.TrimSpace(name), "lot nord") && exceptID != "f1" {
					return []string{"Lot Nord"}, nil
				}
			}
			return nil, nil
		},
	}
	svc := usecase.NewFieldService(repo)

	_, err := svc.CreateField(&domain.Field{Name: "  LOT NORD ", Geometry: json.RawMessage(validPolygon)})
	var taken *usecase.FieldNameTakenError
	if !errors.As(err, &taken) || err.Error() != "Există deja un teren cu numele „Lot Nord”." {
		t.Fatalf("nume dublat la creare: %v", err)
	}
	if asked[0] != "LOT NORD" || except != "" {
		t.Errorf("se caută numele curățat, fără excepție: %q %q", asked, except)
	}

	// terenul își păstrează numele la editare; alt teren nu-l poate lua
	if _, err := svc.UpdateField("f1", &domain.Field{Name: "Lot Nord", Geometry: json.RawMessage(validPolygon)}); err != nil {
		t.Errorf("editarea propriului teren: %v", err)
	}
	if _, err := svc.UpdateField("f2", &domain.Field{Name: "lot nord", Geometry: json.RawMessage(validPolygon)}); !errors.As(err, &taken) {
		t.Errorf("alt teren ia numele: %v", err)
	}

	// două salvări simultane: indexul unic din baza de date
	repo.existingNames = nil
	repo.create = func(*domain.Field) error { return repository.ErrFieldNameTaken }
	if _, err := svc.CreateField(&domain.Field{Name: "Lot Sud", Geometry: json.RawMessage(validPolygon)}); !errors.As(err, &taken) || taken.Name != "Lot Sud" {
		t.Errorf("indexul unic: %v", err)
	}
}

// T106: suprafața are o limită rezonabilă (10 000 ha), și la import.
func TestFieldService_MaxArea(t *testing.T) {
	svc := usecase.NewFieldService(&fieldRepoMock{})
	field := func(area float64) *domain.Field {
		return &domain.Field{Name: "Lot", AreaHa: &area, Geometry: json.RawMessage(validPolygon)}
	}
	if _, err := svc.CreateField(field(1e12)); err == nil || err.Error() != "suprafața unui teren poate fi cel mult 10000 ha" {
		t.Errorf("10¹² ha: %v", err)
	}
	if _, err := svc.CreateField(field(usecase.MaxFieldAreaHa)); err != nil {
		t.Errorf("la limită: %v", err)
	}
	_, problems, err := svc.ImportFields([]domain.Field{*field(20000)})
	if !errors.Is(err, usecase.ErrFieldImportInvalid) || len(problems) != 1 || problems[0].Index != 0 {
		t.Errorf("import cu 20 000 ha: %v %+v", err, problems)
	}
}

// T106: la import, numele dublate în fișier sau deja folosite sunt refuzate, cu rândul lor.
func TestFieldService_ImportUniqueNames(t *testing.T) {
	repo := &fieldRepoMock{
		existingNames: func(names []string, _ string) ([]string, error) {
			for _, name := range names {
				if strings.EqualFold(name, "Lot Nord") {
					return []string{"Lot Nord"}, nil
				}
			}
			return nil, nil
		},
	}
	svc := usecase.NewFieldService(repo)
	polygon := json.RawMessage(validPolygon)
	_, problems, err := svc.ImportFields([]domain.Field{
		{Name: "Lot Est", Geometry: polygon},
		{Name: "lot est ", Geometry: polygon},
		{Name: "LOT NORD", Geometry: polygon},
	})
	if !errors.Is(err, usecase.ErrFieldImportInvalid) {
		t.Fatalf("importul trebuie refuzat: %v", err)
	}
	want := []usecase.FieldImportError{
		{Index: 1, Message: "numele „lot est” apare de două ori în fișier (rândul 1)"},
		{Index: 2, Message: "există deja un teren cu numele „Lot Nord”"},
	}
	if len(problems) != len(want) {
		t.Fatalf("probleme: %+v", problems)
	}
	for i := range want {
		if problems[i] != want[i] {
			t.Errorf("problema %d:\n got %+v\nwant %+v", i, problems[i], want[i])
		}
	}
}
