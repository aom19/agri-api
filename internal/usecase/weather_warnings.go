package usecase

import (
	"context"
	"time"

	"agri-api/internal/domain"
)

// WeatherPlanRepository dă lucrările planificate cu pragurile de vreme ale template-ului.
type WeatherPlanRepository interface {
	ListWeatherPlans(from, to time.Time) ([]domain.WeatherPlan, error)
}

// WeatherWarningService compară zilele planificate ale lucrărilor cu prognoza fermei (T80).
type WeatherWarningService struct {
	weather  *WeatherService
	plans    WeatherPlanRepository
	location func() (WeatherLocation, error)
}

func NewWeatherWarningService(weather *WeatherService, plans WeatherPlanRepository, location func() (WeatherLocation, error)) *WeatherWarningService {
	return &WeatherWarningService{weather: weather, plans: plans, location: location}
}

// Forecast întoarce prognoza pentru locația fermei din setări (Cantemir dacă setările lipsesc).
func (s *WeatherWarningService) Forecast(ctx context.Context) (domain.WeatherForecast, error) {
	location := WeatherLocation{Latitude: defaultWeatherLatitude, Longitude: defaultWeatherLongitude, Name: "Cantemir"}
	if s.location != nil {
		if farm, err := s.location(); err == nil {
			location = farm
		}
	}
	return s.weather.GetForecastFor(ctx, location)
}

// Warnings întoarce lucrările cu zile planificate nepotrivite în orizontul prognozei.
func (s *WeatherWarningService) Warnings(ctx context.Context) ([]domain.FieldOperationWeatherWarning, error) {
	forecast, err := s.Forecast(ctx)
	if err != nil {
		return nil, err
	}
	if len(forecast.Days) == 0 {
		return []domain.FieldOperationWeatherWarning{}, nil
	}
	zone := farmZone()
	from, errFrom := time.ParseInLocation(time.DateOnly, forecast.Days[0].Date, zone)
	to, errTo := time.ParseInLocation(time.DateOnly, forecast.Days[len(forecast.Days)-1].Date, zone)
	if errFrom != nil || errTo != nil {
		return []domain.FieldOperationWeatherWarning{}, nil
	}
	plans, err := s.plans.ListWeatherPlans(from, to.AddDate(0, 0, 1))
	if err != nil {
		return nil, err
	}
	return WeatherWarnings(plans, forecast, zone), nil
}

// WeatherWarnings verifică fiecare zi a fiecărei lucrări (de la începutul la sfârșitul planificat,
// în ora fermei) cu pragurile template-ului; zilele fără prognoză nu dau avertisment.
func WeatherWarnings(plans []domain.WeatherPlan, forecast domain.WeatherForecast, zone *time.Location) []domain.FieldOperationWeatherWarning {
	byDate := make(map[string]domain.ForecastDay, len(forecast.Days))
	for _, day := range forecast.Days {
		byDate[day.Date] = day
	}
	warnings := []domain.FieldOperationWeatherWarning{}
	for _, plan := range plans {
		start := plan.PlannedStartAt.In(zone)
		end := start
		if plan.PlannedEndAt != nil && plan.PlannedEndAt.After(start) {
			end = plan.PlannedEndAt.In(zone)
		}
		var days []domain.WeatherWarningDay
		for day := dateOnly(start); !day.After(dateOnly(end)); day = day.AddDate(0, 0, 1) {
			forecastDay, ok := byDate[day.Format(time.DateOnly)]
			if !ok {
				continue
			}
			if reasons := plan.Limits.Exceeded(forecastDay); len(reasons) > 0 {
				days = append(days, domain.WeatherWarningDay{Date: forecastDay.Date, Condition: forecastDay.Condition,
					Icon: forecastDay.Icon, Reasons: reasons})
			}
		}
		if len(days) > 0 {
			warnings = append(warnings, domain.FieldOperationWeatherWarning{FieldOperationID: plan.FieldOperationID, Days: days})
		}
	}
	return warnings
}

func dateOnly(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

func farmZone() *time.Location {
	zone, err := time.LoadLocation("Europe/Chisinau")
	if err != nil {
		return time.UTC
	}
	return zone
}
