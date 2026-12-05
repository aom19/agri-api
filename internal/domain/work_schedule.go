package domain

import (
	"math"
	"time"
)

// FarmTimeZone este fusul orar al fermei: zilele de lucru, „azi” și programul se socotesc în el.
const FarmTimeZone = "Europe/Chisinau"

// FarmLocation întoarce fusul orar al fermei (UTC dacă nu se poate încărca).
func FarmLocation() *time.Location {
	location, err := time.LoadLocation(FarmTimeZone)
	if err != nil {
		return time.UTC
	}
	return location
}

// DefaultWorkHoursPerDay și DefaultWorkDayStart sunt programul implicit, fără setări.
const (
	DefaultWorkHoursPerDay = 8.0
	DefaultWorkDayStart    = 7 * time.Hour
)

// WorkSchedule este programul unei zile de lucru (T60): ora de început (a fermei) și câte ore
// lucrează operatorul (al lui sau al fermei).
type WorkSchedule struct {
	DayStart    time.Duration
	HoursPerDay float64
	Location    *time.Location
}

// NewWorkSchedule face programul din ora de început „HH:MM[:SS]” și orele pe zi; valorile lipsă
// sau greșite devin cele implicite.
func NewWorkSchedule(dayStart string, hoursPerDay float64) WorkSchedule {
	schedule := WorkSchedule{DayStart: DefaultWorkDayStart, HoursPerDay: hoursPerDay, Location: FarmLocation()}
	if parsed, err := time.Parse("15:04:05", dayStart); err == nil {
		schedule.DayStart = time.Duration(parsed.Hour())*time.Hour + time.Duration(parsed.Minute())*time.Minute
	} else if parsed, err := time.Parse("15:04", dayStart); err == nil {
		schedule.DayStart = time.Duration(parsed.Hour())*time.Hour + time.Duration(parsed.Minute())*time.Minute
	}
	if schedule.HoursPerDay <= 0 {
		schedule.HoursPerDay = DefaultWorkHoursPerDay
	}
	return schedule
}

func (s WorkSchedule) location() *time.Location {
	if s.Location == nil {
		return FarmLocation()
	}
	return s.Location
}

func (s WorkSchedule) dayLength() time.Duration {
	return time.Duration(s.HoursPerDay * float64(time.Hour))
}

// DayWindow este programul zilei în care cade momentul dat: [început, sfârșit).
func (s WorkSchedule) DayWindow(at time.Time) (time.Time, time.Time) {
	local := at.In(s.location())
	midnight := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, s.location())
	start := midnight.Add(s.DayStart)
	return start, start.Add(s.dayLength())
}

// PlannedHours este timpul de lucru estimat din intervalul planificat: într-o singură zi, toată
// durata; pe mai multe zile, doar orele din programul fiecărei zile (fără nopți).
func (s WorkSchedule) PlannedHours(start, end time.Time) float64 {
	if !end.After(start) {
		return 0
	}
	if s.PlannedDays(start, end) == 1 {
		return roundHours(end.Sub(start).Hours())
	}
	var total time.Duration
	for day := start; ; day = day.AddDate(0, 0, 1) {
		windowStart, windowEnd := s.DayWindow(day)
		if !windowStart.Before(end) {
			break
		}
		from, to := maxTime(start, windowStart), minTime(end, windowEnd)
		if to.After(from) {
			total += to.Sub(from)
		}
	}
	return roundHours(total.Hours())
}

// PlannedDays este numărul de zile calendaristice (ale fermei) atinse de interval.
func (s WorkSchedule) PlannedDays(start, end time.Time) int {
	if !end.After(start) {
		return 1
	}
	first := start.In(s.location())
	// sfârșitul e exclusiv: o lucrare până la miezul nopții nu ține și ziua următoare
	last := end.Add(-time.Nanosecond).In(s.location())
	a := time.Date(first.Year(), first.Month(), first.Day(), 0, 0, 0, 0, time.UTC)
	b := time.Date(last.Year(), last.Month(), last.Day(), 0, 0, 0, 0, time.UTC)
	return int(b.Sub(a).Hours()/24) + 1
}

// IsMultiDay spune dacă planificarea cere mai multe zile de lucru: intervalul trece de o zi sau
// timpul estimat depășește programul operatorului.
func (s WorkSchedule) IsMultiDay(start, end time.Time) bool {
	return s.PlannedDays(start, end) > 1 || s.PlannedHours(start, end) > s.HoursPerDay+1e-9
}

// AutoCloseAt este momentul în care o zi de lucru uitată deschisă se închide: sfârșitul
// programului zilei în care a început; începută după program, chiar momentul pornirii. Dacă
// lucrarea e planificată să se termine mai târziu în aceeași zi (ex. 07:00–22:00 cu program de
// 8 h), ziua ține până la sfârșitul planificării.
func (s WorkSchedule) AutoCloseAt(sessionStart time.Time, plannedEnd *time.Time) time.Time {
	_, end := s.DayWindow(sessionStart)
	closeAt := maxTime(end, sessionStart)
	if plannedEnd != nil && plannedEnd.After(closeAt) && s.sameDay(*plannedEnd, sessionStart) {
		return *plannedEnd
	}
	return closeAt
}

// sameDay spune dacă momentul a cade în aceeași zi a fermei cu b; miezul nopții care încheie
// ziua lui b se socotește tot în ea (planificare „până la 24:00”).
func (s WorkSchedule) sameDay(a, b time.Time) bool {
	day := b.In(s.location())
	midnight := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, s.location())
	return !a.Before(midnight) && !a.After(midnight.AddDate(0, 0, 1))
}

func roundHours(hours float64) float64 {
	return math.Round(hours*100) / 100
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

// WorkSession este o zi de lucru pe o lucrare (T60): de la „Încep lucrul” la „Opresc pentru azi”
// sau „Am terminat”. ProgressPercent e cât e gata din lucrare la sfârșitul zilei.
type WorkSession struct {
	ID               int64      `json:"id"`
	FieldOperationID int64      `json:"field_operation_id"`
	StartedAt        time.Time  `json:"started_at"`
	EndedAt          *time.Time `json:"ended_at,omitempty"`
	Hours            float64    `json:"hours"`
	ProgressPercent  *int       `json:"progress_percent,omitempty"`
	// AutoClosed: închisă singură la sfârșitul programului; NeedsReview: orele sunt de verificat.
	AutoClosed    bool    `json:"auto_closed"`
	NeedsReview   bool    `json:"needs_review"`
	StartedByName *string `json:"started_by_name,omitempty"`
	EndedByName   *string `json:"ended_by_name,omitempty"`
}

// OpenWorkSession este o zi de lucru încă deschisă, cu programul operatorului principal, pentru
// închiderea automată.
type OpenWorkSession struct {
	ID               int64
	FieldOperationID int64
	StartedAt        time.Time
	OperatorID       *int64
	Schedule         WorkSchedule
	// PlannedEnd este sfârșitul planificat al lucrării; prelungește ziua dacă e mai târziu în ea.
	PlannedEnd *time.Time
}

// CloseAt este momentul în care ziua, uitată deschisă, se închide singură.
func (s OpenWorkSession) CloseAt() time.Time {
	return s.Schedule.AutoCloseAt(s.StartedAt, s.PlannedEnd)
}
