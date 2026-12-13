package usecase

import (
	"agri-api/internal/auth"
	"agri-api/internal/domain"
	"agri-api/internal/repository"
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
)

type RBACService struct {
	roles       repository.RoleRepository
	permissions repository.PermissionRepository
	users       repository.UserRepository
	jwtService  *auth.JWTService
	refreshRepo *auth.Repo
	blacklist   *auth.Blacklist
	live        LiveConnections
}

// WithLiveConnections închide conexiunile live ale contului căruia i se schimbă rolul (T115).
func (s *RBACService) WithLiveConnections(live LiveConnections) *RBACService {
	s.live = live
	return s
}

func NewRBACService(
	roles repository.RoleRepository,
	permissions repository.PermissionRepository,
	users repository.UserRepository,
	jwt *auth.JWTService,
	refreshRepo *auth.Repo,
	blacklist *auth.Blacklist,
) *RBACService {
	return &RBACService{
		roles:       roles,
		permissions: permissions,
		users:       users,
		jwtService:  jwt,
		refreshRepo: refreshRepo,
		blacklist:   blacklist,
	}
}

// ─── Roles ────────────────────────────────────────────────────────────────────

// Erorile de mai jos ajung la utilizator ca atare.
var (
	ErrRoleNotFound = errors.New("rolul nu există")
	ErrRoleLocked   = errors.New("rolul de administrator are mereu acces la tot și nu se modifică")
	ErrRoleSystem   = errors.New("rolurile de bază nu se șterg; le poți schimba permisiunile")
)

// RoleInputError este o greșeală din datele trimise pentru un rol.
type RoleInputError struct{ Message string }

func (e *RoleInputError) Error() string { return e.Message }

func (s *RBACService) GetAllRoles() ([]domain.Role, error) {
	return s.roles.GetAll()
}

func (s *RBACService) GetRoleByID(id int64) (*domain.Role, error) {
	role, err := s.roles.GetByID(id)
	if err != nil {
		return nil, err
	}
	if role == nil {
		return nil, ErrRoleNotFound
	}
	return role, nil
}

const (
	maxRoleName        = 60
	maxRoleDescription = 300
)

// prepare verifică datele unui rol și întoarce permisiunile complete: scrierea aduce citirea, iar
// planificarea listele din care alege. current e rolul editat, nil la creare.
func (s *RBACService) prepare(input *domain.RoleInput, current *domain.Role) ([]string, error) {
	input.Name = strings.Join(strings.Fields(input.Name), " ")
	input.Description = strings.TrimSpace(input.Description)
	switch {
	case input.Name == "":
		return nil, &RoleInputError{"scrie numele rolului"}
	case utf8.RuneCountInString(input.Name) > maxRoleName:
		return nil, &RoleInputError{fmt.Sprintf("numele rolului are cel mult %d de caractere", maxRoleName)}
	case utf8.RuneCountInString(input.Description) > maxRoleDescription:
		return nil, &RoleInputError{fmt.Sprintf("descrierea are cel mult %d de caractere", maxRoleDescription)}
	case input.DataScope != domain.DataScopeOwn && input.DataScope != domain.DataScopeAll:
		return nil, &RoleInputError{"alege ce date vede rolul: doar ale lui sau toate"}
	case len(input.Permissions) == 0:
		return nil, &RoleInputError{"alege cel puțin o permisiune"}
	case current != nil && current.Code == domain.RoleOperator && input.DataScope != domain.DataScopeOwn:
		return nil, &RoleInputError{"rolul Operator vede doar lucrările lui; pentru acces la toate datele creează alt rol"}
	}

	roles, err := s.roles.GetAll()
	if err != nil {
		return nil, err
	}
	for _, role := range roles {
		if strings.EqualFold(role.Name, input.Name) && (current == nil || role.ID != current.ID) {
			return nil, &RoleInputError{"există deja un rol cu acest nume"}
		}
	}

	all, err := s.permissions.GetAllPermissions()
	if err != nil {
		return nil, err
	}
	known := make(map[string]domain.Permission, len(all))
	for _, permission := range all {
		known[permission.Name] = permission
	}
	names := domain.WithRequiredPermissions(input.Permissions)
	// întâi cele alese, ca mesajul să numească ce a bifat omul, nu o permisiune adăugată pe urmă
	for _, name := range append(append([]string(nil), input.Permissions...), names...) {
		permission, ok := known[name]
		switch {
		case !ok:
			return nil, &RoleInputError{fmt.Sprintf("permisiunea „%s” nu există", name)}
		case domain.IsAdminOnlyPermission(name):
			return nil, &RoleInputError{fmt.Sprintf("„%s” rămâne doar la administrator", permission.Description)}
		case !input.DataScope.AllowsPermission(name):
			return nil, &RoleInputError{fmt.Sprintf("„%s” arată datele întregii ferme, deci nu se potrivește cu un rol care vede doar lucrările lui", permission.Description)}
		}
	}
	return names, nil
}

