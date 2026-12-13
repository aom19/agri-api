package domain

import (
	"sort"
	"strings"
	"time"
)

// Codurile rolurilor de bază. Adminul nu se schimbă, viewer e rolul conturilor noi, iar operator cel
// dat din pagina Operatori. Restul codului nu se uită la ele, ci la permisiuni și la DataScope.
const (
	RoleAdmin    = "admin"
	RoleManager  = "manager"
	RoleOperator = "operator"
	RoleViewer   = "viewer"
)

// DataScope: ce date vede un rol, în limita permisiunilor lui (T148).
type DataScope string

const (
	// DataScopeOwn: doar lucrările în care contul e în echipaj. Conturile acestea lucrează pe teren:
	// apar la Operatori și pot fi puse pe lucrări.
	DataScopeOwn DataScope = "own"
	// DataScopeAll: datele întregii ferme.
	DataScopeAll DataScope = "all"
)

type Role struct {
	ID          int64     `json:"id"`
	Code        string    `json:"code"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	DataScope   DataScope `json:"data_scope"`
	// UserCount: conturile cu acest rol, inclusiv cele dezactivate.
	UserCount int `json:"user_count"`
	// Locked: rolul nu se modifică (adminul). System: rol de bază, nu se șterge.
	Locked    bool      `json:"locked"`
	System    bool      `json:"system"`
	CreatedAt time.Time `json:"created_at"`
}

// MarkSystem completează Locked și System după codul rolului.
func (r *Role) MarkSystem() {
	r.Locked = r.Code == RoleAdmin
	r.System = r.Locked || r.Code == RoleManager || r.Code == RoleOperator || r.Code == RoleViewer
}

type Permission struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// Requires: permisiunile fără de care aceasta nu ajută; se adaugă singure la rol.
	Requires []string `json:"requires,omitempty"`
	// AdminOnly: rămâne doar la administrator (altfel cineva și-ar putea da singur orice drept).
	AdminOnly bool `json:"admin_only"`
	// OwnScope: se poate da unui rol care vede doar lucrările lui.
	OwnScope bool `json:"own_scope"`
}

// Permisiunile care nu se dau altui rol: cine le are își poate da singur restul.
var adminOnlyPermissions = map[string]bool{"users:write": true, "roles:write": true}

// Ce poate avea un rol care vede doar lucrările lui: lucrările, notificările și listele fără date
// despre munca altora. Restul (tablou de bord, rapoarte, hartă, stocuri, planificare…) arată sau
// schimbă datele întregii ferme.
var ownScopePermissions = map[string]bool{
	"field_operations:read": true, "field_operations:execute": true, "notifications:read": true,
	"fields:read": true, "machines:read": true, "implements:read": true, "operations:read": true,
}

// Pe lângă regula „scrierea cere citirea” a fiecărui modul.
var extraRequirements = map[string][]string{
	"field_operations:execute": {"field_operations:read"},
	// formularul de planificare alege din toate aceste liste
	"field_operations:write": {"crops:read", "fields:read", "implements:read", "machines:read", "operations:read", "operators:read"},
	"refuels:write":          {"machines:read", "resources:read"},
	// filtrele și listele paginilor respective
	"crops:read":       {"fields:read"},
	"map:read":         {"crops:read", "fields:read"},
	"operations:write": {"crops:read", "resources:read"},
	"reports:read":     {"crops:read", "fields:read", "machines:read", "operators:read"},
	// analizele AI sunt un tab din Rapoarte
	"ai_analysis:read": {"reports:read"},
}

// modulele fără permisiune de citire
var writeOnlyModules = map[string]bool{"refuels": true, "settings": true}

// PermissionRequirements întoarce permisiunile cerute direct de una dată.
func PermissionRequirements(name string) []string {
	var required []string
	if module, isWrite := strings.CutSuffix(name, ":write"); isWrite && !writeOnlyModules[module] {
		required = append(required, module+":read")
	}
	return append(required, extraRequirements[name]...)
}

// IsAdminOnlyPermission: permisiunea rămâne doar la administrator.
func IsAdminOnlyPermission(name string) bool { return adminOnlyPermissions[name] }

// AllowsPermission: un rol cu acest DataScope poate avea permisiunea.
func (s DataScope) AllowsPermission(name string) bool {
	return s == DataScopeAll || ownScopePermissions[name]
}

// Describe completează regulile permisiunii, ca interfața să nu le repete.
func (p *Permission) Describe() {
	p.Requires = PermissionRequirements(p.Name)
	p.AdminOnly = IsAdminOnlyPermission(p.Name)
	p.OwnScope = DataScopeOwn.AllowsPermission(p.Name)
}

// WithRequiredPermissions adaugă permisiunile cerute de cele date, fără repetări, în ordine alfabetică.
func WithRequiredPermissions(names []string) []string {
	seen := map[string]bool{}
	queue := append([]string(nil), names...)
	for len(queue) > 0 {
		name := queue[0]
		queue = queue[1:]
		if seen[name] {
			continue
		}
		seen[name] = true
		queue = append(queue, PermissionRequirements(name)...)
	}
	all := make([]string, 0, len(seen))
	for name := range seen {
		all = append(all, name)
	}
	sort.Strings(all)
	return all
}

// RoleInput este un rol trimis din interfață, la creare sau la editare.
type RoleInput struct {
	Name        string
	Description string
	DataScope   DataScope
	Permissions []string
}
