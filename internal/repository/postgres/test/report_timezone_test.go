package postgres_test

import (
	"testing"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/repository/postgres"
	"agri-api/internal/usecase"
)

// T142: o lucrare de la 00:30 apare în ziua, săptămâna și luna ei, iarna (UTC+2) și vara (UTC+3),
// iar perioada aleasă începe și se termină la miezul nopții de la fermă.
func TestReports_DaysAreFarmDays(t *testing.T) {
	db := requireDB(t)
	service := usecase.NewReportService(postgres.NewReportRepo(db))
	weather := postgres.NewWeatherSnapshotRepo(db)

	for name, first := range map[string]time.Time{
		"iarna": time.Date(2031, 12, 1, 0, 0, 0, 0, domain.FarmLocation()),
		"vara":  time.Date(2031, 7, 1, 0, 0, 0, 0, domain.FarmLocation()),
	} {
		field := insertField(t, db, "Lot T142 "+name)
		day := func(n int) string { return first.AddDate(0, 0, n).Format("2006-01-02") }
		// 00:30 în prima zi a lunii, 23:30 în aceeași zi
		for _, at := range []time.Duration{30 * time.Minute, 23*time.Hour + 30*time.Minute} {
			insertFieldOperation(t, db, fieldOperation{FieldID: field, OperationType: "plowing", Status: "planned", PlannedStart: first.Add(at), AreaPlannedHa: 5})
			if _, err := db.Exec(`INSERT INTO weather_snapshots (field_id, latitude, longitude, observed_at, temperature_c) VALUES ($1, 47, 28, $2, 10)`, field, first.Add(at)); err != nil {
				t.Fatal(err)
			}
		}

		for _, c := range []struct {
			what, from, to string
			want           map[string]int
		}{
			{"zile", day(-1), day(1), map[string]int{day(-1): 0, day(0): 2, day(1): 0}},
			{"doar ziua ei", day(0), day(0), map[string]int{day(0): 2}},
			{"ziua dinainte", day(-1), day(-1), map[string]int{day(-1): 0}},
			{"ziua următoare", day(1), day(1), map[string]int{day(1): 0}},
		} {
			report, err := service.GetOperations(usecase.ReportQuery{From: c.from, To: c.to, FieldID: field})
			if err != nil {
				t.Fatal(err)
			}
			total := 0
			for _, bucket := range report.Timeline {
				if want, ok := c.want[bucket.Bucket]; !ok || bucket.Planned != want {
					t.Errorf("%s, %s: %s are %d lucrări, trebuia %d", name, c.what, bucket.Bucket, bucket.Planned, want)
				}
				total += bucket.Planned
			}
			if len(report.Timeline) != len(c.want) || total != report.Metrics.OperationsTotal {
				t.Errorf("%s, %s: graficul (%d) și indicatorii (%d) trebuie să coincidă: %+v", name, c.what, total, report.Metrics.OperationsTotal, report.Timeline)
			}
		}

		// la margine de lună, în luna ei
		months, err := service.GetOperations(usecase.ReportQuery{From: first.AddDate(0, -8, 0).Format("2006-01-02"), To: day(5), FieldID: field})
		if err != nil {
			t.Fatal(err)
		}
		last := months.Timeline[len(months.Timeline)-1]
		if months.Period.Granularity != "month" || last.Bucket != day(0) || last.Planned != 2 {
			t.Errorf("%s, pe luni: %+v", name, months.Timeline)
		}

		filter, _, err := service.ResolvePeriod(usecase.ReportQuery{From: day(-1), To: day(1), FieldID: field})
		if err != nil {
			t.Fatal(err)
		}
		days, err := weather.GetDailyAggregates(filter)
		if err != nil || len(days) != 1 || days[0].Day != day(0) || days[0].Samples != 2 {
			t.Errorf("%s: observațiile meteo stau în ziua lor: %v %+v", name, err, days)
		}
	}
}
