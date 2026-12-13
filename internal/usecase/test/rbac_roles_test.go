package usecase_test

import (
	"errors"
	"strings"
	"testing"

	"agri-api/internal/domain"
	"agri-api/internal/repository"
	"agri-api/internal/usecase"
)

var allPermissionNames = []string{
	"crops:read", "dashboard:read", "field_operations:execute", "field_operations:read", "field_operations:write",
	"fields:read", "implements:read", "machines:read", "machines:write", "notifications:read", "operations:read",
	"operators:read", "reports:read", "roles:write", "users:write",
}

func rolesService() (*usecase.RBACService, *roleRepoMock) {
	roles := map[int64]*domain.Role{
		1:  {ID: 1, Code: "admin", Name: "Administrator", DataScope: domain.DataScopeAll},
		3:  {ID: 3, Code: "operator", Name: "Operator", DataScope: domain.DataScopeOwn},
		10: {ID: 10, Code: "rol_x", Name: "Contabil", DataScope: domain.DataScopeAll},
	}
	repo := &roleRepoMock{}
	repo.getAll = func() ([]domain.Role, error) {
		var all []domain.Role
		for _, role := range roles {
			all = append(all, *role)
		}
		return all, nil
	}
	repo.getByID = func(id int64) (*domain.Role, error) {
		role, ok := roles[id]
		if !ok {
			if repo.saved != nil && repo.saved.ID == id {
				role = repo.saved
			} else {
				return nil, nil
			}
		}
		found := *role
		found.MarkSystem()
		return &found, nil
	}
	perms := &permissionRepoMock{getAllPermissions: func() ([]domain.Permission, error) {
		var all []domain.Permission
		for i, name := range allPermissionNames {
			all = append(all, domain.Permission{ID: int64(i + 1), Name: name, Description: name})
		}
		return all, nil
	}}
	return usecase.NewRBACService(repo, perms, &userRepoMock{}, nil, nil, nil), repo
}

func TestRBACService_CreateRole(t *testing.T) {
	svc, repo := rolesService()
	role, err := svc.CreateRole(domain.RoleInput{
		Name: "  Șef   de fermă ", DataScope: domain.DataScopeAll, Permissions: []string{"field_operations:write", "machines:write"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if role.Name != "Șef de fermă" || role.System || role.Locked || !strings.HasPrefix(role.Code, "rol_") {
		t.Errorf("rolul creat: %+v", role)
	}
	// scrierea aduce citirea, planificarea aduce listele din care alege
	want := "crops:read,field_operations:read,field_operations:write,fields:read,implements:read,machines:read,machines:write,operations:read,operators:read"
	if got := strings.Join(repo.savedPerms, ","); got != want {
		t.Errorf("permisiuni:\n are      %s\n așteptat %s", got, want)
	}
}

func TestRBACService_RoleRules(t *testing.T) {
	ok := func() domain.RoleInput {
		return domain.RoleInput{Name: "Mecanizator", DataScope: domain.DataScopeOwn, Permissions: []string{"field_operations:execute"}}
	}
	for name, change := range map[string]func(*domain.RoleInput){
		"fără nume":                     func(in *domain.RoleInput) { in.Name = "  " },
		"nume prea lung":                func(in *domain.RoleInput) { in.Name = strings.Repeat("ă", 61) },
		"descriere prea lungă":          func(in *domain.RoleInput) { in.Description = strings.Repeat("a", 301) },
		"nume existent, alte majuscule": func(in *domain.RoleInput) { in.Name = "CONTABIL" },
		"fără date alese":               func(in *domain.RoleInput) { in.DataScope = "" },
		"fără permisiuni":               func(in *domain.RoleInput) { in.Permissions = nil },
		"permisiune inexistentă":        func(in *domain.RoleInput) { in.Permissions = []string{"stock.view"} },
		"doar la admin": func(in *domain.RoleInput) {
			in.DataScope = domain.DataScopeAll
			in.Permissions = []string{"users:write"}
		},
		"roluri, doar la admin": func(in *domain.RoleInput) {
			in.DataScope = domain.DataScopeAll
			in.Permissions = []string{"roles:write"}
		},
		"rapoartele fermei la un rol restrâns": func(in *domain.RoleInput) { in.Permissions = []string{"reports:read"} },
		"planificarea la un rol restrâns":      func(in *domain.RoleInput) { in.Permissions = []string{"field_operations:write"} },
	} {
		svc, repo := rolesService()
		input := ok()
		change(&input)
		var invalid *usecase.RoleInputError
		if _, err := svc.CreateRole(input); !errors.As(err, &invalid) || repo.saved != nil {
			t.Errorf("%s: %v, salvat %v", name, err, repo.saved)
		}
	}

	svc, repo := rolesService()
	if _, err := svc.CreateRole(ok()); err != nil {
		t.Fatalf("rolul corect: %v", err)
	}
	repo.writeErr = repository.ErrDuplicateEntry
	var invalid *usecase.RoleInputError
	if _, err := svc.CreateRole(ok()); !errors.As(err, &invalid) {
		t.Errorf("numele luat între timp: %v", err)
	}
}

func TestRBACService_UpdateAndDeleteRole(t *testing.T) {
	svc, repo := rolesService()
	input := domain.RoleInput{Name: "Contabil", DataScope: domain.DataScopeAll, Permissions: []string{"reports:read"}}

	if _, err := svc.UpdateRole(1, input); !errors.Is(err, usecase.ErrRoleLocked) {
		t.Errorf("adminul nu se modifică: %v", err)
	}
	if _, err := svc.UpdateRole(99, input); !errors.Is(err, usecase.ErrRoleNotFound) {
		t.Errorf("rol inexistent: %v", err)
	}
	// același nume ca înainte nu e un duplicat
	if _, err := svc.UpdateRole(10, input); err != nil || repo.saved.Code != "rol_x" {
		t.Errorf("editare: %v, %+v", err, repo.saved)
	}
	var invalid *usecase.RoleInputError
	if _, err := svc.UpdateRole(3, domain.RoleInput{Name: "Operator", DataScope: domain.DataScopeAll, Permissions: []string{"fields:read"}}); !errors.As(err, &invalid) {
		t.Errorf("operatorul rămâne cu lucrările lui: %v", err)
	}
	if _, err := svc.UpdateRole(3, domain.RoleInput{Name: "Operator", DataScope: domain.DataScopeOwn, Permissions: []string{"field_operations:execute", "fields:read"}}); err != nil {
		t.Errorf("permisiunile operatorului se pot schimba: %v", err)
	}

	for _, id := range []int64{1, 3} {
		if _, err := svc.DeleteRole(id); !errors.Is(err, usecase.ErrRoleSystem) {
			t.Errorf("rolul de bază %d nu se șterge: %v", id, err)
		}
	}
	if _, err := svc.DeleteRole(10); err != nil {
		t.Errorf("ștergere: %v", err)
	}
	repo.writeErr = repository.ErrRoleInUse
	if _, err := svc.DeleteRole(10); !errors.Is(err, repository.ErrRoleInUse) {
		t.Errorf("rol folosit: %v", err)
	}
}
