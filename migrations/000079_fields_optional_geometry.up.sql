-- T75: un teren poate exista fără contur (doar nume și suprafață) și primește poligonul mai târziu,
-- de ex. când vine dintr-un import în care parcela n-are geometrie.
ALTER TABLE fields ALTER COLUMN geometry DROP NOT NULL;
