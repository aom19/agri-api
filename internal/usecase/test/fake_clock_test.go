package usecase_test

import (
	"testing"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/usecase"
)

func TestFakeClock(t *testing.T) {
	clock, err := usecase.FakeClock("2026-11-16T17:30")
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 11, 16, 17, 30, 0, 0, domain.FarmLocation())
	if got := clock(); got.Before(want) || got.Sub(want) > time.Minute {
		t.Errorf("ora simulată pornește de la FAKE_NOW, în ora fermei: %v", got)
	}
	if _, err := usecase.FakeClock("2026-11-16T15:30:00Z"); err != nil {
		t.Errorf("RFC3339: %v", err)
	}
	if _, err := usecase.FakeClock("mâine"); err == nil {
		t.Error("o valoare greșită e refuzată")
	}
}
