package postgres_test

import (
	"errors"
	"testing"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/repository/postgres"
	"agri-api/internal/usecase"
)

// T50: tot lanțul prețului mediu ponderat, pe Postgres. Două achiziții de motorină la prețuri
// diferite dau prețul mediu; fiecare își păstrează prețul de cumpărare; consumul și vânzarea
// ies la prețul mediu, iar vânzarea își păstrează prețul de vânzare. Anularea unei achiziții
// scoate cantitatea la prețul ei și recalculează media.
func TestStockMovements_WeightedAveragePriceChain(t *testing.T) {
	db := requireDB(t)
	svc := newStockMovementService(db)
	repo := postgres.NewStockMovementRepo(db)
	resourceID := insertStock(t, db, "Motorină (preț mediu)", 0, 0, 0)

	averagePrice := func() float64 {
		t.Helper()
		var price float64
		if err := db.QueryRow(`SELECT price_per_unit FROM resources WHERE id = $1`, resourceID).Scan(&price); err != nil {
			t.Fatal(err)
		}
		return price
	}
	create := func(input domain.StockMovementInput) *domain.StockMovement {
		t.Helper()
		input.ResourceID = resourceID
		result, err := svc.Create(input)
		if err != nil {
			t.Fatalf("%s: %v", input.Reason, err)
		}
		return result.Movement
	}

	first := create(domain.StockMovementInput{
		Reason: domain.ReasonPurchase, Quantity: 1000, UnitPrice: ptr(25.0),
		OperationDate: "2026-03-02", Counterparty: "Petrom Moldova", DocumentNumber: "FA-0101",
	})
	if got := averagePrice(); got != 25 {
		t.Fatalf("după prima achiziție prețul mediu e %v, nu 25", got)
	}
	second := create(domain.StockMovementInput{
		Reason: domain.ReasonPurchase, Quantity: 500, UnitPrice: ptr(28.0),
		OperationDate: "2026-04-10", Counterparty: "Lukoil", DocumentNumber: "FA-0230",
	})
	// (1000 × 25 + 500 × 28) / 1500 = 26
	if got := averagePrice(); got != 26 {
		t.Fatalf("după a doua achiziție prețul mediu e %v, nu 26", got)
	}

	consumption := create(domain.StockMovementInput{Reason: domain.ReasonConsumption, Quantity: 300, Notes: "arat"})
	if *consumption.UnitCost != 26 || *consumption.TotalCost != 7800 || averagePrice() != 26 {
		t.Errorf("consumul iese la prețul mediu: %+v", consumption)
	}

	sale := create(domain.StockMovementInput{
		Reason: domain.ReasonSale, Quantity: 100, UnitPrice: ptr(31.0), Counterparty: "Agro Vecin SRL", DocumentNumber: "FV-7",
	})
	if *sale.UnitCost != 26 || *sale.TotalCost != 2600 || *sale.DocumentUnitPrice != 31 || *sale.DocumentTotal != 3100 {
		t.Errorf("vânzarea: cost la prețul mediu, preț de vânzare pe document: %+v", sale)
	}

	// inventarul fixează nivelul fără să schimbe prețul mediu
	create(domain.StockMovementInput{Reason: domain.ReasonInventory, Quantity: 1095})
	if got, quantity := averagePrice(), stockQuantity(t, db, resourceID); got != 26 || quantity != 1095 {
		t.Errorf("inventarul: preț %v, stoc %v", got, quantity)
	}

	// fiecare achiziție își păstrează prețul de cumpărare, iar lista se poate filtra pe motiv și dată
	purchases, err := repo.List(domain.StockMovementFilter{ResourceID: resourceID, Reasons: []domain.StockMovementReason{domain.ReasonPurchase}})
	if err != nil || len(purchases) != 2 {
		t.Fatalf("achizițiile: %v, %d", err, len(purchases))
	}
	byID := map[int64]domain.StockMovement{purchases[0].ID: purchases[0], purchases[1].ID: purchases[1]}
	if p := byID[first.ID]; *p.DocumentUnitPrice != 25 || *p.DocumentTotal != 25000 || p.Counterparty != "Petrom Moldova" ||
		p.DocumentNumber != "FA-0101" || p.OperationDate != "2026-03-02" || *p.ResultingAveragePrice != 25 || p.ReasonLabel != "Achiziție" {
		t.Errorf("prima achiziție: %+v", p)
	}
	if p := byID[second.ID]; *p.DocumentUnitPrice != 28 || *p.ResultingAveragePrice != 26 {
		t.Errorf("a doua achiziție: %+v", p)
	}
	from, to := parseDay(t, "2026-04-01"), parseDay(t, "2026-05-01")
	if april, err := repo.List(domain.StockMovementFilter{ResourceID: resourceID, From: &from, To: &to}); err != nil || len(april) != 1 || april[0].ID != second.ID {
		t.Errorf("filtrul pe data operațiunii: %v, %+v", err, april)
	}

	// anularea celei de-a doua achiziții: ies 500 L la 28 → (1095 × 26 − 500 × 28) / 595
	reversal, err := svc.Reverse(second.ID, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	want := 24.3193 // (28470 − 14000) / 595 = 24,31932…
	if got := averagePrice(); got != want || *reversal.Movement.ResultingAveragePrice != want || *reversal.Movement.DocumentTotal != -14000 {
		t.Errorf("după anulare: preț %v, mișcare %+v", got, reversal.Movement)
	}
	if _, err := svc.Reverse(second.ID, "", nil); !errors.Is(err, usecase.ErrInvalidStockMovement) {
		t.Errorf("a doua anulare trebuie refuzată: %v", err)
	}
	if _, err := svc.Reverse(consumption.ID, "", nil); !errors.Is(err, usecase.ErrInvalidStockMovement) {
		t.Errorf("consumul nu se anulează: %v", err)
	}
	if _, err := svc.Reverse(999999, "", nil); !errors.Is(err, usecase.ErrStockMovementNotFound) {
		t.Errorf("mișcare inexistentă: %v", err)
	}
	reloaded, err := repo.List(domain.StockMovementFilter{ResourceID: resourceID, Reasons: []domain.StockMovementReason{domain.ReasonPurchase}})
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range reloaded {
		if item.ID == second.ID && (item.ReversedByID == nil || *item.ReversedByID != reversal.Movement.ID) {
			t.Errorf("achiziția anulată trebuie să arate anularea: %+v", item)
		}
	}

	// un consum la lucrare după anulare iese la noul preț mediu
	after := create(domain.StockMovementInput{Reason: domain.ReasonConsumption, Quantity: 10})
	if *after.UnitCost != want || *after.TotalCost != 243.19 {
		t.Errorf("consumul după anulare: %+v", after)
	}
	assertMovementsExplainStocks(t, db)
}

func parseDay(t *testing.T, value string) time.Time {
	t.Helper()
	day, err := time.Parse("2006-01-02", value)
	if err != nil {
		t.Fatal(err)
	}
	return day
}
