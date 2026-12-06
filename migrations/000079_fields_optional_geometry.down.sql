-- Terenurile fără contur primesc un poligon gol ca să se poată pune la loc constrângerea.
UPDATE fields SET geometry = '{"type":"Polygon","coordinates":[]}'::jsonb WHERE geometry IS NULL;
ALTER TABLE fields ALTER COLUMN geometry SET NOT NULL;
