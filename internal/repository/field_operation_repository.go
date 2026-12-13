package repository

import (
	"agri-api/internal/domain"
	"agri-api/internal/dto"
	"database/sql"
	"errors"
	"time"
)

// ErrCrewDuplicate: același operator, utilaj sau echipament apare în două echipaje ale lucrării.
var ErrCrewDuplicate = errors.New("același operator, utilaj sau echipament apare în două echipaje ale lucrării")

// ErrFieldOperationNotActive: lucrarea nu mai e planificată sau în lucru (a fost finalizată, anulată
// sau ștearsă între timp), deci nu mai poate fi pornită sau finalizată (T96).
var ErrFieldOperationNotActive = errors.New("lucrarea nu mai este planificată sau în lucru")

// ErrFieldOperationStatusChanged: lucrarea are alt status decât cel văzut la deschiderea formularului
// (a fost pornită, finalizată, anulată sau ștearsă între timp), deci editarea ei nu se salvează (T133).
var ErrFieldOperationStatusChanged = errors.New("lucrarea și-a schimbat statusul între timp; reîncarcă pagina")

// ErrAssetsInactive: o mașină sau un echipament al lucrării nu e activ (ex. în service).
var ErrAssetsInactive = errors.New("un utilaj sau un echipament al lucrării nu este activ")

// ResourcesBusyError: o resursă a lucrării e pe altă lucrare la care se lucrează acum.
type ResourcesBusyError struct {
	Conflict dto.FieldOperationConflict
}

func (e *ResourcesBusyError) Error() string {
	return "resursele lucrării sunt deja pe o lucrare în lucru"
}

// ErrFieldOperationNotDeletable: lucrarea a fost pornită sau finalizată ori are consum din stoc,
// deci ștergerea ei ar lăsa stocul și rapoartele nepotrivite (T98).
var ErrFieldOperationNotDeletable = errors.New("doar o lucrare planificată sau anulată, fără consum din stoc, se poate șterge")

// FieldOperationSort este ordonarea listei de lucrări.
type FieldOperationSort string

const (
	FieldOperationSortRecent      FieldOperationSort = ""
	FieldOperationSortPlannedAsc  FieldOperationSort = "planned_asc"
	FieldOperationSortPlannedDesc FieldOperationSort = "planned_desc"
	FieldOperationSortAreaAsc     FieldOperationSort = "area_asc"
	FieldOperationSortAreaDesc    FieldOperationSort = "area_desc"
	FieldOperationSortFieldAsc    FieldOperationSort = "field_asc"
	FieldOperationSortFieldDesc   FieldOperationSort = "field_desc"
)

type FieldOperationFilter struct {
	Status string
	// Statuses: oricare din statusurile date (ex. Alocări: planned + in_progress).
	Statuses       []string
	FieldID        string
	OperationType  string
	OperationGroup string
	// MachineID / OperatorID: lucrările unde utilajul sau operatorul e în oricare echipaj.
	MachineID  string
	OperatorID string
	// AssignedUserID: lucrările operatorului conectat, din oricare echipaj.
	AssignedUserID int64
	// PlannedFrom / PlannedTo: începutul planificat în [PlannedFrom, PlannedTo).
	PlannedFrom *time.Time
	PlannedTo   *time.Time
	// ActiveFrom / ActiveTo: intervalul planificat [început, sfârșit sau început] se suprapune cu
	// [ActiveFrom, ActiveTo) — lucrările din săptămâna calendarului, și cele începute înainte (T78).
	ActiveFrom *time.Time
	ActiveTo   *time.Time
	// Sort: ordonarea listei; gol = cele mai recente primele.
	Sort FieldOperationSort
	// Search: text căutat în teren, template, mașină, echipament, operator, cultură și note.
	Search string
}

// FieldOperationConflictQuery descrie o lucrare (salvată sau doar în formular) pentru care se
// caută suprapuneri: resursele tuturor echipajelor ei și intervalul planificat. ExcludeID e
// lucrarea însăși, la editare.
type FieldOperationConflictQuery struct {
	ExcludeID    int64
	OperatorIDs  []int64
	MachineIDs   []int64
	ImplementIDs []int64
	StartAt      time.Time
	EndAt        *time.Time
}

// IsEmpty spune dacă lucrarea nu are nicio resursă.
func (q FieldOperationConflictQuery) IsEmpty() bool {
	return len(q.OperatorIDs) == 0 && len(q.MachineIDs) == 0 && len(q.ImplementIDs) == 0
}

// FieldOperationReferences sunt elementele alese pe o lucrare care trebuie să nu fie șterse:
// terenul, template-ul și resursele din toate echipajele. Câmpurile goale nu se verifică.
type FieldOperationReferences struct {
	FieldID      string
	TemplateID   *int64
	MachineIDs   []int64
	ImplementIDs []int64
	OperatorIDs  []int64
}

