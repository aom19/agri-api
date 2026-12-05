package postgres_test

import (
	"encoding/json"
	"testing"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/repository/postgres"
)

// T23 „harta”: terenurile vin cu geometria GeoJSON așa cum e salvată, cultura curentă din sezon e
// cea deschisă, iar etapa terenului vine din lucrările lui neanulate și neșterse.

func mapDay(day string) time.Time {
	at, _ := time.ParseInLocation("2006-01-02", day, time.Local)
	return at
}

func TestMapRepo_FieldsAndSeasonCrops(t *testing.T) {
	db := requireDB(t)
	repo := postgres.NewMapRepo(db)
	north, south := insertField(t, db, "Nord"), insertField(t, db, "Sud")
	archived := insertField(t, db, "Arhivat")
	if _, err := db.Exec(`UPDATE fields SET deleted_at = NOW() WHERE id = $1`, archived); err != nil {
		t.Fatal(err)
	}
	season := insertSeason(t, db, "Sezon 2026", "2026-01-01", "2026-12-31")
	wheat, corn := insertCrop(t, db, "Grâu"), insertCrop(t, db, "Porumb")
	if _, err := db.Exec(`UPDATE crops SET color = '#E3B505' WHERE id = $1`, wheat); err != nil {
		t.Fatal(err)
	}
	// Nord: grâu compromis, apoi porumb deschis → porumbul; Sud: doar grâu închis → grâul
	if _, err := db.Exec(`
		INSERT INTO field_crops (field_id, season_id, crop_id, planted_at, status, closed_at) VALUES
			($1, $3, $4, '2026-03-01', 'compromised', '2026-04-01'),
			($1, $3, $5, '2026-04-20', 'open', NULL),
			($2, $3, $4, '2026-03-05', 'closed', '2026-07-10')`,
		north, south, season, wheat, corn); err != nil {
		t.Fatal(err)
	}

	fields, err := repo.ListFields()
	if err != nil || len(fields) != 2 {
		t.Fatalf("terenurile active: %v, %d", err, len(fields))
	}
	var geometry struct {
		Type        string        `json:"type"`
		Coordinates [][][]float64 `json:"coordinates"`
	}
	if err := json.Unmarshal(fields[0].Geometry, &geometry); err != nil || geometry.Type != "Polygon" || len(geometry.Coordinates[0]) != 4 {
		t.Errorf("geometria trebuie să fie GeoJSON-ul salvat: %s (%v)", fields[0].Geometry, err)
	}
	if field, _ := repo.GetField(archived); field != nil {
		t.Error("un teren arhivat nu apare pe hartă")
	}

	crops, err := repo.ListSeasonFieldCrops(season)
	if err != nil || len(crops) != 2 {
		t.Fatalf("culturile sezonului: %v, %+v", err, crops)
	}
	byField := map[string]domain.MapFieldCrop{}
	for _, crop := range crops {
		byField[crop.FieldID] = crop
	}
	if byField[north].CropID != corn || byField[north].Color != nil {
		t.Errorf("Nord trebuie să aibă porumbul deschis (fără culoare): %+v", byField[north])
	}
	if byField[south].CropID != wheat || byField[south].Color == nil || *byField[south].Color != "#E3B505" {
		t.Errorf("Sud trebuie să aibă grâul, cu culoarea lui: %+v", byField[south])
	}
}

