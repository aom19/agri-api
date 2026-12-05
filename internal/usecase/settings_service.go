package usecase

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"

	"agri-api/internal/domain"
	"agri-api/internal/repository"
)

// ErrInvalidSettings acoperă orice valoare respinsă la salvarea setărilor; mesajul spune care.
var ErrInvalidSettings = errors.New("setări invalide")

const (
	defaultWeatherLocationName = "Cantemir"
	defaultMapZoom             = 13
	maxFarmNameLength          = 100
	maxLocationNameLength      = 100
)

// SettingsValidationError spune ce valoare a fost respinsă; errors.Is(err, ErrInvalidSettings) e adevărat.
type SettingsValidationError struct {
	Message string
}

func (err *SettingsValidationError) Error() string { return err.Message }

func (err *SettingsValidationError) Is(target error) bool { return target == ErrInvalidSettings }

var workDayStartPattern = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)

// SettingsService gestionează setările fermei (T74) și calculează locațiile folosite de aplicație:
// cea aleasă în setări, altfel centrul terenurilor, altfel valoarea implicită din cod.
type SettingsService struct {
	repo   repository.SettingsRepository
	fields repository.FieldRepository
}

func NewSettingsService(repo repository.SettingsRepository, fields repository.FieldRepository) *SettingsService {
	return &SettingsService{repo: repo, fields: fields}
}

func (service *SettingsService) Get() (*domain.FarmSettings, error) {
	settings, err := service.repo.Get()
	if err != nil {
		return nil, err
	}
	center, hasCenter, err := service.fieldsCenter()
	if err != nil {
		return nil, err
	}
	settings.Weather = effectiveWeather(settings, center, hasCenter)
	settings.MapCenter = effectiveMapCenter(settings, center, hasCenter)
	return settings, nil
}

func (service *SettingsService) Update(input domain.FarmSettingsInput, updatedBy *int64) (*domain.FarmSettings, error) {
	normalized, err := normalizeSettingsInput(input)
	if err != nil {
		return nil, err
	}
	if err := service.repo.Update(normalized, updatedBy); err != nil {
		return nil, err
	}
	return service.Get()
}

// WeatherLocation este locația pentru vremea din antet.
func (service *SettingsService) WeatherLocation() (WeatherLocation, error) {
	settings, err := service.Get()
	if err != nil {
		return WeatherLocation{}, err
	}
	return WeatherLocation{
		Latitude:  settings.Weather.Latitude,
		Longitude: settings.Weather.Longitude,
		Name:      settings.Weather.Name,
	}, nil
}

type geoPoint struct {
	lat, lon float64
}

// fieldsCenter este centrul dreptunghiului care cuprinde centrele tuturor terenurilor cu poligon.
func (service *SettingsService) fieldsCenter() (geoPoint, bool, error) {
	fields, err := service.fields.GetAll()
	if err != nil {
		return geoPoint{}, false, err
	}
	minLat, minLon := math.Inf(1), math.Inf(1)
	maxLat, maxLon := math.Inf(-1), math.Inf(-1)
	found := false
	for _, field := range fields {
		lat, lon, ok := polygonCentroid(field.Geometry)
		if !ok {
			continue
		}
		found = true
		minLat, maxLat = math.Min(minLat, lat), math.Max(maxLat, lat)
		minLon, maxLon = math.Min(minLon, lon), math.Max(maxLon, lon)
	}
	if !found {
		return geoPoint{}, false, nil
	}
	return geoPoint{lat: (minLat + maxLat) / 2, lon: (minLon + maxLon) / 2}, true, nil
}

func effectiveWeather(settings *domain.FarmSettings, center geoPoint, hasCenter bool) domain.EffectiveLocation {
	if settings.WeatherLatitude != nil && settings.WeatherLongitude != nil {
		name := settings.FarmName
		if settings.WeatherLocationName != nil {
			name = *settings.WeatherLocationName
		}
		return domain.EffectiveLocation{
			Name: name, Latitude: *settings.WeatherLatitude, Longitude: *settings.WeatherLongitude,
			Source: domain.LocationSourceSettings,
		}
	}
	if hasCenter {
		return domain.EffectiveLocation{
			Name: settings.FarmName, Latitude: round5(center.lat), Longitude: round5(center.lon),
			Source: domain.LocationSourceFields,
		}
	}
	return domain.EffectiveLocation{
		Name: defaultWeatherLocationName, Latitude: defaultWeatherLatitude, Longitude: defaultWeatherLongitude,
		Source: domain.LocationSourceDefault,
	}
}

