package usecase

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"agri-api/internal/domain"
)

const (
	defaultWeatherLatitude  = 46.27749
	defaultWeatherLongitude = 28.20052
	openMeteoURL            = "https://api.open-meteo.com/v1/forecast"
	openWeatherMapURL       = "https://api.openweathermap.org/data/2.5/weather"
	openMeteoGeocodingURL   = "https://geocoding-api.open-meteo.com/v1/search"
	weatherCacheTTL         = 10 * time.Minute
	forecastCacheTTL        = time.Hour
	// ForecastDays: Open-Meteo dă cel mult 16 zile de prognoză.
	ForecastDays        = 16
	maxGeocodingResults = 8
)

// ErrPlaceQueryTooShort: căutarea unei localități cere cel puțin 2 litere.
var ErrPlaceQueryTooShort = errors.New("scrie cel puțin 2 litere din numele localității")

type WeatherLocation struct {
	Latitude  float64
	Longitude float64
	Name      string
}

type weatherCacheEntry struct {
	weather  domain.CurrentWeather
	cachedAt time.Time
}

type WeatherService struct {
	client            *http.Client
	openWeatherAPIKey string
	now               func() time.Time
	mu                sync.Mutex
	cache             map[string]weatherCacheEntry
	forecastCache     map[string]forecastCacheEntry
}

type forecastCacheEntry struct {
	forecast domain.WeatherForecast
	cachedAt time.Time
}

func NewWeatherService(openWeatherAPIKey string) *WeatherService {
	return &WeatherService{
		client:            &http.Client{Timeout: 4 * time.Second},
		openWeatherAPIKey: openWeatherAPIKey,
		now:               time.Now,
		cache:             make(map[string]weatherCacheEntry),
		forecastCache:     make(map[string]forecastCacheEntry),
	}
}

type openMeteoCurrentWeatherResponse struct {
	Current struct {
		Time               string  `json:"time"`
		Temperature2M      float64 `json:"temperature_2m"`
		WeatherCode        int     `json:"weather_code"`
		IsDay              int     `json:"is_day"`
		RelativeHumidity2M int     `json:"relative_humidity_2m"`
		Precipitation      float64 `json:"precipitation"`
		CloudCover         int     `json:"cloud_cover"`
		WindSpeed10M       float64 `json:"wind_speed_10m"`
		WindDirection10M   int     `json:"wind_direction_10m"`
	} `json:"current"`
}

type openMeteoDailyResponse struct {
	Daily struct {
		Time                        []string   `json:"time"`
		WeatherCode                 []*int     `json:"weather_code"`
		Temperature2MMax            []*float64 `json:"temperature_2m_max"`
		Temperature2MMin            []*float64 `json:"temperature_2m_min"`
		PrecipitationSum            []*float64 `json:"precipitation_sum"`
		PrecipitationProbabilityMax []*int     `json:"precipitation_probability_max"`
		WindSpeed10MMax             []*float64 `json:"wind_speed_10m_max"`
	} `json:"daily"`
}

type openWeatherCurrentWeatherResponse struct {
	Name    string `json:"name"`
	Weather []struct {
		ID          int    `json:"id"`
		Description string `json:"description"`
		Icon        string `json:"icon"`
	} `json:"weather"`
	Main struct {
		Temp     float64 `json:"temp"`
		Humidity int     `json:"humidity"`
	} `json:"main"`
	Wind struct {
		Speed float64 `json:"speed"`
		Deg   int     `json:"deg"`
	} `json:"wind"`
	Clouds struct {
		All int `json:"all"`
	} `json:"clouds"`
	Rain     map[string]float64 `json:"rain"`
	Snow     map[string]float64 `json:"snow"`
	Dt       int64              `json:"dt"`
	Timezone int                `json:"timezone"`
}

func (service *WeatherService) GetCurrent(ctx context.Context) (domain.CurrentWeather, error) {
	return service.GetCurrentFor(ctx, WeatherLocation{
		Latitude:  defaultWeatherLatitude,
		Longitude: defaultWeatherLongitude,
		Name:      "Cantemir",
	})
}

func (service *WeatherService) GetCurrentFor(ctx context.Context, location WeatherLocation) (domain.CurrentWeather, error) {
	if location.Name == "" {
		location.Name = "Teren"
	}

	cacheKey := fmt.Sprintf("%.4f:%.4f", location.Latitude, location.Longitude)

	service.mu.Lock()
	defer service.mu.Unlock()

	if entry, ok := service.cache[cacheKey]; ok && service.now().Sub(entry.cachedAt) < weatherCacheTTL {
		return entry.weather, nil
	}

	weather, err := service.fetchCurrent(ctx, location)
	if err != nil {
		return domain.CurrentWeather{}, err
	}

	service.cache[cacheKey] = weatherCacheEntry{weather: weather, cachedAt: service.now()}

	return weather, nil
}

