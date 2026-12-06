-- T80: praguri de vreme pe template; o lucrare planificată într-o zi care le depășește primește avertisment.
-- NULL = fără prag pentru acea mărime. Temperatura minimă e cea de lucru: ziua e prea rece dacă
-- nici maxima ei nu ajunge la prag.
ALTER TABLE operation_templates
    ADD COLUMN weather_max_precipitation_mm NUMERIC(6,1),
    ADD COLUMN weather_max_wind_kmh         NUMERIC(6,1),
    ADD COLUMN weather_min_temperature_c    NUMERIC(5,1),
    ADD COLUMN weather_max_temperature_c    NUMERIC(5,1),
    ADD CONSTRAINT operation_templates_weather_limits_check CHECK (
        (weather_max_precipitation_mm IS NULL OR weather_max_precipitation_mm >= 0)
        AND (weather_max_wind_kmh IS NULL OR weather_max_wind_kmh >= 0)
        AND (weather_min_temperature_c IS NULL OR weather_max_temperature_c IS NULL
             OR weather_min_temperature_c <= weather_max_temperature_c)
    );

-- Praguri uzuale pentru template-urile existente, după tipul lucrării (se pot schimba din formular).
UPDATE operation_templates SET weather_max_precipitation_mm = 2, weather_max_wind_kmh = 15,
       weather_min_temperature_c = 10, weather_max_temperature_c = 25
 WHERE operation_type IN ('spraying', 'herbicide_application', 'crop_treatment');
UPDATE operation_templates SET weather_max_precipitation_mm = 5, weather_min_temperature_c = 5
 WHERE operation_type = 'seeding';
UPDATE operation_templates SET weather_max_precipitation_mm = 5, weather_max_wind_kmh = 30
 WHERE operation_type = 'fertilization';
UPDATE operation_templates SET weather_max_precipitation_mm = 1
 WHERE operation_type IN ('harvesting', 'mowing', 'raking', 'baling');
UPDATE operation_templates SET weather_max_precipitation_mm = 10, weather_min_temperature_c = 0
 WHERE operation_type IN ('plowing', 'disking', 'subsoiling', 'seedbed_preparation', 'soil_preparation', 'hoeing');
