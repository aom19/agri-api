package postgres

import (
	"database/sql"

	"agri-api/internal/domain"
)

type SettingsRepo struct {
	db *sql.DB
}

func NewSettingsRepo(db *sql.DB) *SettingsRepo {
	return &SettingsRepo{db: db}
}

func (repo *SettingsRepo) Get() (*domain.FarmSettings, error) {
	var (
		settings                  domain.FarmSettings
		locationName, updatedName sql.NullString
		weatherLat, weatherLon    sql.NullFloat64
		mapLat, mapLon            sql.NullFloat64
		mapZoom                   sql.NullInt32
		updatedBy                 sql.NullInt64
	)
	err := repo.db.QueryRow(`
		SELECT s.farm_name, s.weather_location_name, s.weather_latitude, s.weather_longitude,
		       s.map_center_latitude, s.map_center_longitude, s.map_zoom,
		       to_char(s.work_day_start, 'HH24:MI'), s.work_hours_per_day::float8,
		       s.updated_at, s.updated_by,
		       COALESCE(NULLIF(BTRIM(CONCAT_WS(' ', up.first_name, up.last_name)), ''), u.email)
		FROM farm_settings s
		LEFT JOIN users u ON u.id = s.updated_by
		LEFT JOIN user_profiles up ON up.user_id = s.updated_by
		WHERE s.id = 1`).Scan(
		&settings.FarmName, &locationName, &weatherLat, &weatherLon,
		&mapLat, &mapLon, &mapZoom,
		&settings.WorkDayStart, &settings.WorkHoursPerDay,
		&settings.UpdatedAt, &updatedBy, &updatedName,
	)
	if err != nil {
		return nil, err
	}

	settings.WeatherLocationName = nullStringPtr(locationName)
	settings.WeatherLatitude = nullFloatPtr(weatherLat)
	settings.WeatherLongitude = nullFloatPtr(weatherLon)
	settings.MapCenterLatitude = nullFloatPtr(mapLat)
	settings.MapCenterLongitude = nullFloatPtr(mapLon)
	if mapZoom.Valid {
		zoom := int(mapZoom.Int32)
		settings.MapZoom = &zoom
	}
	if updatedBy.Valid {
		settings.UpdatedBy = &updatedBy.Int64
	}
	settings.UpdatedByName = nullStringPtr(updatedName)
	return &settings, nil
}

func (repo *SettingsRepo) Update(input domain.FarmSettingsInput, updatedBy *int64) error {
	// UPSERT: rândul există din migrație, dar o bază golită de mână nu trebuie să blocheze salvarea.
	_, err := repo.db.Exec(`
		INSERT INTO farm_settings (id, farm_name, weather_location_name, weather_latitude, weather_longitude,
		                           map_center_latitude, map_center_longitude, map_zoom,
		                           work_day_start, work_hours_per_day, updated_at, updated_by)
		VALUES (1, $1, $2, $3, $4, $5, $6, $7, $8::time, $9, NOW(), $10)
		ON CONFLICT (id) DO UPDATE SET
			farm_name = EXCLUDED.farm_name,
			weather_location_name = EXCLUDED.weather_location_name,
			weather_latitude = EXCLUDED.weather_latitude,
			weather_longitude = EXCLUDED.weather_longitude,
			map_center_latitude = EXCLUDED.map_center_latitude,
			map_center_longitude = EXCLUDED.map_center_longitude,
			map_zoom = EXCLUDED.map_zoom,
			work_day_start = EXCLUDED.work_day_start,
			work_hours_per_day = EXCLUDED.work_hours_per_day,
			updated_at = EXCLUDED.updated_at,
			updated_by = EXCLUDED.updated_by`,
		input.FarmName, input.WeatherLocationName, input.WeatherLatitude, input.WeatherLongitude,
		input.MapCenterLatitude, input.MapCenterLongitude, input.MapZoom,
		input.WorkDayStart, input.WorkHoursPerDay, updatedBy,
	)
	return err
}