type openMeteoGeocodingResponse struct {
	Results []struct {
		Name      string  `json:"name"`
		Latitude  float64 `json:"latitude"`
		Longitude float64 `json:"longitude"`
		Country   string  `json:"country"`
		Admin1    string  `json:"admin1"`
	} `json:"results"`
}

// SearchPlaces caută localități după nume (geocodare Open-Meteo), pentru setările fermei (T74).
func (service *WeatherService) SearchPlaces(ctx context.Context, name string) ([]domain.GeoPlace, error) {
	name = strings.TrimSpace(name)
	if len([]rune(name)) < 2 {
		return nil, ErrPlaceQueryTooShort
	}

	requestURL, err := url.Parse(openMeteoGeocodingURL)
	if err != nil {
		return nil, err
	}
	query := requestURL.Query()
	query.Set("name", name)
	query.Set("count", fmt.Sprintf("%d", maxGeocodingResults))
	query.Set("language", "en") // cu "ro", unele localități vin în chirilică („Кахул”)
	query.Set("format", "json")
	requestURL.RawQuery = query.Encode()

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL.String(), nil)
	if err != nil {
		return nil, err
	}
	response, err := service.client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("open-meteo geocoding returned status %d", response.StatusCode)
	}

	var payload openMeteoGeocodingResponse
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		return nil, err
	}
	places := make([]domain.GeoPlace, 0, len(payload.Results))
	for _, result := range payload.Results {
		places = append(places, domain.GeoPlace{
			Name:      result.Name,
			Region:    result.Admin1,
			Country:   result.Country,
			Latitude:  result.Latitude,
			Longitude: result.Longitude,
		})
	}
	return places, nil
}

func (service *WeatherService) fetchCurrent(ctx context.Context, location WeatherLocation) (domain.CurrentWeather, error) {
	if service.openWeatherAPIKey != "" {
		weather, err := service.fetchOpenWeatherCurrent(ctx, location)
		if err == nil {
			return weather, nil
		}
	}

	return service.fetchOpenMeteoCurrent(ctx, location)
}

func (service *WeatherService) fetchOpenMeteoCurrent(ctx context.Context, location WeatherLocation) (domain.CurrentWeather, error) {
	requestURL, err := url.Parse(openMeteoURL)
	if err != nil {
		return domain.CurrentWeather{}, err
	}

	query := requestURL.Query()
	query.Set("latitude", fmt.Sprintf("%.5f", location.Latitude))
	query.Set("longitude", fmt.Sprintf("%.5f", location.Longitude))
	query.Set("current", "temperature_2m,relative_humidity_2m,precipitation,weather_code,cloud_cover,wind_speed_10m,wind_direction_10m,is_day")
	query.Set("timezone", "Europe/Chisinau")
	requestURL.RawQuery = query.Encode()

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL.String(), nil)
	if err != nil {
		return domain.CurrentWeather{}, err
	}

	response, err := service.client.Do(request)
	if err != nil {
		return domain.CurrentWeather{}, err
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		return domain.CurrentWeather{}, fmt.Errorf("open-meteo returned status %d", response.StatusCode)
	}

	var payload openMeteoCurrentWeatherResponse
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		return domain.CurrentWeather{}, err
	}

	timezone, err := time.LoadLocation("Europe/Chisinau")
	if err != nil {
		timezone = time.UTC
	}

	observedAt, err := time.ParseInLocation("2006-01-02T15:04", payload.Current.Time, timezone)
	if err != nil {
		return domain.CurrentWeather{}, errors.New("open-meteo response is missing current weather time")
	}

	return domain.CurrentWeather{
		Location:          location.Name,
		TemperatureC:      int(math.Round(payload.Current.Temperature2M)),
		Condition:         weatherDescription(payload.Current.WeatherCode),
		Icon:              weatherIcon(payload.Current.WeatherCode, payload.Current.IsDay),
		WeatherCode:       payload.Current.WeatherCode,
		ObservedAt:        observedAt,
		Source:            "Open-Meteo",
		HumidityPercent:   intPtr(payload.Current.RelativeHumidity2M),
		WindSpeedKmh:      floatPtr(round1(payload.Current.WindSpeed10M)),
		WindDirectionDeg:  intPtr(payload.Current.WindDirection10M),
		PrecipitationMM:   floatPtr(round1(payload.Current.Precipitation)),
		CloudCoverPercent: intPtr(payload.Current.CloudCover),
	}, nil
}

