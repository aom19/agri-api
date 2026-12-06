package usecase_test

import (
	"context"
	"errors"
	"sort"
	"testing"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/usecase"
)

// fakeMarketRepo ține prețurile, cursurile și vânzările în memorie.
type fakeMarketRepo struct {
	prices    []domain.MarketPriceWeek
	rates     []domain.ExchangeRate
	resources []domain.SaleResourceRow
	farm      []domain.FarmSaleMonthRow
	lastSales []domain.FarmLastSale
}

func (r *fakeMarketRepo) SavePrices(prices []domain.MarketPriceWeek) error {
	for _, price := range prices {
		replaced := false
		for i := range r.prices {
			if r.prices[i].Product == price.Product && r.prices[i].WeekStart.Equal(price.WeekStart) {
				r.prices[i] = price
				replaced = true
			}
		}
		if !replaced {
			r.prices = append(r.prices, price)
		}
	}
	return nil
}

func (r *fakeMarketRepo) Prices(from time.Time) ([]domain.MarketPriceWeek, error) {
	return r.prices, nil
}

func (r *fakeMarketRepo) MarketUpdatedAt() (*time.Time, error) { return nil, nil }

func (r *fakeMarketRepo) SaveRate(rate domain.ExchangeRate) error {
	rate.Day = rate.Date.Format("2006-01-02")
	r.rates = append(r.rates, rate)
	sort.Slice(r.rates, func(i, j int) bool { return r.rates[i].Date.Before(r.rates[j].Date) })
	return nil
}

func (r *fakeMarketRepo) MissingRateDates(from time.Time) ([]time.Time, error) {
	seen := map[time.Time]bool{}
	for _, rate := range r.rates {
		seen[rate.Date] = true
	}
	var dates []time.Time
	for _, price := range r.prices {
		if !seen[price.WeekEnd] {
			seen[price.WeekEnd] = true
			dates = append(dates, price.WeekEnd)
		}
	}
	return dates, nil
}

func (r *fakeMarketRepo) Rates(from time.Time) ([]domain.ExchangeRate, error) { return r.rates, nil }

func (r *fakeMarketRepo) LatestRate() (*domain.ExchangeRate, error) {
	if len(r.rates) == 0 {
		return nil, nil
	}
	return &r.rates[len(r.rates)-1], nil
}

func (r *fakeMarketRepo) SaleResources() ([]domain.SaleResourceRow, error) { return r.resources, nil }

func (r *fakeMarketRepo) FarmSaleMonths(from time.Time) ([]domain.FarmSaleMonthRow, error) {
	return r.farm, nil
}

func (r *fakeMarketRepo) FarmLastSales() ([]domain.FarmLastSale, error) { return r.lastSales, nil }

type fetchCall struct {
	products []domain.MarketProduct
	from     time.Time
}

type fakePriceSource struct {
	calls []fetchCall
	weeks []domain.MarketPriceWeek
	err   error
}

func (s *fakePriceSource) FetchWeeks(_ context.Context, products []domain.MarketProduct, from, _ time.Time) ([]domain.MarketPriceWeek, error) {
	s.calls = append(s.calls, fetchCall{products: products, from: from})
	return s.weeks, s.err
}

type fakeRateSource struct{ dates []string }

func (s *fakeRateSource) EURRate(_ context.Context, date time.Time) (float64, error) {
	s.dates = append(s.dates, date.Format("2006-01-02"))
	return 20, nil
}

func day(value string) time.Time {
	parsed, err := time.Parse("2006-01-02", value)
	if err != nil {
		panic(err)
	}
	return parsed
}

func week(product domain.MarketProduct, start string, price float64) domain.MarketPriceWeek {
	begin := day(start)
	return domain.MarketPriceWeek{Product: product, WeekStart: begin, WeekEnd: begin.AddDate(0, 0, 6), PriceEUR: price, Source: "test"}
}

