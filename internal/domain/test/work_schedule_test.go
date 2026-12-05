package domain_test

import (
	"testing"
	"time"

	"agri-api/internal/domain"
)

// T60: timpul estimat al unei lucrări din planificare, după programul operatorului.
func TestWorkSchedule(t *testing.T) {
	schedule := domain.NewWorkSchedule("07:00", 8)
	farm := schedule.Location
	at := func(d, h, m int) time.Time { return time.Date(2026, 11, d, h, m, 0, 0, farm) }

	cases := []struct {
		name       string
		start, end time.Time
		hours      float64
		days       int
		multiDay   bool
	}{
		{"o zi întreagă", at(2, 7, 0), at(2, 15, 0), 8, 1, false},
		{"jumătate de zi", at(2, 9, 0), at(2, 13, 30), 4.5, 1, false},
		{"12 h într-o zi depășesc programul", at(2, 7, 0), at(2, 19, 0), 12, 1, true},
		{"trei zile, fără nopți", at(2, 7, 0), at(4, 15, 0), 24, 3, true},
		{"începută la prânz, gata a doua zi", at(2, 12, 0), at(3, 11, 0), 7, 2, true},
		{"până la miezul nopții e tot o zi", at(2, 16, 0), at(3, 0, 0), 8, 1, false},
	}
	for _, c := range cases {
		if got := schedule.PlannedHours(c.start, c.end); got != c.hours {
			t.Errorf("%s: %v ore, vreau %v", c.name, got, c.hours)
		}
		if got := schedule.PlannedDays(c.start, c.end); got != c.days {
			t.Errorf("%s: %d zile, vreau %d", c.name, got, c.days)
		}
		if got := schedule.IsMultiDay(c.start, c.end); got != c.multiDay {
			t.Errorf("%s: pe mai multe zile %v, vreau %v", c.name, got, c.multiDay)
		}
	}

	// ziua uitată deschisă se închide la sfârșitul programului; începută după program, la pornire
	if got := schedule.AutoCloseAt(at(2, 8, 0), nil); !got.Equal(at(2, 15, 0)) {
		t.Errorf("închidere: %v", got)
	}
	if got := schedule.AutoCloseAt(at(2, 18, 0), nil); !got.Equal(at(2, 18, 0)) {
		t.Errorf("pornită după program: %v", got)
	}
	// planificată până seara în aceeași zi: ziua ține până la sfârșitul planificării
	if got := schedule.AutoCloseAt(at(2, 8, 0), ptrTime(at(2, 22, 0))); !got.Equal(at(2, 22, 0)) {
		t.Errorf("planificată până la 22:00: %v", got)
	}
	// planificată pe mai multe zile sau terminată mai devreme: programul zilei
	if got := schedule.AutoCloseAt(at(2, 8, 0), ptrTime(at(4, 15, 0))); !got.Equal(at(2, 15, 0)) {
		t.Errorf("pe mai multe zile: %v", got)
	}
	if got := schedule.AutoCloseAt(at(2, 8, 0), ptrTime(at(2, 12, 0))); !got.Equal(at(2, 15, 0)) {
		t.Errorf("planificată până la 12:00: %v", got)
	}

	// valori lipsă → programul implicit
	if fallback := domain.NewWorkSchedule("", 0); fallback.HoursPerDay != 8 || fallback.DayStart != 7*time.Hour {
		t.Errorf("implicit: %+v", fallback)
	}
	if late := domain.NewWorkSchedule("06:30:00", 10); late.DayStart != 6*time.Hour+30*time.Minute {
		t.Errorf("ora cu secunde: %+v", late)
	}
}

func ptrTime(t time.Time) *time.Time { return &t }