func (service *WeatherService) fetchOpenWeatherCurrent(ctx context.Context, location WeatherLocation) (domain.CurrentWeather, error) {
	requestURL, err := url.Parse(openWeatherMapURL)
	if err != nil {
		return domain.CurrentWeather{}, err
	}

	query := requestURL.Query()
	query.Set("lat", fmt.Sprintf("%.5f", location.Latitude))
	query.Set("lon", fmt.Sprintf("%.5f", location.Longitude))
	query.Set("units", "metric")
	query.Set("lang", "ro")
	query.Set("appid", service.openWeatherAPIKey)
	requestURL.RawQuery = query.Encode()

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL.String(), nil)
	if err != nil {
		return domain.CurrentWeather{}, err
	}

	response, err := service.client.Do(request)
	if err != nil {
		return domain.CurrentWeather{}, err
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		return domain.CurrentWeather{}, fmt.Errorf("openweathermap returned status %d", response.StatusCode)
	}

	var payload openWeatherCurrentWeatherResponse
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		return domain.CurrentWeather{}, err
	}

	if len(payload.Weather) == 0 {
		return domain.CurrentWeather{}, errors.New("openweathermap response is missing weather conditions")
	}

	condition := payload.Weather[0]
	observedAt := time.Unix(payload.Dt, 0).In(time.FixedZone("OpenWeatherMap", payload.Timezone))
	precipitation := payload.Rain["1h"] + payload.Snow["1h"]

	return domain.CurrentWeather{
		Location:          location.Name,
		TemperatureC:      int(math.Round(payload.Main.Temp)),
		Condition:         openWeatherDescription(condition.Description, condition.ID),
		Icon:              openWeatherIcon(condition.ID, condition.Icon),
		WeatherCode:       condition.ID,
		ObservedAt:        observedAt,
		Source:            "OpenWeatherMap",
		HumidityPercent:   intPtr(payload.Main.Humidity),
		WindSpeedKmh:      floatPtr(round1(payload.Wind.Speed * 3.6)),
		WindDirectionDeg:  intPtr(payload.Wind.Deg),
		PrecipitationMM:   floatPtr(round1(precipitation)),
		CloudCoverPercent: intPtr(payload.Clouds.All),
	}, nil
}

func weatherDescription(code int) string {
	descriptions := map[int]string{
		0:  "Senin",
		1:  "Mai mult senin",
		2:  "Parțial noros",
		3:  "Înnorat",
		45: "Ceață",
		48: "Ceață cu chiciură",
		51: "Burniță ușoară",
		53: "Burniță",
		55: "Burniță densă",
		61: "Ploaie slabă",
		63: "Ploaie",
		65: "Ploaie puternică",
		71: "Ninsoare slabă",
		73: "Ninsoare",
		75: "Ninsoare puternică",
		80: "Averse slabe",
		81: "Averse",
		82: "Averse puternice",
		85: "Averse slabe de ninsoare",
		86: "Averse de ninsoare",
		95: "Furtună",
		96: "Furtună cu grindină",
		99: "Furtună cu grindină",
	}

	if description, ok := descriptions[code]; ok {
		return description
	}

	return "Condiții meteo"
}

func weatherIcon(code int, isDay int) string {
	if code == 0 {
		if isDay == 0 {
			return "moon"
		}
		return "sunny"
	}
	if code == 1 || code == 2 {
		return "partly_cloudy"
	}
	if code == 3 || code == 45 || code == 48 {
		return "cloudy"
	}
	if code >= 51 && code <= 67 {
		return "rain"
	}
	if (code >= 71 && code <= 77) || code == 85 || code == 86 {
		return "snow"
	}
	if code >= 80 && code <= 82 {
		return "showers"
	}
	if code >= 95 {
		return "storm"
	}

	return "partly_cloudy"
}

func openWeatherDescription(description string, code int) string {
	if description == "" {
		return openWeatherFallbackDescription(code)
	}

	runes := []rune(strings.TrimSpace(description))
	if len(runes) == 0 {
		return openWeatherFallbackDescription(code)
	}

	runes[0] = []rune(strings.ToUpper(string(runes[0])))[0]
	return string(runes)
}

func openWeatherFallbackDescription(code int) string {
	switch {
	case code >= 200 && code < 300:
		return "Furtună"
	case code >= 300 && code < 400:
		return "Burniță"
	case code >= 500 && code < 600:
		return "Ploaie"
	case code >= 600 && code < 700:
		return "Ninsoare"
	case code >= 700 && code < 800:
		return "Vizibilitate redusă"
	case code == 800:
		return "Senin"
	case code > 800:
		return "Înnorat"
	default:
		return "Condiții meteo"
	}
}