func TestMarketPriceSyncBackfillThenRecent(t *testing.T) {
	repo := &fakeMarketRepo{}
	prices := &fakePriceSource{weeks: []domain.MarketPriceWeek{week(domain.MarketWheat, "2026-11-23", 200)}}
	rates := &fakeRateSource{}
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	sync := usecase.NewMarketPriceSync(repo, prices, rates, &testLogger{}, time.Hour).WithClock(func() time.Time { return now })

	result, err := sync.RunOnce(context.Background())
	if err != nil || result.Weeks != 1 || result.Rates != 2 {
		t.Fatalf("prima rulare: %+v %v", result, err)
	}
	// la prima rulare tot istoricul, de la 1 ianuarie anul trecut, pentru toate produsele
	if len(prices.calls) != 1 || !prices.calls[0].from.Equal(day("2025-01-01")) || len(prices.calls[0].products) != 6 {
		t.Fatalf("cereri: %+v", prices.calls)
	}
	if len(rates.dates) != 2 || rates.dates[0] != "2026-11-29" || rates.dates[1] != "2026-12-06" {
		t.Fatalf("cursuri: %v", rates.dates)
	}

	// a doua rulare: grâul de la ultima săptămână − 21 de zile; restul (fără date publicate),
	// doar ultimele 6 săptămâni, nu tot istoricul din nou
	prices.calls = nil
	rates.dates = nil
	if _, err := sync.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(prices.calls) != 2 {
		t.Fatalf("cereri: %+v", prices.calls)
	}
	if !prices.calls[0].from.Equal(day("2026-10-25")) || len(prices.calls[0].products) != 5 {
		t.Errorf("fără date: %+v", prices.calls[0])
	}
	if !prices.calls[1].from.Equal(day("2026-11-02")) || len(prices.calls[1].products) != 1 || prices.calls[1].products[0] != domain.MarketWheat {
		t.Errorf("grâu: %+v", prices.calls[1])
	}
	if len(rates.dates) != 1 || rates.dates[0] != "2026-12-06" {
		t.Errorf("doar cursul de azi: %v", rates.dates)
	}
}

func TestMarketPriceSyncKeepsPartialResults(t *testing.T) {
	repo := &fakeMarketRepo{}
	prices := &fakePriceSource{weeks: []domain.MarketPriceWeek{week(domain.MarketCorn, "2026-11-23", 210)}, err: errors.New("429")}
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	sync := usecase.NewMarketPriceSync(repo, prices, &fakeRateSource{}, &testLogger{}, time.Hour).WithClock(func() time.Time { return now })

	result, err := sync.RunOnce(context.Background())
	if err == nil || result.Weeks != 1 || len(repo.prices) != 1 {
		t.Fatalf("rezultat: %+v %v", result, err)
	}
	// istoricul a eșuat: la rularea următoare produsele fără date se cer din nou de la început
	prices.calls = nil
	_, _ = sync.RunOnce(context.Background())
	if !prices.calls[0].from.Equal(day("2025-01-01")) {
		t.Errorf("reluarea istoricului: %+v", prices.calls)
	}
}

