package postgres_test

import (
	"agri-api/internal/domain"
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	"agri-api/internal/repository"
	"agri-api/internal/repository/postgres"
	"agri-api/internal/usecase"
)

const seedFile = "../../../../seeds/seed.sql"

// seasonsSeedFile e ferma pe cinci sezoane (T85), încărcată de `make seed-seasons` după conturile de test.
const seasonsSeedFile = "../../../../seeds/seasons/sezoane.sql"

// runSeed rulează seeds/seed.sql ca `make seed`: tot fișierul, într-o singură tranzacție.
func runSeed(t *testing.T, db *sql.DB) {
	t.Helper()
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	content, err := os.ReadFile(seedFile)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(string(content)); err != nil {
		t.Fatalf("seed.sql: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

// runSeedSeasons încarcă ferma pe sezoane ca `make seed-seasons`: conturile de test, apoi sezoane.sql,
// care are tranzacția lui (BEGIN ... COMMIT), deci rulează pe o conexiune proprie, anulată la eroare
// ca să nu rămână în pool cu tranzacția întreruptă.
func runSeedSeasons(t *testing.T, db *sql.DB) {
	t.Helper()
	runTestAccounts(t, db)
	content, err := os.ReadFile(seasonsSeedFile)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_, err = conn.ExecContext(ctx, string(content))
	if err != nil {
		_, _ = conn.ExecContext(ctx, "ROLLBACK")
	}
	_ = conn.Close()
	if err != nil {
		t.Fatalf("sezoane.sql: %v", err)
	}
}

// T85, T93: `make seed-seasons` pune o fermă pe cinci sezoane, cu cifre plauzibile, pe terenurile din jurul
// Lingurii. Rulează de două ori, o dată peste terenurile din seed.sql și o dată peste propriile date.
func TestSeasonsSeed_FiveSeasonsOnExistingFields(t *testing.T) {
	db := requireDB(t)
	runSeed(t, db)
	// terenurile fermei care există deja în bază rămân cum sunt: unul redenumit și cu altă suprafață nu e atins
	if _, err := db.Exec(`UPDATE fields SET name = 'Tarlaua de la drum', area_ha = 8.5 WHERE cadastral_number = '2925101.001.01'`); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		runSeedSeasons(t, db)
	}

	// T93: rămân doar terenurile din jurul Lingurii (37, ~1.980 ha); cele împrăștiate prin raion din seed.sql dispar
	var fields, renamed, scattered int
	var area, minLat, maxLat, minLon, maxLon float64
	if err := db.QueryRow(`SELECT COUNT(*), COUNT(*) FILTER (WHERE name = 'Tarlaua de la drum' AND area_ha = 8.5),
			COUNT(*) FILTER (WHERE name LIKE 'Plopi%' OR name LIKE 'Gotesti%' OR name = 'Cahul'), SUM(area_ha),
			MIN((geometry->'coordinates'->0->0->>1)::float8), MAX((geometry->'coordinates'->0->0->>1)::float8),
			MIN((geometry->'coordinates'->0->0->>0)::float8), MAX((geometry->'coordinates'->0->0->>0)::float8)
		FROM fields WHERE deleted_at IS NULL`).Scan(&fields, &renamed, &scattered, &area, &minLat, &maxLat, &minLon, &maxLon); err != nil {
		t.Fatal(err)
	}
	if fields != 37 || renamed != 1 || scattered != 0 || area < 1950 || area > 2050 {
		t.Errorf("37 de terenuri (~2.000 ha), cu terenul redenumit neatins și fără cele vechi: %d, %d, %d, %.1f ha", fields, renamed, scattered, area)
	}
	// toate la cel mult ~7 km de Lingura (46.2298 N, 28.3231 E)
	if minLat < 46.17 || maxLat > 46.29 || minLon < 28.24 || maxLon > 28.41 {
		t.Errorf("terenurile trebuie să fie în jurul Lingurii: lat %.4f–%.4f, lon %.4f–%.4f", minLat, maxLat, minLon, maxLon)
	}

	var seasons, active, fieldCrops, compromised, packages, shortPackages, templates, bareTemplates int
	if err := db.QueryRow(`SELECT (SELECT COUNT(*) FROM seasons), (SELECT COUNT(*) FROM seasons WHERE is_active AND end_date IS NULL),
		(SELECT COUNT(*) FROM field_crops), (SELECT COUNT(*) FROM field_crops WHERE status = 'compromised'),
		(SELECT COUNT(*) FROM operation_packages),
		(SELECT COUNT(*) FROM operation_packages p WHERE (SELECT COUNT(*) FROM operation_package_steps s WHERE s.package_id = p.id) < 2),
		(SELECT COUNT(*) FROM operation_templates),
		(SELECT COUNT(*) FROM operation_templates t WHERE description = ''
			OR NOT EXISTS (SELECT 1 FROM template_resources r WHERE r.template_id = t.id)
			OR NOT EXISTS (SELECT 1 FROM template_machine_types m WHERE m.template_id = t.id))`).
		Scan(&seasons, &active, &fieldCrops, &compromised, &packages, &shortPackages, &templates, &bareTemplates); err != nil {
		t.Fatal(err)
	}
	if seasons != 5 || active != 1 || fieldCrops != 175 || compromised != 1 {
		t.Errorf("cinci sezoane (ultimul în curs), 35 de culturi pe sezon, una compromisă: %d, %d, %d, %d", seasons, active, fieldCrops, compromised)
	}
	if packages < 8 || shortPackages != 0 || templates < 30 || bareTemplates != 0 {
		t.Errorf("pachete cu cel puțin două lucrări și template-uri complete: %d pachete (%d scurte), %d template-uri (%d incomplete)",
			packages, shortPackages, templates, bareTemplates)
	}

	reports := usecase.NewReportService(postgres.NewReportRepo(db)).WithCrops(postgres.NewCropRepo(db))
	// sezoanele încheiate: fiecare cultură are cost, toate componentele lui, venit și randament
	for season := int64(1); season <= 4; season++ {
		past, err := reports.GetCrops(season, "")
		if err != nil {
			t.Fatal(err)
		}
		if len(past.ByCrop) < 5 {
			t.Fatalf("sezonul %d: cel puțin cinci culturi în asolament: %+v", season, past.ByCrop)
		}
		for _, crop := range past.ByCrop {
			if crop.CostPerHa != nil && crop.Revenue.Revenue != nil && crop.YieldPerHa != nil {
				t.Logf("sezonul %d, %-17s %6.1f ha: %.2f t/ha, cost %6.0f lei/ha, venit %6.0f lei/ha", season, crop.CropName,
					crop.PlantedAreaHa, *crop.YieldPerHa, *crop.CostPerHa, *crop.Revenue.Revenue/crop.PlantedAreaHa)
			}
			if crop.CostPerHa == nil || *crop.CostPerHa < 2500 || *crop.CostPerHa > 16000 {
				t.Errorf("sezonul %d, %s: cost pe hectar neplauzibil: %v", season, crop.CropName, crop.CostPerHa)
			}
			if crop.FuelCost <= 0 || crop.LabourCost <= 0 || crop.MachineCost <= 0 || crop.ConsumablesCost <= 0 {
				t.Errorf("sezonul %d, %s: toate componentele costului: %+v", season, crop.CropName, crop.CostBreakdown)
			}
			if crop.Revenue.Revenue == nil || *crop.Revenue.Revenue <= 0 || crop.YieldPerHa == nil {
				t.Errorf("sezonul %d, %s: venit și randament: %+v, %v", season, crop.CropName, crop.Revenue, crop.YieldPerHa)
			}
		}
		// ferma iese pe plus în fiecare an, chiar și în anul secetos
		if past.Totals.Revenue.Revenue == nil || *past.Totals.Revenue.Revenue <= past.Totals.RealCost {
			t.Errorf("sezonul %d: venit peste cost pe toată ferma: %+v, cost %.0f", season, past.Totals.Revenue, past.Totals.RealCost)
		}
	}
	// vânzările din toamna lui 2026 țin de recolta sezonului trecut, nu de sezonul în curs
	current, err := reports.GetCrops(5, "")
	if err != nil {
		t.Fatal(err)
	}
	if current.Totals.Revenue.Revenue != nil || current.Totals.RealCost <= 0 {
		t.Errorf("sezonul în curs: costuri de toamnă, fără venit: %+v", current.Totals)
	}

	// toată motorina alimentată e pe lucrări
	machines, err := postgres.NewReportRepo(db).GetMachineRows(domain.ReportFilter{
		From: time.Date(2022, 7, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	worked := 0
	for _, m := range machines {
		if m.RefueledL <= 0 {
			continue // mașina agronomului și tractorul scos din exploatare
		}
		worked++
		if m.UnallocatedL > 1 || m.MeterHours == nil {
			t.Errorf("%s: alimentări împărțite pe lucrări și ore de bord: %+v", m.Name, m)
		}
	}
	if worked != 15 {
		t.Errorf("15 utilaje au lucrat și au fost alimentate: %d", worked)
	}

	counts := map[string]int{}
	rows, err := db.Query(`SELECT status, COUNT(*) FROM field_operations GROUP BY status`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var status string
		var n int
		if err := rows.Scan(&status, &n); err != nil {
			t.Fatal(err)
		}
		counts[status] = n
	}
	_ = rows.Close()
	if counts["in_progress"] != 1 || counts["canceled"] != 1 || counts["planned"] != 3 || counts["completed"] < 1400 {
		t.Errorf("o lucrare în lucru, una abandonată, trei planificate: %v", counts)
	}
	var review, parallel int
	if err := db.QueryRow(`SELECT (SELECT COUNT(*) FROM field_operation_sessions WHERE needs_review),
		(SELECT COUNT(*) FROM field_operations WHERE notes LIKE 'Lucrare împărțită pe două echipaje%')`).Scan(&review, &parallel); err != nil {
		t.Fatal(err)
	}
	if review != 1 || parallel < 30 || parallel%2 != 0 {
		t.Errorf("o zi de verificat și lucrări împărțite pe două echipaje: %d, %d", review, parallel)
	}

	// Rapoarte pe ultimele 30 de zile dinaintea „azi”-ului fix al seed-ului (generate.py: TODAY)
	summary, err := reports.GetSummary(usecase.ReportQuery{From: "2026-11-07", To: "2026-12-07"})
	if err != nil {
		t.Fatal(err)
	}
	last := summary.Current
	if last.OperationsInProgress == 0 || last.OverdueOperations == 0 || last.FuelUsedL <= 0 || last.RealCost <= 0 {
		t.Errorf("sumarul pe ultimele 30 de zile e incomplet: %+v", last)
	}

	// Alocări: lucrările planificate sau în lucru au utilaj și operator
	operations := postgres.NewFieldOperationRepo(db)
	for _, status := range []string{"planned", "in_progress"} {
		open, err := operations.GetAll(repository.FieldOperationFilter{Status: status})
		if err != nil {
			t.Fatal(err)
		}
		for _, op := range open {
			if op.MachineID == nil || op.OperatorID == nil {
				t.Errorf("lucrarea #%d nu are utilaj sau operator", op.ID)
			}
		}
	}

	// stocul rămâne explicat de mișcări, iar recolta înregistrată a intrat în stoc
	assertMovementsExplainStocks(t, db)
	var harvestIn int
	if err := db.QueryRow(`SELECT COUNT(*) FROM stock_movements WHERE field_crop_id IS NOT NULL AND movement_type = 'in'`).Scan(&harvestIn); err != nil || harvestIn < 130 {
		t.Errorf("recolta înregistrată trebuie să intre în stoc: %d, %v", harvestIn, err)
	}

	// T56: „Recoltat grâu” cere o combină și propune 1–2 transporturi
	found, _, err := postgres.NewOperationTemplateRepo(db).List(domain.ListFilter{Query: "Recoltat grâu"}, nil)
	if err != nil || len(found) != 1 {
		t.Fatalf("template-ul de recoltat: %v, %d", err, len(found))
	}
	harvest := found[0]
	if len(harvest.MachineTypes) != 1 || harvest.MachineTypes[0] != "combine" || len(harvest.SupportCrews) != 1 ||
		harvest.SupportCrews[0].Role != domain.CrewRoleTransport || harvest.SupportCrews[0].MinCount != 1 || harvest.SupportCrews[0].MaxCount != 2 {
		t.Errorf("recoltatul: utilaje %v, echipaje %+v", harvest.MachineTypes, harvest.SupportCrews)
	}
}
