package postgres

import (
	"agri-api/internal/domain"
	"agri-api/internal/repository"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/lib/pq"
)

// OperatorRepo implementează repository.OperatorRepository peste users + user_profiles.
type OperatorRepo struct {
	db *sql.DB
}

func NewOperatorRepo(db *sql.DB) *OperatorRepo {
	return &OperatorRepo{db: db}
}

// mainCrewJoin este echipajul principal al lucrării (alias `fo`): mc = field_operation_crews.
// Utilajul, echipamentul și operatorul afișați ai unei lucrări sunt ai lui.
const mainCrewJoin = `
	LEFT JOIN field_operation_crews mc ON mc.field_operation_id = fo.id AND mc.role = 'main'`

// Operatorul echipajului principal (mainCrewJoin trebuie să fie înainte) este un utilizator:
// ou = users, oup = user_profiles.
const operatorJoin = `
	LEFT JOIN users ou          ON ou.id = mc.operator_id
	LEFT JOIN user_profiles oup ON oup.user_id = ou.id`

// operatorNameExpr este numele operatorului (alias-uri ou/oup): prenume + nume din profil sau,
// în lipsă, e-mailul contului.
var operatorNameExpr = userNameExpr("ou", "oup")

// userNameExpr este numele unui cont (alias-urile tabelelor users și user_profiles date):
// prenume + nume din profil sau, în lipsă, e-mailul.
func userNameExpr(user, profile string) string {
	return fmt.Sprintf(`COALESCE(NULLIF(BTRIM(CONCAT_WS(' ', %[2]s.first_name, %[2]s.last_name)), ''), %[1]s.email)`, user, profile)
}

// operatorUsersFrom sunt conturile cu rolul operator (alias u).
const operatorUsersFrom = `users u JOIN roles r ON r.id = u.role_id AND r.code = 'operator'`

// unusablePasswordHash nu e un hash bcrypt valid, deci contul nu se poate autentifica până
// când operatorul își setează parola (resetare prin e-mail).
const unusablePasswordHash = "!"

const operatorSelect = `
	SELECT
		u.id,
		COALESCE(up.first_name, ''),
		COALESCE(up.last_name, ''),
		COALESCE(up.phone, ''),
		u.email,
		COALESCE(up.notes, ''),
		u.deleted_at IS NULL,
		up.work_hours_per_day::float8,
		up.hourly_rate::float8,
		u.email_confirmed AND u.password_hash <> '!',
		up.phone_key IS NOT NULL,
		u.must_change_password
	FROM users u
	JOIN roles r ON r.id = u.role_id AND r.code = 'operator'
	LEFT JOIN user_profiles up ON up.user_id = u.id`

func scanOperator(row interface{ Scan(...interface{}) error }) (*domain.Operator, error) {
	var (
		o                   domain.Operator
		active, hasPassword bool
		hasPhone            bool
	)
	if err := row.Scan(&o.ID, &o.FirstName, &o.LastName, &o.Phone, &o.Email, &o.Notes, &active, &o.WorkHoursPerDay, &o.HourlyRate,
		&hasPassword, &hasPhone, &o.MustChangePassword); err != nil {
		return nil, err
	}
	o.Name = o.FullName()
	if o.Name == "" {
		o.Name = o.Email
	}
	if domain.IsPlaceholderEmail(o.Email) {
		o.Email = ""
	}
	o.CanLogIn = active && hasPassword && (hasPhone || o.Email != "")
	o.Status = domain.OperatorStatusInactive
	if active {
		o.Status = domain.OperatorStatusActive
	}
	return &o, nil
}

// GetAll returnează toți operatorii, inclusiv cei dezactivați, ordonați după nume.
func (operatorRepo *OperatorRepo) GetAll() ([]domain.Operator, error) {
	operators, _, err := operatorRepo.List(domain.ListFilter{}, nil)
	return operators, err
}

// List întoarce operatorii, inclusiv cei dezactivați, filtrate după textul căutat (prenume, nume, nume complet, telefon, e-mail), ordonate după nume; cu page, doar pagina cerută și totalul.
func (operatorRepo *OperatorRepo) List(filter domain.ListFilter, page *domain.PageRequest) ([]domain.Operator, int, error) {
	var args []interface{}
	query := operatorSelect + " WHERE TRUE" + textSearchClause(filter.Query, &args,
		"up.first_name", "up.last_name", "CONCAT_WS(' ', up.first_name, up.last_name)", "up.phone", "u.email")
	return listPage(operatorRepo.db, query, args, "up.first_name, up.last_name, u.id", page, func(rows *sql.Rows) (domain.Operator, error) {
		o, err := scanOperator(rows)
		if err != nil {
			return domain.Operator{}, err
		}
		return *o, nil
	})
}

