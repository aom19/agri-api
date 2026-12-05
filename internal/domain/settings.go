package domain

import "time"

// Sursa unei locații efective: aleasă în setări, centrul terenurilor sau valoarea implicită din cod.
const (
	LocationSourceSettings = "settings"
	LocationSourceFields   = "fields"
	LocationSourceDefault  = "default"
)

// FarmSettings sunt setările fermei (T74), un singur rând. Câmpurile de locație lipsă înseamnă
// „centrul terenurilor”; locațiile efective, calculate, sunt în Weather și MapCenter.
type FarmSettings struct {
	FarmName            string    `json:"farm_name"`
	WeatherLocationName *string   `json:"weather_location_name"`
	WeatherLatitude     *float64  `json:"weather_latitude"`
	WeatherLongitude    *float64  `json:"weather_longitude"`
	MapCenterLatitude   *float64  `json:"map_center_latitude"`
	MapCenterLongitude  *float64  `json:"map_center_longitude"`
	MapZoom             *int      `json:"map_zoom"`
	WorkDayStart        string    `json:"work_day_start"` // HH:MM
	WorkHoursPerDay     float64   `json:"work_hours_per_day"`
	UpdatedAt           time.Time `json:"updated_at"`
	UpdatedBy           *int64    `json:"updated_by,omitempty"`
	UpdatedByName       *string   `json:"updated_by_name,omitempty"`

	// Calculate la citire.
	Weather   EffectiveLocation `json:"weather"`
	MapCenter EffectiveLocation `json:"map_center"`
}

// EffectiveLocation este locația folosită de aplicație și de unde provine (LocationSource*).
type EffectiveLocation struct {
	Name      string  `json:"name"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
	Zoom      int     `json:"zoom,omitempty"`
	Source    string  `json:"source"`
}

// FarmSettingsInput este ce se poate schimba din pagina de setări; înlocuiește tot rândul.
type FarmSettingsInput struct {
	FarmName            string   `json:"farm_name"`
	WeatherLocationName *string  `json:"weather_location_name"`
	WeatherLatitude     *float64 `json:"weather_latitude"`
	WeatherLongitude    *float64 `json:"weather_longitude"`
	MapCenterLatitude   *float64 `json:"map_center_latitude"`
	MapCenterLongitude  *float64 `json:"map_center_longitude"`
	MapZoom             *int     `json:"map_zoom"`
	WorkDayStart        string   `json:"work_day_start"`
	WorkHoursPerDay     float64  `json:"work_hours_per_day"`
}

// GeoPlace este un rezultat al căutării unei localități după nume.
type GeoPlace struct {
	Name      string  `json:"name"`
	Region    string  `json:"region,omitempty"`
	Country   string  `json:"country,omitempty"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}