func TestSalePriceHistory(t *testing.T) {
	wheat, alfalfa, soy := "wheat", "alfalfa", "soy"
	wheatName, alfalfaName, soyName := "Grâu", "Lucernă", "Soia"
	id := func(value int64) *int64 { return &value }
	text := func(value string) *string { return &value }
	repo := &fakeMarketRepo{
		prices: []domain.MarketPriceWeek{
			week(domain.MarketWheat, "2026-10-26", 200), // se încheie pe 1 noiembrie
			week(domain.MarketWheat, "2026-11-09", 210),
			week(domain.MarketWheat, "2026-11-23", 220),
			week(domain.MarketCorn, "2026-11-23", 180),
		},
		rates: []domain.ExchangeRate{
			{Date: day("2026-10-01"), Day: "2026-10-01", EurMdl: 19.5},
			{Date: day("2026-11-01"), Day: "2026-11-01", EurMdl: 20},
			{Date: day("2026-11-20"), Day: "2026-11-20", EurMdl: 21},
		},
		resources: []domain.SaleResourceRow{
			{CropID: id(1), CropName: &wheatName, CropCode: &wheat, ResourceID: id(1), ResourceName: text("Recoltă grâu"),
				Unit: "t", StockQuantity: 50, AverageCost: 2500},
			{CropID: id(9), CropName: text("Grâu la kg"), CropCode: &wheat, ResourceID: id(2), Unit: "kg"},
			{CropID: id(8), CropName: &alfalfaName, CropCode: &alfalfa, ResourceID: id(3), Unit: "t"},
			{ResourceID: id(4), ResourceName: text("Paie"), Unit: "balot"},
			{CropID: id(6), CropName: &soyName, CropCode: &soy, Unit: "t"},
		},
		farm: []domain.FarmSaleMonthRow{
			{ResourceID: 1, Year: 2026, Month: 11, TotalLei: 41000, Quantity: 10, Sales: 2},
			{ResourceID: 3, Year: 2025, Month: 6, TotalLei: 3000, Quantity: 2, Sales: 1},
		},
		lastSales: []domain.FarmLastSale{{ResourceID: 1, Date: day("2026-11-25"), PriceLei: 4200}},
	}
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	history, err := usecase.NewSalePriceService(repo).WithClock(func() time.Time { return now }).History()
	if err != nil {
		t.Fatal(err)
	}
	if len(history.Years) != 2 || history.Years[0] != 2025 || history.Years[1] != 2026 {
		t.Fatalf("ani: %v", history.Years)
	}
	if history.LatestRate == nil || history.LatestRate.EurMdl != 21 || history.MarketSource == "" {
		t.Errorf("curs/sursă: %+v %q", history.LatestRate, history.MarketSource)
	}
	if len(history.Resources) != 5 {
		t.Fatalf("resurse: %d", len(history.Resources))
	}

	grain := history.Resources[0]
	if grain.Key != "crop-1" || grain.Name != "Grâu" || *grain.ResourceName != "Recoltă grâu" {
		t.Errorf("rândul: %q %q", grain.Key, grain.Name)
	}
	if grain.MarketProduct == nil || *grain.MarketProduct != domain.MarketWheat || *grain.MarketLabel != "grâu panificabil" {
		t.Fatalf("produs: %+v", grain.MarketProduct)
	}
	if len(grain.Months) != 24 {
		t.Fatalf("luni: %d", len(grain.Months))
	}
	november := grain.Months[12+10]
	if november.Year != 2026 || november.Month != 11 {
		t.Fatalf("luna: %+v", november)
	}
	// media celor trei săptămâni încheiate în noiembrie; în lei, fiecare la cursul zilei
	if november.MarketEUR == nil || *november.MarketEUR != 210 {
		t.Errorf("piața în euro: %v", november.MarketEUR)
	}
	wantLei := (200*20 + 210*20 + 220*21) / 3.0
	if november.MarketLei == nil || *november.MarketLei != float64(int64(wantLei*100+0.5))/100 {
		t.Errorf("piața în lei: %v, voiam %v", november.MarketLei, wantLei)
	}
	// ferma: media ponderată în lei, în euro la media cursurilor din lună
	if november.FarmLei == nil || *november.FarmLei != 4100 || november.FarmQuantity != 10 {
		t.Errorf("ferma: %+v", november)
	}
	if november.FarmEUR == nil || *november.FarmEUR != 200 {
		t.Errorf("ferma în euro: %v", november.FarmEUR)
	}
	if october := grain.Months[12+9]; october.MarketEUR != nil || october.FarmLei != nil {
		t.Errorf("octombrie trebuia gol: %+v", october)
	}
	if grain.LastMarketEUR == nil || *grain.LastMarketEUR != 220 || *grain.LastMarketLei != 4620 || *grain.LastMarketWeek != "2026-11-29" {
		t.Errorf("ultima săptămână: %v %v %v", grain.LastMarketEUR, grain.LastMarketLei, grain.LastMarketWeek)
	}
	if grain.LastFarmLei == nil || *grain.LastFarmLei != 4200 || *grain.LastFarmEUR != 200 || *grain.LastFarmSaleDay != "2026-11-25" {
		t.Errorf("ultima vânzare: %v %v %v", grain.LastFarmLei, grain.LastFarmEUR, grain.LastFarmSaleDay)
	}

	// același produs la kg: prețul pe tonă / 1000
	if kg := history.Resources[1]; kg.LastMarketEUR == nil || *kg.LastMarketEUR != 0.22 {
		t.Errorf("kg: %v", kg.LastMarketEUR)
	}
	// lucerna nu are preț public de piață; vânzarea din 2025 apare, în euro la primul curs știut
	alfalfaItem := history.Resources[2]
	if alfalfaItem.MarketProduct != nil || alfalfaItem.LastMarketEUR != nil {
		t.Errorf("lucernă: %+v", alfalfaItem)
	}
	june := alfalfaItem.Months[5]
	if june.FarmLei == nil || *june.FarmLei != 1500 || june.FarmEUR == nil || *june.FarmEUR != round2(1500/19.5) {
		t.Errorf("lucernă iunie 2025: %+v", june)
	}
	if straw := history.Resources[3]; straw.MarketProduct != nil || straw.Key != "resource-4" || straw.Name != "Paie" {
		t.Errorf("paie: %+v", straw)
	}
	// soia, fără resursă de recoltă: doar prețul pieței (aici fără săptămâni) și nicio vânzare
	soyItem := history.Resources[4]
	if soyItem.Key != "crop-6" || soyItem.ResourceID != nil || soyItem.MarketProduct == nil || soyItem.LastFarmLei != nil {
		t.Errorf("soia: %+v", soyItem)
	}
}

