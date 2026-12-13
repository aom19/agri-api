package domain

import "time"

type User struct {
	ID             int64  `json:"id"`
	Email          string `json:"email"`
	PasswordHash   string `json:"-"`
	EmailConfirmed bool   `json:"email_confirmed"`
	Disabled       bool   `json:"disabled"`
	// MustChangePassword e setat pe conturile cu parolă provizorie (ex. administratorul creat la
	// pornire): până la schimbarea parolei, API-ul acceptă doar schimbarea ei, profilul și logout.
	MustChangePassword bool   `json:"must_change_password"`
	RoleID             int64  `json:"role_id"`
	RoleCode           string `json:"role_code"`
	RoleName           string `json:"role"`
}

type UserProfile struct {
	UserID   int64  `json:"user_id"`
	Email    string `json:"email"`
	RoleID   int64  `json:"role_id"`
	RoleCode string `json:"role_code"`
	// DataScope: ce date vede rolul (T148); interfața alege după el tabloul de bord și meniul.
	DataScope    DataScope  `json:"data_scope"`
	RoleName     string     `json:"role"`
	FirstName    string     `json:"first_name"`
	LastName     string     `json:"last_name"`
	DateOfBirth  *time.Time `json:"date_of_birth"`
	ProfilePhoto string     `json:"profile_photo"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}
