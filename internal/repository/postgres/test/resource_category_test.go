package postgres_test

import (
	"testing"
)

const resourceCategoryMigration = "000066_resource_category_unit"

// T49: migrația 066 mută categoria și unitatea din resource_types pe resursă și șterge tabelul;
// unitățile scrise altfel („l”) ajung în forma din listă („L”). Down readuce câte un tip pe
// fiecare pereche (categorie, unitate), iar up-ul reaplicat dă aceleași valori.
func TestResources_MigrationMovesCategoryAndUnitToResource(t *testing.T) {
	db := requireDB(t)
	runMigrationFile(t, db, resourceCategoryMigration+".down.sql")
	applied := false
	migrateUp := func() {
		t.Helper()
		applied = true
		runMigrationFile(t, db, resourceCategoryMigration+".up.sql")
	}
	t.Cleanup(func() {
		if !applied {
			migrateUp()
		}
	})

	fuel := insertID(t, db, `INSERT INTO resource_types (name, category, default_unit) VALUES ('Combustibil', 'fuel', 'l') RETURNING id`)
	seed := insertID(t, db, `INSERT INTO resource_types (name, category, default_unit) VALUES ('Semințe', 'seed', 'kg') RETURNING id`)
	diesel := insertID(t, db, `INSERT INTO resources (name, resource_type_id) VALUES ('Motorină', $1) RETURNING id`, fuel)
	wheat := insertID(t, db, `INSERT INTO resources (name, resource_type_id) VALUES ('Sămânță grâu', $1) RETURNING id`, seed)

	migrateUp()
	want := map[int64][2]string{diesel: {"fuel", "L"}, wheat: {"seed", "kg"}}
	assertCategoryAndUnit := func(when string) {
		t.Helper()
		for id, expected := range want {
			var category, unit string
			if err := db.QueryRow(`SELECT category, unit FROM resources WHERE id = $1`, id).Scan(&category, &unit); err != nil {
				t.Fatal(err)
			}
			if category != expected[0] || unit != expected[1] {
				t.Errorf("%s, resursa %d: %s %s, aștept %v", when, id, category, unit, expected)
			}
		}
	}
	assertCategoryAndUnit("după up")
	if exists := queryStrings(t, db, `SELECT to_regclass('public.resource_types')::text WHERE to_regclass('public.resource_types') IS NOT NULL`); len(exists) != 0 {
		t.Errorf("tabelul resource_types trebuie șters: %v", exists)
	}
	if _, err := db.Exec(`INSERT INTO resources (name, category, unit) VALUES ('Gaz', 'gaz', 'L')`); err == nil {
		t.Error("o categorie din afara listei trebuie respinsă de baza de date")
	}

	// down + up: tipurile reapar, legăturile se refac, iar valorile rămân aceleași
	runMigrationFile(t, db, resourceCategoryMigration+".down.sql")
	applied = false
	var types int
	if err := db.QueryRow(`
		SELECT COUNT(*) FROM resources r JOIN resource_types rt ON rt.id = r.resource_type_id
		WHERE r.id IN ($1, $2)`, diesel, wheat).Scan(&types); err != nil || types != 2 {
		t.Fatalf("după down, fiecare resursă are tipul ei: %d, %v", types, err)
	}
	migrateUp()
	assertCategoryAndUnit("după down + up")
}
