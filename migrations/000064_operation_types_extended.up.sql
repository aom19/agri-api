-- T54: lista de lucrări extinsă, pe grupe (domain.OperationType). Cele 6 coduri vechi rămân
-- valabile: seeding, fertilization, harvesting și irrigation sunt chiar lucrări din listă, iar
-- soil_preparation și spraying devin lucrările generice ale grupelor lor.

ALTER TABLE operation_templates DROP CONSTRAINT operation_templates_operation_type_check;
ALTER TABLE field_operations DROP CONSTRAINT field_operations_operation_type_check;

-- Template-urile existente trec pe lucrarea potrivită, după nume. Operațiunile cu template
-- iau tipul din template, deci se mută odată cu el; cele fără template își păstrează tipul.
UPDATE operation_templates SET operation_type = CASE
        WHEN name ~* '\mscarific' THEN 'subsoiling'
        WHEN name ~* '\mdisc' AND name !~* 'grap' THEN 'disking'
        WHEN name ~* 'pat germinativ' THEN 'seedbed_preparation'
        WHEN name ~* '\mtoca' THEN 'residue_chopping'
        WHEN name ~* '\marat' THEN 'plowing'
        ELSE operation_type
    END
WHERE operation_type = 'soil_preparation';

UPDATE operation_templates SET operation_type = CASE
        WHEN name ~* 'erbicid' THEN 'herbicide_application'
        WHEN name ~* 'fungicid|insecticid|tratament' THEN 'crop_treatment'
        ELSE operation_type
    END
WHERE operation_type = 'spraying';

-- „Cosit și balotat” începe cu cositul; balotatul separat are template propriu.
UPDATE operation_templates SET operation_type = CASE
        WHEN name ~* '\mcosi' THEN 'mowing'
        WHEN name ~* '\mbalot' THEN 'baling'
        WHEN name ~* '\mgreblat' THEN 'raking'
        ELSE operation_type
    END
WHERE operation_type = 'harvesting';

ALTER TABLE operation_templates ADD CONSTRAINT operation_templates_operation_type_check
    CHECK (operation_type IN (
        'plowing', 'disking', 'subsoiling', 'seedbed_preparation', 'residue_chopping', 'soil_preparation',
        'seeding',
        'fertilization',
        'herbicide_application', 'crop_treatment', 'spraying',
        'hoeing', 'irrigation',
        'harvesting', 'mowing', 'raking', 'baling',
        'harvest_transport', 'bale_transport', 'supply_transport'
    ));

ALTER TABLE field_operations ADD CONSTRAINT field_operations_operation_type_check
    CHECK (operation_type IN (
        'plowing', 'disking', 'subsoiling', 'seedbed_preparation', 'residue_chopping', 'soil_preparation',
        'seeding',
        'fertilization',
        'herbicide_application', 'crop_treatment', 'spraying',
        'hoeing', 'irrigation',
        'harvesting', 'mowing', 'raking', 'baling',
        'harvest_transport', 'bale_transport', 'supply_transport'
    ));
