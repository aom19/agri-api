package repository

import (
	"agri-api/internal/domain"
	"errors"
)

// ErrEmailTaken: adresa de e-mail aparține deja altui cont.
var ErrEmailTaken = errors.New("email already in use")

// ErrPhoneTaken: numărul de telefon aparține deja altui cont (cu el se face autentificarea, T68).
var ErrPhoneTaken = errors.New("phone already in use")

// OperatorRepository lucrează pe utilizatorii cu rolul `operator` (users + user_profiles).
type OperatorRepository interface {
	GetAll() ([]domain.Operator, error)
	// List: căutare (nume, telefon, e-mail) și paginare opțională.
	List(filter domain.ListFilter, page *domain.PageRequest) ([]domain.Operator, int, error)
	GetByID(id int64) (*domain.Operator, error)
	// Create creează contul (rol operator, fără parolă utilizabilă) și profilul, într-o tranzacție.
	Create(operator *domain.Operator) error
	// Update schimbă e-mailul contului și profilul.
	Update(id int64, operator *domain.Operator) error
	// SetActive activează sau dezactivează contul.
	SetActive(id int64, active bool) error
	// SetTemporaryPassword pune parola provizorie (hash), cerută schimbată la prima intrare (T68).
	// Sesiunile le închide serviciul: revocate aici, access token-urile lor n-ar mai fi găsite și
	// blocate (T130).
	SetTemporaryPassword(id int64, passwordHash string) error
}
