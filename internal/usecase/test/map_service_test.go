package usecase_test

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/usecase"
)

var mapNow = time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)

func mapAt(days int) time.Time { return mapNow.AddDate(0, 0, days) }

func mapField(id string, area float64) domain.MapField {
	return domain.MapField{ID: id, Name: "Teren " + id, AreaHa: &area, Geometry: json.RawMessage(`{"type":"Polygon","coordinates":[]}`)}
}

func TestMapService_GetCrops(t *testing.T) {
	yellow := "#E3B505"
	planted := mapAt(-40)
	season := &domain.Season{ID: 3, Name: "Sezon 2026"}
	repo := &mapRepoMock{
		fields: []domain.MapField{mapField("a", 10), mapField("b", 5), mapField("c", 2)},
		fieldCrops: []domain.MapFieldCrop{
			{FieldID: "a", CropID: 1, CropName: "Grâu", Color: &yellow, PlantedAt: &planted},
			{FieldID: "b", CropID: 1, CropName: "Grâu", Color: &yellow},
		},
		lastWorks: []domain.MapLastWork{{FieldID: "a", Type: domain.OperationTypeFertilization, Date: mapAt(-2)}},
	}
	seasons := &cropRepoMock{getActiveOrLatestSeason: func() (*domain.Season, error) { return season, nil }}
	svc := usecase.NewMapService(repo, seasons).WithClock(func() time.Time { return mapNow })

	res, err := svc.GetCrops(0)
	if err != nil {
		t.Fatal(err)
	}
	if repo.gotSeasonID != 3 || res.Season == nil || res.Season.ID != 3 {
		t.Errorf("implicit sezonul activ: am cerut %d, răspuns %+v", repo.gotSeasonID, res.Season)
	}
	a, c := res.Features[0].Properties, res.Features[2].Properties
	if a.Color == nil || *a.Color != yellow || a.SeededAt == nil || *a.SeededAt != planted.Format("2006-01-02") {
		t.Errorf("teren cu cultură: %+v", a)
	}
	if a.DaysSinceSeeding == nil || *a.DaysSinceSeeding != 40 {
		t.Errorf("zile de la semănat: %v, vreau 40", a.DaysSinceSeeding)
	}
	if a.LastWorkLabel == nil || *a.LastWorkLabel != "Fertilizat" {
		t.Errorf("ultima lucrare: %v", a.LastWorkLabel)
	}
	if c.CropName != nil || c.Color != nil || res.FieldsWithoutCrop != 1 || res.FieldsWithoutCropAreaHa != 2 {
		t.Errorf("terenul fără cultură trebuie să aibă crop_name și color null: %+v", c)
	}
	if len(res.Summary) != 1 || res.Summary[0].FieldsCount != 2 || res.Summary[0].TotalAreaHa != 15 {
		t.Errorf("legenda: %+v", res.Summary)
	}

	if repo.gotLastUntil != nil {
		t.Errorf("sezon în curs: ultima lucrare fără limită, am %v", repo.gotLastUntil)
	}
	// sezon încheiat: ultima lucrare e cea de până la sfârșitul lui (inclusiv ultima zi)
	end := "2025-07-31"
	seasons.getSeasonByID = func(id int64) (*domain.Season, error) {
		if id != 2 {
			return nil, nil
		}
		return &domain.Season{ID: 2, Name: "Sezon 2024/2025", EndDate: &end}, nil
	}
	if _, err := svc.GetCrops(2); err != nil {
		t.Fatal(err)
	}
	if repo.gotLastUntil == nil || repo.gotLastUntil.Format("2006-01-02") != "2025-08-01" {
		t.Errorf("sezon încheiat: ultima lucrare până la 2025-08-01 exclusiv, am %v", repo.gotLastUntil)
	}

	if _, err := svc.GetCrops(99); !errors.Is(err, usecase.ErrMapSeasonNotFound) {
		t.Errorf("sezon inexistent: %v", err)
	}
}

// O cultură fără culoare în catalog primește mereu aceeași culoare din paletă.
func TestCropColor(t *testing.T) {
	green := "#6FA35A"
	if got := usecase.CropColor(4, &green); got != green {
		t.Errorf("culoarea din catalog: %s", got)
	}
	first, second := usecase.CropColor(4, nil), usecase.CropColor(4, nil)
	if first == "" || first != second {
		t.Errorf("culoarea de rezervă trebuie să fie stabilă: %s / %s", first, second)
	}
}

func stageOp(status domain.FieldOperationStatus, opType domain.OperationType, days int) domain.MapStageOperation {
	return domain.MapStageOperation{FieldID: "a", Status: status, Type: opType, Date: mapAt(days)}
}

