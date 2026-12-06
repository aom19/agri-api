package postgres_test

import (
	"context"
	"os"
	"testing"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/repository/postgres"
	"agri-api/internal/usecase"
)

const farmSeedFile = "../../../../seeds/farm/ferma.sql"

// T66: ferma simulată (`make seed-farm`) dă o bază pe care rapoartele arată cifre plauzibile pentru
// un sezon întreg: costuri pe hectar, venit și profit pe fiecare cultură, motorina alimentărilor
// împărțită pe lucrări, iar sezonul în curs are o lucrare în lucru și câteva planificate.
func TestFarmSeed_FullSeasonWithPlausibleNumbers(t *testing.T) {
	db := requireDB(t)
	runTestAccounts(t, db)
	content, err := os.ReadFile(farmSeedFile)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for range 2 { // a doua rulare pe aceeași bază repune aceleași date
		conn, err := db.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := conn.ExecContext(ctx, string(content)); err != nil {
			_, _ = conn.ExecContext(ctx, "ROLLBACK")
			_ = conn.Close()
			t.Fatalf("ferma.sql: %v", err)
		}
		_ = conn.Close()
	}

	var fields int
	var area float64
	if err := db.QueryRow(`SELECT COUNT(*), SUM(area_ha) FROM fields`).Scan(&fields, &area); err != nil {
		t.Fatal(err)
	}
	if fields < 30 || fields > 40 || area < 300 || area > 500 {
		t.Errorf("30–40 de parcele pe 300–500 ha: %d, %.1f ha", fields, area)
	}

	crops := usecase.NewReportService(postgres.NewReportRepo(db)).WithCrops(postgres.NewCropRepo(db))
	past, err := crops.GetCrops(1, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(past.ByCrop) != 5 {
		t.Fatalf("cinci culturi în asolament: %+v", past.ByCrop)
	}
	for _, crop := range past.ByCrop {
		if crop.CostPerHa == nil || *crop.CostPerHa < 2500 || *crop.CostPerHa > 15000 {
			t.Errorf("%s: cost pe hectar neplauzibil: %v", crop.CropName, crop.CostPerHa)
		}
		if crop.FuelCost <= 0 || crop.LabourCost <= 0 || crop.MachineCost <= 0 || crop.ConsumablesCost <= 0 {
			t.Errorf("%s: toate componentele costului: %+v", crop.CropName, crop.CostBreakdown)
		}
		if crop.Revenue.Revenue == nil || *crop.Revenue.Revenue <= crop.RealCost || crop.YieldPerHa == nil {
			t.Errorf("%s: venit peste cost și randament: %+v, %v", crop.CropName, crop.Revenue, crop.YieldPerHa)
		}
	}
	// vânzările din toamna lui 2026 țin de recolta sezonului trecut, nu de sezonul în curs
	current, err := crops.GetCrops(2, "")
	if err != nil {
		t.Fatal(err)
	}
	if current.Totals.Revenue.Revenue != nil || current.Totals.RealCost <= 0 {
		t.Errorf("sezonul în curs: costuri de toamnă, fără venit: %+v", current.Totals)
	}

	// toată motorina alimentată e pe lucrări
	machines, err := postgres.NewReportRepo(db).GetMachineRows(domain.ReportFilter{
		From: time.Date(2025, 7, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range machines {
		if m.RefueledL <= 0 || m.UnallocatedL > 1 || m.MeterHours == nil {
			t.Errorf("%s: alimentări împărțite pe lucrări și ore de bord: %+v", m.Name, m)
		}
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
	if counts["in_progress"] != 1 || counts["canceled"] != 1 || counts["planned"] < 1 || counts["completed"] < 300 {
		t.Errorf("o lucrare în lucru, una abandonată, câteva planificate: %v", counts)
	}
	var review, multiDay int
	if err := db.QueryRow(`SELECT COUNT(*) FILTER (WHERE needs_review),
		(SELECT COUNT(*) FROM (SELECT 1 FROM field_operation_sessions GROUP BY field_operation_id HAVING COUNT(*) > 1) x)
		FROM field_operation_sessions`).Scan(&review, &multiDay); err != nil {
		t.Fatal(err)
	}
	if review != 1 || multiDay < 20 {
		t.Errorf("o zi de verificat și lucrări pe mai multe zile: %d, %d", review, multiDay)
	}
}
