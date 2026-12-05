package usecase_test

import (
	"database/sql"
	"errors"
	"testing"

	"agri-api/internal/domain"
	"agri-api/internal/repository"
	"agri-api/internal/usecase"

	"github.com/DATA-DOG/go-sqlmock"
)

func newResourceService(t *testing.T) (*usecase.ResourceService, *resourceRepoMock, sqlmock.Sqlmock) {
	db, mock := newSQLMock(t)
	resources := &resourceRepoMock{
		getByID: func(id int64) (*domain.Resource, error) {
			if id == 1 {
				return &domain.Resource{ID: 1, Name: "Diesel", Category: domain.ResourceCategoryFuel, Unit: "L", PricePerUnit: 7}, nil
			}
			return nil, nil
		},
		create: func(r *domain.Resource) error { r.ID = 1; return nil },
	}
	return usecase.NewResourceService(db, resources, &stockMovementRepoMock{}), resources, mock
}

func TestResourceService_Resources(t *testing.T) {
	svc, resources, mock := newResourceService(t)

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
		"preț negativ":             {Name: "x", Category: "fuel", Unit: "L", PricePerUnit: -1},
		"minim <0":                 {Name: "x", Category: "fuel", Unit: "L", MinimumQuantity: -1},
	}
	for name, in := range invalid {
		if _, err := svc.CreateResource(in, nil); err == nil {
			t.Errorf("create %s: mă așteptam la eroare", name)
		}
		if _, err := svc.UpdateResource(1, in); err == nil {
			t.Errorf("update %s: mă așteptam la eroare", name)
		}
	}

	if _, err := svc.CreateResource(&domain.Resource{Name: "x", Category: domain.ResourceCategoryFertilizer, Unit: "kg", Quantity: -1}, nil); err == nil {
		t.Error("cantitatea inițială negativă trebuie să dea eroare")
	}
	mock.ExpectBegin()
	mock.ExpectCommit()
	created, err := svc.CreateResource(&domain.Resource{Name: "Diesel", Category: domain.ResourceCategoryFuel, Unit: "L", PricePerUnit: 7}, nil)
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
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Error(err)
	}
}

// T12: resursa se creează cu stocul ei. Cantitatea inițială devine o ajustare de inventar, în
// aceeași tranzacție cu resursa; fără cantitate nu se generează nicio mișcare.
func TestResourceService_CreateWithInitialStock(t *testing.T) {
	db, mock := newSQLMock(t)
	stored := map[int64]*domain.Resource{}
	resources := &resourceRepoMock{
		create: func(r *domain.Resource) error {
			r.ID = int64(len(stored) + 1)
			saved := *r
			stored[r.ID] = &saved
			return nil
		},
		getByID: func(id int64) (*domain.Resource, error) { return stored[id], nil },
	}
	var applied *domain.StockMovement
	movements := &stockMovementRepoMock{
		lockStock: func(_ *sql.Tx, id int64) (*repository.StockLock, error) {
			return &repository.StockLock{ResourceID: id, Quantity: stored[id].Quantity, PriceUnit: 3}, nil
		},
		applyMovement: func(_ *sql.Tx, mv *domain.StockMovement) error {
			applied = mv
			stored[mv.ResourceID].Quantity = mv.ResultingQuantity
			return nil
		},
	}
	svc := usecase.NewResourceService(db, resources, movements)

	mock.ExpectBegin()
	mock.ExpectCommit()
	actor := int64(7)
	created, err := svc.CreateResource(&domain.Resource{Name: "Uree", Category: domain.ResourceCategoryFertilizer, Unit: "kg", Quantity: 5, MinimumQuantity: 1}, &actor)
	if err != nil {
		t.Fatalf("CreateResource: %v", err)
	}
	if applied == nil || applied.MovementType != domain.StockMovementAdjustment || applied.QuantityDelta != 5 ||
		applied.ResultingQuantity != 5 || applied.Notes != "Stoc inițial" || *applied.ActorID != 7 {
		t.Fatalf("mișcarea de stoc inițial: %+v", applied)
	}
	if created.Quantity != 5 || created.MinimumQuantity != 1 {
		t.Errorf("resursa creată trebuie să aibă cantitatea din mișcare: %+v", created)
	}

	applied = nil
	mock.ExpectBegin()
	mock.ExpectCommit()
	if _, err := svc.CreateResource(&domain.Resource{Name: "NPK", Category: domain.ResourceCategoryFertilizer, Unit: "kg"}, nil); err != nil || applied != nil {
		t.Errorf("resursă fără stoc inițial: %v, mișcare %+v", err, applied)
	}

	// o mișcare eșuată anulează și crearea resursei
	boom := errors.New("db down")
	movements.applyMovement = func(*sql.Tx, *domain.StockMovement) error { return boom }
	mock.ExpectBegin()
	mock.ExpectRollback()
	if _, err := svc.CreateResource(&domain.Resource{Name: "Motorină", Category: domain.ResourceCategoryFuel, Unit: "L", Quantity: 10}, nil); !errors.Is(err, boom) {
		t.Errorf("eroarea la mișcare trebuie propagată: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Error(err)
	}
}