func TestDeriveFieldStage(t *testing.T) {
	cases := []struct {
		name       string
		ops        []domain.MapStageOperation
		wantStage  domain.OperationType
		wantStatus domain.MapStageStatus
		wantDays   int
	}{
		{"fără lucrări", nil, "", domain.MapStageNone, 0},
		{"doar planificată: încă fără etapă", []domain.MapStageOperation{
			stageOp(domain.FieldOperationStatusPlanned, domain.OperationTypeSeeding, 3),
		}, "", domain.MapStageNone, 0},
		{"ultima finalizată", []domain.MapStageOperation{
			stageOp(domain.FieldOperationStatusCompleted, domain.OperationTypeSoilPreparation, -20),
			stageOp(domain.FieldOperationStatusCompleted, domain.OperationTypeSeeding, -6),
		}, domain.OperationTypeSeeding, domain.MapStageDone, 6},
		// o lucrare în desfășurare e etapa curentă, chiar dacă alta s-a terminat după ce a început ea
		{"în lucru bate finalizată", []domain.MapStageOperation{
			stageOp(domain.FieldOperationStatusInProgress, domain.OperationTypeSpraying, -3),
			stageOp(domain.FieldOperationStatusCompleted, domain.OperationTypeFertilization, -1),
		}, domain.OperationTypeSpraying, domain.MapStageInProgress, 3},
		{"două în lucru: cea începută ultima", []domain.MapStageOperation{
			stageOp(domain.FieldOperationStatusInProgress, domain.OperationTypeSpraying, -5),
			stageOp(domain.FieldOperationStatusInProgress, domain.OperationTypeIrrigation, -2),
		}, domain.OperationTypeIrrigation, domain.MapStageInProgress, 2},
	}
	for _, c := range cases {
		props := usecase.DeriveFieldStage(domain.MapWorkProperties{}, c.ops, mapNow)
		if props.StageStatus != c.wantStatus {
			t.Errorf("%s: stare %s, vreau %s", c.name, props.StageStatus, c.wantStatus)
		}
		if c.wantStage == "" {
			if props.Stage != nil || props.StageColor != nil || props.DaysInStage != nil {
				t.Errorf("%s: fără etapă, am %+v", c.name, props)
			}
			continue
		}
		if props.Stage == nil || *props.Stage != c.wantStage || props.StageLabel == nil || *props.StageLabel != c.wantStage.Label() {
			t.Errorf("%s: etapă %v, vreau %s", c.name, props.Stage, c.wantStage)
			continue
		}
		if props.StageColor == nil || *props.StageColor != usecase.StageColor(c.wantStage) {
			t.Errorf("%s: culoare %v", c.name, props.StageColor)
		}
		if props.DaysInStage == nil || *props.DaysInStage != c.wantDays {
			t.Errorf("%s: zile în etapă %v, vreau %d", c.name, props.DaysInStage, c.wantDays)
		}
	}
}

// Următoarea lucrare e cea planificată cel mai devreme, inclusiv una întârziată.
func TestDeriveFieldStage_NextPlannedWork(t *testing.T) {
	props := usecase.DeriveFieldStage(domain.MapWorkProperties{}, []domain.MapStageOperation{
		stageOp(domain.FieldOperationStatusCompleted, domain.OperationTypeSeeding, -10),
		stageOp(domain.FieldOperationStatusPlanned, domain.OperationTypeSpraying, 8),
		stageOp(domain.FieldOperationStatusPlanned, domain.OperationTypeFertilization, -1),
	}, mapNow)
	if props.NextWorkType == nil || *props.NextWorkType != domain.OperationTypeFertilization ||
		props.NextWorkLabel == nil || *props.NextWorkLabel != "Fertilizat" || !props.NextWorkDate.Equal(mapAt(-1)) {
		t.Errorf("următoarea lucrare: %v %v %v", props.NextWorkType, props.NextWorkLabel, props.NextWorkDate)
	}
}

func TestStageColor(t *testing.T) {
	seen := map[string]domain.OperationType{}
	unknown := usecase.StageColor("necunoscut")
	for _, stage := range domain.OperationTypes {
		color := usecase.StageColor(stage)
		if color == unknown {
			t.Errorf("lucrarea %s nu are culoare proprie", stage)
		}
		if other, ok := seen[color]; ok {
			t.Errorf("%s și %s au aceeași culoare %s", stage, other, color)
		}
		seen[color] = stage
	}
	if usecase.StageColor("necunoscut") == "" {
		t.Error("un tip necunoscut primește tot o culoare")
	}
}

