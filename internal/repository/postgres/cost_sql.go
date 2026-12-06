package postgres

// Costul complet al unei lucrări (alias fo), pe componente (T77). Suma lor e costul real.

// movementCostExpr: valoarea ieșirilor din stoc legate de lucrare, filtrată pe categoria resursei.
func movementCostExpr(categoryFilter string) string {
	return `COALESCE((
			SELECT SUM(sm.total_cost)
			FROM stock_movements sm
			JOIN resources sr ON sr.id = sm.resource_id
			WHERE sm.field_operation_id = fo.id AND sm.movement_type = 'out' AND ` + categoryFilter + `
		), 0)`
}

// consumablesCostExpr: semințe, îngrășăminte, pesticide etc. ieșite din stoc pentru lucrare.
var consumablesCostExpr = movementCostExpr(`sr.category IS DISTINCT FROM 'fuel'`)

// fuelCostExpr: motorina scăzută la finalizare (date vechi) sau atribuită din alimentări (T62).
var fuelCostExpr = `(` + movementCostExpr(`sr.category = 'fuel'`) + ` + ` + refuelCostExpr + `)`

// labourCostExpr: orele lucrării × tarifele operatorilor din echipaje (principal și sprijin), ca
// în raportul Operatori, unde fiecare operator primește orele lucrării.
var labourCostExpr = `(COALESCE((
			SELECT SUM(lup.hourly_rate)
			FROM field_operation_crews lc
			JOIN user_profiles lup ON lup.user_id = lc.operator_id
			WHERE lc.field_operation_id = fo.id
		), 0) * ` + operationHoursExpr + `)`

// machineCostExpr: orele fiecărui utilaj din echipaje × costul lui pe oră, cu orele din raportul
// Flotă (corectate pe echipaj sau orele lucrării).
var machineCostExpr = `COALESCE((
			SELECT SUM(mm.hourly_rate * COALESCE(mcc.machine_hours, ` + machineHoursExpr + `))
			FROM field_operation_crews mcc
			JOIN machines mm ON mm.id = mcc.machine_id
			WHERE mcc.field_operation_id = fo.id AND mm.hourly_rate IS NOT NULL
		), 0)`
