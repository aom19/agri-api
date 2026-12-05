-- Revine la cele 6 tipuri din migrația 051: fiecare lucrare nouă trece pe tipul vechi al grupei ei.
ALTER TABLE operation_templates DROP CONSTRAINT operation_templates_operation_type_check;
ALTER TABLE field_operations DROP CONSTRAINT field_operations_operation_type_check;

UPDATE operation_templates SET operation_type = CASE
        WHEN operation_type IN ('plowing', 'disking', 'subsoiling', 'seedbed_preparation', 'residue_chopping', 'hoeing') THEN 'soil_preparation'
        WHEN operation_type IN ('herbicide_application', 'crop_treatment') THEN 'spraying'
        WHEN operation_type IN ('mowing', 'raking', 'baling', 'harvest_transport', 'bale_transport', 'supply_transport') THEN 'harvesting'
        ELSE operation_type
    END;

UPDATE field_operations SET operation_type = CASE
        WHEN operation_type IN ('plowing', 'disking', 'subsoiling', 'seedbed_preparation', 'residue_chopping', 'hoeing') THEN 'soil_preparation'
        WHEN operation_type IN ('herbicide_application', 'crop_treatment') THEN 'spraying'
        WHEN operation_type IN ('mowing', 'raking', 'baling', 'harvest_transport', 'bale_transport', 'supply_transport') THEN 'harvesting'
        ELSE operation_type
    END
WHERE operation_type IS NOT NULL;

ALTER TABLE operation_templates ADD CONSTRAINT operation_templates_operation_type_check
    CHECK (operation_type IN ('soil_preparation', 'seeding', 'fertilization', 'spraying', 'harvesting', 'irrigation'));

ALTER TABLE field_operations ADD CONSTRAINT field_operations_operation_type_check
    CHECK (operation_type IN ('soil_preparation', 'seeding', 'fertilization', 'spraying', 'harvesting', 'irrigation'));
