package postgres_test

import (
	"testing"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/repository/postgres"
	"agri-api/internal/usecase"
)

// T80: pragurile de vreme se salvează pe template, iar lucrările planificate în zilele de ploaie
// sau de vânt peste prag primesc avertisment; cele fără prag, finalizate sau din afara prognozei, nu.
func TestWeatherLimits_PlannedOperationsInBadDays(t *testing.T) {
	db := requireDB(t)
	templates := usecase.NewOperationService(postgres.NewOperationTemplateRepo(db))
	two, fifteen, ten, twentyFive := 2.0, 15.0, 10.0, 25.0
	spray, err := templates.CreateTemplate(&domain.OperationTemplate{OperationType: domain.OperationTypeSpraying,
		Name: "Stropit T80", Unit: "ha", WeatherLimits: domain.WeatherLimits{MaxPrecipitationMM: &two, MaxWindKmh: &fifteen,
			MinTemperatureC: &ten, MaxTemperatureC: &twentyFive}})
	if err != nil {
		t.Fatal(err)
	}
	if spray.WeatherLimits.MaxWindKmh == nil || *spray.WeatherLimits.MaxWindKmh != 15 || *spray.WeatherLimits.MinTemperatureC != 10 {
		t.Fatalf("pragurile se citesc înapoi: %+v", spray.WeatherLimits)
	}
	wrong := 30.0
	if _, err := templates.UpdateTemplate(spray.ID, &domain.OperationTemplate{OperationType: domain.OperationTypeSpraying,
		Name: "Stropit T80", Unit: "ha", WeatherLimits: domain.WeatherLimits{MinTemperatureC: &wrong, MaxTemperatureC: &twentyFive}}); err == nil {
		t.Error("minima peste maximă e refuzată")
	}
	plain, err := templates.CreateTemplate(&domain.OperationTemplate{OperationType: domain.OperationTypeIrrigation, Name: "Irigat T80", Unit: "ha"})
	if err != nil || !plain.WeatherLimits.IsEmpty() {
		t.Fatalf("fără praguri: %v %+v", err, plain)
	}

	zone, _ := time.LoadLocation("Europe/Chisinau")
	day := func(n int, hour int) time.Time { return time.Date(2031, 5, 10+n, hour, 0, 0, 0, zone) }
	field := insertField(t, db, "Tarla T80")
	sprayID := spray.ID
	plainID := plain.ID
	threeDays := day(2, 18)
	multi := insertFieldOperation(t, db, fieldOperation{FieldID: field, TemplateID: &sprayID, Status: "planned",
		PlannedStart: day(0, 8), PlannedEnd: &threeDays, AreaPlannedHa: 10})
	calm := insertFieldOperation(t, db, fieldOperation{FieldID: field, TemplateID: &sprayID, Status: "planned",
		PlannedStart: day(3, 8), AreaPlannedHa: 10})
	insertFieldOperation(t, db, fieldOperation{FieldID: field, TemplateID: &plainID, Status: "planned", PlannedStart: day(1, 8), AreaPlannedHa: 10})
	insertFieldOperation(t, db, fieldOperation{FieldID: field, TemplateID: &sprayID, Status: "completed", PlannedStart: day(1, 8), AreaPlannedHa: 10})
	insertFieldOperation(t, db, fieldOperation{FieldID: field, TemplateID: &sprayID, Status: "planned", PlannedStart: day(30, 8), AreaPlannedHa: 10})

	plans, err := postgres.NewFieldOperationRepo(db).ListWeatherPlans(day(0, 0), day(4, 0))
	if err != nil {
		t.Fatal(err)
	}
	if len(plans) != 2 || plans[0].FieldOperationID != multi || plans[1].FieldOperationID != calm {
		t.Fatalf("doar lucrările planificate cu praguri din orizont: %+v", plans)
	}

	forecast := domain.WeatherForecast{Days: []domain.ForecastDay{
		{Date: "2031-05-10", PrecipitationMM: 0, WindMaxKmh: 10, TemperatureMinC: 9, TemperatureMaxC: 20},
		{Date: "2031-05-11", PrecipitationMM: 8.4, WindMaxKmh: 22, TemperatureMinC: 11, TemperatureMaxC: 18, Condition: "Ploaie"},
		{Date: "2031-05-12", PrecipitationMM: 0, WindMaxKmh: 8, TemperatureMinC: 15, TemperatureMaxC: 29},
		{Date: "2031-05-13", PrecipitationMM: 0, WindMaxKmh: 8, TemperatureMinC: 10, TemperatureMaxC: 22},
	}}
	warnings := usecase.WeatherWarnings(plans, forecast, zone)
	if len(warnings) != 1 || warnings[0].FieldOperationID != multi || len(warnings[0].Days) != 2 {
		t.Fatalf("lucrarea pe trei zile are două zile nepotrivite: %+v", warnings)
	}
	rainy := warnings[0].Days[0]
	if rainy.Date != "2031-05-11" || len(rainy.Reasons) != 2 || rainy.Reasons[0] != "Ploaie 8,4 mm (prag 2 mm)" {
		t.Errorf("ploaie și vânt peste prag: %+v", rainy)
	}
	if hot := warnings[0].Days[1]; hot.Reasons[0] != "Prea cald: maxima 29 °C (prag 25 °C)" {
		t.Errorf("prea cald: %+v", hot)
	}
}
