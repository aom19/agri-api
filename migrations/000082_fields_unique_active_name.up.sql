-- T106: două terenuri active nu pot avea același nume (fără diferențe de majuscule sau spații
-- la capete); în liste și formulare nu s-ar putea deosebi. Terenurile arhivate nu contează.
CREATE UNIQUE INDEX IF NOT EXISTS idx_fields_active_name_unique
ON fields (LOWER(BTRIM(name)))
WHERE deleted_at IS NULL;
