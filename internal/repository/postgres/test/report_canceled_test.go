package postgres_test

import (
	"math"
	"testing"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/repository/postgres"
)

// T138: o lucrare anulată nu se mai adună la suprafața planificată și la costul estimat, în niciun
// raport; costul estimat din raportul de lucrări rămâne egal cu cel din raportul de stocuri.
func TestReports_CanceledOperationsAreNotPlanned(t *testing.T) {
	db := requireDB(t)
	repo := postgres.NewReportRepo(db)
	now := time.Now()
	filter := domain.ReportFilter{From: now.AddDate(0, 0, -5), To: now.AddDate(0, 0, 5)}

	fieldCrop, _ := insertFieldCrop(t, db, "Grâu T138", "Lot T138", 0)
	var field string
	var season int64
	if err := db.QueryRow(`SELECT field_id, season_id FROM field_crops WHERE id = $1`, fieldCrop).Scan(&field, &season); err != nil {
		t.Fatal(err)
	}
	machine, operator := insertMachine(t, db, "Tractor T138", "T138"), insertOperator(t, db, "Dan")
	resource := insertID(t, db, `INSERT INTO resources (name, category, unit, price_per_unit) VALUES ('NPK T138', 'fertilizer', 'kg', 10) RETURNING id`)
	template := insertID(t, db, `INSERT INTO operation_templates (name, operation_type) VALUES ('Fertilizat T138', 'fertilization') RETURNING id`)
	if _, err := db.Exec(`INSERT INTO template_resources (template_id, resource_id, quantity_per_unit) VALUES ($1, $2, 5)`, template, resource); err != nil {
		t.Fatal(err)
	}
	var canceled int64
	for _, area := range []float64{40, 10} {
		id := insertFieldOperation(t, db, fieldOperation{FieldID: field, TemplateID: &template, MachineID: &machine, OperatorID: &operator, Status: "planned", PlannedStart: now, AreaPlannedHa: area})
		if _, err := db.Exec(`UPDATE field_operations SET field_crop_id = $2 WHERE id = $1`, id, fieldCrop); err != nil {
			t.Fatal(err)
		}
		if area == 40 {
			canceled = id
		}
	}

	check := func(when string, area, cost float64, canceledCount int) {
		t.Helper()
		equal := func(what string, got, want float64) {
			t.Helper()
			if math.Abs(got-want) > 0.001 {
				t.Errorf("%s, %s: %v, trebuia %v", when, what, got, want)
			}
		}
		must := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		metrics, err := repo.GetOperationsMetrics(filter)
		must(err)
		equal("suprafața din indicatori", metrics.PlannedAreaHa, area)
		equal("costul din indicatori", metrics.EstimatedCost, cost)
		if metrics.OperationsTotal != 2 || metrics.OperationsCanceled != canceledCount {
			t.Errorf("%s: lucrările anulate se numără separat: %+v", when, metrics)
		}
		byType, err := repo.GetOperationsByType(filter)
		must(err)
		if len(byType) != 1 || byType[0].Total != 2 || byType[0].Canceled != canceledCount {
			t.Fatalf("%s: pe tip: %+v", when, byType)
		}
		equal("suprafața pe tip", byType[0].AreaHa, area)
		equal("costul pe tip", byType[0].EstimatedCost, cost)
		timeline, err := repo.GetOperationsTimeline(filter, "month")
		must(err)
		var timelineArea float64
		for _, bucket := range timeline {
			timelineArea += bucket.AreaHa
		}
		equal("suprafața din grafic", timelineArea, area)
		fields, err := repo.GetFieldRows(domain.ReportFilter{From: filter.From, To: filter.To, FieldID: field})
		must(err)
		equal("suprafața terenului", fields[0].PlannedAreaHa, area)
		equal("costul terenului", fields[0].EstimatedCost, cost)
		machines, err := repo.GetMachineRows(domain.ReportFilter{From: filter.From, To: filter.To, MachineID: machine})
		must(err)
		equal("suprafața mașinii", machines[0].PlannedAreaHa, area)
		operators, err := repo.GetOperatorRows(domain.ReportFilter{From: filter.From, To: filter.To, OperatorID: operator})
		must(err)
		equal("suprafața operatorului", operators[0].PlannedAreaHa, area)
		crops, err := repo.GetFieldCropRows(season, field)
		must(err)
		equal("costul culturii", crops[0].EstimatedCost, cost)
		// aceeași regulă ca raportul de stocuri
		consumption, err := repo.GetEstimatedConsumption(filter)
		must(err)
		var estimated float64
		for _, row := range consumption {
			estimated += row.Cost
		}
		equal("costul din raportul de stocuri", estimated, metrics.EstimatedCost)
	}

	check("planificate", 50, 2500, 0)
	if _, err := db.Exec(`UPDATE field_operations SET status = 'canceled' WHERE id = $1`, canceled); err != nil {
		t.Fatal(err)
	}
	check("după anulare", 10, 500, 1)

	// în listă, lucrarea anulată își arată în continuare suprafața și costul ei
	rows, err := repo.GetOperationRows(filter, 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.ID == canceled && (row.EstimatedCost != 2000 || row.AreaPlannedHa == nil || *row.AreaPlannedHa != 40) {
			t.Errorf("rândul lucrării anulate: %+v", row)
		}
	}
}
