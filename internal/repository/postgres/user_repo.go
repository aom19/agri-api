package postgres

import (
	"agri-api/internal/domain"
	"agri-api/internal/repository"
	"database/sql"
)

type UserRepo struct {
	db *sql.DB
}

func NewUserRepo(db *sql.DB) *UserRepo {
	return &UserRepo{db: db}
}

func (r *UserRepo) GetAll() ([]domain.User, error) {
	users, _, err := r.List(domain.ListFilter{}, nil)
	return users, err
}

const userListSelect = `
		SELECT u.id, u.email, u.password_hash, u.email_confirmed, (u.deleted_at IS NOT NULL) AS disabled, u.must_change_password, u.role_id, COALESCE(ro.code, ''), COALESCE(ro.name, '')
		FROM users u
		LEFT JOIN roles ro ON ro.id = u.role_id
		WHERE TRUE`

func scanUserRow(rows *sql.Rows) (domain.User, error) {
	var u domain.User
	err := rows.Scan(&u.ID, &u.Email, &u.PasswordHash, &u.EmailConfirmed, &u.Disabled, &u.MustChangePassword, &u.RoleID, &u.RoleCode, &u.RoleName)
	return u, err
}

// List întoarce conturile (inclusiv cele dezactivate) filtrate după e-mail sau rol, ordonate după
// e-mail; cu page, doar pagina cerută și totalul.
func (r *UserRepo) List(filter domain.ListFilter, page *domain.PageRequest) ([]domain.User, int, error) {
	var args []interface{}
	query := userListSelect + textSearchClause(filter.Query, &args, "u.email", "ro.name", "ro.code")
	return listPage(r.db, query, args, "u.email, u.id", page, scanUserRow)
}

func (r *UserRepo) GetByEmail(email string) (*domain.User, error) {
	query := `
		SELECT u.id, u.email, u.password_hash, u.email_confirmed, u.must_change_password, u.role_id, COALESCE(ro.code, ''), COALESCE(ro.name, '')
		FROM users u
		LEFT JOIN roles ro ON ro.id = u.role_id
		WHERE LOWER(u.email) = $1 AND u.deleted_at IS NULL`
	var u domain.User
	err := r.db.QueryRow(query, domain.NormalizeEmail(email)).Scan(&u.ID, &u.Email, &u.PasswordHash, &u.EmailConfirmed, &u.MustChangePassword, &u.RoleID, &u.RoleCode, &u.RoleName)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return &u, err
}

func (r *UserRepo) GetByPhone(phone string) (*domain.User, error) {
	query := `
		SELECT u.id, u.email, u.password_hash, u.email_confirmed, u.must_change_password, u.role_id, COALESCE(ro.code, ''), COALESCE(ro.name, '')
		FROM users u
		JOIN user_profiles up ON up.user_id = u.id
		LEFT JOIN roles ro ON ro.id = u.role_id
		WHERE up.phone_key = phone_key($1) AND u.deleted_at IS NULL`
	var u domain.User
	err := r.db.QueryRow(query, phone).Scan(&u.ID, &u.Email, &u.PasswordHash, &u.EmailConfirmed, &u.MustChangePassword, &u.RoleID, &u.RoleCode, &u.RoleName)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return &u, err
}

// GetDisabledByEmail caută printre conturile dezactivate (T112).
func (r *UserRepo) GetDisabledByEmail(email string) (*domain.User, error) {
	return r.findDisabled(`LOWER(u.email) = $1`, domain.NormalizeEmail(email))
}

// GetDisabledByPhone caută printre conturile dezactivate (T112).
func (r *UserRepo) GetDisabledByPhone(phone string) (*domain.User, error) {
	return r.findDisabled(`u.id = (SELECT user_id FROM user_profiles WHERE phone_key = phone_key($1))`, phone)
}

