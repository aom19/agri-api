package postgres_test

import (
	"testing"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/repository/postgres"
)

func testDay(t *testing.T, value string) time.Time {
	t.Helper()
	parsed, err := time.Parse("2006-01-02", value)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

// T82: prețurile de piață se actualizează pe săptămână, iar cursurile lipsă se găsesc după
// sfârșitul săptămânilor.
func TestMarketPricesAndRates(t *testing.T) {
	db := requireDB(t)
	repo := postgres.NewMarketPriceRepo(db)
	week := func(product domain.MarketProduct, start string, price float64) domain.MarketPriceWeek {
		begin := testDay(t, start)
		return domain.MarketPriceWeek{Product: product, WeekStart: begin, WeekEnd: begin.AddDate(0, 0, 6), PriceEUR: price, Source: "test"}
	}
	if err := repo.SavePrices([]domain.MarketPriceWeek{
		week(domain.MarketWheat, "2026-11-16", 200), week(domain.MarketWheat, "2026-11-23", 205), week(domain.MarketCorn, "2026-11-23", 180),
	}); err != nil {
		t.Fatal(err)
	}
	// a doua preluare corectează prețul aceleiași săptămâni
	if err := repo.SavePrices([]domain.MarketPriceWeek{week(domain.MarketWheat, "2026-11-23", 207.5)}); err != nil {
		t.Fatal(err)
	}
	prices, err := repo.Prices(testDay(t, "2026-11-20"))
	if err != nil {
		t.Fatal(err)
	}
	// săptămâna 16–22 noiembrie se încheie după 20, deci intră
	if len(prices) != 3 || prices[0].Product != domain.MarketCorn || prices[2].PriceEUR != 207.5 {
		t.Fatalf("prețuri: %+v", prices)
	}
	if updated, err := repo.MarketUpdatedAt(); err != nil || updated == nil {
		t.Errorf("actualizat: %v %v", updated, err)
	}

	if err := repo.SaveRate(domain.ExchangeRate{Date: testDay(t, "2026-11-22"), EurMdl: 19.9}); err != nil {
		t.Fatal(err)
	}
	missing, err := repo.MissingRateDates(testDay(t, "2026-01-01"))
	if err != nil {
		t.Fatal(err)
	}
	if len(missing) != 1 || missing[0].Format("2006-01-02") != "2026-11-29" {
		t.Fatalf("cursuri lipsă: %v", missing)
	}
	if err := repo.SaveRate(domain.ExchangeRate{Date: testDay(t, "2026-11-29"), EurMdl: 20.1}); err != nil {
		t.Fatal(err)
	}
	if err := repo.SaveRate(domain.ExchangeRate{Date: testDay(t, "2026-11-29"), EurMdl: 20.13}); err != nil {
		t.Fatal(err)
	}
	// de la 25 noiembrie: și cursul de dinainte (22), pentru prima lună
	rates, err := repo.Rates(testDay(t, "2026-11-25"))
	if err != nil {
		t.Fatal(err)
	}
	if len(rates) != 2 || rates[0].Day != "2026-11-22" || rates[1].EurMdl != 20.13 {
		t.Fatalf("cursuri: %+v", rates)
	}
	latest, err := repo.LatestRate()
	if err != nil || latest == nil || latest.Day != "2026-11-29" {
		t.Errorf("ultimul curs: %+v %v", latest, err)
	}
}

// T82: resursele care se vând și vânzările fermei pe luni, fără cele anulate.
func TestFarmSales(t *testing.T) {
	db := requireDB(t)
	wheat := insertID(t, db, `
		INSERT INTO resources (name, category, unit, price_per_unit, quantity) VALUES ('Recoltă Grâu', 'harvest', 't', 2100, 40)
		RETURNING id`)
	insertID(t, db, `INSERT INTO crops (name, code, harvest_resource_id) VALUES ('Grâu', 'wheat', $1) RETURNING id`, wheat)
	insertID(t, db, `INSERT INTO crops (name, code, yield_unit) VALUES ('Soia', 'soy', 't') RETURNING id`)
	straw := insertID(t, db, `INSERT INTO resources (name, category, unit, quantity) VALUES ('Paie', 'other', 'balot', 10) RETURNING id`)
	insertID(t, db, `INSERT INTO resources (name, category, unit, quantity) VALUES ('Motorină', 'fuel', 'L', 100) RETURNING id`)

	sale := func(resource int64, day string, quantity, price float64) int64 {
		return insertID(t, db, `
			INSERT INTO stock_movements (resource_id, movement_type, reason, quantity_delta, resulting_quantity,
				operation_date, counterparty, document_unit_price, document_total)
			VALUES ($1, 'out', 'sale', $2, 0, $3, 'Client', $4, $5) RETURNING id`,
			resource, -quantity, day, price, quantity*price)
	}
	sale(wheat, "2026-07-06", 10, 3000)
	sale(wheat, "2026-07-20", 30, 3400)
	reversed := sale(wheat, "2026-07-25", 50, 1000)
	if _, err := db.Exec(`
		INSERT INTO stock_movements (resource_id, movement_type, reason, quantity_delta, resulting_quantity,
			operation_date, counterparty, document_unit_price, document_total, reversal_of_id)
		VALUES ($1, 'in', 'sale', 50, 0, '2026-07-26', 'Client', 1000, -50000, $2)`, wheat, reversed); err != nil {
		t.Fatal(err)
	}
	sale(wheat, "2024-11-03", 5, 2900)
	sale(straw, "2026-08-10", 4, 25)

	repo := postgres.NewMarketPriceRepo(db)
	resources, err := repo.SaleResources()
	if err != nil {
		t.Fatal(err)
	}
	// întâi catalogul de culturi (grâul, cu resursa lui; soia, fără resursă), apoi paiele, vândute;
	// motorina nu se vinde
	if len(resources) != 3 {
		t.Fatalf("resurse: %+v", resources)
	}
	grain, soy, strawRow := resources[0], resources[1], resources[2]
	if grain.CropCode == nil || *grain.CropCode != "wheat" || *grain.CropName != "Grâu" || grain.ResourceID == nil ||
		*grain.ResourceID != wheat || *grain.ResourceName != "Recoltă Grâu" || grain.StockQuantity != 40 || grain.AverageCost != 2100 {
		t.Errorf("grâu: %+v", grain)
	}
	if soy.CropName == nil || *soy.CropName != "Soia" || soy.ResourceID != nil || soy.Unit != "t" || soy.StockQuantity != 0 {
		t.Errorf("soia: %+v", soy)
	}
	if strawRow.CropID != nil || strawRow.ResourceID == nil || *strawRow.ResourceID != straw || *strawRow.ResourceName != "Paie" {
		t.Errorf("paie: %+v", strawRow)
	}

	months, err := repo.FarmSaleMonths(testDay(t, "2025-01-01"))
	if err != nil {
		t.Fatal(err)
	}
	// 2024 rămâne în afară; vânzarea anulată nu intră
	if len(months) != 2 {
		t.Fatalf("luni: %+v", months)
	}
	july := months[0]
	if july.ResourceID != wheat || july.Year != 2026 || july.Month != 7 || july.TotalLei != 132000 || july.Quantity != 40 || july.Sales != 2 {
		t.Errorf("iulie: %+v", july)
	}

	last, err := repo.FarmLastSales()
	if err != nil {
		t.Fatal(err)
	}
	if len(last) != 2 || last[0].ResourceID != wheat || last[0].PriceLei != 3400 || last[0].Date.Format("2006-01-02") != "2026-07-20" {
		t.Errorf("ultimele vânzări: %+v", last)
	}
}
