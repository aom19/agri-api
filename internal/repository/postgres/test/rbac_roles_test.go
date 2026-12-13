package postgres_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/repository"
	"agri-api/internal/repository/postgres"
)

// newRole creează un rol ca din pagina Roluri și îl șterge la sfârșitul testului.
func newRole(t *testing.T, repo *postgres.RBACRepo, name string, scope domain.DataScope, permissions ...string) *domain.Role {
	t.Helper()
	role := &domain.Role{Code: "rol_" + strings.ToLower(name), Name: name, DataScope: scope}
	if err := repo.Create(role, permissions); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := testDB.Exec(`UPDATE users SET role_id = (SELECT id FROM roles WHERE code = 'viewer') WHERE role_id = $1`, role.ID); err != nil {
			t.Error(err)
		}
		if _, err := testDB.Exec(`DELETE FROM roles WHERE id = $1`, role.ID); err != nil {
			t.Error(err)
		}
	})
	return role
}

// T148: un rol creat primește exact permisiunile și datele alese, iar cererile le văd imediat.
func TestRBACRepo_CreateUpdateDeleteRole(t *testing.T) {
	db := requireDB(t)
	repo := postgres.NewRBACRepo(db)
	role := newRole(t, repo, "Contabil", domain.DataScopeAll, "reports:read", "resources:read")

	access, err := repo.Access(role.ID, "reports:read")
	if err != nil || !access.Allowed || access.DataScope != domain.DataScopeAll {
		t.Errorf("rolul nou: %+v, %v", access, err)
	}
	if access, err := repo.Access(role.ID, "machines:read"); err != nil || access.Allowed {
		t.Errorf("ce nu e bifat nu e permis: %+v, %v", access, err)
	}

	role.Name, role.DataScope = "Contabil șef", domain.DataScopeOwn
	if err := repo.Update(role, []string{"machines:read"}); err != nil {
		t.Fatal(err)
	}
	saved, err := repo.GetByID(role.ID)
	if err != nil || saved.Name != "Contabil șef" || saved.DataScope != domain.DataScopeOwn || saved.System || saved.Locked {
		t.Errorf("după editare: %+v, %v", saved, err)
	}
	if got := rolePermissions(t, db, role.Code); !reflect.DeepEqual(got, []string{"machines:read"}) {
		t.Errorf("permisiunile se înlocuiesc: %v", got)
	}

	// o permisiune inexistentă anulează toată salvarea
	if err := repo.Update(role, []string{"fields:read", "nu:exista"}); !errors.Is(err, repository.ErrForeignKeyViolation) {
		t.Errorf("permisiune inexistentă: %v", err)
	}
	if got := rolePermissions(t, db, role.Code); !reflect.DeepEqual(got, []string{"machines:read"}) {
		t.Errorf("salvarea eșuată nu lasă urme: %v", got)
	}

	// și un cont dezactivat ține rolul: altfel ar rămâne fără rol
	user := insertID(t, db, `INSERT INTO users (email, password_hash, role_id, deleted_at) VALUES ('c@test.ro', '!', $1, NOW()) RETURNING id`, role.ID)
	if err := repo.Delete(role.ID); !errors.Is(err, repository.ErrRoleInUse) {
		t.Errorf("rol folosit: %v", err)
	}
	if saved, err := repo.GetByID(role.ID); err != nil || saved == nil || saved.UserCount != 1 {
		t.Errorf("rolul folosit rămâne: %+v, %v", saved, err)
	}
	if _, err := db.Exec(`DELETE FROM users WHERE id = $1`, user); err != nil {
		t.Fatal(err)
	}
	if err := repo.Delete(role.ID); err != nil {
		t.Errorf("rol nefolosit: %v", err)
	}
	if access, err := repo.Access(role.ID, "machines:read"); err != nil || access.Allowed || access.DataScope != domain.DataScopeOwn {
		t.Errorf("rolul șters nu are voie nimic: %+v, %v", access, err)
	}
}

