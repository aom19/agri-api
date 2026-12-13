package domain

import "strings"

type OperatorStatus string

const (
	OperatorStatusActive   OperatorStatus = "active"
	OperatorStatusInactive OperatorStatus = "inactive"
)

// PlaceholderEmailDomain este domeniul adreselor tehnice date operatorilor fără e-mail. Contul
// există (lucrările îi sunt asignate), dar nu se poate folosi până nu primește un e-mail real.
const PlaceholderEmailDomain = "fara-email.local"

// NormalizeEmail este forma în care se salvează și se caută adresa contului: litere mici, fără
// spații la capete (T140). Tastatura telefonului pune adesea prima literă mare.
func NormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// IsPlaceholderEmail spune dacă adresa este una tehnică, nu e-mailul real al persoanei.
func IsPlaceholderEmail(email string) bool {
	return strings.HasSuffix(NormalizeEmail(email), "@"+PlaceholderEmailDomain)
}

// Operator este un utilizator cu rolul `operator`: contul (users) plus profilul (user_profiles).
// ID-ul este id-ul utilizatorului; statusul inactiv înseamnă cont dezactivat.
type Operator struct {
	ID        int64  `json:"id"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	Name      string `json:"name"`
	Phone     string `json:"phone"`
	// Email este gol când contul are doar o adresă tehnică.
	Email  string         `json:"email"`
	Notes  string         `json:"notes"`
	Status OperatorStatus `json:"status"`
	// WorkHoursPerDay: programul operatorului în ore pe zi (T60); lipsă = programul fermei.
	WorkHoursPerDay *float64 `json:"work_hours_per_day,omitempty"`
	// HourlyRate: tariful pe oră, în lei, pentru manopera din costul lucrărilor (T77).
	HourlyRate *float64 `json:"hourly_rate,omitempty"`
	// CanLogIn: contul e activ, are parolă și un telefon sau e-mail cu care intră (T68).
	CanLogIn bool `json:"can_log_in"`
	// MustChangePassword: are încă parola provizorie pusă de manager.
	MustChangePassword bool `json:"must_change_password"`
	// TemporaryPassword: parola provizorie dată la creare (doar în cerere, nu se întoarce).
	TemporaryPassword string `json:"-"`
}

// PhoneDigits numără cifrele numărului de telefon, oricum ar fi scris.
func PhoneDigits(phone string) int {
	n := 0
	for _, r := range phone {
		if r >= '0' && r <= '9' {
			n++
		}
	}
	return n
}

// FullName este numele afișat: prenume + nume.
func (o Operator) FullName() string {
	return strings.TrimSpace(strings.Join(strings.Fields(o.FirstName+" "+o.LastName), " "))
}