func TestMapRepo_StageOperationsAndFieldWorks(t *testing.T) {
	db := requireDB(t)
	repo := postgres.NewMapRepo(db)
	north, south := insertField(t, db, "Nord"), insertField(t, db, "Sud")
	tractor := insertMachine(t, db, "Tractor", "TR-1")
	operator := insertOperator(t, db, "Ion")

	// Nord: două finalizate (ultima: fertilizarea din 3 iunie), două planificate (prima: semănatul)
	done := mapDay("2026-06-03")
	fertilization := insertFieldOperation(t, db, fieldOperation{
		FieldID: north, OperationType: "fertilization", MachineID: &tractor, OperatorID: &operator,
		Status: "completed", PlannedStart: mapDay("2026-06-02"), ActualEnd: &done,
	})
	insertFieldOperation(t, db, fieldOperation{FieldID: north, OperationType: "soil_preparation", Status: "completed", PlannedStart: mapDay("2026-05-01")})
	insertFieldOperation(t, db, fieldOperation{FieldID: north, OperationType: "spraying", Status: "planned", PlannedStart: mapDay("2026-06-20")})
	insertFieldOperation(t, db, fieldOperation{FieldID: north, OperationType: "seeding", Status: "planned", PlannedStart: mapDay("2026-06-10")})
	// anulată sau ștearsă: nu contează
	insertFieldOperation(t, db, fieldOperation{FieldID: north, OperationType: "irrigation", Status: "canceled", PlannedStart: mapDay("2026-06-25")})
	insertFieldOperation(t, db, fieldOperation{FieldID: north, OperationType: "harvesting", Status: "in_progress", PlannedStart: mapDay("2026-06-26"), Deleted: true})
	// Sud: două în lucru (contează cea începută ultima) și o finalizată
	insertFieldOperation(t, db, fieldOperation{FieldID: south, OperationType: "soil_preparation", Status: "in_progress", PlannedStart: mapDay("2026-05-25")})
	insertFieldOperation(t, db, fieldOperation{FieldID: south, OperationType: "irrigation", Status: "in_progress", PlannedStart: mapDay("2026-05-28")})
	insertFieldOperation(t, db, fieldOperation{FieldID: south, OperationType: "seeding", Status: "completed", PlannedStart: mapDay("2026-01-10")})

	ops, err := repo.ListStageOperations()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]domain.MapStageOperation{}
	for _, op := range ops {
		got[op.FieldID+"/"+string(op.Status)] = op
	}
	want := map[string]domain.OperationType{
		north + "/completed":   domain.OperationTypeFertilization,
		north + "/planned":     domain.OperationTypeSeeding,
		south + "/in_progress": domain.OperationTypeIrrigation,
		south + "/completed":   domain.OperationTypeSeeding,
	}
	if len(ops) != len(want) {
		t.Errorf("o lucrare pe teren și stare: vreau %d, am %d: %+v", len(want), len(ops), ops)
	}
	for key, opType := range want {
		if got[key].Type != opType {
			t.Errorf("%s: %q, vreau %q", key, got[key].Type, opType)
		}
	}
	if !got[north+"/completed"].Date.Equal(done) {
		t.Errorf("finalizata contează de la sfârșitul ei: %v", got[north+"/completed"].Date)
	}

	// ultima lucrare efectuată (harta culturilor): pentru un sezon încheiat la 31 mai, cea de dinainte
	last, err := repo.ListLastWorks(nil)
	if err != nil {
		t.Fatal(err)
	}
	lastByField := map[string]domain.MapLastWork{}
	for _, work := range last {
		lastByField[work.FieldID] = work
	}
	if work := lastByField[north]; work.Type != domain.OperationTypeFertilization || !work.Date.Equal(done) {
		t.Errorf("ultima lucrare pe Nord: %+v", work)
	}
	until := mapDay("2026-06-01")
	last, _ = repo.ListLastWorks(&until)
	lastByField = map[string]domain.MapLastWork{}
	for _, work := range last {
		lastByField[work.FieldID] = work
	}
	if lastByField[north].Type != domain.OperationTypeSoilPreparation {
		t.Errorf("până la 1 iunie, pe Nord: %+v", lastByField[north])
	}

	// consumul fertilizării: îngrășământ și motorină (l), cu cost
	fertilizer := insertStock(t, db, "Azotat", 1000, 0, 2)
	if _, err := db.Exec(`
		INSERT INTO stock_movements (resource_id, field_operation_id, movement_type, reason, quantity_delta, resulting_quantity, unit_cost, total_cost)
		VALUES ($1, $2, 'out', 'consumption', -50, 950, 2, 100), ($3, $2, 'out', 'consumption', -20, 980, 7, 140)`,
		fertilizer, fertilization, insertStock(t, db, "Motorină", 1000, 0, 7)); err != nil {
		t.Fatal(err)
	}

	works, err := repo.ListFieldWorks(north, 10)
	if err != nil || len(works) != 4 {
		t.Fatalf("lucrările neanulate ale terenului Nord: %v, %+v", err, works)
	}
	// cele mai recente întâi: stropirea planificată, semănatul planificat, fertilizarea, pregătirea
	if works[0].Type != domain.OperationTypeSpraying || works[3].Type != domain.OperationTypeSoilPreparation {
		t.Errorf("ordinea: %s … %s", works[0].Type, works[3].Type)
	}
	work := works[2]
	if work.ID != fertilization || work.MachineName == nil || *work.MachineName != "Tractor" || work.OperatorName == nil || *work.OperatorName != "Ion" {
		t.Fatalf("detaliile lucrării: %+v", work)
	}
	if len(work.Resources) != 2 || work.Resources[0].ResourceName != "Azotat" || work.Resources[0].Quantity != 50 ||
		work.Resources[1].Unit != "L" || work.Resources[1].Cost == nil || *work.Resources[1].Cost != 140 {
		t.Errorf("resursele consumate: %+v", work.Resources)
	}
	if limited, _ := repo.ListFieldWorks(north, 2); len(limited) != 2 || limited[0].Type != domain.OperationTypeSpraying {
		t.Errorf("limita: %+v", limited)
	}
}
