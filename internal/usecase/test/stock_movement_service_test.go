package usecase_test

import (
	"database/sql"
	"errors"
	"testing"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/repository"
	"agri-api/internal/usecase"
)

func TestBuildMovement(t *testing.T) {
	lock := &repository.StockLock{ResourceID: 2, ResourceName: "Motorină", Category: "fuel", Quantity: 10, Minimum: 3, PriceUnit: 5}

	// achiziția intră la prețul din document și mută prețul mediu: (10×5 + 30×9) / 40 = 8
	purchase, err := usecase.BuildMovement(lock, usecase.MovementSpec{
		Reason: domain.ReasonPurchase, Direction: domain.StockMovementIn, Quantity: 30,
		UnitCost: ptr(9.0), AffectsAverage: true, DocumentPrice: ptr(9.0),
		OperationDate: "2026-11-02", Counterparty: "Petrom", DocumentNumber: "F-12", Notes: "recepție", ActorID: ptr(int64(9)),
	})
	if err != nil || purchase.QuantityDelta != 30 || purchase.ResultingQuantity != 40 || *purchase.UnitCost != 9 || *purchase.TotalCost != 270 {
		t.Fatalf("achiziție: %v, %+v", err, purchase)
	}
	if *purchase.ResultingAveragePrice != 8 || *purchase.DocumentUnitPrice != 9 || *purchase.DocumentTotal != 270 {
		t.Errorf("prețul mediu și documentul achiziției: %+v", purchase)
	}
	if purchase.ResourceID != 2 || purchase.ResourceName != "Motorină" || purchase.Category != "fuel" || purchase.Notes != "recepție" ||
		*purchase.ActorID != 9 || purchase.Reason != domain.ReasonPurchase || purchase.ReasonLabel != "Achiziție" ||
		purchase.OperationDate != "2026-11-02" || purchase.Counterparty != "Petrom" || purchase.DocumentNumber != "F-12" {
		t.Errorf("câmpurile mișcării: %+v", purchase)
	}

	// vânzarea iese la prețul mediu, iar prețul de vânzare rămâne pe document
	sale, err := usecase.BuildMovement(lock, usecase.MovementSpec{
		Reason: domain.ReasonSale, Direction: domain.StockMovementOut, Quantity: 4, DocumentPrice: ptr(12.0),
	})
	if err != nil || sale.QuantityDelta != -4 || sale.ResultingQuantity != 6 || *sale.UnitCost != 5 || *sale.TotalCost != 20 ||
		*sale.DocumentUnitPrice != 12 || *sale.DocumentTotal != 48 || *sale.ResultingAveragePrice != 5 {
		t.Fatalf("vânzare: %v, %+v", err, sale)
	}

	// consumul la lucrare iese la prețul mediu, fără document
	consumption, err := usecase.BuildMovement(lock, usecase.SystemMovement(domain.ReasonConsumption, domain.StockMovementOut, 4, ptr(int64(3)), "", nil))
	if err != nil || *consumption.TotalCost != 20 || *consumption.FieldOperationID != 3 || consumption.DocumentUnitPrice != nil || consumption.OperationDate == "" {
		t.Fatalf("consum: %v, %+v", err, consumption)
	}

	// inventarul fixează nivelul și nu schimbă prețul mediu (un cost negativ e ignorat)
	inventory, err := usecase.BuildMovement(lock, usecase.MovementSpec{
		Reason: domain.ReasonInventory, Direction: domain.StockMovementAdjustment, Quantity: 7, UnitCost: ptr(-1.0),
	})
	if err != nil || inventory.QuantityDelta != -3 || inventory.ResultingQuantity != 7 || *inventory.UnitCost != 5 || *inventory.ResultingAveragePrice != 5 {
		t.Fatalf("inventar: %v, %+v", err, inventory)
	}

	// anularea unei achiziții are totalul din document negativ
	reversal, err := usecase.BuildMovement(lock, usecase.MovementSpec{
		Reason: domain.ReasonPurchase, Direction: domain.StockMovementOut, Quantity: 2, UnitCost: ptr(9.0),
		AffectsAverage: true, DocumentPrice: ptr(9.0), DocumentSign: -1, ReversalOfID: ptr(int64(40)),
	})
	if err != nil || *reversal.DocumentTotal != -18 || *reversal.ReversalOfID != 40 || *reversal.ResultingAveragePrice != 4 {
		t.Fatalf("anulare: %v, %+v", err, reversal)
	}

	if _, err := usecase.BuildMovement(lock, usecase.MovementSpec{Direction: "teleport", Quantity: 1}); !errors.Is(err, usecase.ErrInvalidStockMovement) {
		t.Errorf("direcție invalidă: %v", err)
	}
	if _, err := usecase.BuildMovement(lock, usecase.MovementSpec{Direction: domain.StockMovementOut, Quantity: 11}); !errors.Is(err, usecase.ErrInvalidStockMovement) {
		t.Errorf("stoc insuficient: %v", err)
	}
}

