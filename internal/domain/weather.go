package domain

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

type CurrentWeather struct {
	Location          string    `json:"location"`
	TemperatureC      int       `json:"temperature_c"`
	Condition         string    `json:"condition"`
	Icon              string    `json:"icon"`
	WeatherCode       int       `json:"weather_code"`
	ObservedAt        time.Time `json:"observed_at"`
	Source            string    `json:"source"`
	HumidityPercent   *int      `json:"humidity_percent,omitempty"`
	WindSpeedKmh      *float64  `json:"wind_speed_kmh,omitempty"`
	WindDirectionDeg  *int      `json:"wind_direction_deg,omitempty"`
	PrecipitationMM   *float64  `json:"precipitation_mm,omitempty"`
	CloudCoverPercent *int      `json:"cloud_cover_percent,omitempty"`
}

// ForecastDay este prognoza Open-Meteo pentru o zi (T80), în ora Moldovei.
type ForecastDay struct {
	Date                     string  `json:"date"` // YYYY-MM-DD
	WeatherCode              int     `json:"weather_code"`
	Condition                string  `json:"condition"`
	Icon                     string  `json:"icon"`
	TemperatureMinC          float64 `json:"temperature_min_c"`
	TemperatureMaxC          float64 `json:"temperature_max_c"`
	PrecipitationMM          float64 `json:"precipitation_mm"`
	PrecipitationProbability *int    `json:"precipitation_probability,omitempty"`
	WindMaxKmh               float64 `json:"wind_max_kmh"`
}

// WeatherForecast este prognoza pe zile pentru locația fermei.
type WeatherForecast struct {
	Location  string        `json:"location"`
	Source    string        `json:"source"`
	FetchedAt time.Time     `json:"fetched_at"`
	Days      []ForecastDay `json:"days"`
}

// WeatherLimits sunt pragurile de vreme ale unui template (T80): o zi care le depășește e
// nepotrivită pentru lucrare. nil = fără prag pentru acea mărime.
type WeatherLimits struct {
	MaxPrecipitationMM *float64 `json:"max_precipitation_mm"`
	MaxWindKmh         *float64 `json:"max_wind_kmh"`
	// MinTemperatureC este temperatura minimă de lucru: ziua e prea rece dacă nici maxima ei nu
	// ajunge la prag (ex. stropit sub 10 °C, arat pe sol înghețat toată ziua).
	MinTemperatureC *float64 `json:"min_temperature_c"`
	// MaxTemperatureC: ziua e prea caldă dacă maxima trece de prag (ex. stropit peste 25 °C).
	MaxTemperatureC *float64 `json:"max_temperature_c"`
}

// IsEmpty spune dacă template-ul nu are niciun prag.
func (l WeatherLimits) IsEmpty() bool {
	return l.MaxPrecipitationMM == nil && l.MaxWindKmh == nil && l.MinTemperatureC == nil && l.MaxTemperatureC == nil
}

// Exceeded întoarce motivele pentru care ziua nu e potrivită (gol = potrivită).
func (l WeatherLimits) Exceeded(day ForecastDay) []string {
	var reasons []string
	if l.MaxPrecipitationMM != nil && day.PrecipitationMM > *l.MaxPrecipitationMM {
		reasons = append(reasons, fmt.Sprintf("Ploaie %s mm (prag %s mm)", formatNumber(day.PrecipitationMM), formatNumber(*l.MaxPrecipitationMM)))
	}
	if l.MaxWindKmh != nil && day.WindMaxKmh > *l.MaxWindKmh {
		reasons = append(reasons, fmt.Sprintf("Vânt %s km/h (prag %s km/h)", formatNumber(day.WindMaxKmh), formatNumber(*l.MaxWindKmh)))
	}
	if l.MinTemperatureC != nil && day.TemperatureMaxC < *l.MinTemperatureC {
		reasons = append(reasons, fmt.Sprintf("Prea rece: maxima %s °C (minim %s °C)", formatNumber(day.TemperatureMaxC), formatNumber(*l.MinTemperatureC)))
	}
	if l.MaxTemperatureC != nil && day.TemperatureMaxC > *l.MaxTemperatureC {
		reasons = append(reasons, fmt.Sprintf("Prea cald: maxima %s °C (prag %s °C)", formatNumber(day.TemperatureMaxC), formatNumber(*l.MaxTemperatureC)))
	}
	return reasons
}

func formatNumber(value float64) string {
	return strings.Replace(strconv.FormatFloat(value, 'f', -1, 64), ".", ",", 1)
}

// WeatherPlan este o lucrare planificată sau în lucru, cu zilele ei și pragurile template-ului.
type WeatherPlan struct {
	FieldOperationID int64
	PlannedStartAt   time.Time
	PlannedEndAt     *time.Time
	Limits           WeatherLimits
}

// WeatherWarningDay este o zi nepotrivită din planul unei lucrări.
type WeatherWarningDay struct {
	Date      string   `json:"date"`
	Condition string   `json:"condition"`
	Icon      string   `json:"icon"`
	Reasons   []string `json:"reasons"`
}

// FieldOperationWeatherWarning: lucrarea are zile planificate în care vremea depășește pragurile.
type FieldOperationWeatherWarning struct {
	FieldOperationID int64               `json:"field_operation_id"`
	Days             []WeatherWarningDay `json:"days"`
}
