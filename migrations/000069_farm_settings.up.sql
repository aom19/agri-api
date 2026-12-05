-- T74: setările fermei, un singur rând (id = 1).
-- Coordonatele lipsă înseamnă „centrul terenurilor”, calculat la cerere din poligoane.
CREATE TABLE farm_settings (
    id                    SMALLINT PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    farm_name             TEXT          NOT NULL DEFAULT 'Ferma mea',
    weather_location_name TEXT,
    weather_latitude      DOUBLE PRECISION CHECK (weather_latitude BETWEEN -90 AND 90),
    weather_longitude     DOUBLE PRECISION CHECK (weather_longitude BETWEEN -180 AND 180),
    map_center_latitude   DOUBLE PRECISION CHECK (map_center_latitude BETWEEN -90 AND 90),
    map_center_longitude  DOUBLE PRECISION CHECK (map_center_longitude BETWEEN -180 AND 180),
    map_zoom              SMALLINT      CHECK (map_zoom BETWEEN 3 AND 19),
    work_day_start        TIME          NOT NULL DEFAULT '07:00',
    work_hours_per_day    NUMERIC(4, 2) NOT NULL DEFAULT 8 CHECK (work_hours_per_day > 0 AND work_hours_per_day <= 24),
    updated_at            TIMESTAMPTZ   NOT NULL DEFAULT NOW(),
    updated_by            BIGINT        REFERENCES users (id) ON DELETE SET NULL,
    CHECK ((weather_latitude IS NULL) = (weather_longitude IS NULL)),
    CHECK ((map_center_latitude IS NULL) = (map_center_longitude IS NULL))
);

INSERT INTO farm_settings (id) VALUES (1);