// effectiveMapCenter: centrul ales; altfel al terenurilor; altfel locația vremii; altfel implicit.
func effectiveMapCenter(settings *domain.FarmSettings, center geoPoint, hasCenter bool) domain.EffectiveLocation {
	zoom := defaultMapZoom
	if settings.MapZoom != nil {
		zoom = *settings.MapZoom
	}
	location := domain.EffectiveLocation{Name: settings.FarmName, Zoom: zoom}
	switch {
	case settings.MapCenterLatitude != nil && settings.MapCenterLongitude != nil:
		location.Latitude, location.Longitude = *settings.MapCenterLatitude, *settings.MapCenterLongitude
		location.Source = domain.LocationSourceSettings
	case hasCenter:
		location.Latitude, location.Longitude = round5(center.lat), round5(center.lon)
		location.Source = domain.LocationSourceFields
	case settings.WeatherLatitude != nil && settings.WeatherLongitude != nil:
		location.Latitude, location.Longitude = *settings.WeatherLatitude, *settings.WeatherLongitude
		location.Source = domain.LocationSourceSettings
	default:
		location.Latitude, location.Longitude = defaultWeatherLatitude, defaultWeatherLongitude
		location.Source = domain.LocationSourceDefault
	}
	return location
}

func normalizeSettingsInput(input domain.FarmSettingsInput) (domain.FarmSettingsInput, error) {
	invalid := func(message string) (domain.FarmSettingsInput, error) {
		return domain.FarmSettingsInput{}, &SettingsValidationError{Message: message}
	}

	input.FarmName = strings.TrimSpace(input.FarmName)
	if input.FarmName == "" {
		return invalid("Numele fermei este obligatoriu")
	}
	if len([]rune(input.FarmName)) > maxFarmNameLength {
		return invalid(fmt.Sprintf("Numele fermei are cel mult %d de caractere", maxFarmNameLength))
	}

	if (input.WeatherLatitude == nil) != (input.WeatherLongitude == nil) {
		return invalid("Latitudinea și longitudinea pentru vreme se completează împreună")
	}
	if input.WeatherLatitude != nil && !validCoordinates(*input.WeatherLatitude, *input.WeatherLongitude) {
		return invalid("Coordonatele pentru vreme sunt în afara intervalului")
	}
	if input.WeatherLatitude == nil {
		input.WeatherLocationName = nil // fără coordonate, numele nu mai are la ce se referi
	}
	if input.WeatherLocationName != nil {
		name := strings.TrimSpace(*input.WeatherLocationName)
		if name == "" {
			input.WeatherLocationName = nil
		} else if len([]rune(name)) > maxLocationNameLength {
			return invalid(fmt.Sprintf("Numele localității are cel mult %d de caractere", maxLocationNameLength))
		} else {
			input.WeatherLocationName = &name
		}
	}

	if (input.MapCenterLatitude == nil) != (input.MapCenterLongitude == nil) {
		return invalid("Latitudinea și longitudinea centrului hărții se completează împreună")
	}
	if input.MapCenterLatitude != nil && !validCoordinates(*input.MapCenterLatitude, *input.MapCenterLongitude) {
		return invalid("Centrul hărții este în afara intervalului")
	}
	if input.MapZoom != nil && (*input.MapZoom < 3 || *input.MapZoom > 19) {
		return invalid("Zoomul hărții este între 3 și 19")
	}

	input.WorkDayStart = strings.TrimSpace(input.WorkDayStart)
	if !workDayStartPattern.MatchString(input.WorkDayStart) {
		return invalid("Ora de început a programului are formatul HH:MM")
	}
	if input.WorkHoursPerDay < 1 || input.WorkHoursPerDay > 24 {
		return invalid("Programul de lucru are între 1 și 24 de ore pe zi")
	}
	input.WorkHoursPerDay = math.Round(input.WorkHoursPerDay*4) / 4 // din sfert în sfert de oră
	return input, nil
}

func validCoordinates(lat, lon float64) bool {
	return lat >= -90 && lat <= 90 && lon >= -180 && lon <= 180 && !(lat == 0 && lon == 0)
}

func round5(value float64) float64 {
	return math.Round(value*1e5) / 1e5
}