func roleSaveError(err error) error {
	if errors.Is(err, repository.ErrDuplicateEntry) {
		return &RoleInputError{"există deja un rol cu acest nume"}
	}
	return err
}

// CreateRole creează un rol. Codul lui intern e generat și nu se schimbă la redenumire.
func (s *RBACService) CreateRole(input domain.RoleInput) (*domain.Role, error) {
	permissions, err := s.prepare(&input, nil)
	if err != nil {
		return nil, err
	}
	role := &domain.Role{
		Code: "rol_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12],
		Name: input.Name, Description: input.Description, DataScope: input.DataScope,
	}
	if err := s.roles.Create(role, permissions); err != nil {
		return nil, roleSaveError(err)
	}
	return s.GetRoleByID(role.ID)
}

// UpdateRole schimbă rolul. Permisiunile se verifică la fiecare cerere, deci conturile lui le au pe
// cele noi imediat, fără să se autentifice din nou.
func (s *RBACService) UpdateRole(id int64, input domain.RoleInput) (*domain.Role, error) {
	role, err := s.GetRoleByID(id)
	if err != nil {
		return nil, err
	}
	if role.Locked {
		return nil, ErrRoleLocked
	}
	permissions, err := s.prepare(&input, role)
	if err != nil {
		return nil, err
	}
	role.Name, role.Description, role.DataScope = input.Name, input.Description, input.DataScope
	if err := s.roles.Update(role, permissions); err != nil {
		return nil, roleSaveError(err)
	}
	return s.GetRoleByID(id)
}

// DeleteRole șterge un rol creat din aplicație, dacă nu îl are niciun cont.
func (s *RBACService) DeleteRole(id int64) (*domain.Role, error) {
	role, err := s.GetRoleByID(id)
	if err != nil {
		return nil, err
	}
	if role.System {
		return nil, ErrRoleSystem
	}
	return role, s.roles.Delete(id)
}

// ─── Permissions ──────────────────────────────────────────────────────────────

func (s *RBACService) GetAllPermissions() ([]domain.Permission, error) {
	return s.permissions.GetAllPermissions()
}

func (s *RBACService) GetPermissionByID(id int64) (*domain.Permission, error) {
	permission, err := s.permissions.GetPermissionByID(id)
	if err != nil {
		return nil, err
	}
	if permission == nil {
		return nil, errors.New("permission not found")
	}
	return permission, nil
}

func (s *RBACService) GetRolePermissions(roleID int64) ([]domain.Permission, error) {
	role, err := s.roles.GetByID(roleID)
	if err != nil {
		return nil, err
	}
	if role == nil {
		return nil, errors.New("role not found")
	}
	return s.roles.GetPermissions(roleID)
}

// ─── User role assignment ─────────────────────────────────────────────────────

// AssignRoleToUser schimbă rolul unui user și revocă toate sesiunile active ale
// acestuia (forțând re-login cu noul role_id în JWT).
func (s *RBACService) AssignRoleToUser(userID int64, roleID int64) error {
	role, err := s.roles.GetByID(roleID)
	if err != nil {
		return err
	}
	if role == nil {
		return errors.New("role not found")
	}

	if err := s.users.UpdateRole(userID, roleID); err != nil {
		return err
	}

	// Revocă toate sesiunile active — forțează re-login cu noul role_id
	oldJTIs, _ := s.refreshRepo.RevokeAllUserSessions(userID)
	for _, jti := range oldJTIs {
		_ = s.blacklist.Add(context.Background(), jti, s.jwtService.AccessTokenTTL())
	}
	if s.live != nil {
		s.live.CloseConnections(userID)
	}

	return nil
}