func TestMapService_GetWorks(t *testing.T) {
	repo := &mapRepoMock{
		fields: []domain.MapField{mapField("a", 10), mapField("b", 5), mapField("c", 2.5), mapField("d", 1)},
		stageOps: []domain.MapStageOperation{
			{FieldID: "a", Status: domain.FieldOperationStatusInProgress, Type: domain.OperationTypeHarvesting, Date: mapAt(-1)},
			{FieldID: "b", Status: domain.FieldOperationStatusCompleted, Type: domain.OperationTypeHarvesting, Date: mapAt(-4)},
			{FieldID: "c", Status: domain.FieldOperationStatusCompleted, Type: domain.OperationTypeSeeding, Date: mapAt(-9)},
			{FieldID: "d", Status: domain.FieldOperationStatusPlanned, Type: domain.OperationTypeSeeding, Date: mapAt(2)},
		},
	}
	svc := usecase.NewMapService(repo, &cropRepoMock{}).WithClock(func() time.Time { return mapNow })

	res, err := svc.GetWorks()
	if err != nil {
		t.Fatal(err)
	}
	if res.Type != "FeatureCollection" || len(res.Features) != 4 || res.Features[0].Type != "Feature" {
		t.Fatalf("FeatureCollection invalid: %+v", res)
	}
	// legenda: doar lucrările de pe hartă, în ordinea sezonului (semănat înaintea recoltatului),
	// fiecare cu grupa ei; terenul doar cu lucrare planificată nu intră în legendă
	if len(res.Summary) != 2 {
		t.Fatalf("legenda are doar lucrările prezente: %+v", res.Summary)
	}
	seeding, harvest := res.Summary[0], res.Summary[1]
	if seeding.Stage != domain.OperationTypeSeeding || seeding.FieldsCount != 1 || seeding.Group != domain.OperationGroupSeeding {
		t.Errorf("semănat: %+v", seeding)
	}
	if harvest.Stage != domain.OperationTypeHarvesting || harvest.FieldsCount != 2 || harvest.InProgressCount != 1 ||
		harvest.TotalAreaHa != 15 || harvest.Label != "Recoltat" || harvest.GroupLabel != "Recoltare" ||
		harvest.Color != usecase.StageColor(domain.OperationTypeHarvesting) {
		t.Errorf("recoltare: %+v", harvest)
	}
	// terenul doar cu lucrare planificată nu are încă etapă, dar are următoarea lucrare
	d := res.Features[3].Properties
	if d.Stage != nil || d.NextWorkType == nil || res.FieldsWithoutWorks != 1 || res.FieldsWithoutWorksAreaHa != 1 {
		t.Errorf("teren fără lucrări efectuate: %+v (fără lucrări: %d)", d, res.FieldsWithoutWorks)
	}
}

// T57, „Gata când”: un teren cosit și unul balotat au culori diferite și rânduri separate în
// legendă, ambele sub grupa Recoltare.
func TestMapService_GetWorks_MowingAndBalingSeparate(t *testing.T) {
	repo := &mapRepoMock{
		fields: []domain.MapField{mapField("a", 10), mapField("b", 5)},
		stageOps: []domain.MapStageOperation{
			{FieldID: "a", Status: domain.FieldOperationStatusCompleted, Type: domain.OperationTypeMowing, Date: mapAt(-2)},
			{FieldID: "b", Status: domain.FieldOperationStatusCompleted, Type: domain.OperationTypeBaling, Date: mapAt(-1)},
		},
	}
	res, err := usecase.NewMapService(repo, &cropRepoMock{}).WithClock(func() time.Time { return mapNow }).GetWorks()
	if err != nil {
		t.Fatal(err)
	}
	a, b := res.Features[0].Properties, res.Features[1].Properties
	if a.StageColor == nil || b.StageColor == nil || *a.StageColor == *b.StageColor {
		t.Errorf("cosit și balotat au culori diferite: %v / %v", a.StageColor, b.StageColor)
	}
	if len(res.Summary) != 2 || res.Summary[0].Label != "Cosit" || res.Summary[1].Label != "Balotat" ||
		res.Summary[0].GroupLabel != "Recoltare" || res.Summary[1].GroupLabel != "Recoltare" {
		t.Errorf("legenda: %+v", res.Summary)
	}
}

func TestMapService_GetFieldWorks(t *testing.T) {
	cost := 42.5
	repo := &mapRepoMock{
		fields: []domain.MapField{mapField("a", 10)},
		fieldWorks: []domain.MapFieldWork{
			{ID: 1, Resources: []domain.MapWorkResource{{ResourceName: "Motorină", Quantity: 30, Unit: "l", Cost: &cost}, {ResourceName: "Sămânță"}}},
			{ID: 2, Resources: []domain.MapWorkResource{}},
		},
	}
	svc := usecase.NewMapService(repo, &cropRepoMock{}).WithClock(func() time.Time { return mapNow })

	res, err := svc.GetFieldWorks("a", 0)
	if err != nil {
		t.Fatal(err)
	}
	if repo.gotLimit != 10 {
		t.Errorf("implicit ultimele 10 lucrări, am cerut %d", repo.gotLimit)
	}
	if res.FieldName != "Teren a" || res.Works[0].TotalCost != 42.5 || res.Works[1].TotalCost != 0 || res.TotalCost != 42.5 {
		t.Errorf("costuri: %+v", res)
	}
	if _, err := svc.GetFieldWorks("a", 500); err != nil || repo.gotLimit != 50 {
		t.Errorf("limita maximă e 50, am cerut %d (%v)", repo.gotLimit, err)
	}
	if _, err := svc.GetFieldWorks("x", 5); !errors.Is(err, usecase.ErrMapFieldNotFound) {
		t.Errorf("teren inexistent: %v", err)
	}
}
