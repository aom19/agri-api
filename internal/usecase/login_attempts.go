package usecase

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"agri-api/internal/domain"
)

// LoginAttempts numără încercările de autentificare pe cont (T139); implementarea e în Redis.
type LoginAttempts interface {
	// Attempt înregistrează o încercare și întoarce cât mai e de așteptat (0 = se poate verifica).
	Attempt(ctx context.Context, key string) (time.Duration, error)
	Reset(ctx context.Context, key string) error
}

// TooManyLoginAttemptsError: prea multe parole greșite; contul nu se poate autentifica încă Wait.
type TooManyLoginAttemptsError struct {
	Wait time.Duration
}

func (err *TooManyLoginAttemptsError) Error() string {
	minutes := int((err.Wait + time.Minute - 1) / time.Minute)
	when := fmt.Sprintf("%d minute", minutes)
	if minutes <= 1 {
		when = "un minut"
	}
	return "Prea multe încercări cu parolă greșită. Încearcă din nou peste " + when + "."
}

// WithLoginAttempts limitează încercările cu parolă greșită (T139).
func (service *AuthService) WithLoginAttempts(attempts LoginAttempts) *AuthService {
	service.attempts = attempts
	return service
}

// loginKey e cheia după care se numără încercările: contul, ca e-mailul și telefonul lui să aibă
// aceeași limită. Un cont inexistent se numără după textul scris, altfel lipsa limitei ar arăta ce
// conturi există; textul se ține ca amprentă, nu în clar.
func loginKey(user *domain.User, identifier string) string {
	if user != nil {
		return fmt.Sprintf("user:%d", user.ID)
	}
	normalized := strings.ToLower(strings.Join(strings.Fields(identifier), ""))
	sum := sha256.Sum256([]byte(normalized))
	return "unknown:" + hex.EncodeToString(sum[:])
}

// countLoginAttempt se apelează înainte de verificarea parolei, ca nici cererile simultane să nu
// treacă de limită. Fără Redis, autentificarea merge în continuare, ca la blacklist.
func (service *AuthService) countLoginAttempt(key string) error {
	if service.attempts == nil {
		return nil
	}
	wait, err := service.attempts.Attempt(context.Background(), key)
	if err != nil || wait <= 0 {
		return nil
	}
	return &TooManyLoginAttemptsError{Wait: wait}
}

func (service *AuthService) resetLoginAttempts(key string) {
	if service.attempts != nil {
		_ = service.attempts.Reset(context.Background(), key)
	}
}
