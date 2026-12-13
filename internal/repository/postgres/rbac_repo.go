package postgres

import (
	"agri-api/internal/domain"
	"agri-api/internal/repository"
	"database/sql"
	"errors"

	"github.com/lib/pq"
)

type RBACRepo struct {
	db *sql.DB
}

func NewRBACRepo(db *sql.DB) *RBACRepo {
	return &RBACRepo{db: db}
}

// ─── Role ────────────────────────────────────────────────────────────────────

const roleSelect = `
	SELECT r.id, r.code, r.name, r.description, r.data_scope, r.created_at,
	       (SELECT COUNT(*) FROM users u WHERE u.role_id = r.id)
	FROM roles r`

func scanRole(row interface{ Scan(...interface{}) error }) (*domain.Role, error) {
	var role domain.Role
	if err := row.Scan(&role.ID, &role.Code, &role.Name, &role.Description, &role.DataScope, &role.CreatedAt, &role.UserCount); err != nil {
		return nil, err
	}
	role.MarkSystem()
	return &role, nil
}

func (r *RBACRepo) GetAll() ([]domain.Role, error) {
	rows, err := r.db.Query(roleSelect + ` ORDER BY r.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var roles []domain.Role
	for rows.Next() {
		role, err := scanRole(rows)
		if err != nil {
			return nil, err
		}
		roles = append(roles, *role)
	}
	return roles, rows.Err()
}

func (r *RBACRepo) getRole(where string, value interface{}) (*domain.Role, error) {
	role, err := scanRole(r.db.QueryRow(roleSelect+where, value))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return role, err
}

func (r *RBACRepo) GetByID(id int64) (*domain.Role, error) {
	return r.getRole(` WHERE r.id = $1`, id)
}

func (r *RBACRepo) GetByCode(code string) (*domain.Role, error) {
	return r.getRole(` WHERE r.code = $1`, code)
}

// setRolePermissions înlocuiește permisiunile rolului. Un nume care nu există în tabelă e o greșeală,
// nu o permisiune de ignorat.
func setRolePermissions(tx *sql.Tx, roleID int64, names []string) error {
	if _, err := tx.Exec(`DELETE FROM role_permissions WHERE role_id = $1`, roleID); err != nil {
		return err
	}
	result, err := tx.Exec(`
		INSERT INTO role_permissions (role_id, permission_id)
		SELECT $1, id FROM permissions WHERE name = ANY($2)`, roleID, pq.Array(names))
	if err != nil {
		return err
	}
	inserted, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if int(inserted) != len(names) {
		return repository.ErrForeignKeyViolation
	}
	return nil
}

func roleWriteError(err error) error {
	var pqErr *pq.Error
	if errors.As(err, &pqErr) && pqErr.Code == "23505" {
		return repository.ErrDuplicateEntry
	}
	return err
}

func (r *RBACRepo) Create(role *domain.Role, permissions []string) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := tx.QueryRow(`
		INSERT INTO roles (code, name, description, data_scope) VALUES ($1, $2, $3, $4)
		RETURNING id, created_at`, role.Code, role.Name, role.Description, role.DataScope,
	).Scan(&role.ID, &role.CreatedAt); err != nil {
		return roleWriteError(err)
	}
	if err := setRolePermissions(tx, role.ID, permissions); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *RBACRepo) Update(role *domain.Role, permissions []string) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var current domain.DataScope
	if err := tx.QueryRow(`SELECT data_scope FROM roles WHERE id = $1 FOR UPDATE`, role.ID).Scan(&current); err != nil {
		return err
	}
	// cine vede toate datele nu mai poate fi în echipaje, deci întâi se eliberează lucrările
	if current == domain.DataScopeOwn && role.DataScope == domain.DataScopeAll {
		var busy bool
		if err := tx.QueryRow(`
			SELECT EXISTS (
				SELECT 1 FROM field_operation_crews c
				JOIN field_operations fo ON fo.id = c.field_operation_id
				JOIN users u ON u.id = c.operator_id
				WHERE u.role_id = $1 AND fo.status IN ('planned', 'in_progress'))`, role.ID).Scan(&busy); err != nil {
			return err
		}
		if busy {
			return repository.ErrRoleHasOpenWork
		}
	}
	if _, err := tx.Exec(`UPDATE roles SET name = $1, description = $2, data_scope = $3 WHERE id = $4`,
		role.Name, role.Description, role.DataScope, role.ID); err != nil {
		return roleWriteError(err)
	}
	if err := setRolePermissions(tx, role.ID, permissions); err != nil {
		return err
	}
	return tx.Commit()
}

// Delete șterge rolul doar dacă nu are conturi: altfel ele ar rămâne fără rol (ON DELETE SET NULL).
// Blocarea rolului ține pe loc un cont care l-ar primi în aceeași clipă.
func (r *RBACRepo) Delete(id int64) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`SELECT 1 FROM roles WHERE id = $1 FOR UPDATE`, id); err != nil {
		return err
	}
	var used bool
	if err := tx.QueryRow(`SELECT EXISTS (SELECT 1 FROM users WHERE role_id = $1)`, id).Scan(&used); err != nil {
		return err
	}
	if used {
		return repository.ErrRoleInUse
	}
	if _, err := tx.Exec(`DELETE FROM roles WHERE id = $1`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// GetPermissions returnează toate permisiunile asociate unui rol
func (r *RBACRepo) GetPermissions(roleID int64) ([]domain.Permission, error) {
	rows, err := r.db.Query(`
		SELECT p.id, p.name, p.description
		FROM permissions p
		JOIN role_permissions rp ON rp.permission_id = p.id
		WHERE rp.role_id = $1
		ORDER BY p.name`, roleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var perms []domain.Permission
	for rows.Next() {
		var p domain.Permission
		if err := rows.Scan(&p.ID, &p.Name, &p.Description); err != nil {
			return nil, err
		}
		p.Describe()
		perms = append(perms, p)
	}
	return perms, nil
}

// ─── Permission ──────────────────────────────────────────────────────────────

func (r *RBACRepo) GetAllPermissions() ([]domain.Permission, error) {
	rows, err := r.db.Query(`SELECT id, name, description FROM permissions ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var perms []domain.Permission
	for rows.Next() {
		var p domain.Permission
		if err := rows.Scan(&p.ID, &p.Name, &p.Description); err != nil {
			return nil, err
		}
		p.Describe()
		perms = append(perms, p)
	}
	return perms, nil
}

func (r *RBACRepo) GetPermissionByID(id int64) (*domain.Permission, error) {
	var p domain.Permission
	err := r.db.QueryRow(
		`SELECT id, name, description FROM permissions WHERE id = $1`, id,
	).Scan(&p.ID, &p.Name, &p.Description)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	p.Describe()
	return &p, err
}

// Access este query-ul apelat de RequirePermission la fiecare cerere. Un rol care nu mai există nu are
// voie nimic.
func (r *RBACRepo) Access(roleID int64, permissionName string) (repository.RoleAccess, error) {
	var access repository.RoleAccess
	err := r.db.QueryRow(`
		SELECT r.data_scope, EXISTS (
			SELECT 1
			FROM role_permissions rp
			JOIN permissions p ON p.id = rp.permission_id
			WHERE rp.role_id = r.id AND p.name = $2
		)
		FROM roles r WHERE r.id = $1`, roleID, permissionName,
	).Scan(&access.DataScope, &access.Allowed)
	if err == sql.ErrNoRows {
		return repository.RoleAccess{DataScope: domain.DataScopeOwn}, nil
	}
	return access, err
}

func (r *RBACRepo) HasPermission(roleID int64, permissionName string) (bool, error) {
	access, err := r.Access(roleID, permissionName)
	return access.Allowed, err
}
