ALTER TABLE operation_templates
    DROP CONSTRAINT IF EXISTS operation_templates_weather_limits_check,
    DROP COLUMN IF EXISTS weather_max_precipitation_mm,
    DROP COLUMN IF EXISTS weather_max_wind_kmh,
    DROP COLUMN IF EXISTS weather_min_temperature_c,
    DROP COLUMN IF EXISTS weather_max_temperature_c;