// findDisabled citește doar ce îi trebuie login-ului ca să verifice parola.
func (r *UserRepo) findDisabled(condition, value string) (*domain.User, error) {
	u := domain.User{Disabled: true}
	err := r.db.QueryRow(`
		SELECT u.id, u.email, u.password_hash FROM users u
		WHERE u.deleted_at IS NOT NULL AND `+condition, value).Scan(&u.ID, &u.Email, &u.PasswordHash)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (r *UserRepo) GetByID(id int64) (*domain.User, error) {
	query := `
		SELECT u.id, u.email, u.password_hash, u.email_confirmed, u.must_change_password, u.role_id, COALESCE(ro.code, ''), COALESCE(ro.name, '')
		FROM users u
		LEFT JOIN roles ro ON ro.id = u.role_id
		WHERE u.id = $1 AND u.deleted_at IS NULL`
	var u domain.User
	err := r.db.QueryRow(query, id).Scan(&u.ID, &u.Email, &u.PasswordHash, &u.EmailConfirmed, &u.MustChangePassword, &u.RoleID, &u.RoleCode, &u.RoleName)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return &u, err
}

func (r *UserRepo) Create(user *domain.User) error {
	user.Email = domain.NormalizeEmail(user.Email)
	query := `
		INSERT INTO users (email, password_hash, role_id, email_confirmed, must_change_password)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id`
	return r.db.QueryRow(query, user.Email, user.PasswordHash, user.RoleID, user.EmailConfirmed, user.MustChangePassword).Scan(&user.ID)
}

func (r *UserRepo) CountByRole(roleCode string) (int, error) {
	var count int
	err := r.db.QueryRow(`
		SELECT COUNT(*)
		FROM users u
		JOIN roles ro ON ro.id = u.role_id
		WHERE ro.code = $1 AND u.deleted_at IS NULL`, roleCode).Scan(&count)
	return count, err
}

func (r *UserRepo) SetMustChangePassword(id int64, value bool) error {
	_, err := r.db.Exec(`UPDATE users SET must_change_password = $1, updated_at = NOW() WHERE id = $2`, value, id)
	return err
}

// keepingAdmin rulează o modificare de cont și o anulează dacă nu mai rămâne niciun administrator
// activ, cu e-mail confirmat (T131). Conturile de administrator se blochează întâi, în aceeași ordine:
// doi administratori care se dezactivează reciproc în aceeași clipă trec pe rând.
func (r *UserRepo) keepingAdmin(query string, args ...interface{}) error {
	const admins = `
		SELECT u.id FROM users u
		WHERE u.role_id = (SELECT id FROM roles WHERE code = 'admin') AND u.deleted_at IS NULL AND u.email_confirmed
		ORDER BY u.id`
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	count := func(query string) (int, error) {
		rows, err := tx.Query(query)
		if err != nil {
			return 0, err
		}
		defer rows.Close()
		total := 0
		for rows.Next() {
			total++
		}
		return total, rows.Err()
	}
	before, err := count(admins + ` FOR UPDATE`)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(query, args...); err != nil {
		return err
	}
	after, err := count(admins)
	if err != nil {
		return err
	}
	if before > 0 && after == 0 {
		return repository.ErrLastAdmin
	}
	return tx.Commit()
}

func (r *UserRepo) Update(user *domain.User) error {
	user.Email = domain.NormalizeEmail(user.Email)
	return r.keepingAdmin(
		`UPDATE users
		 SET email = $1, role_id = $2, email_confirmed = $3, updated_at = NOW()
		 WHERE id = $4 AND deleted_at IS NULL`,
		user.Email,
		user.RoleID,
		user.EmailConfirmed,
		user.ID,
	)
}

func (r *UserRepo) Delete(id int64) error {
	return r.Disable(id)
}

func (r *UserRepo) Disable(id int64) error {
	return r.keepingAdmin(`UPDATE users SET deleted_at = NOW(), updated_at = NOW() WHERE id = $1 AND deleted_at IS NULL`, id)
}

func (r *UserRepo) Enable(id int64) error {
	_, err := r.db.Exec(`UPDATE users SET deleted_at = NULL, updated_at = NOW() WHERE id = $1 AND deleted_at IS NOT NULL`, id)
	return err
}

func (r *UserRepo) MarkEmailConfirmed(id int64) error {
	_, err := r.db.Exec(`UPDATE users SET email_confirmed = TRUE, updated_at = NOW() WHERE id = $1`, id)
	return err
}

func (r *UserRepo) UpdatePassword(id int64, passwordHash string) error {
	_, err := r.db.Exec(`UPDATE users SET password_hash = $1, updated_at = NOW() WHERE id = $2`, passwordHash, id)
	return err
}

func (r *UserRepo) UpdateRole(userID int64, roleID int64) error {
	return r.keepingAdmin(`UPDATE users SET role_id = $1, updated_at = NOW() WHERE id = $2`, roleID, userID)
}

func (r *UserRepo) GetProfile(userID int64) (*domain.UserProfile, error) {
	query := `
		SELECT u.id, u.email, u.role_id, COALESCE(ro.code, ''), COALESCE(ro.name, ''), COALESCE(ro.data_scope, 'own'),
		       COALESCE(p.first_name,''), COALESCE(p.last_name,''),
		       p.date_of_birth, COALESCE(p.profile_photo,''),
		       COALESCE(p.created_at, NOW()), COALESCE(p.updated_at, NOW())
		FROM users u
		LEFT JOIN roles ro ON ro.id = u.role_id
		LEFT JOIN user_profiles p ON p.user_id = u.id
		WHERE u.id = $1 AND u.deleted_at IS NULL`
	var p domain.UserProfile
	err := r.db.QueryRow(query, userID).Scan(
		&p.UserID, &p.Email, &p.RoleID, &p.RoleCode, &p.RoleName, &p.DataScope,
		&p.FirstName, &p.LastName,
		&p.DateOfBirth, &p.ProfilePhoto,
		&p.CreatedAt, &p.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return &domain.UserProfile{UserID: userID}, nil
	}
	return &p, err
}

func (r *UserRepo) UpsertProfile(p *domain.UserProfile) error {
	query := `
		INSERT INTO user_profiles (user_id, first_name, last_name, date_of_birth, profile_photo, updated_at)
		VALUES ($1, $2, $3, $4, $5, NOW())
		ON CONFLICT (user_id) DO UPDATE SET
			first_name    = EXCLUDED.first_name,
			last_name     = EXCLUDED.last_name,
			date_of_birth = EXCLUDED.date_of_birth,
			profile_photo = EXCLUDED.profile_photo,
			updated_at    = NOW()`
	_, err := r.db.Exec(query, p.UserID, p.FirstName, p.LastName, p.DateOfBirth, p.ProfilePhoto)
	return err
}