// T148: cine vede doar lucrările lui lucrează pe teren, orice nume ar avea rolul.
func TestRBACRepo_OwnScopeRoleWorksLikeOperator(t *testing.T) {
	db := requireDB(t)
	repo := postgres.NewRBACRepo(db)
	role := newRole(t, repo, "Mecanizator", domain.DataScopeOwn, "field_operations:execute", "field_operations:read")
	worker := insertOperator(t, db, "Vasile")
	if _, err := db.Exec(`UPDATE users SET role_id = $1 WHERE id = $2`, role.ID, worker); err != nil {
		t.Fatal(err)
	}

	works := postgres.NewFieldOperationRepo(db)
	if names, err := works.NonOperators([]int64{worker}); err != nil || len(names) != 0 {
		t.Errorf("mecanizatorul poate fi pus pe lucrări: %v, %v", names, err)
	}
	if operator, err := postgres.NewOperatorRepo(db).GetByID(worker); err != nil || operator == nil {
		t.Errorf("mecanizatorul apare la Operatori: %+v, %v", operator, err)
	}

	insertFieldOperation(t, db, fieldOperation{
		FieldID: insertField(t, db, "P1"), OperationType: "plowing", OperatorID: &worker, Status: "planned", PlannedStart: time.Now(),
	})
	role.DataScope = domain.DataScopeAll
	if err := repo.Update(role, []string{"field_operations:read"}); !errors.Is(err, repository.ErrRoleHasOpenWork) {
		t.Errorf("are o lucrare neterminată: %v", err)
	}
	if _, err := db.Exec(`UPDATE field_operations SET status = 'canceled'`); err != nil {
		t.Fatal(err)
	}
	if err := repo.Update(role, []string{"field_operations:read"}); err != nil {
		t.Fatal(err)
	}
	if names, err := works.NonOperators([]int64{worker}); err != nil || len(names) != 1 {
		t.Errorf("cu toate datele, nu mai intră în echipaje: %v, %v", names, err)
	}
}

// T148: notificările fermei ajung la cine planifică lucrările și vede toate datele.
func TestNotificationRepo_FarmAudience(t *testing.T) {
	db := requireDB(t)
	repo := postgres.NewRBACRepo(db)
	chief := newRole(t, repo, "Agronom", domain.DataScopeAll, "field_operations:read", "field_operations:write", "notifications:read")
	silent := newRole(t, repo, "Tacut", domain.DataScopeAll, "field_operations:read", "field_operations:write")
	reader := newRole(t, repo, "Cititor", domain.DataScopeAll, "field_operations:read", "notifications:read")

	ids := map[string]int64{}
	for _, code := range []string{"admin", "manager", "operator", "viewer", chief.Code, silent.Code, reader.Code} {
		ids[code] = insertID(t, db, `INSERT INTO users (email, password_hash, role_id) SELECT $1 || '@n.ro', '!', id FROM roles WHERE code = $1 RETURNING id`, code)
	}
	got, err := postgres.NewNotificationRepo(db).GetFarmAudienceUserIDs()
	if err != nil {
		t.Fatal(err)
	}
	audience := map[int64]bool{}
	for _, id := range got {
		audience[id] = true
	}
	want := map[int64]bool{ids["admin"]: true, ids["manager"]: true, ids[chief.Code]: true}
	if !reflect.DeepEqual(audience, want) {
		t.Errorf("primesc notificările: %v, așteptat %v (conturi %v)", audience, want, ids)
	}
}

// Regulile din domain vorbesc despre permisiuni care există; rolurile de bază le respectă.
func TestRBAC_PolicyMatchesDatabase(t *testing.T) {
	rbac := requireRBAC(t)
	known := map[string]bool{}
	for _, name := range rbac[""] {
		known[name] = true
	}
	for name := range known {
		for _, required := range domain.PermissionRequirements(name) {
			if !known[required] {
				t.Errorf("%q cere %q, care nu există", name, required)
			}
		}
	}
	for _, name := range []string{"users:write", "roles:write"} {
		if !known[name] || !domain.IsAdminOnlyPermission(name) {
			t.Errorf("%q trebuie să existe și să rămână la admin", name)
		}
	}
	scopes := map[string]domain.DataScope{"manager": domain.DataScopeAll, "operator": domain.DataScopeOwn, "viewer": domain.DataScopeAll}
	for code, scope := range scopes {
		if got := queryStrings(t, testDB, `SELECT data_scope FROM roles WHERE code = $1`, code); len(got) != 1 || got[0] != string(scope) {
			t.Errorf("%s vede %v, așteptat %s", code, got, scope)
		}
		if got := domain.WithRequiredPermissions(rbac[code]); !reflect.DeepEqual(got, rbac[code]) {
			t.Errorf("%s nu respectă dependențele: are %v, cu ele %v", code, rbac[code], got)
		}
		for _, name := range rbac[code] {
			if domain.IsAdminOnlyPermission(name) || !scope.AllowsPermission(name) {
				t.Errorf("%s nu poate avea %q", code, name)
			}
		}
	}
}
