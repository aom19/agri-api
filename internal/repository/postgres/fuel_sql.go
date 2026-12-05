package postgres

// legacyFuelExpr: combustibilul scăzut din stoc la finalizare, înainte de T62 (alias `fo`): ieșirile
// pe resurse de combustibil legate de lucrare. NULL când nu există; lucrările noi nu mai au.
const legacyFuelExpr = `(
		SELECT SUM(-fsm.quantity_delta)
		FROM stock_movements fsm
		JOIN resources fr ON fr.id = fsm.resource_id
		WHERE fsm.field_operation_id = fo.id AND fsm.movement_type = 'out' AND fr.category = 'fuel'
	)`

// fuelUsedExpr este combustibilul lucrării (alias `fo`), singura sursă folosită și de rapoarte: din
// alimentările utilajelor ei, împărțite pe orele lucrate (T62, funcția operation_fuel din migrația
// 075); la lucrările vechi, cel scăzut la finalizare. Include partea provizorie. NULL fără nimic.
var fuelUsedExpr = `COALESCE(` + legacyFuelExpr + `, (SELECT ofu.liters FROM operation_fuel(fo.id) ofu))`

// fuelProvisionalExpr: partea din combustibil care vine din ultima alimentare a unui utilaj,
// provizorie până la alimentarea următoare.
var fuelProvisionalExpr = `CASE WHEN ` + legacyFuelExpr + ` IS NULL
		THEN (SELECT ofu.provisional_liters FROM operation_fuel(fo.id) ofu) END`

// fuelNormExpr: norma de combustibil a template-ului, în L/ha; NULL fără normă.
const fuelNormExpr = `(SELECT SUM(tr.quantity_per_unit)::float8 FROM template_resources tr
		JOIN resources r ON r.id = tr.resource_id AND r.category = 'fuel'
		WHERE tr.template_id = fo.operation_template_id)`

// refuelCostExpr: costul combustibilului din alimentări atribuit lucrării, la prețul cu care a
// ieșit din stoc; 0 la lucrările vechi, al căror combustibil e deja în ieșirile legate de ele.
var refuelCostExpr = `CASE WHEN ` + legacyFuelExpr + ` IS NULL
		THEN COALESCE((SELECT ofu.cost FROM operation_fuel(fo.id) ofu), 0) ELSE 0 END`

// machineFuelExpr: litrii lucrării (alias `fo`, echipaj `c`) din alimentările utilajului dat; la o
// lucrare veche, combustibilul scăzut la finalizare se socotește utilajului principal.
func machineFuelExpr(machine string) string {
	return `CASE WHEN ` + legacyFuelExpr + ` IS NOT NULL THEN CASE WHEN c.role = 'main' THEN ` + legacyFuelExpr + ` ELSE 0 END
		ELSE COALESCE((SELECT ofu.liters FROM operation_fuel(fo.id, ` + machine + `) ofu), 0) END`
}
