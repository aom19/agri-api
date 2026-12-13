package repository

import (
	"errors"

	"agri-api/internal/domain"
)

// ErrLastAdmin: modificarea ar lăsa aplicația fără niciun administrator care se poate conecta (T131).
var ErrLastAdmin = errors.New("este ultimul administrator activ: dă întâi rolul de administrator altui cont activ, cu e-mail confirmat")

type UserRepository interface {
	GetAll() ([]domain.User, error)
	// List: căutare (e-mail, rol) și paginare opțională.
	List(filter domain.ListFilter, page *domain.PageRequest) ([]domain.User, int, error)
	GetByEmail(email string) (*domain.User, error)
	// GetByPhone caută contul activ după numărul de telefon din profil, în orice formă scris
	// („+40 722 123 456”, „0722123456”); nil, nil dacă nu există (T68).
	GetByPhone(phone string) (*domain.User, error)
	// GetDisabledByEmail și GetDisabledByPhone caută doar conturile dezactivate, ca login-ul să poată
	// spune că un cont e dezactivat (T112); nil, nil dacă nu există.
	GetDisabledByEmail(email string) (*domain.User, error)
	GetDisabledByPhone(phone string) (*domain.User, error)
	GetByID(id int64) (*domain.User, error)
	Create(user *domain.User) error
	// Update, Delete, Disable și UpdateRole întorc ErrLastAdmin dacă ar lua ultimul administrator.
	Update(user *domain.User) error
	Delete(id int64) error
	Disable(id int64) error
	Enable(id int64) error
	MarkEmailConfirmed(id int64) error
	UpdatePassword(id int64, passwordHash string) error
	UpdateRole(userID int64, roleID int64) error
	// CountByRole numără conturile active cu rolul dat (după codul rolului).
	CountByRole(roleCode string) (int, error)
	SetMustChangePassword(id int64, value bool) error
	GetProfile(userID int64) (*domain.UserProfile, error)
	UpsertProfile(profile *domain.UserProfile) error
}