// GetByID returnează operatorul după id-ul contului; nil, nil dacă nu există sau nu e operator.
func (operatorRepo *OperatorRepo) GetByID(id int64) (*domain.Operator, error) {
	o, err := scanOperator(operatorRepo.db.QueryRow(operatorSelect+" WHERE u.id = $1", id))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return o, err
}

func (operatorRepo *OperatorRepo) Create(operator *domain.Operator) error {
	tx, err := operatorRepo.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	email := strings.TrimSpace(operator.Email)
	if email == "" {
		if email, err = placeholderEmail(); err != nil {
			return err
		}
	}
	err = tx.QueryRow(`
		INSERT INTO users (email, password_hash, role_id, email_confirmed)
		VALUES ($1, $2, (SELECT id FROM roles WHERE code = 'operator'), FALSE)
		RETURNING id`, email, unusablePasswordHash,
	).Scan(&operator.ID)
	if err != nil {
		return mapEmailTaken(err)
	}
	if err := upsertOperatorProfile(tx, operator.ID, operator); err != nil {
		return err
	}
	return tx.Commit()
}

func (operatorRepo *OperatorRepo) Update(id int64, operator *domain.Operator) error {
	tx, err := operatorRepo.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	// Fără e-mail, contul își păstrează adresa tehnică sau primește una nouă.
	email := strings.TrimSpace(operator.Email)
	if email == "" {
		var current string
		if err := tx.QueryRow(`SELECT email FROM users WHERE id = $1`, id).Scan(&current); err != nil {
			return err
		}
		email = current
		if !domain.IsPlaceholderEmail(current) {
			if email, err = placeholderEmail(); err != nil {
				return err
			}
		}
	}
	if _, err := tx.Exec(`UPDATE users SET email = $1, updated_at = NOW() WHERE id = $2`, email, id); err != nil {
		return mapEmailTaken(err)
	}
	if err := upsertOperatorProfile(tx, id, operator); err != nil {
		return err
	}
	return tx.Commit()
}

// SetActive dezactivează contul (deleted_at, ca în pagina Utilizatori) sau îl reactivează.
func (operatorRepo *OperatorRepo) SetActive(id int64, active bool) error {
	query := `UPDATE users SET deleted_at = NOW(), updated_at = NOW() WHERE id = $1 AND deleted_at IS NULL`
	if active {
		query = `UPDATE users SET deleted_at = NULL, updated_at = NOW() WHERE id = $1 AND deleted_at IS NOT NULL`
	}
	_, err := operatorRepo.db.Exec(query, id)
	return err
}

func (operatorRepo *OperatorRepo) SetTemporaryPassword(id int64, passwordHash string) error {
	tx, err := operatorRepo.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	// Contul pus în funcțiune de manager e considerat confirmat: operatorul fără e-mail n-are ce confirma.
	if _, err := tx.Exec(`
		UPDATE users SET password_hash = $2, must_change_password = TRUE, email_confirmed = TRUE, updated_at = NOW()
		WHERE id = $1`, id, passwordHash); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE refresh_tokens SET revoked = TRUE WHERE user_id = $1 AND NOT revoked`, id); err != nil {
		return err
	}
	return tx.Commit()
}

func upsertOperatorProfile(tx *sql.Tx, userID int64, operator *domain.Operator) error {
	_, err := tx.Exec(`
		INSERT INTO user_profiles (user_id, first_name, last_name, phone, notes, work_hours_per_day, hourly_rate)
		VALUES ($1, $2, NULLIF($3, ''), NULLIF($4, ''), NULLIF($5, ''), $6, $7)
		ON CONFLICT (user_id) DO UPDATE SET
			first_name         = EXCLUDED.first_name,
			last_name          = EXCLUDED.last_name,
			phone              = EXCLUDED.phone,
			notes              = EXCLUDED.notes,
			work_hours_per_day = EXCLUDED.work_hours_per_day,
			hourly_rate        = EXCLUDED.hourly_rate,
			updated_at         = NOW()`,
		userID,
		strings.TrimSpace(operator.FirstName),
		strings.TrimSpace(operator.LastName),
		strings.TrimSpace(operator.Phone),
		strings.TrimSpace(operator.Notes),
		operator.WorkHoursPerDay,
		operator.HourlyRate,
	)
	return mapEmailTaken(err)
}

// placeholderEmail generează o adresă tehnică unică pentru un operator fără e-mail.
func placeholderEmail() (string, error) {
	buf := make([]byte, 6)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return "operator-" + hex.EncodeToString(buf) + "@" + domain.PlaceholderEmailDomain, nil
}

func mapEmailTaken(err error) error {
	var pqErr *pq.Error
	if errors.As(err, &pqErr) && pqErr.Code == "23505" {
		if pqErr.Constraint == "user_profiles_phone_key_unique" {
			return repository.ErrPhoneTaken
		}
		return repository.ErrEmailTaken
	}
	return err
}
