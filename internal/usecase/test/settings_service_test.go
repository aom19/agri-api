package usecase_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"agri-api/internal/domain"
	"agri-api/internal/usecase"
)

type settingsRepoMock struct {
	stored  domain.FarmSettings
	updated *domain.FarmSettingsInput
}

func (m *settingsRepoMock) Get() (*domain.FarmSettings, error) {
	copy := m.stored
	return &copy, nil
}

func (m *settingsRepoMock) Update(input domain.FarmSettingsInput, _ *int64) error {
	m.updated = &input
	m.stored.FarmName = input.FarmName
	m.stored.WeatherLocationName = input.WeatherLocationName
	m.stored.WeatherLatitude, m.stored.WeatherLongitude = input.WeatherLatitude, input.WeatherLongitude
	m.stored.MapCenterLatitude, m.stored.MapCenterLongitude = input.MapCenterLatitude, input.MapCenterLongitude
	m.stored.MapZoom = input.MapZoom
	m.stored.WorkDayStart, m.stored.WorkHoursPerDay = input.WorkDayStart, input.WorkHoursPerDay
	return nil
}

func squareField(lon, lat float64) domain.Field {
	d := 0.01
	geometry, _ := json.Marshal(map[string]interface{}{
		"type": "Polygon",
		"coordinates": [][][]float64{{
			{lon - d, lat - d}, {lon + d, lat - d}, {lon + d, lat + d}, {lon - d, lat + d}, {lon - d, lat - d},
		}},
	})
	return domain.Field{ID: "f", Name: "Teren", Geometry: geometry}
}

func floatRef(value float64) *float64 { return &value }

func TestSettingsService_EffectiveLocations(t *testing.T) {
	fields := []domain.Field{squareField(28.0, 46.0), squareField(28.4, 46.4), {ID: "fara-poligon", Name: "Fără"}}
	repo := &settingsRepoMock{stored: domain.FarmSettings{FarmName: "Ferma Sud", WorkDayStart: "07:00", WorkHoursPerDay: 8}}
	svc := usecase.NewSettingsService(repo, &fieldRepoMock{getAll: func() ([]domain.Field, error) { return fields, nil }})

	// Fără coordonate în setări: centrul terenurilor, cu numele fermei.
	settings, err := svc.Get()
	if err != nil {
		t.Fatal(err)
	}
	if settings.Weather.Source != domain.LocationSourceFields || settings.Weather.Latitude != 46.2 || settings.Weather.Longitude != 28.2 || settings.Weather.Name != "Ferma Sud" {
		t.Errorf("vremea trebuia din centrul terenurilor: %+v", settings.Weather)
	}
	if settings.MapCenter.Source != domain.LocationSourceFields || settings.MapCenter.Zoom != 13 {
		t.Errorf("centrul hărții trebuia din terenuri, zoom 13: %+v", settings.MapCenter)
	}

	// Localitatea aleasă câștigă pentru vreme; harta rămâne pe terenuri.
	name := "Cahul"
	repo.stored.WeatherLocationName, repo.stored.WeatherLatitude, repo.stored.WeatherLongitude = &name, floatRef(45.9), floatRef(28.19)
	location, err := svc.WeatherLocation()
	if err != nil {
		t.Fatal(err)
	}
	if location.Name != "Cahul" || location.Latitude != 45.9 || location.Longitude != 28.19 {
		t.Errorf("vremea trebuia pentru Cahul: %+v", location)
	}
	if settings, _ = svc.Get(); settings.MapCenter.Source != domain.LocationSourceFields {
		t.Errorf("harta trebuia să rămână pe terenuri: %+v", settings.MapCenter)
	}

	// Fără terenuri: harta merge la localitatea vremii; fără nimic, la valoarea implicită.
	svc = usecase.NewSettingsService(repo, &fieldRepoMock{})
	if settings, _ = svc.Get(); settings.MapCenter.Latitude != 45.9 || settings.MapCenter.Source != domain.LocationSourceSettings {
		t.Errorf("harta trebuia la localitatea vremii: %+v", settings.MapCenter)
	}
	repo.stored.WeatherLocationName, repo.stored.WeatherLatitude, repo.stored.WeatherLongitude = nil, nil, nil
	if settings, _ = svc.Get(); settings.Weather.Source != domain.LocationSourceDefault || settings.MapCenter.Source != domain.LocationSourceDefault {
		t.Errorf("fără setări și terenuri, valoarea implicită: %+v / %+v", settings.Weather, settings.MapCenter)
	}
}

func TestSettingsService_UpdateValidation(t *testing.T) {
	valid := func() domain.FarmSettingsInput {
		return domain.FarmSettingsInput{FarmName: "  Ferma Nord ", WorkDayStart: "06:30", WorkHoursPerDay: 9.1}
	}
	cases := []struct {
		name    string
		change  func(*domain.FarmSettingsInput)
		message string
	}{
		{"nume gol", func(in *domain.FarmSettingsInput) { in.FarmName = "  " }, "Numele fermei"},
		{"nume lung", func(in *domain.FarmSettingsInput) { in.FarmName = strings.Repeat("a", 101) }, "cel mult 100"},
		{"doar latitudine", func(in *domain.FarmSettingsInput) { in.WeatherLatitude = floatRef(46) }, "împreună"},
		{"latitudine mare", func(in *domain.FarmSettingsInput) {
			in.WeatherLatitude, in.WeatherLongitude = floatRef(95), floatRef(28)
		}, "în afara"},
		{"centru incomplet", func(in *domain.FarmSettingsInput) { in.MapCenterLongitude = floatRef(28) }, "centrului hărții"},
		{"zoom", func(in *domain.FarmSettingsInput) { zoom := 25; in.MapZoom = &zoom }, "Zoomul"},
		{"ora", func(in *domain.FarmSettingsInput) { in.WorkDayStart = "7:00" }, "HH:MM"},
		{"ore zero", func(in *domain.FarmSettingsInput) { in.WorkHoursPerDay = 0 }, "între 1 și 24"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &settingsRepoMock{}
			svc := usecase.NewSettingsService(repo, &fieldRepoMock{})
			input := valid()
			tc.change(&input)
			_, err := svc.Update(input, nil)
			if !errors.Is(err, usecase.ErrInvalidSettings) || !strings.Contains(err.Error(), tc.message) {
				t.Errorf("eroare așteptată cu %q, primit %v", tc.message, err)
			}
			if repo.updated != nil {
				t.Error("setările invalide nu trebuie salvate")
			}
		})
	}

	// Valid: numele e curățat, orele rotunjite la sfert, numele localității șters fără coordonate.
	repo := &settingsRepoMock{}
	svc := usecase.NewSettingsService(repo, &fieldRepoMock{})
	input := valid()
	orphan := "Cahul"
	input.WeatherLocationName = &orphan
	settings, err := svc.Update(input, nil)
	if err != nil {
		t.Fatal(err)
	}
	if repo.updated.FarmName != "Ferma Nord" || repo.updated.WorkHoursPerDay != 9 || repo.updated.WeatherLocationName != nil {
		t.Errorf("normalizare greșită: %+v", repo.updated)
	}
	if settings.FarmName != "Ferma Nord" || settings.Weather.Source != domain.LocationSourceDefault {
		t.Errorf("setările întoarse după salvare: %+v", settings)
	}
}
