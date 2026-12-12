package usecase_test

import (
	"errors"
	"testing"

	"agri-api/internal/domain"
	"agri-api/internal/usecase"
)

// T120: terenul (4 ha) a fost micșorat după închiderea unei culturi de 5 ha.
func TestCropService_ClosedCropLargerThanField(t *testing.T) {
	saved := &domain.FieldCrop{ID: 8, FieldID: "f1", SeasonID: 1, CropID: 1, PlantedAreaHa: ptr(5.0),
		Status: domain.FieldCropStatusClosed, ClosedAt: ptr("2026-10-01")}
	areas := map[string]*float64{"f1": ptr(4.0), "f2": ptr(4.5), "f3": nil}
	var updated *domain.FieldCrop
	reopened := 0
	repo := &cropRepoMock{
		getSeasonByID:    func(id int64) (*domain.Season, error) { return &domain.Season{ID: id}, nil },
		getCropByID:      func(id int64) (*domain.Crop, error) { return &domain.Crop{ID: id}, nil },
		getFieldCropByID: func(int64) (*domain.FieldCrop, error) { copy := *saved; return &copy, nil },
		updateFieldCrop:  func(_ int64, x *domain.FieldCrop) error { updated = x; return nil },
		reopenFieldCrop:  func(int64) error { reopened++; return nil },
	}
	svc := usecase.NewCropService(repo, &fieldRepoMock{getByID: func(id string) (*domain.Field, error) {
		area, ok := areas[id]
		if !ok {
			return nil, nil
		}
		return &domain.Field{ID: id, AreaHa: area}, nil
	}}, nil, nil)
	edit := func(field string, area float64) error {
		updated = nil
		_, err := svc.UpdateFieldCrop(8, &domain.FieldCrop{FieldID: field, SeasonID: 1, CropID: 1,
			PlantedAreaHa: &area, ProductionTotal: ptr(20.0)})
		return err
	}

	// producția se corectează; suprafața se verifică doar dacă ea sau terenul se schimbă
	if err := edit("f1", 5); err != nil || updated == nil || *updated.ProductionTotal != 20 || *updated.PlantedAreaHa != 5 {
		t.Errorf("corectarea producției: %v %+v", err, updated)
	}
	if err := edit("f1", 4); err != nil {
		t.Errorf("suprafața corectată: %v", err)
	}
	for name, err := range map[string]error{"altă suprafață prea mare": edit("f1", 4.8), "mutată pe alt teren mic": edit("f2", 5)} {
		if !errors.Is(err, usecase.ErrCropInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}

	// redeschiderea cere ca suprafața să încapă
	_, err := svc.ReopenFieldCrop(8)
	if !errors.Is(err, usecase.ErrCropNotReopenable) || reopened != 0 || err.Error() !=
		"cultura nu poate fi redeschisă: suprafața cultivată (5 ha) depășește suprafața terenului (4 ha). Corectează întâi suprafața culturii sau a terenului" {
		t.Errorf("redeschidere fără loc: %v (%d)", err, reopened)
	}
	saved.FieldID = "șters"
	if _, err := svc.ReopenFieldCrop(8); !errors.Is(err, usecase.ErrCropNotReopenable) || reopened != 0 {
		t.Errorf("redeschidere pe un teren șters: %v", err)
	}
	for i, field := range []string{"f3", "f1"} { // fără suprafață nu e limită; apoi terenul mărit la loc
		saved.FieldID, areas["f1"] = field, ptr(5.0)
		if _, err := svc.ReopenFieldCrop(8); err != nil || reopened != i+1 {
			t.Errorf("redeschidere pe %s: %v (%d)", field, err, reopened)
		}
	}

	// o cultură deschisă se verifică mereu
	saved.Status, saved.ClosedAt, areas["f1"] = domain.FieldCropStatusOpen, nil, ptr(4.0)
	if err := edit("f1", 5); !errors.Is(err, usecase.ErrCropInvalid) {
		t.Errorf("cultură deschisă prea mare: %v", err)
	}
}
