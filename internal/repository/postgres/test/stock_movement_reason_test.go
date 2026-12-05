package postgres_test

import (
	"testing"
)

// T50: migrația 067 dă fiecărei mișcări vechi un motiv dedus (ajustare → inventar, ieșire la
// lucrare → consum, intrare de la cultură → recoltă, intrare fără legături → achiziție, ieșire
// „Vânzare …” → vânzare), data operațiunii din data înregistrării și, la achiziții, prețul din
// document. Down + up dau aceleași valori.
func TestStockMovements_MigrationDeducesReason(t *testing.T) {
	db := requireDB(t)
	runMigrationFile(t, db, movementReasonMigration+".down.sql")
	applied := false
	migrateUp := func() {
		t.Helper()
		applied = true
		runMigrationFile(t, db, movementReasonMigration+".up.sql")
	}
	t.Cleanup(func() {
		if !applied {
			migrateUp()
		}
	})

	resource := insertID(t, db, `INSERT INTO resources (name, category, unit, price_per_unit) VALUES ('Motorină', 'fuel', 'L', 25) RETURNING id`)
	operation := insertID(t, db, `INSERT INTO field_operations (field_id, operation_type, status) VALUES ($1, 'plowing', 'completed') RETURNING id`, insertField(t, db, "Tarla Migrare"))
	fieldCrop, _ := insertFieldCrop(t, db, "Grâu", "Tarla Paie", 10)
	insert := func(movementType string, delta float64, operationID, fieldCropID any, notes string) int64 {
		t.Helper()
		return insertID(t, db, `
			INSERT INTO stock_movements (resource_id, movement_type, quantity_delta, resulting_quantity, unit_cost, total_cost, field_operation_id, field_crop_id, notes, created_at)
			VALUES ($1, $2, $3::numeric, 0, 25, ABS($3::numeric) * 25, $4, $5, $6, '2026-03-01 22:30:00+00') RETURNING id`,
			resource, movementType, delta, operationID, fieldCropID, notes)
	}
	want := map[int64]string{
		insert("adjustment", 100, nil, nil, "Stoc inițial"):           "inventory",
		insert("out", -10, operation, nil, "Consum la finalizare"):    "consumption",
		insert("in", 5, nil, fieldCrop, "Paie"):                       "harvest",
		insert("in", 40, nil, nil, "Recepție furnizor"):               "purchase",
		insert("out", -3, nil, nil, "[Sezon 2024/2025] Vânzare Grâu"): "sale",
		insert("out", -2, nil, nil, "Casat"):                          "consumption",
	}

	check := func(when string) {
		t.Helper()
		for id, reason := range want {
			var got, date string
			var documentPrice *float64
			if err := db.QueryRow(`SELECT reason, operation_date::text, document_unit_price FROM stock_movements WHERE id = $1`, id).Scan(&got, &date, &documentPrice); err != nil {
				t.Fatal(err)
			}
			if got != reason {
				t.Errorf("%s, mișcarea %d: motiv %q, aștept %q", when, id, got, reason)
			}
			// 22:30 UTC pe 1 martie e deja 2 martie la Chișinău
			if date != "2026-03-02" {
				t.Errorf("%s, mișcarea %d: data operațiunii %s", when, id, date)
			}
			if (reason == "purchase") != (documentPrice != nil) {
				t.Errorf("%s, mișcarea %d: prețul din document %v", when, id, documentPrice)
			}
		}
	}
	migrateUp()
	check("după up")
	if _, err := db.Exec(`INSERT INTO stock_movements (resource_id, movement_type, reason, quantity_delta, resulting_quantity) VALUES ($1, 'in', 'inventory', 1, 1)`, resource); err == nil {
		t.Error("inventarul trebuie să fie o ajustare")
	}
	if _, err := db.Exec(`INSERT INTO stock_movements (resource_id, movement_type, reason, quantity_delta, resulting_quantity) VALUES ($1, 'in', 'gift', 1, 1)`, resource); err == nil {
		t.Error("un motiv din afara listei trebuie respins")
	}

	runMigrationFile(t, db, movementReasonMigration+".down.sql")
	applied = false
	migrateUp()
	check("după down + up")
}