// Prețul mediu ponderat: (stoc × preț mediu + cantitate × preț) / (stoc + cantitate).
func TestWeightedAverage(t *testing.T) {
	cases := []struct {
		name                        string
		stock, average, delta, cost float64
		want                        float64
	}{
		{"prima achiziție, fără stoc", 0, 0, 1000, 25, 25},
		{"a doua achiziție", 1000, 25, 500, 28, 26},
		{"stoc rămas la zero după anulare", 100, 20, -100, 20, 20},
		{"anularea unei achiziții scumpe", 150, 26, -50, 28, 25},
		{"valoarea nu devine negativă", 10, 1, -5, 100, 0},
		{"rotunjire la 4 zecimale", 3, 1, 3, 2, 1.5},
		{"rotunjire periodică", 1, 1, 2, 1.5, 1.3333},
	}
	for _, c := range cases {
		if got := usecase.WeightedAverage(c.stock, c.average, c.delta, c.cost); got != c.want {
			t.Errorf("%s: %v, vreau %v", c.name, got, c.want)
		}
	}
}

// newStockMovementService întoarce serviciul cu „azi” fixat; tranzacțiile sqlmock acceptă
// oricâte begin/commit, în orice ordine (testele verifică mișcările, nu SQL-ul).
func newStockMovementService(t *testing.T) (*usecase.StockMovementService, *stockMovementRepoMock) {
	t.Helper()
	db, mock := newSQLMock(t)
	repo := &stockMovementRepoMock{}
	svc := usecase.NewStockMovementService(db, repo)
	svc.SetNow(func() time.Time { return time.Date(2026, 12, 5, 22, 30, 0, 0, time.UTC) }) // 6 dec. la Chișinău
	mock.MatchExpectationsInOrder(false)
	for i := 0; i < 50; i++ {
		mock.ExpectBegin()
		mock.ExpectCommit()
	}
	return svc, repo
}

