package market_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/market"
)

func TestParseEuroPrice(t *testing.T) {
	cases := map[string]float64{"€174,27": 174.27, "€525.39": 525.39, " € 1.234,50 ": 1234.5, "210": 210}
	for raw, want := range cases {
		got, ok := market.ParseEuroPrice(raw)
		if !ok || got != want {
			t.Errorf("%q: got %v %v, want %v", raw, got, ok, want)
		}
	}
	for _, raw := range []string{"", "€", "n/a", "€0,00", "€-5"} {
		if _, ok := market.ParseEuroPrice(raw); ok {
			t.Errorf("%q: trebuia respins", raw)
		}
	}
}

const cerealBody = `[
 {"beginDate":"23/11/2026","endDate":"29/11/2026","price":"€200,00","productName":"Milling wheat","marketName":"Muntenia","stageName":"Departure from silo - after some storage"},
 {"beginDate":"23/11/2026","endDate":"29/11/2026","price":"€210,00","productName":"Milling wheat","marketName":"Oltenia","stageName":"Departure from silo - after some storage"},
 {"beginDate":"23/11/2026","endDate":"29/11/2026","price":"€250,00","productName":"Milling wheat","marketName":"Constanta","stageName":"Free On Board - Incoterm"},
 {"beginDate":"23/11/2026","endDate":"29/11/2026","price":"€190,00","productName":"Breadmaking common wheat","marketName":"National Average","stageName":"National Average - Not Specified"},
 {"beginDate":"23/11/2026","endDate":"29/11/2026","price":"€180,00","productName":"Feed wheat","marketName":"Banat","stageName":"Departure from silo - after some storage"},
 {"beginDate":"23/11/2026","endDate":"29/11/2026","price":"€206,19","productName":"Feed maize","marketName":"Muntenia","stageName":"Departure from silo - after some storage"}
]`

const oilseedBody = `[
 {"beginDate":"23/11/2026","endDate":"29/11/2026","price":"€525.39","product":"Rapeseed","market":"National Average","marketStage":"DEPSILO"},
 {"beginDate":"23/11/2026","endDate":"29/11/2026","price":"€900.00","product":"Crude rape oil","market":"Not Defined","marketStage":"Not Defined"}
]`

func TestAgrifoodFetchWeeks(t *testing.T) {
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path+"?"+r.URL.RawQuery)
		if r.URL.Query().Get("memberStateCodes") != "RO" {
			t.Errorf("țara: %s", r.URL.RawQuery)
		}
		switch {
		case strings.HasPrefix(r.URL.Path, "/cereal/"):
			_, _ = w.Write([]byte(cerealBody))
		case r.URL.Query().Get("beginDate") == "26/10/2026" && r.URL.Query().Get("endDate") == "30/11/2026":
			_, _ = w.Write([]byte(oilseedBody))
		default:
			// intervalul de două luni și octombrie sunt respinse
			_, _ = w.Write([]byte(`{"code":"303001","message":"State : SUSPENDED"}`))
		}
	}))
	defer server.Close()

	client := market.NewAgrifoodClient().WithBaseURL(server.URL)
	from := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	weeks, err := client.FetchWeeks(context.Background(),
		[]domain.MarketProduct{domain.MarketWheat, domain.MarketCorn, domain.MarketRapeseed}, from, to)

	// la oleaginoase intervalul lung s-a reluat lună cu lună; doar octombrie a eșuat
	if err == nil || !strings.Contains(err.Error(), "SUSPENDED") || !strings.Contains(err.Error(), "01/10/2026–31/10/2026") ||
		strings.Contains(err.Error(), "01/11/2026") {
		t.Fatalf("eroarea parțială: %v", err)
	}
	if len(paths) != 4 {
		t.Errorf("cereri: %v", paths)
	}
	got := map[domain.MarketProduct]float64{}
	for _, week := range weeks {
		got[week.Product] = week.PriceEUR
		if week.WeekStart.Format("2006-01-02") != "2026-11-23" || week.WeekEnd.Format("2006-01-02") != "2026-11-29" {
			t.Errorf("săptămâna: %+v", week)
		}
	}
	want := map[domain.MarketProduct]float64{domain.MarketWheat: 205, domain.MarketCorn: 206.19, domain.MarketRapeseed: 525.39}
	if len(got) != len(want) {
		t.Fatalf("produse: %+v", got)
	}
	for product, price := range want {
		if got[product] != price {
			t.Errorf("%s: %v, voiam %v", product, got[product], price)
		}
	}
}

func TestAgrifoodSkipsUnusedFeed(t *testing.T) {
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		w.WriteHeader(http.StatusNotFound) // „No results found” înseamnă interval gol
		_, _ = w.Write([]byte(`{"error":"Not Found","status":"404"}`))
	}))
	defer server.Close()
	day := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	_, err := market.NewAgrifoodClient().WithBaseURL(server.URL).
		FetchWeeks(context.Background(), []domain.MarketProduct{domain.MarketSunflower}, day, day.AddDate(0, 0, 20))
	if err != nil || len(paths) != 1 || paths[0] != "/oilseeds/prices" {
		t.Fatalf("cereri: %v, %v", paths, err)
	}
}

func TestAgrifoodRetriesAfterTooManyRequests(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte(cerealBody))
	}))
	defer server.Close()
	day := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	weeks, err := market.NewAgrifoodClient().WithBaseURL(server.URL).
		FetchWeeks(context.Background(), []domain.MarketProduct{domain.MarketCorn}, day, day.AddDate(0, 0, 29))
	if err != nil || calls != 2 || len(weeks) != 1 || weeks[0].PriceEUR != 206.19 {
		t.Fatalf("după 429: %d cereri, %+v, %v", calls, weeks, err)
	}
}

func TestBNMEuroRate(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("date") != "05.12.2026" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><ValCurs Date="05.12.2026">
<Valute ID="47"><NumCode>840</NumCode><CharCode>USD</CharCode><Nominal>1</Nominal><Name>US Dollar</Name><Value>17.3000</Value></Valute>
<Valute ID="44"><NumCode>978</NumCode><CharCode>EUR</CharCode><Nominal>1</Nominal><Name>Euro</Name><Value>20.1307</Value></Valute>
</ValCurs>`))
	}))
	defer server.Close()

	client := market.NewBNMClient().WithBaseURL(server.URL)
	rate, err := client.EURRate(context.Background(), time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC))
	if err != nil || rate != 20.1307 {
		t.Fatalf("curs: %v %v", rate, err)
	}
	if _, err := client.EURRate(context.Background(), time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)); err == nil {
		t.Error("statusul 400 trebuia să fie eroare")
	}
	if _, err := market.ParseBNMEuroRate([]byte(`<ValCurs><Valute><CharCode>USD</CharCode><Nominal>1</Nominal><Value>17</Value></Valute></ValCurs>`)); err == nil {
		t.Error("fără EUR trebuia să fie eroare")
	}
	rate, err = market.ParseBNMEuroRate([]byte(`<ValCurs><Valute><CharCode>EUR</CharCode><Nominal>10</Nominal><Value>201,30</Value></Valute></ValCurs>`))
	if err != nil || rate != 20.13 {
		t.Errorf("nominal 10: %v %v", rate, err)
	}
}