func openWeatherIcon(code int, icon string) string {
	switch {
	case code >= 200 && code < 300:
		return "storm"
	case code >= 300 && code < 600:
		return "rain"
	case code >= 600 && code < 700:
		return "snow"
	case code >= 700 && code < 800:
		return "cloudy"
	case code == 800:
		if strings.HasSuffix(icon, "n") {
			return "moon"
		}
		return "sunny"
	case code == 801 || code == 802:
		return "partly_cloudy"
	case code > 802:
		return "cloudy"
	default:
		return "partly_cloudy"
	}
}

func intPtr(value int) *int {
	return &value
}

func floatPtr(value float64) *float64 {
	return &value
}

func round1(value float64) float64 {
	return math.Round(value*10) / 10
}

// GetForecastFor întoarce prognoza pe ForecastDays zile (Open-Meteo), păstrată o oră în cache:
// prognoza se schimbă rar, iar calendarul și avertismentele o cer des (T80).
func (service *WeatherService) GetForecastFor(ctx context.Context, location WeatherLocation) (domain.WeatherForecast, error) {
	if location.Name == "" {
		location.Name = "Teren"
	}
	cacheKey := fmt.Sprintf("%.4f:%.4f", location.Latitude, location.Longitude)

	service.mu.Lock()
	defer service.mu.Unlock()

	if entry, ok := service.forecastCache[cacheKey]; ok && service.now().Sub(entry.cachedAt) < forecastCacheTTL {
		forecast := entry.forecast
		forecast.Location = location.Name
		return forecast, nil
	}
	forecast, err := service.fetchOpenMeteoForecast(ctx, location)
	if err != nil {
		return domain.WeatherForecast{}, err
	}
	service.forecastCache[cacheKey] = forecastCacheEntry{forecast: forecast, cachedAt: service.now()}
	return forecast, nil
}

func (service *WeatherService) fetchOpenMeteoForecast(ctx context.Context, location WeatherLocation) (domain.WeatherForecast, error) {
	requestURL, err := url.Parse(openMeteoURL)
	if err != nil {
		return domain.WeatherForecast{}, err
	}
	query := requestURL.Query()
	query.Set("latitude", fmt.Sprintf("%.5f", location.Latitude))
	query.Set("longitude", fmt.Sprintf("%.5f", location.Longitude))
	query.Set("daily", "weather_code,temperature_2m_max,temperature_2m_min,precipitation_sum,precipitation_probability_max,wind_speed_10m_max")
	query.Set("forecast_days", fmt.Sprint(ForecastDays))
	query.Set("timezone", "Europe/Chisinau")
	requestURL.RawQuery = query.Encode()

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL.String(), nil)
	if err != nil {
		return domain.WeatherForecast{}, err
	}
	response, err := service.client.Do(request)
	if err != nil {
		return domain.WeatherForecast{}, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return domain.WeatherForecast{}, fmt.Errorf("open-meteo returned status %d", response.StatusCode)
	}

	var payload openMeteoDailyResponse
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		return domain.WeatherForecast{}, err
	}
	daily := payload.Daily
	if len(daily.Time) == 0 {
		return domain.WeatherForecast{}, errors.New("open-meteo response has no daily forecast")
	}
	days := make([]domain.ForecastDay, 0, len(daily.Time))
	for i, date := range daily.Time {
		code, ok := at(daily.WeatherCode, i)
		if !ok {
			continue // zilele de la capătul orizontului vin uneori fără valori
		}
		day := domain.ForecastDay{
			Date:        date,
			WeatherCode: code,
			Condition:   weatherDescription(code),
			Icon:        weatherIcon(code, 1),
		}
		if value, ok := at(daily.Temperature2MMin, i); ok {
			day.TemperatureMinC = round1(value)
		}
		if value, ok := at(daily.Temperature2MMax, i); ok {
			day.TemperatureMaxC = round1(value)
		}
		if value, ok := at(daily.PrecipitationSum, i); ok {
			day.PrecipitationMM = round1(value)
		}
		if value, ok := at(daily.WindSpeed10MMax, i); ok {
			day.WindMaxKmh = round1(value)
		}
		if value, ok := at(daily.PrecipitationProbabilityMax, i); ok {
			day.PrecipitationProbability = intPtr(value)
		}
		days = append(days, day)
	}
	return domain.WeatherForecast{Location: location.Name, Source: "Open-Meteo", FetchedAt: service.now(), Days: days}, nil
}

func at[T any](values []*T, index int) (T, bool) {
	var zero T
	if index >= len(values) || values[index] == nil {
		return zero, false
	}
	return *values[index], true
}
