package auth

import (
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"
)

type Repo struct {
	db *sql.DB
}

func NewRepo(db *sql.DB) *Repo {
	return &Repo{db: db}
}

func GenerateRefreshToken() string {
	// Implement refresh token generation logic here (e.g., using UUID or random string
	return uuid.NewString()
}

func (r *Repo) StoreRefreshToken(userID int64, refreshToken, accessJTI string, expiresAt time.Time) error {
	query := `INSERT INTO refresh_tokens (user_id, token, access_jti, expires_at) VALUES ($1, $2, $3, $4)`
	_, err := r.db.Exec(query, userID, refreshToken, accessJTI, expiresAt)
	return err
}

// ValidateRefreshToken returnează (userID, accessJTI, error)
// ConsumeRefreshToken verifică și revocă refresh token-ul într-un singur pas (T95): un UPDATE
// condiționat, deci din mai multe cereri simultane cu același token doar una îl găsește activ;
// celelalte primesc eroare. Întoarce utilizatorul și JTI-ul access token-ului emis odată cu el.
func (r *Repo) ConsumeRefreshToken(refreshToken string) (int64, string, error) {
	var userID int64
	var accessJTI sql.NullString
	err := r.db.QueryRow(`
		UPDATE refresh_tokens SET revoked = TRUE
		WHERE token = $1 AND revoked = FALSE AND expires_at > NOW()
		RETURNING user_id, access_jti`, refreshToken).Scan(&userID, &accessJTI)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", errors.New("invalid, revoked or expired refresh token")
	}
	if err != nil {
		return 0, "", err
	}
	return userID, accessJTI.String, nil
}

// IsAccountDisabled spune dacă token-ul, chiar revocat sau expirat, e al unui cont dezactivat (T112).
func (r *Repo) IsAccountDisabled(refreshToken string) (bool, error) {
	var disabled bool
	err := r.db.QueryRow(`
		SELECT u.deleted_at IS NOT NULL FROM refresh_tokens rt
		JOIN users u ON u.id = rt.user_id
		WHERE rt.token = $1`, refreshToken).Scan(&disabled)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return disabled, err
}

func (r *Repo) RevokeRefreshToken(refreshToken string) error {
	_, err := r.db.Exec(`UPDATE refresh_tokens SET revoked = TRUE WHERE token = $1`, refreshToken)
	return err
}

// RevokeAllUserSessions revocă toate sesiunile active ale unui user și returnează access JTI-urile lor
func (r *Repo) RevokeAllUserSessions(userID int64) ([]string, error) {
	rows, err := r.db.Query(
		`UPDATE refresh_tokens SET revoked = TRUE
		 WHERE user_id = $1 AND revoked = FALSE AND expires_at > NOW()
		 RETURNING access_jti`,
		userID,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var jtis []string
	for rows.Next() {
		var jti sql.NullString
		if err := rows.Scan(&jti); err != nil {
			continue
		}
		if jti.Valid && jti.String != "" {
			jtis = append(jtis, jti.String)
		}
	}
	return jtis, nil
}

func (r *Repo) StoreResetToken(userID int64, token string, expiresAt time.Time) error {
	// Invalidează orice token anterior pentru același user
	_, _ = r.db.Exec(`UPDATE password_reset_tokens SET used = TRUE WHERE user_id = $1`, userID)
	query := `INSERT INTO password_reset_tokens (user_id, token, expires_at) VALUES ($1, $2, $3)`
	_, err := r.db.Exec(query, userID, token, expiresAt)
	return err
}

func (r *Repo) ValidateResetToken(token string) (int64, error) {
	var userID int64
	var expiresAt time.Time
	var used bool

	err := r.db.QueryRow(
		`SELECT user_id, expires_at, used FROM password_reset_tokens WHERE token = $1`,
		token,
	).Scan(&userID, &expiresAt, &used)
	if err != nil {
		return 0, errors.New("invalid reset token")
	}
	if used || time.Now().After(expiresAt) {
		return 0, errors.New("reset token expired or already used")
	}
	return userID, nil
}

func (r *Repo) InvalidateResetToken(token string) error {
	_, err := r.db.Exec(`UPDATE password_reset_tokens SET used = TRUE WHERE token = $1`, token)
	return err
}

func (r *Repo) StoreEmailConfirmationToken(userID int64, token string, expiresAt time.Time) error {
	_, _ = r.db.Exec(`UPDATE email_confirmation_tokens SET used = TRUE WHERE user_id = $1`, userID)
	query := `INSERT INTO email_confirmation_tokens (user_id, token, expires_at) VALUES ($1, $2, $3)`
	_, err := r.db.Exec(query, userID, token, expiresAt)
	return err
}

func (r *Repo) ValidateEmailConfirmationToken(token string) (int64, error) {
	var userID int64
	var expiresAt time.Time
	var used bool

	err := r.db.QueryRow(
		`SELECT user_id, expires_at, used FROM email_confirmation_tokens WHERE token = $1`,
		token,
	).Scan(&userID, &expiresAt, &used)
	if err != nil {
		return 0, errors.New("invalid confirmation token")
	}
	if used || time.Now().After(expiresAt) {
		return 0, errors.New("confirmation token expired or already used")
	}
	return userID, nil
}

func (r *Repo) InvalidateEmailConfirmationToken(token string) error {
	_, err := r.db.Exec(`UPDATE email_confirmation_tokens SET used = TRUE WHERE token = $1`, token)
	return err
}

// GetEmailConfirmationTokenUserID returnează user_id indiferent dacă tokenul a fost deja folosit.
func (r *Repo) GetEmailConfirmationTokenUserID(token string) (int64, error) {
	var userID int64
	err := r.db.QueryRow(`SELECT user_id FROM email_confirmation_tokens WHERE token = $1`, token).Scan(&userID)
	if err != nil {
		return 0, errors.New("invalid confirmation token")
	}
	return userID, nil
}