type FieldOperationRepository interface {
	GetAll(filter FieldOperationFilter) ([]dto.FieldOperationResponse, error)
	// List: filtre și paginare opțională; cele mai recente primele.
	List(filter FieldOperationFilter, page *domain.PageRequest) ([]dto.FieldOperationResponse, int, error)
	// CountByStatus numără lucrările filtrului pe fiecare status (statusurile din filtru sunt ignorate).
	CountByStatus(filter FieldOperationFilter) (map[string]int, error)
	GetByID(id int64) (*dto.FieldOperationResponse, error)
	// GetByIDForAssignedUser: lucrarea, dacă operatorul dat e în oricare echipaj al ei.
	GetByIDForAssignedUser(id int64, userID int64) (*dto.FieldOperationResponse, error)
	Create(op *domain.FieldOperation) error
	// CreateMany salvează lucrările într-o tranzacție; la eșec, eroarea e un *BatchItemError.
	CreateMany(ops []*domain.FieldOperation) error
	// Update salvează o lucrare planificată sau în lucru; cu ErrFieldOperationStatusChanged dacă
	// între timp nu mai e în statusul din care se poate ajunge la op.Status. La una la care se
	// lucrează acum, resursele adăugate trebuie să fie active și libere, ca la pornire (T134):
	// ErrAssetsInactive sau *ResourcesBusyError.
	Update(id int64, op *domain.FieldOperation) error
	// UpdateNotes schimbă doar notele unei lucrări încheiate (și statusul din from în to, la
	// reactivarea uneia anulate), ca să nu atingă nimic din ce e deja în stoc și rapoarte (T133).
	UpdateNotes(id int64, from, to domain.FieldOperationStatus, notes string) error
	UpdateStatus(id int64, status domain.FieldOperationStatus) error
	// UpdateSchedule mută doar intervalul planificat al lucrării (calendarul, T78).
	UpdateSchedule(id int64, start time.Time, end *time.Time) error
	// MarkStarted trece operațiunea în lucru, reține momentul primei porniri și deschide ziua de
	// lucru (T60), dacă nu e deja una deschisă. În aceeași tranzacție verifică resursele tuturor
	// echipajelor (T135): ErrAssetsInactive sau *ResourcesBusyError.
	MarkStarted(id int64, at time.Time, by *int64) error
	// Complete finalizează operațiunea cu datele reale, în tranzacția dată.
	Complete(tx *sql.Tx, id int64, completion domain.FieldOperationCompletion, at time.Time) error
	// GetAssetCompatibility returnează tipurile de mașini și echipamente acceptate de template
	// și tipurile mașinii și echipamentului date (nil = neales).
	GetAssetCompatibility(templateID int64, machineID, implementID *int64) (*domain.AssetCompatibility, error)
	// ArchivedReferences întoarce, dintre terenul, template-ul, mașinile, echipamentele și
	// operatorii dați, pe cei șterși (arhivați).
	ArchivedReferences(refs FieldOperationReferences) ([]string, error)
	// NonOperators întoarce numele celor din ids care nu sunt conturi cu rolul operator (T101);
	// un id inexistent apare ca „utilizatorul #id”.
	NonOperators(ids []int64) ([]string, error)
	// FieldAreaHa este suprafața terenului (T105); nil dacă terenul nu are suprafață sau nu există.
	FieldAreaHa(fieldID string) (*float64, error)
	// GetTemplateOperationType returnează tipul template-ului (gol = template inexistent).
	GetTemplateOperationType(templateID int64) (domain.OperationType, error)
	// GetTemplateResources returnează normele de consum ale șablonului (resurse + prețuri).
	GetTemplateResources(templateID int64) ([]domain.TemplateResourceUsage, error)
	// WorkedHoursSinceMeter sunt orele lucrate pe lucrare (din zilele de lucru, T61) după ultima
	// citire de pe bord a utilajului: orele dinainte sunt deja în citire.
	WorkedHoursSinceMeter(tx *sql.Tx, id, machineID int64) (float64, error)
	// LastWorkEnd: sfârșitul ultimei zile de lucru, când nu e niciuna deschisă; altfel nil (T72).
	LastWorkEnd(id int64) (*time.Time, error)
	// AddMachineHours adaugă ore de funcționare la mașină, în tranzacția dată.
	AddMachineHours(tx *sql.Tx, machineID int64, hours float64) error
	// SetCrewHours reține orele corectate ale utilajului unui echipaj de sprijin.
	SetCrewHours(tx *sql.Tx, operationID, crewID int64, hours float64) error
	Delete(id int64) error
	// FindConflicts întoarce lucrările planificate sau în lucru care folosesc operatorul, mașina
	// sau echipamentul dat într-un interval suprapus.
	FindConflicts(query FieldOperationConflictQuery) ([]dto.FieldOperationConflict, error)
	// InProgressConflicts întoarce celelalte lucrări în lucru care folosesc operatorul, mașina
	// sau echipamentul dat, indiferent de interval (intervalul din query e ignorat): acestea
	// blochează pornirea.
	InProgressConflicts(query FieldOperationConflictQuery) ([]dto.FieldOperationConflict, error)
	// GetOverdueInProgress returnează operațiunile în lucru al căror sfârșit planificat
	// este înainte de `now` și pentru care nu s-a trimis încă notificarea de depășire.
	GetOverdueInProgress(now time.Time) ([]dto.OverdueFieldOperation, error)
	// MarkOverdueNotified marchează că notificarea de depășire a fost trimisă.
	MarkOverdueNotified(id int64, at time.Time) error
}
