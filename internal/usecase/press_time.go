package usecase

import (
	"time"
)

// MaxPressDelay: cât de veche poate fi apăsarea unui buton trimisă mai târziu de pe telefon (T71).
// Peste atât, ziua se introduce de manager („Adaugă o zi trecută”, T72).
const MaxPressDelay = 72 * time.Hour

// pressClockSkew: ceasul telefonului poate fi puțin înaintea serverului.
const pressClockSkew = 5 * time.Minute

// pressTime întoarce momentul real al apăsării: cel trimis de telefon (acțiune păstrată fără semnal
// și trimisă la reconectare) sau, fără el, acum. Refuză un moment din viitor sau prea vechi.
func pressTime(at *time.Time, now time.Time) (time.Time, error) {
	if at == nil || at.IsZero() {
		return now, nil
	}
	if at.After(now.Add(pressClockSkew)) {
		return time.Time{}, &WorkSessionError{"Ora apăsării e în viitor; verifică ceasul telefonului"}
	}
	if at.Before(now.Add(-MaxPressDelay)) {
		return time.Time{}, &WorkSessionError{"Apăsarea e mai veche de 3 zile; cere managerului să introducă ziua de lucru"}
	}
	if at.After(now) {
		return now, nil
	}
	return *at, nil
}