func TestStockMovementService_CreateValidation(t *testing.T) {
	svc, _ := newStockMovementService(t)

	invalid := map[string]domain.StockMovementInput{
		"resursă lipsă":            {Reason: domain.ReasonConsumption, Quantity: 1},
		"motiv lipsă":              {ResourceID: 1, Quantity: 1},
		"motiv necunoscut":         {ResourceID: 1, Reason: "gift", Quantity: 1},
		"returul nu e manual":      {ResourceID: 1, Reason: domain.ReasonReturn, Quantity: 1, FieldOperationID: ptr(int64(2))},
		"alimentarea nu e manuală": {ResourceID: 1, Reason: domain.ReasonRefuel, Quantity: 1},
		"cantitate zero":           {ResourceID: 1, Reason: domain.ReasonConsumption},
		"inventar negativ":         {ResourceID: 1, Reason: domain.ReasonInventory, Quantity: -1},
		"achiziție fără preț":      {ResourceID: 1, Reason: domain.ReasonPurchase, Quantity: 1},
		"vânzare fără preț":        {ResourceID: 1, Reason: domain.ReasonSale, Quantity: 1},
		"preț negativ":             {ResourceID: 1, Reason: domain.ReasonPurchase, Quantity: 1, UnitPrice: ptr(-1.0)},
		"achiziție cu lucrare":     {ResourceID: 1, Reason: domain.ReasonPurchase, Quantity: 1, UnitPrice: ptr(1.0), FieldOperationID: ptr(int64(2))},
		"consum cu cultură":        {ResourceID: 1, Reason: domain.ReasonConsumption, Quantity: 1, FieldCropID: ptr(int64(2))},
		"dată greșită":             {ResourceID: 1, Reason: domain.ReasonConsumption, Quantity: 1, OperationDate: "05.12.2026"},
		"dată în viitor":           {ResourceID: 1, Reason: domain.ReasonConsumption, Quantity: 1, OperationDate: "2026-12-07"},
		"document prea lung":       {ResourceID: 1, Reason: domain.ReasonConsumption, Quantity: 1, DocumentNumber: string(make([]rune, 101))},
	}
	for name, in := range invalid {
		if _, err := svc.Create(in); !errors.Is(err, usecase.ErrInvalidStockMovement) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestStockMovementService_Create(t *testing.T) {
	svc, repo := newStockMovementService(t)
	purchase := domain.StockMovementInput{
		ResourceID: 1, Reason: domain.ReasonPurchase, Quantity: 30, UnitPrice: ptr(9.0),
		Counterparty: "  Petrom  ", DocumentNumber: " F-12 ", OperationDate: "2026-12-01",
	}

	if _, err := svc.Create(purchase); !errors.Is(err, usecase.ErrResourceNotFound) {
		t.Errorf("resursă inexistentă: %v", err)
	}

	repo.lockStock = func(_ *sql.Tx, id int64) (*repository.StockLock, error) {
		return &repository.StockLock{ResourceID: id, Quantity: 10, Minimum: 3, PriceUnit: 5}, nil
	}
	var applied *domain.StockMovement
	repo.applyMovement = func(_ *sql.Tx, mv *domain.StockMovement) error { applied = mv; return nil }

	result, err := svc.Create(purchase)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if applied == nil || applied.MovementType != domain.StockMovementIn || *applied.ResultingAveragePrice != 8 ||
		applied.Counterparty != "Petrom" || applied.DocumentNumber != "F-12" || applied.OperationDate != "2026-12-01" || result.BelowMinimum {
		t.Errorf("achiziție: %+v", applied)
	}

	// fără dată, ziua de azi la fermă
	result, err = svc.Create(domain.StockMovementInput{ResourceID: 1, Reason: domain.ReasonSale, Quantity: 8, UnitPrice: ptr(12.0)})
	if err != nil || result.Movement.OperationDate != "2026-12-06" || result.Movement.ResultingQuantity != 2 || !result.BelowMinimum || result.Minimum != 3 {
		t.Errorf("vânzare: %v, %+v", err, result)
	}

	if _, err := svc.Create(domain.StockMovementInput{ResourceID: 1, Reason: domain.ReasonConsumption, Quantity: 50}); !errors.Is(err, usecase.ErrInvalidStockMovement) {
		t.Errorf("stoc insuficient: %v", err)
	}

	repo.applyMovement = func(*sql.Tx, *domain.StockMovement) error { return repository.ErrForeignKeyViolation }
	if _, err := svc.Create(domain.StockMovementInput{ResourceID: 1, Reason: domain.ReasonHarvest, Quantity: 1, FieldCropID: ptr(int64(99))}); !errors.Is(err, usecase.ErrInvalidStockMovement) {
		t.Errorf("cultura inexistentă: %v", err)
	}
	boom := errors.New("db down")
	repo.applyMovement = func(*sql.Tx, *domain.StockMovement) error { return boom }
	if _, err := svc.Create(purchase); !errors.Is(err, boom) {
		t.Errorf("eroarea la aplicare trebuie propagată: %v", err)
	}
	repo.lockStock = func(*sql.Tx, int64) (*repository.StockLock, error) { return nil, boom }
	if _, err := svc.Create(purchase); !errors.Is(err, boom) {
		t.Errorf("eroarea la blocare trebuie propagată: %v", err)
	}

	repo.list = func(domain.StockMovementFilter) ([]domain.StockMovement, error) {
		return []domain.StockMovement{{ID: 1}}, nil
	}
	if items, err := svc.List(domain.StockMovementFilter{}); err != nil || len(items) != 1 {
		t.Errorf("List: %v", err)
	}
}

func TestStockMovementService_Reverse(t *testing.T) {
	svc, repo := newStockMovementService(t)
	movements := map[int64]*domain.StockMovement{
		1: {ID: 1, ResourceID: 7, Reason: domain.ReasonPurchase, MovementType: domain.StockMovementIn, QuantityDelta: 50,
			UnitCost: ptr(28.0), DocumentUnitPrice: ptr(28.0), Counterparty: "Petrom", DocumentNumber: "F-2"},
		2: {ID: 2, ResourceID: 7, Reason: domain.ReasonSale, MovementType: domain.StockMovementOut, QuantityDelta: -10,
			UnitCost: ptr(26.0), DocumentUnitPrice: ptr(40.0), Counterparty: "Agro SRL"},
		3: {ID: 3, ResourceID: 7, Reason: domain.ReasonConsumption, MovementType: domain.StockMovementOut, QuantityDelta: -5},
		4: {ID: 4, ResourceID: 7, Reason: domain.ReasonPurchase, MovementType: domain.StockMovementIn, QuantityDelta: 5, ReversedByID: ptr(int64(9))},
		5: {ID: 5, ResourceID: 7, Reason: domain.ReasonPurchase, MovementType: domain.StockMovementOut, QuantityDelta: -5, ReversalOfID: ptr(int64(8))},
	}
	repo.lockMovement = func(_ *sql.Tx, id int64) (*domain.StockMovement, error) { return movements[id], nil }
	repo.lockStock = func(_ *sql.Tx, id int64) (*repository.StockLock, error) {
		return &repository.StockLock{ResourceID: id, Quantity: 150, PriceUnit: 26}, nil
	}
	var applied *domain.StockMovement
	repo.applyMovement = func(_ *sql.Tx, mv *domain.StockMovement) error { applied = mv; return nil }

	if _, err := svc.Reverse(99, "", nil); !errors.Is(err, usecase.ErrStockMovementNotFound) {
		t.Errorf("mișcare inexistentă: %v", err)
	}
	for id, why := range map[int64]string{3: "consumul", 4: "o mișcare deja anulată", 5: "o anulare"} {
		if _, err := svc.Reverse(id, "", nil); !errors.Is(err, usecase.ErrInvalidStockMovement) {
			t.Errorf("%s nu se anulează: %v", why, err)
		}
	}

	// achiziția anulată iese la prețul ei: (150×26 − 50×28) / 100 = 25
	result, err := svc.Reverse(1, "", ptr(int64(3)))
	if err != nil {
		t.Fatalf("anulare achiziție: %v", err)
	}
	if applied.MovementType != domain.StockMovementOut || applied.QuantityDelta != -50 || *applied.ResultingAveragePrice != 25 ||
		*applied.ReversalOfID != 1 || *applied.DocumentTotal != -1400 || applied.Counterparty != "Petrom" ||
		applied.Notes != "Anulare achiziție #1" || applied.OperationDate != "2026-12-06" || result.Movement != applied {
		t.Errorf("anularea achiziției: %+v", applied)
	}

	// vânzarea anulată se întoarce la costul ei: (150×26 + 10×26) / 160 = 26
	if _, err := svc.Reverse(2, "client a refuzat", nil); err != nil {
		t.Fatalf("anulare vânzare: %v", err)
	}
	if applied.MovementType != domain.StockMovementIn || applied.QuantityDelta != 10 || *applied.ResultingAveragePrice != 26 ||
		*applied.DocumentTotal != -400 || applied.Notes != "client a refuzat" {
		t.Errorf("anularea vânzării: %+v", applied)
	}

	boom := errors.New("db down")
	repo.lockMovement = func(*sql.Tx, int64) (*domain.StockMovement, error) { return nil, boom }
	if _, err := svc.Reverse(1, "", nil); !errors.Is(err, boom) {
		t.Errorf("eroarea la citire trebuie propagată: %v", err)
	}
}
