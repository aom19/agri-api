package postgres_test

import (
	"errors"
	"testing"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/repository/postgres"
	"agri-api/internal/usecase"
)

// T52: o factură cu mai multe produse intră într-o singură tranzacție. Aceeași resursă pe două
// linii pornește de la stocul și prețul mediu lăsate de linia dinainte; o linie greșită anulează
// tot documentul.
func TestStockMovements_BatchDocument(t *testing.T) {
	db := requireDB(t)
	svc := newStockMovementService(db)
	diesel := insertStock(t, db, "Motorină (factură)", 0, 0, 0)
	urea := insertStock(t, db, "Uree (factură)", 0, 0, 0)

	results, err := svc.CreateBatch(domain.StockMovementBatchInput{
		Reason: domain.ReasonPurchase, OperationDate: "2026-03-02", Counterparty: "Agro Furnizor", DocumentNumber: "FA-1",
		Lines: []domain.StockMovementBatchLine{
			{ResourceID: urea, Quantity: 100, UnitPrice: ptr(10.0)},
			{ResourceID: diesel, Quantity: 1000, UnitPrice: ptr(25.0)},
			{ResourceID: diesel, Quantity: 500, UnitPrice: ptr(28.0)},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 3 {
		t.Fatalf("trei linii, trei mișcări: %d", len(results))
	}
	// a doua linie de motorină: (1000 × 25 + 500 × 28) / 1500 = 26
	if last := results[2].Movement; last.ResultingQuantity != 1500 || *last.ResultingAveragePrice != 26 {
		t.Errorf("a doua linie pe aceeași resursă: %+v", last)
	}
	for _, result := range results {
		if result.Movement.DocumentNumber != "FA-1" || result.Movement.Counterparty != "Agro Furnizor" || result.Movement.OperationDate != "2026-03-02" {
			t.Errorf("datele documentului sunt comune: %+v", result.Movement)
		}
	}

	// vânzarea a doua linie peste stoc: nimic nu se înregistrează
	_, err = svc.CreateBatch(domain.StockMovementBatchInput{
		Reason: domain.ReasonSale, Counterparty: "Client", DocumentNumber: "FV-1",
		Lines: []domain.StockMovementBatchLine{
			{ResourceID: diesel, Quantity: 100, UnitPrice: ptr(30.0)},
			{ResourceID: urea, Quantity: 101, UnitPrice: ptr(12.0)},
		},
	})
	if !errors.Is(err, usecase.ErrInvalidStockMovement) {
		t.Fatalf("stoc insuficient pe linia 2: %v", err)
	}
	if got := stockQuantity(t, db, diesel); got != 1500 {
		t.Errorf("linia 1 trebuie anulată odată cu documentul: stoc %v", got)
	}

	for name, input := range map[string]domain.StockMovementBatchInput{
		"consum":      {Reason: domain.ReasonConsumption, Lines: []domain.StockMovementBatchLine{{ResourceID: diesel, Quantity: 1}}},
		"fără linii":  {Reason: domain.ReasonPurchase},
		"fără preț":   {Reason: domain.ReasonPurchase, Lines: []domain.StockMovementBatchLine{{ResourceID: diesel, Quantity: 1}}},
		"în viitor":   {Reason: domain.ReasonPurchase, OperationDate: "2999-01-01", Lines: []domain.StockMovementBatchLine{{ResourceID: diesel, Quantity: 1, UnitPrice: ptr(1.0)}}},
		"cantitate 0": {Reason: domain.ReasonSale, Lines: []domain.StockMovementBatchLine{{ResourceID: diesel, Quantity: 0, UnitPrice: ptr(1.0)}}},
	} {
		if _, err := svc.CreateBatch(input); !errors.Is(err, usecase.ErrInvalidStockMovement) {
			t.Errorf("%s: trebuia respins, %v", name, err)
		}
	}
	if _, err := svc.CreateBatch(domain.StockMovementBatchInput{
		Reason: domain.ReasonPurchase, Lines: []domain.StockMovementBatchLine{{ResourceID: 99999, Quantity: 1, UnitPrice: ptr(1.0)}},
	}); !errors.Is(err, usecase.ErrResourceNotFound) {
		t.Errorf("resursă inexistentă: %v", err)
	}
	assertMovementsExplainStocks(t, db)
}

// T53 / T52: jurnalul arată operatorul și utilajul lucrării, prețul mediu de dinainte, se filtrează
// după toate criteriile paginii, iar totalurile urmează aceleași filtre.
func TestStockMovements_JournalFiltersAndSummary(t *testing.T) {
	db := requireDB(t)
	svc := newStockMovementService(db)
	repo := postgres.NewStockMovementRepo(db)
	diesel := insertStock(t, db, "Motorină (jurnal)", 0, 0, 0)
	seed := insertID(t, db, `
		INSERT INTO resources (name, category, unit, minimum_quantity) VALUES ('Sămânță (jurnal)', 'seed', 'kg', 0) RETURNING id`)
	manager := insertOperator(t, db, "Manager")
	ion := insertOperator(t, db, "Ion")
	tractor := insertMachine(t, db, "John Deere 6155", "JD-1")
	field := insertField(t, db, "Sola 1")
	operation := insertFieldOperation(t, db, fieldOperation{
		FieldID: field, OperationType: "soil_preparation", MachineID: &tractor, OperatorID: &ion,
		Status: "in_progress", PlannedStart: time.Now(), AreaPlannedHa: 10,
	})

	create := func(input domain.StockMovementInput) *domain.StockMovement {
		t.Helper()
		result, err := svc.Create(input)
		if err != nil {
			t.Fatalf("%s: %v", input.Reason, err)
		}
		return result.Movement
	}
	create(domain.StockMovementInput{ResourceID: diesel, Reason: domain.ReasonPurchase, Quantity: 1000, UnitPrice: ptr(25.0),
		OperationDate: "2026-03-02", Counterparty: "Petrom", DocumentNumber: "FA-1", ActorID: &manager})
	second := create(domain.StockMovementInput{ResourceID: diesel, Reason: domain.ReasonPurchase, Quantity: 500, UnitPrice: ptr(28.0),
		OperationDate: "2026-03-10", Counterparty: "Lukoil", DocumentNumber: "FA-2", ActorID: &manager})
	create(domain.StockMovementInput{ResourceID: seed, Reason: domain.ReasonPurchase, Quantity: 200, UnitPrice: ptr(50.0),
		OperationDate: "2026-03-10", Counterparty: "Petrom", DocumentNumber: "FA-3"})
	given := create(domain.StockMovementInput{ResourceID: diesel, Reason: domain.ReasonConsumption, Quantity: 100,
		FieldOperationID: &operation, OperationDate: "2026-03-12", ActorID: &manager})
	create(domain.StockMovementInput{ResourceID: diesel, Reason: domain.ReasonSale, Quantity: 100, UnitPrice: ptr(31.0),
		OperationDate: "2026-03-15", Counterparty: "Agro Vecin", DocumentNumber: "FV-1"})

	journal, err := repo.List(domain.StockMovementFilter{ResourceID: diesel})
	if err != nil {
		t.Fatal(err)
	}
	if len(journal) != 4 || journal[0].Reason != domain.ReasonSale {
		t.Fatalf("jurnalul, cele mai recente primele: %+v", journal)
	}
	for _, item := range journal {
		switch item.ID {
		case second.ID:
			if item.PreviousAveragePrice == nil || *item.PreviousAveragePrice != 25 || *item.ResultingAveragePrice != 26 {
				t.Errorf("efectul achiziției asupra prețului mediu (25 → 26): %+v", item)
			}
			if item.ActorName == nil || *item.ActorName != "Manager" {
				t.Errorf("cine a înregistrat: %+v", item.ActorName)
			}
		case given.ID:
			if item.OperatorName == nil || *item.OperatorName != "Ion" || item.MachineName == nil || *item.MachineName != "John Deere 6155" ||
				*item.OperatorID != ion || *item.MachineID != tractor {
				t.Errorf("operatorul și utilajul lucrării: %+v", item)
			}
		}
	}

	count := func(filter domain.StockMovementFilter) int {
		t.Helper()
		items, total, err := repo.ListPage(filter, &domain.PageRequest{Page: 1, PageSize: 2})
		if err != nil {
			t.Fatal(err)
		}
		if len(items) > 2 {
			t.Fatalf("pagina are cel mult 2 rânduri: %d", len(items))
		}
		return total
	}
	for name, tc := range map[string]struct {
		filter domain.StockMovementFilter
		want   int
	}{
		"toate":             {domain.StockMovementFilter{}, 5},
		"resurse":           {domain.StockMovementFilter{ResourceIDs: []int64{diesel, seed}}, 5},
		"categorie":         {domain.StockMovementFilter{Category: "seed"}, 1},
		"operator":          {domain.StockMovementFilter{OperatorID: ion}, 1},
		"utilaj":            {domain.StockMovementFilter{MachineID: tractor}, 1},
		"partener":          {domain.StockMovementFilter{Counterparty: "Petrom"}, 2},
		"autor":             {domain.StockMovementFilter{ActorID: manager}, 3},
		"motiv și partener": {domain.StockMovementFilter{Reasons: []domain.StockMovementReason{domain.ReasonSale}, Counterparty: "Agro Vecin"}, 1},
	} {
		if got := count(tc.filter); got != tc.want {
			t.Errorf("%s: %d mișcări, nu %d", name, got, tc.want)
		}
	}

	purchases := domain.StockMovementFilter{Reasons: []domain.StockMovementReason{domain.ReasonPurchase}}
	summary, err := repo.Summary(purchases)
	if err != nil {
		t.Fatal(err)
	}
	// 25 000 + 14 000 + 10 000; Petrom 35 000 > Lukoil 14 000
	if summary.Count != 3 || summary.DocumentTotal != 49000 || summary.DocumentCount != 3 || summary.InValue != 49000 ||
		summary.TopCounterparty != "Petrom" || summary.TopCounterpartyTotal != 35000 || len(summary.Units) != 2 {
		t.Errorf("totalurile achizițiilor: %+v", summary)
	}

	sales := domain.StockMovementFilter{Reasons: []domain.StockMovementReason{domain.ReasonSale}}
	if summary, err = repo.Summary(sales); err != nil {
		t.Fatal(err)
	}
	// vânzarea iese la prețul mediu 26: cost 2600, încasat 3100
	if summary.DocumentTotal != 3100 || summary.OutValue != 2600 || summary.OutQuantity != 100 || summary.Units[0] != "L" {
		t.Errorf("totalurile vânzărilor: %+v", summary)
	}

	// anularea scoate documentul din numărătoare și totalul din sumă
	if _, err := svc.Reverse(second.ID, "", nil); err != nil {
		t.Fatal(err)
	}
	if summary, err = repo.Summary(purchases); err != nil {
		t.Fatal(err)
	}
	if summary.DocumentTotal != 35000 || summary.DocumentCount != 2 || summary.Count != 4 {
		t.Errorf("după anulare: %+v", summary)
	}

	options, err := repo.FilterOptions([]domain.StockMovementReason{domain.ReasonPurchase})
	if err != nil {
		t.Fatal(err)
	}
	if len(options.Counterparties) != 2 || options.Counterparties[0] != "Lukoil" || options.Counterparties[1] != "Petrom" ||
		len(options.Actors) != 1 || options.Actors[0].ID != manager {
		t.Errorf("furnizorii și autorii achizițiilor: %+v", options)
	}
}

// T51: istoricul resursei dă stocul și prețul mediu după fiecare mișcare, cu prețul de cumpărare
// la achiziții, și starea de la începutul perioadei.
func TestStockMovements_ResourceHistory(t *testing.T) {
	db := requireDB(t)
	svc := newStockMovementService(db)
	repo := postgres.NewStockMovementRepo(db)
	diesel := insertStock(t, db, "Motorină (istoric)", 0, 0, 0)
	for _, input := range []domain.StockMovementInput{
		{Reason: domain.ReasonPurchase, Quantity: 1000, UnitPrice: ptr(25.0), OperationDate: "2026-02-20"},
		{Reason: domain.ReasonPurchase, Quantity: 500, UnitPrice: ptr(28.0), OperationDate: "2026-03-10"},
		{Reason: domain.ReasonConsumption, Quantity: 300, OperationDate: "2026-03-12"},
	} {
		input.ResourceID = diesel
		if _, err := svc.Create(input); err != nil {
			t.Fatal(err)
		}
	}

	from, to := parseDay(t, "2026-03-01"), parseDay(t, "2026-04-01")
	history, err := svc.History(diesel, &from, &to)
	if err != nil {
		t.Fatal(err)
	}
	if history.Opening == nil || history.Opening.Quantity != 1000 || *history.Opening.AveragePrice != 25 {
		t.Errorf("starea de la 1 martie: %+v", history.Opening)
	}
	if len(history.Points) != 2 || history.Truncated {
		t.Fatalf("două mișcări în martie: %+v", history)
	}
	purchase, consumption := history.Points[0], history.Points[1]
	if purchase.Quantity != 1500 || *purchase.AveragePrice != 26 || *purchase.PurchasePrice != 28 || purchase.OperationDate != "2026-03-10" {
		t.Errorf("achiziția: %+v", purchase)
	}
	if consumption.Quantity != 1200 || consumption.PurchasePrice != nil || consumption.QuantityDelta != -300 {
		t.Errorf("consumul: %+v", consumption)
	}

	if all, err := repo.History(diesel, nil, nil, 2); err != nil || len(all.Points) != 2 || !all.Truncated || all.Opening != nil {
		t.Errorf("fără perioadă, limitat la 2 puncte: %v, %+v", err, all)
	}
	if _, err := svc.History(diesel, &to, &from); !errors.Is(err, usecase.ErrInvalidStockMovement) {
		t.Errorf("perioadă inversată: %v", err)
	}
}

// T53: resursa își arată valoarea stocului, ultimul preț de achiziție (fără cele anulate) și
// cantitatea dată la lucrări în curs; rezumatul paginii Stocuri și filtrul „doar sub minim”.
func TestResources_StockFiguresAndSummary(t *testing.T) {
	db := requireDB(t)
	svc := newStockMovementService(db)
	resources := postgres.NewResourceRepo(db)
	diesel := insertStock(t, db, "Motorină (stocuri)", 0, 2000, 0)
	empty := insertStock(t, db, "Erbicid (stocuri)", 0, 5, 0)
	insertStock(t, db, "Apă (stocuri)", 100, 0, 1)
	field := insertField(t, db, "Sola 2")
	running := insertFieldOperation(t, db, fieldOperation{FieldID: field, OperationType: "soil_preparation", Status: "in_progress", PlannedStart: time.Now(), AreaPlannedHa: 5})
	done := insertFieldOperation(t, db, fieldOperation{FieldID: field, OperationType: "soil_preparation", Status: "completed", PlannedStart: time.Now(), AreaPlannedHa: 5})

	today := time.Now().In(time.FixedZone("EET", 2*3600)).Format("2006-01-02")
	for _, input := range []domain.StockMovementInput{
		{Reason: domain.ReasonPurchase, Quantity: 1000, UnitPrice: ptr(25.0), OperationDate: today},
		{Reason: domain.ReasonPurchase, Quantity: 500, UnitPrice: ptr(28.0), OperationDate: today},
		{Reason: domain.ReasonConsumption, Quantity: 100, FieldOperationID: &running},
		{Reason: domain.ReasonConsumption, Quantity: 40, FieldOperationID: &done},
	} {
		input.ResourceID = diesel
		if _, err := svc.Create(input); err != nil {
			t.Fatal(err)
		}
	}
	var lastPurchase int64
	if err := db.QueryRow(`SELECT MAX(id) FROM stock_movements WHERE resource_id = $1 AND reason = 'purchase'`, diesel).Scan(&lastPurchase); err != nil {
		t.Fatal(err)
	}

	res, err := resources.GetByID(diesel)
	if err != nil {
		t.Fatal(err)
	}
	// 1360 L × 26 = 35 360; la lucrarea în curs 100 L (cea finalizată nu se numără)
	if res.StockValue != 35360 || res.LastPurchasePrice == nil || *res.LastPurchasePrice != 28 || res.InProgressQuantity != 100 {
		t.Errorf("cifrele resursei: %+v", res)
	}

	// după anularea ultimei achiziții, ultimul preț e cel de dinainte
	if _, err := svc.Reverse(lastPurchase, "", nil); err != nil {
		t.Fatal(err)
	}
	if res, err = resources.GetByID(diesel); err != nil || *res.LastPurchasePrice != 25 {
		t.Errorf("ultimul preț fără achiziția anulată: %v, %+v", err, res.LastPurchasePrice)
	}

	summary, err := resources.Summary()
	if err != nil {
		t.Fatal(err)
	}
	// motorina are 860 L < 2000 și erbicidul 0 < 5: două sub minim; la lucrări 100 L × 26
	if summary.BelowMinimumCount != 2 || summary.InProgressValue != 2600 || summary.MonthPurchases != 25000 ||
		summary.TotalValue != roundTo2(res.Quantity*res.PricePerUnit+100) {
		t.Errorf("rezumatul stocurilor: %+v (motorină %+v)", summary, res)
	}

	below, err := resources.List(domain.ResourceFilter{BelowMinimum: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(below) != 2 || below[0].ID != empty || below[1].ID != diesel {
		t.Errorf("doar sub minim, cele epuizate primele: %+v", below)
	}
}

func roundTo2(value float64) float64 {
	return float64(int64(value*100+0.5)) / 100
}
