package usecase_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"agri-api/internal/usecase"
)

const forecastBody = `{"daily":{"time":["2026-12-06","2026-12-07","2026-12-08"],
	"weather_code":[61,85,null],"temperature_2m_max":[4.26,-0.9,null],"temperature_2m_min":[-1.04,-4.5,null],
	"precipitation_sum":[6.36,0.6,null],"precipitation_probability_max":[90,null,null],"wind_speed_10m_max":[21.15,17.4,null]}}`

// T80: prognoza pe 16 zile vine de la Open-Meteo, cu zilele fără valori sărite, și se ține o oră în cache.
func TestWeatherService_Forecast(t *testing.T) {
	calls := 0
	var query string
	svc := usecase.NewWeatherService("")
	svc.SetHTTPClient(&http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		query = r.URL.RawQuery
		return jsonResponse(200, forecastBody), nil
	})})
	now := time.Now()
	svc.SetNow(func() time.Time { return now })

	forecast, err := svc.GetForecastFor(context.Background(), usecase.WeatherLocation{Latitude: 46.2, Longitude: 28.2, Name: "Ferma"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(query, "forecast_days=16") || !strings.Contains(query, "wind_speed_10m_max") {
		t.Errorf("cere 16 zile cu vântul maxim: %s", query)
	}
	if forecast.Location != "Ferma" || len(forecast.Days) != 2 {
		t.Fatalf("două zile cu valori: %+v", forecast)
	}
	first := forecast.Days[0]
	if first.Condition != "Ploaie slabă" || first.TemperatureMaxC != 4.3 || first.PrecipitationMM != 6.4 ||
		first.WindMaxKmh != 21.2 || first.PrecipitationProbability == nil || *first.PrecipitationProbability != 90 {
		t.Errorf("prima zi: %+v", first)
	}
	if second := forecast.Days[1]; second.Condition != "Averse slabe de ninsoare" || second.PrecipitationProbability != nil {
		t.Errorf("a doua zi: %+v", second)
	}

	if _, err := svc.GetForecastFor(context.Background(), usecase.WeatherLocation{Latitude: 46.2, Longitude: 28.2}); err != nil || calls != 1 {
		t.Errorf("din cache: %v, apeluri=%d", err, calls)
	}
	svc.SetNow(func() time.Time { return now.Add(time.Hour + time.Second) })
	if _, err := svc.GetForecastFor(context.Background(), usecase.WeatherLocation{Latitude: 46.2, Longitude: 28.2}); err != nil || calls != 2 {
		t.Errorf("cache expirat: %v, apeluri=%d", err, calls)
	}

	for name, body := range map[string]string{"fără zile": `{"daily":{"time":[]}}`, "json invalid": "{"} {
		svc := usecase.NewWeatherService("")
		svc.SetHTTPClient(&http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) { return jsonResponse(200, body), nil })})
		if _, err := svc.GetForecastFor(context.Background(), usecase.WeatherLocation{}); err == nil {
			t.Errorf("%s: mă așteptam la eroare", name)
		}
	}
}
