-- T23: harta culturilor colorează fiecare teren după cultura lui. Culoarea e a culturii din catalog;
-- o cultură fără culoare primește una din paleta fixă din backend (usecase/map_service.go).
ALTER TABLE crops ADD COLUMN color VARCHAR(7)
    CONSTRAINT crops_color_hex_check CHECK (color IS NULL OR color ~ '^#[0-9A-Fa-f]{6}$');

UPDATE crops SET color = CASE code
    WHEN 'wheat'      THEN '#E3B505' -- grâu: galben
    WHEN 'corn'       THEN '#F28C28' -- porumb: portocaliu
    WHEN 'barley'     THEN '#D8C17A' -- orz: bej
    WHEN 'sunflower'  THEN '#B8860B' -- floarea-soarelui: galben închis
    WHEN 'rapeseed'   THEN '#B5C934' -- rapiță: verde-gălbui
    WHEN 'soy'        THEN '#6FA35A' -- soia: verde
    WHEN 'sugar_beet' THEN '#A05C7B' -- sfeclă de zahăr: mov
    WHEN 'alfalfa'    THEN '#3E8E7E' -- lucernă: verde-albăstrui
END
WHERE color IS NULL;
