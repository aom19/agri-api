package repository

import (
	"agri-api/internal/domain"
	"errors"
)

var (
	// ErrRoleInUse: rolul are conturi, deci nu se șterge.
	ErrRoleInUse = errors.New("rolul e folosit de cel puțin un cont, activ sau dezactivat; dă-le întâi alt rol din Utilizatori")
	// ErrRoleHasOpenWork: conturile rolului sunt în echipajele unor lucrări neterminate.
	ErrRoleHasOpenWork = errors.New("conturi cu acest rol sunt puse pe lucrări neterminate; termină lucrările sau schimbă echipajele, apoi dă rolului acces la toate datele")
)

type RoleRepository interface {
	GetAll() ([]domain.Role, error)
	GetByID(id int64) (*domain.Role, error)
	GetByCode(code string) (*domain.Role, error)
	GetPermissions(roleID int64) ([]domain.Permission, error)
	// Create salvează rolul cu permisiunile lui (după nume) și îi completează ID-ul.
	Create(role *domain.Role, permissions []string) error
	// Update schimbă rolul și îi înlocuiește permisiunile.
	Update(role *domain.Role, permissions []string) error
	// Delete șterge rolul; ErrRoleInUse dacă are conturi.
	Delete(id int64) error
}

// RoleAccess este răspunsul verificării unei cereri: are voie și ce date vede.
type RoleAccess struct {
	Allowed   bool
	DataScope domain.DataScope
}

type PermissionRepository interface {
	GetAllPermissions() ([]domain.Permission, error)
	GetPermissionByID(id int64) (*domain.Permission, error)
	// Access este apelat de RequirePermission la fiecare cerere, deci o schimbare a rolului se aplică imediat.
	Access(roleID int64, permissionName string) (RoleAccess, error)
	HasPermission(roleID int64, permissionName string) (bool, error)
}
