package usecase

import (
	"fmt"
	"time"

	"agri-api/internal/domain"
)

// FakeClock întoarce un ceas care pornește de la momentul dat și merge mai departe în ritmul real
// (T72, doar în dezvoltare: FAKE_NOW). Acceptă RFC3339 sau „2006-01-02T15:04” în ora fermei.
func FakeClock(value string) (func() time.Time, error) {
	start, err := time.Parse(time.RFC3339, value)
	if err != nil {
		start, err = time.ParseInLocation("2006-01-02T15:04", value, domain.FarmLocation())
	}
	if err != nil {
		return nil, fmt.Errorf("FAKE_NOW %q: folosește 2026-11-16T17:30 sau RFC3339", value)
	}
	realStart := time.Now()
	return func() time.Time { return start.Add(time.Since(realStart)) }, nil
}
