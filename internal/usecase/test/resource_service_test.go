package usecase_test

import (
	"errors"
	"testing"

	"agri-api/internal/domain"
	"agri-api/internal/usecase"
)

func newResourceService(t *testing.T) (*usecase.ResourceService, *resourceRepoMock) {
	t.Helper()
	resources := &resourceRepoMock{
		getByID: func(id int64) (*domain.Resource, error) {
			if id == 1 {
				return &domain.Resource{ID: 1, Name: "Diesel", Category: domain.ResourceCategoryFuel, Unit: "L", PricePerUnit: 7}, nil
			}
			return nil, nil
		},
		create: func(r *domain.Resource) error { r.ID = 1; return nil },
	}
	return usecase.NewResourceService(resources), resources
}

func TestResourceService_Resources(t *testing.T) {
	svc, resources := newResourceService(t)

	if _, err := svc.GetResourceByID(0); err == nil {
		t.Error("id invalid trebuie să dea eroare")
	}
	if r, err := svc.GetResourceByID(1); err != nil || r.Name != "Diesel" {
		t.Errorf("GetResourceByID: %v", err)
	}
	if _, err := svc.GetResources(); err != nil {
		t.Errorf("GetResources: %v", err)
	}

	invalid := map[string]*domain.Resource{
		"nil":                      nil,
		"nume lipsă":               {Category: "fuel", Unit: "L"},
		"nume din spații":          {Name: "  ", Category: "fuel", Unit: "L"},
		"categorie lipsă":          {Name: "x", Unit: "L"},
		"categorie greșită":        {Name: "x", Category: "gaz", Unit: "L"},
		"unitate lipsă":            {Name: "x", Category: "fuel"},
		"unitate din afara listei": {Name: "x", Category: "fuel", Unit: "galoane"},
		"minim <0":                 {Name: "x", Category: "fuel", Unit: "L", MinimumQuantity: -1},
	}
	for name, in := range invalid {
		if _, err := svc.CreateResource(in); err == nil {
			t.Errorf("create %s: mă așteptam la eroare", name)
		}
		if _, err := svc.UpdateResource(1, in); err == nil {
			t.Errorf("update %s: mă așteptam la eroare", name)
		}
	}

	created, err := svc.CreateResource(&domain.Resource{Name: "Diesel", Category: domain.ResourceCategoryFuel, Unit: "L"})
	if err != nil || created.ID != 1 {
		t.Fatalf("CreateResource: %v, %+v", err, created)
	}

	if _, err := svc.UpdateResource(0, created); err == nil {
		t.Error("update cu id invalid trebuie să dea eroare")
	}
	if _, err := svc.UpdateResource(2, created); !errors.Is(err, usecase.ErrResourceNotFound) {
		t.Errorf("update pe resursă inexistentă: %v", err)
	}
	if updated, err := svc.UpdateResource(1, &domain.Resource{Name: "Diesel Premium", Category: domain.ResourceCategoryFuel, Unit: "L", PricePerUnit: 8}); err != nil || updated == nil {
		t.Fatalf("UpdateResource: %v", err)
	}

	if err := svc.DeleteResource(0); err == nil {
		t.Error("delete cu id invalid trebuie să dea eroare")
	}
	if err := svc.DeleteResource(2); !errors.Is(err, usecase.ErrResourceNotFound) {
		t.Errorf("delete pe resursă inexistentă: %v", err)
	}
	if err := svc.DeleteResource(1); err != nil {
		t.Errorf("DeleteResource: %v", err)
	}

	resources.getByID = func(int64) (*domain.Resource, error) { return nil, errors.New("db down") }
	if _, err := svc.UpdateResource(1, &domain.Resource{Name: "x", Category: domain.ResourceCategoryFertilizer, Unit: "kg"}); err == nil {
		t.Error("eroarea de citire trebuie propagată")
	}
	if err := svc.DeleteResource(1); err == nil {
		t.Error("eroarea de citire trebuie propagată la ștergere")
	}
}

// T50: resursa se creează fără stoc și fără preț. Cantitatea și prețul trimise pe resursă se
// ignoră: stocul vine din achiziții, iar prețul mediu se calculează din ele.
func TestResourceService_CreateWithoutStockOrPrice(t *testing.T) {
	var saved *domain.Resource
	resources := &resourceRepoMock{
		create:  func(r *domain.Resource) error { r.ID = 4; copied := *r; saved = &copied; return nil },
		getByID: func(int64) (*domain.Resource, error) { return saved, nil },
		update:  func(_ int64, r *domain.Resource) error { copied := *r; saved = &copied; return nil },
	}
	svc := usecase.NewResourceService(resources)

	created, err := svc.CreateResource(&domain.Resource{Name: "Uree", Category: domain.ResourceCategoryFertilizer, Unit: "kg", Quantity: 5, PricePerUnit: 9, MinimumQuantity: 1})
	if err != nil {
		t.Fatalf("CreateResource: %v", err)
	}
	if created.Quantity != 0 || created.PricePerUnit != 0 || created.MinimumQuantity != 1 {
		t.Errorf("resursa nouă pornește fără stoc și fără preț: %+v", created)
	}

	saved.Quantity, saved.PricePerUnit = 40, 7.5
	updated, err := svc.UpdateResource(4, &domain.Resource{Name: "Uree 46%", Category: domain.ResourceCategoryFertilizer, Unit: "kg", PricePerUnit: 99})
	if err != nil {
		t.Fatalf("UpdateResource: %v", err)
	}
	if updated.Name != "Uree 46%" || updated.PricePerUnit != 7.5 || updated.Quantity != 40 {
		t.Errorf("editarea nu schimbă prețul mediu și stocul: %+v", updated)
	}
}