func round2(value float64) float64 { return float64(int64(value*100+0.5)) / 100 }

func TestMarketPriceSyncFillsGapsOnceAfterStart(t *testing.T) {
	repo := &fakeMarketRepo{prices: []domain.MarketPriceWeek{
		week(domain.MarketWheat, "2025-01-06", 200),
		week(domain.MarketWheat, "2025-01-13", 201),
		week(domain.MarketWheat, "2026-11-23", 220), // lipsesc aproape doi ani
		week(domain.MarketCorn, "2025-01-06", 180),
		week(domain.MarketCorn, "2025-01-13", 181),
	}}
	prices := &fakePriceSource{}
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	sync := usecase.NewMarketPriceSync(repo, prices, &fakeRateSource{}, &testLogger{}, time.Hour).WithClock(func() time.Time { return now })

	if _, err := sync.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	froms := map[domain.MarketProduct]string{}
	for _, call := range prices.calls {
		for _, product := range call.products {
			froms[product] = call.from.Format("2006-01-02")
		}
	}
	// grâul de la începutul golului; porumbul de la ultima săptămână − 21 de zile (aici, începutul
	// istoricului); soia, fără date, tot istoricul
	if froms[domain.MarketWheat] != "2025-01-13" || froms[domain.MarketCorn] != "2025-01-01" || froms[domain.MarketSoy] != "2025-01-01" {
		t.Fatalf("prima rulare: %v", froms)
	}

	// după o verificare reușită, doar ultimele săptămâni
	prices.calls = nil
	_, _ = sync.RunOnce(context.Background())
	for _, call := range prices.calls {
		for _, product := range call.products {
			if product == domain.MarketWheat && call.from.Format("2006-01-02") != "2026-11-02" {
				t.Errorf("grâu la a doua rulare: %s", call.from.Format("2006-01-02"))
			}
		}
	}
}
