package usecase

import (
	"agri-api/internal/domain"
	"agri-api/internal/dto"
	"agri-api/internal/repository"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

var (
	ErrFieldOperationNotFound              = errors.New("operațiunea pe teren nu a fost găsită")
	ErrFieldOperationInvalidStatus         = errors.New("statusul operațiunii nu este valid")
	ErrFieldOperationFieldRequired         = errors.New("terenul este obligatoriu")
	ErrFieldOperationTypeRequired          = errors.New("tipul operațiunii este obligatoriu")
	ErrFieldOperationTypeInvalid           = errors.New("tipul operațiunii nu este valid")
	ErrFieldOperationTemplateNotFound      = errors.New("template-ul operațiunii nu a fost găsit")
	ErrFieldOperationTypeMismatch          = errors.New("tipul operațiunii nu corespunde template-ului")
	ErrFieldOperationBadDates              = errors.New("sfârșitul planificat nu poate fi înaintea începutului planificat")
	ErrFieldOperationResourcesUnavailable  = errors.New("utilajele și echipamentele tuturor echipajelor trebuie să fie active înainte de pornire")
	ErrFieldOperationCannotStart           = errors.New("lucrarea nu poate fi pornită din statusul curent")
	ErrFieldOperationMachineIncompatible   = errors.New("tipul mașinii nu este acceptat de template-ul operațiunii")
	ErrFieldOperationImplementIncompatible = errors.New("tipul echipamentului nu este acceptat de template-ul operațiunii")
	ErrFieldOperationArchivedReference     = errors.New("nu poți alege elemente șterse")
	// ErrFieldOperationResourceBusy: operatorul, mașina sau echipamentul sunt deja pe o lucrare în lucru.
	ErrFieldOperationResourceBusy = errors.New("resursele lucrării sunt deja pe o lucrare în lucru")
	// ErrFieldOperationCrewInvalid: un echipaj de sprijin are rol greșit sau e gol.
	ErrFieldOperationCrewInvalid = errors.New("echipajul de sprijin nu este valid")
	// ErrFieldOperationCrewDuplicate: aceeași resursă în două echipaje ale aceleiași lucrări.
	ErrFieldOperationCrewDuplicate = repository.ErrCrewDuplicate
	// ErrFieldOperationNotMainCrew: operatorul e doar în echipajele de sprijin, deci vede lucrarea,
	// dar n-o poate porni sau finaliza.
	// ErrFieldOperationNotPlanned: în calendar se mută doar lucrările încă nepornite (T78).
	ErrFieldOperationNotPlanned  = errors.New("doar o lucrare planificată, încă nepornită, se poate muta pe altă zi")
	ErrFieldOperationNotMainCrew = errors.New("doar operatorul echipajului principal poate porni sau finaliza lucrarea")
)

type FieldOperationService struct {
	repo repository.FieldOperationRepository
}

func NewFieldOperationService(repo repository.FieldOperationRepository) *FieldOperationService {
	return &FieldOperationService{repo: repo}
}

func (s *FieldOperationService) GetAll(filter repository.FieldOperationFilter) ([]dto.FieldOperationResponse, error) {
	return s.repo.GetAll(filter)
}

// List întoarce lucrările filtrate; cu page, doar pagina cerută și totalul.
func (s *FieldOperationService) List(filter repository.FieldOperationFilter, page *domain.PageRequest) ([]dto.FieldOperationResponse, int, error) {
	return s.repo.List(filter, page)
}

// CountByStatus întoarce numărul lucrărilor filtrului pe fiecare status și totalul; statusurile
// fără lucrări apar cu 0.
func (s *FieldOperationService) CountByStatus(filter repository.FieldOperationFilter) (map[string]int, error) {
	counts, err := s.repo.CountByStatus(filter)
	if err != nil {
		return nil, err
	}
	result := map[string]int{"total": 0}
	for _, status := range []domain.FieldOperationStatus{
		domain.FieldOperationStatusPlanned, domain.FieldOperationStatusInProgress,
		domain.FieldOperationStatusCompleted, domain.FieldOperationStatusCanceled,
	} {
		result[string(status)] = counts[string(status)]
		result["total"] += counts[string(status)]
	}
	return result, nil
}

func (s *FieldOperationService) GetByID(id int64) (*dto.FieldOperationResponse, error) {
	item, err := s.repo.GetByID(id)
	if err != nil {
		return nil, err
	}
	if item == nil {
		return nil, ErrFieldOperationNotFound
	}
	return item, nil
}

func (s *FieldOperationService) GetByIDForAssignedUser(id int64, userID int64) (*dto.FieldOperationResponse, error) {
	item, err := s.repo.GetByIDForAssignedUser(id, userID)
	if err != nil {
		return nil, err
	}
	if item == nil {
		return nil, ErrFieldOperationNotFound
	}
	return item, nil
}

func (s *FieldOperationService) Create(input *domain.FieldOperation) (*dto.FieldOperationResponse, error) {
	if err := s.prepareCreate(input); err != nil {
		return nil, err
	}
	if err := s.repo.Create(input); err != nil {
		return nil, err
	}
	return s.repo.GetByID(input.ID)
}

// prepareCreate validează o lucrare nouă și îi completează valorile implicite.
func (s *FieldOperationService) prepareCreate(input *domain.FieldOperation) error {
	if err := s.validate(input); err != nil {
		return err
	}
	if input.SupportCrews == nil {
		input.SupportCrews = &[]domain.FieldOperationCrew{}
	}
	if err := validateCrews(input, nil); err != nil {
		return err
	}
	if err := s.validateActiveReferences(input, nil); err != nil {
		return err
	}
	if input.Status == "" {
		input.Status = domain.FieldOperationStatusPlanned
	}
	// o lucrare nouă e planificată: pornirea și finalizarea au butoanele lor (T97)
	if input.Status != domain.FieldOperationStatusPlanned {
		return ErrFieldOperationStatusChange
	}
	input.Notes = strings.TrimSpace(input.Notes)
	return nil
}

// ErrFieldOperationStatusChange: din formular statusul se schimbă doar între planificată și
// anulată (T97). Pornirea și finalizarea trec prin acțiunile lor, care scad stocul, înregistrează
// orele reale și combustibilul; altfel lucrarea ar apărea finalizată fără consum.
var ErrFieldOperationStatusChange = errors.New("pornirea și finalizarea se fac din butoanele lucrării; din formular lucrarea poate fi doar planificată sau anulată")

// checkFormStatusChange permite statusul neschimbat și trecerea între planificată și anulată.
func checkFormStatusChange(current string, next domain.FieldOperationStatus) error {
	if string(next) == current {
		return nil
	}
	editable := func(status string) bool {
		return status == string(domain.FieldOperationStatusPlanned) || status == string(domain.FieldOperationStatusCanceled)
	}
	if editable(current) && editable(string(next)) {
		return nil
	}
	return ErrFieldOperationStatusChange
}

// MaxFieldOperationBatch limitează câte lucrări se creează deodată (T58).
const MaxFieldOperationBatch = 20

// ErrFieldOperationBatchSize: o listă goală sau prea lungă de lucrări de creat.
var ErrFieldOperationBatchSize = fmt.Errorf("trimite între 1 și %d lucrări", MaxFieldOperationBatch)

// FieldOperationBatchError spune care lucrare din listă nu e validă (Index pornește de la 0).
type FieldOperationBatchError struct {
	Index int
	Err   error
}

func (e *FieldOperationBatchError) Error() string {
	return fmt.Sprintf("lucrarea %d: %v", e.Index+1, e.Err)
}

func (e *FieldOperationBatchError) Unwrap() error { return e.Err }

// CreateMany creează mai multe lucrări planificate deodată, de ex. dintr-un pachet (T58): toate
// sau niciuna. Întâi le validează pe toate, apoi le salvează într-o singură tranzacție.
func (s *FieldOperationService) CreateMany(inputs []*domain.FieldOperation) ([]*dto.FieldOperationResponse, error) {
	if len(inputs) == 0 || len(inputs) > MaxFieldOperationBatch {
		return nil, ErrFieldOperationBatchSize
	}
	for i, input := range inputs {
		if input != nil && input.Status != "" && input.Status != domain.FieldOperationStatusPlanned {
			return nil, &FieldOperationBatchError{Index: i, Err: ErrFieldOperationInvalidStatus}
		}
		if err := s.prepareCreate(input); err != nil {
			return nil, &FieldOperationBatchError{Index: i, Err: err}
		}
	}
	if err := s.repo.CreateMany(inputs); err != nil {
		var itemErr *repository.BatchItemError
		if errors.As(err, &itemErr) {
			return nil, &FieldOperationBatchError{Index: itemErr.Index, Err: itemErr.Err}
		}
		return nil, err
	}
	items := make([]*dto.FieldOperationResponse, 0, len(inputs))
	for _, input := range inputs {
		item, err := s.repo.GetByID(input.ID)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}

func (s *FieldOperationService) Update(id int64, input *domain.FieldOperation) (*dto.FieldOperationResponse, error) {
	existing, err := s.repo.GetByID(id)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, ErrFieldOperationNotFound
	}
	if isClosedStatus(existing.Status) {
		return s.updateClosed(existing, input)
	}
	if err := s.validate(input); err != nil {
		return nil, err
	}
	if err := validateCrews(input, existing); err != nil {
		return nil, err
	}
	if err := s.validateActiveReferences(input, existing); err != nil {
		return nil, err
	}
	if input.Status == "" {
		input.Status = domain.FieldOperationStatus(existing.Status)
	}
	if err := checkFormStatusChange(existing.Status, input.Status); err != nil {
		return nil, err
	}
	input.Notes = strings.TrimSpace(input.Notes)

	if err := s.repo.Update(id, input); err != nil {
		return nil, resourceError(err)
	}
	return s.repo.GetByID(id)
}

// ErrFieldOperationClosed: consumul din stoc, orele și costul unei lucrări încheiate sunt deja în
// rapoarte, deci terenul, tipul, suprafața și echipajele ei nu se mai schimbă (T133).
var ErrFieldOperationClosed = errors.New("doar notele se mai pot schimba")

func isClosedStatus(status string) bool {
	return status == string(domain.FieldOperationStatusCompleted) || status == string(domain.FieldOperationStatusCanceled)
}

// updateClosed salvează notele unei lucrări finalizate sau anulate. Cea anulată se poate readuce la
// planificată (T97); restul datelor se schimbă după aceea.
func (s *FieldOperationService) updateClosed(existing *dto.FieldOperationResponse, input *domain.FieldOperation) (*dto.FieldOperationResponse, error) {
	if input == nil {
		return nil, errors.New("datele operațiunii lipsesc")
	}
	from := domain.FieldOperationStatus(existing.Status)
	if input.Status == "" {
		input.Status = from
	}
	if err := checkFormStatusChange(existing.Status, input.Status); err != nil {
		return nil, err
	}
	if !sameOperationData(existing, input) {
		if from == domain.FieldOperationStatusCanceled {
			return nil, fmt.Errorf("lucrarea este anulată: %w. Ca să schimbi altceva, treci-o întâi pe „Planificată” și salvează", ErrFieldOperationClosed)
		}
		return nil, fmt.Errorf("lucrarea este finalizată, iar consumul și orele ei sunt înregistrate: %w", ErrFieldOperationClosed)
	}
	if err := s.repo.UpdateNotes(existing.ID, from, input.Status, strings.TrimSpace(input.Notes)); err != nil {
		return nil, err
	}
	return s.repo.GetByID(existing.ID)
}

// sameOperationData spune dacă formularul lasă neschimbat tot ce nu e notă sau status.
func sameOperationData(existing *dto.FieldOperationResponse, input *domain.FieldOperation) bool {
	if input.FieldID != existing.FieldID || !sameID(input.OperationTemplateID, existing.OperationTemplateID) {
		return false
	}
	// cu template, tipul e al lui și poate lipsi din cerere
	if string(input.OperationType) != existing.OperationType && (input.OperationTemplateID == nil || input.OperationType != "") {
		return false
	}
	if !sameMinute(input.PlannedStartAt, existing.PlannedStartAt) || !sameMinute(input.PlannedEndAt, existing.PlannedEndAt) {
		return false
	}
	if (input.AreaPlannedHa == nil) != (existing.AreaPlannedHa == nil) ||
		(input.AreaPlannedHa != nil && math.Abs(*input.AreaPlannedHa-*existing.AreaPlannedHa) > 0.005) {
		return false
	}
	// fără cultură în cerere = neschimbată; FieldCropNone cere explicit „fără cultură”
	if input.FieldCropNone && existing.FieldCropID != nil ||
		input.FieldCropID != nil && !sameID(input.FieldCropID, existing.FieldCropID) {
		return false
	}
	return slices.EqualFunc(allCrews(input, existing), savedCrews(existing), func(a, b domain.FieldOperationCrew) bool {
		return a.Role == b.Role && sameID(a.MachineID, b.MachineID) && sameID(a.ImplementID, b.ImplementID) && sameID(a.OperatorID, b.OperatorID)
	})
}

func sameID(a, b *int64) bool {
	return (a == nil) == (b == nil) && (a == nil || *a == *b)
}

// sameMinute compară momentele la minut, cât de precis le trimite formularul.
func sameMinute(a, b *time.Time) bool {
	return (a == nil) == (b == nil) && (a == nil || a.Truncate(time.Minute).Equal(b.Truncate(time.Minute)))
}

// Start pornește lucrarea sau, la o lucrare pe mai multe zile oprită pentru azi, deschide o
// nouă zi de lucru (T60). Cu ziua deja deschisă nu face nimic.
func (s *FieldOperationService) Start(id int64, actorID *int64) (*dto.FieldOperationResponse, error) {
	return s.StartAt(id, actorID, nil)
}

// StartAt e Start cu momentul real al apăsării, când telefonul a trimis-o mai târziu (T71).
func (s *FieldOperationService) StartAt(id int64, actorID *int64, at *time.Time) (*dto.FieldOperationResponse, error) {
	startAt, err := pressTime(at, time.Now())
	if err != nil {
		return nil, err
	}
	existing, err := s.repo.GetByID(id)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, ErrFieldOperationNotFound
	}
	if err := s.start(existing, actorID, startAt); err != nil {
		return nil, err
	}
	return s.repo.GetByID(id)
}

// start trece lucrarea în lucru (sau deschide ziua de lucru următoare) după verificări: utilajele
// active și resursele libere.
func (s *FieldOperationService) start(existing *dto.FieldOperationResponse, actorID *int64, at time.Time) error {
	if isWorkingNow(existing) {
		return nil
	}
	if err := validateStartReadiness(existing); err != nil {
		return err
	}
	// refuz rapid; verificarea care contează e cea din tranzacția pornirii (T135)
	if err := s.ensureResourcesFree(existing.ID, savedCrewResources(existing)); err != nil {
		return err
	}
	if err := s.repo.MarkStarted(existing.ID, at, actorID); err != nil {
		if errors.Is(err, repository.ErrFieldOperationNotActive) {
			// a fost finalizată sau anulată între citire și pornire (T96)
			return ErrFieldOperationCannotStart
		}
		return resourceError(err)
	}
	return nil
}

// isWorkingNow: lucrarea e în lucru și are ziua de lucru deschisă.
func isWorkingNow(op *dto.FieldOperationResponse) bool {
	return op.Status == string(domain.FieldOperationStatusInProgress) && op.OpenSessionStartedAt != nil
}

func (s *FieldOperationService) StartForAssignedUser(id int64, userID int64) (*dto.FieldOperationResponse, error) {
	return s.StartForAssignedUserAt(id, userID, nil)
}

// StartForAssignedUserAt e StartForAssignedUser cu momentul real al apăsării (T71).
func (s *FieldOperationService) StartForAssignedUserAt(id int64, userID int64, at *time.Time) (*dto.FieldOperationResponse, error) {
	startAt, err := pressTime(at, time.Now())
	if err != nil {
		return nil, err
	}
	existing, err := s.repo.GetByIDForAssignedUser(id, userID)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, ErrFieldOperationNotFound
	}
	if err := ensureMainOperator(existing, userID); err != nil {
		return nil, err
	}
	if err := s.start(existing, &userID, startAt); err != nil {
		return nil, err
	}
	return s.repo.GetByIDForAssignedUser(id, userID)
}

// ensureMainOperator: operatorul dat e cel al echipajului principal. Ceilalți operatori ai
// lucrării o văd, dar n-o pornesc și n-o finalizează.
func ensureMainOperator(op *dto.FieldOperationResponse, userID int64) error {
	if op.OperatorID == nil || *op.OperatorID != userID {
		return ErrFieldOperationNotMainCrew
	}
	return nil
}

// FindConflicts întoarce lucrările planificate sau în lucru care folosesc unul din operatorii,
// utilajele sau echipamentele date într-un interval suprapus. E doar un avertisment pentru
// formular: salvarea nu e blocată. Fără dată de început sau fără nicio resursă, nu există conflicte.
func (s *FieldOperationService) FindConflicts(query repository.FieldOperationConflictQuery) ([]dto.FieldOperationConflict, error) {
	if query.StartAt.IsZero() || query.IsEmpty() {
		return []dto.FieldOperationConflict{}, nil
	}
	if query.EndAt != nil && query.EndAt.Before(query.StartAt) {
		return nil, ErrFieldOperationBadDates
	}
	return s.repo.FindConflicts(query)
}

// ensureResourcesFree refuză trecerea în lucru cât timp un operator, o mașină sau un echipament din
// echipajele lucrării sunt pe altă lucrare în lucru: nimeni nu poate fi în două locuri deodată.
func (s *FieldOperationService) ensureResourcesFree(id int64, resources repository.FieldOperationConflictQuery) error {
	if resources.IsEmpty() {
		return nil
	}
	resources.ExcludeID = id
	busy, err := s.repo.InProgressConflicts(resources)
	if err != nil {
		return err
	}
	if len(busy) == 0 {
		return nil
	}
	return &resourceBusyError{message: busyMessage(busy[0])}
}

// resourceError traduce refuzul din tranzacție în mesajele verificării de la pornire.
func resourceError(err error) error {
	var busy *repository.ResourcesBusyError
	switch {
	case errors.As(err, &busy):
		return &resourceBusyError{message: busyMessage(busy.Conflict)}
	case errors.Is(err, repository.ErrAssetsInactive):
		return ErrFieldOperationResourcesUnavailable
	default:
		return err
	}
}

// crewResources sunt resursele tuturor echipajelor lucrării din formular. Fără echipaje de sprijin
// trimise (nil), la editare rămân cele salvate.
func crewResources(input *domain.FieldOperation, existing *dto.FieldOperationResponse) repository.FieldOperationConflictQuery {
	return resourcesOf(allCrews(input, existing))
}

// savedCrewResources sunt resursele tuturor echipajelor unei lucrări salvate.
func savedCrewResources(op *dto.FieldOperationResponse) repository.FieldOperationConflictQuery {
	return resourcesOf(savedCrews(op))
}

// savedCrews: echipajul principal și cele de sprijin ale unei lucrări salvate.
func savedCrews(op *dto.FieldOperationResponse) []domain.FieldOperationCrew {
	main := domain.FieldOperationCrew{Role: domain.CrewRoleMain, MachineID: op.MachineID, ImplementID: op.ImplementID, OperatorID: op.OperatorID}
	return append([]domain.FieldOperationCrew{main}, savedSupportCrews(op)...)
}

// allCrews: echipajul principal și cele de sprijin ale lucrării din formular.
func allCrews(input *domain.FieldOperation, existing *dto.FieldOperationResponse) []domain.FieldOperationCrew {
	crews := []domain.FieldOperationCrew{{Role: domain.CrewRoleMain, MachineID: input.MachineID, ImplementID: input.ImplementID, OperatorID: input.OperatorID}}
	switch {
	case input.SupportCrews != nil:
		crews = append(crews, *input.SupportCrews...)
	case existing != nil:
		crews = append(crews, savedSupportCrews(existing)...)
	}
	return crews
}

// savedSupportCrews sunt echipajele de sprijin ale unei lucrări salvate.
func savedSupportCrews(op *dto.FieldOperationResponse) []domain.FieldOperationCrew {
	crews := make([]domain.FieldOperationCrew, 0, len(op.SupportCrews))
	for _, crew := range op.SupportCrews {
		crews = append(crews, domain.FieldOperationCrew{
			ID: crew.ID, Role: domain.CrewRole(crew.Role),
			MachineID: crew.MachineID, ImplementID: crew.ImplementID, OperatorID: crew.OperatorID,
		})
	}
	return crews
}

// resourcesOf adună operatorii, mașinile și echipamentele echipajelor, fiecare o singură dată.
func resourcesOf(crews []domain.FieldOperationCrew) repository.FieldOperationConflictQuery {
	var q repository.FieldOperationConflictQuery
	add := func(list *[]int64, id *int64) {
		if id != nil && !slices.Contains(*list, *id) {
			*list = append(*list, *id)
		}
	}
	for _, crew := range crews {
		add(&q.OperatorIDs, crew.OperatorID)
		add(&q.MachineIDs, crew.MachineID)
		add(&q.ImplementIDs, crew.ImplementID)
	}
	return q
}

// validateCrews verifică echipajele de sprijin: rol de transport sau aprovizionare, cel puțin un
// utilaj sau un operator, cel mult MaxSupportCrews; nicio resursă nu apare în două echipaje.
func validateCrews(input *domain.FieldOperation, existing *dto.FieldOperationResponse) error {
	if input.SupportCrews != nil {
		if len(*input.SupportCrews) > domain.MaxSupportCrews {
			return fmt.Errorf("%w: cel mult %d echipaje de sprijin", ErrFieldOperationCrewInvalid, domain.MaxSupportCrews)
		}
		for index, crew := range *input.SupportCrews {
			if !crew.Role.IsSupport() {
				return fmt.Errorf("%w: echipajul %d trebuie să fie de transport sau de aprovizionare", ErrFieldOperationCrewInvalid, index+1)
			}
			if crew.IsEmpty() {
				return fmt.Errorf("%w: echipajul %d nu are nici utilaj, nici operator", ErrFieldOperationCrewInvalid, index+1)
			}
		}
	}
	seen := map[string]bool{}
	for _, crew := range allCrews(input, existing) {
		for kind, id := range map[string]*int64{"operator": crew.OperatorID, "machine": crew.MachineID, "implement": crew.ImplementID} {
			if id == nil {
				continue
			}
			key := fmt.Sprintf("%s:%d", kind, *id)
			if seen[key] {
				return ErrFieldOperationCrewDuplicate
			}
			seen[key] = true
		}
	}
	return nil
}

type resourceBusyError struct{ message string }

func (e *resourceBusyError) Error() string        { return e.message }
func (e *resourceBusyError) Is(target error) bool { return target == ErrFieldOperationResourceBusy }

// busyMessage: „Operatorul Ion Pop și mașina JD 6R sunt deja pe lucrarea #12 (Arat - Tarla Mare),
// aflată în lucru. Finalizeaz-o întâi.”
func busyMessage(conflict dto.FieldOperationConflict) string {
	labels := make([]string, 0, len(conflict.Shared))
	for _, shared := range conflict.Shared {
		labels = append(labels, resourceLabel(shared.Kind, shared.Name))
	}
	if len(labels) == 0 {
		for _, resource := range conflict.Resources {
			labels = append(labels, resourceLabel(resource, ""))
		}
	}
	who := strings.Join(labels, " și ")
	verb := "este"
	if len(labels) > 1 {
		verb = "sunt"
	}
	if who == "" {
		who, verb = "Resursele lucrării", "sunt"
	} else {
		who = strings.ToUpper(who[:1]) + who[1:]
	}
	return fmt.Sprintf("%s %s deja pe lucrarea #%d (%s - %s), aflată în lucru. Finalizeaz-o întâi.",
		who, verb, conflict.OperationID, conflict.OperationTypeName, conflict.FieldName)
}

func resourceLabel(resource, name string) string {
	var label string
	switch resource {
	case dto.ConflictResourceOperator:
		label = "operatorul"
	case dto.ConflictResourceMachine:
		label = "mașina"
	case dto.ConflictResourceImplement:
		label = "echipamentul"
	default:
		return resource
	}
	if name = strings.TrimSpace(name); name != "" {
		return label + " " + name
	}
	return label
}

func (s *FieldOperationService) Delete(id int64) error {
	existing, err := s.repo.GetByID(id)
	if err != nil {
		return err
	}
	if existing == nil {
		return ErrFieldOperationNotFound
	}
	if !isDeletableStatus(existing.Status) {
		return ErrFieldOperationNotDeletable
	}
	if err := s.repo.Delete(id); err != nil {
		if errors.Is(err, repository.ErrFieldOperationNotDeletable) {
			// ștearsă de altcineva între timp, sau pornită, finalizată ori cu consum (T98)
			current, getErr := s.repo.GetByID(id)
			if getErr != nil {
				return getErr
			}
			if current == nil {
				return ErrFieldOperationNotFound
			}
			return ErrFieldOperationNotDeletable
		}
		return err
	}
	return nil
}

// ErrFieldOperationNotDeletable: o lucrare pornită sau finalizată are ore lucrate, consum și cost în
// rapoarte; ștergerea ei ar lăsa stocul scăzut fără lucrarea care l-a folosit (T98).
var ErrFieldOperationNotDeletable = errors.New("doar o lucrare planificată sau anulată se poate șterge; una pornită sau finalizată are consum și ore înregistrate (corecțiile de stoc se fac din Stocuri)")

// isDeletableStatus: doar lucrările care n-au fost pornite (planificate sau anulate) se pot șterge.
func isDeletableStatus(status string) bool {
	return status == string(domain.FieldOperationStatusPlanned) || status == string(domain.FieldOperationStatusCanceled)
}

func (s *FieldOperationService) validate(input *domain.FieldOperation) error {
	if input == nil {
		return errors.New("datele operațiunii lipsesc")
	}
	if strings.TrimSpace(input.FieldID) == "" {
		return ErrFieldOperationFieldRequired
	}
	if err := s.resolveOperationType(input); err != nil {
		return err
	}
	if input.Status != "" && !isValidFieldOperationStatus(input.Status) {
		return ErrFieldOperationInvalidStatus
	}
	if input.AreaPlannedHa != nil && *input.AreaPlannedHa < 0 {
		return errors.New("suprafața planificată nu poate fi negativă")
	}
	if input.AreaPlannedHa != nil {
		if err := checkAreaWithinField(s.repo, input.FieldID, *input.AreaPlannedHa, "planificată"); err != nil {
			return err
		}
	}
	if input.PlannedStartAt != nil && input.PlannedEndAt != nil &&
		input.PlannedEndAt.Before(*input.PlannedStartAt) {
		return ErrFieldOperationBadDates
	}
	return s.validateAssetCompatibility(input)
}

// resolveOperationType aplică regula tipului: cu template, operațiunea moștenește tipul lui și nu
// reține unul propriu (un tip trimis trebuie să fie același); fără template, tipul e obligatoriu.
func (s *FieldOperationService) resolveOperationType(input *domain.FieldOperation) error {
	if input.OperationTemplateID == nil {
		if input.OperationType == "" {
			return ErrFieldOperationTypeRequired
		}
		if !input.OperationType.IsValid() {
			return ErrFieldOperationTypeInvalid
		}
		return nil
	}
	templateType, err := s.repo.GetTemplateOperationType(*input.OperationTemplateID)
	if err != nil {
		return err
	}
	if templateType == "" {
		return ErrFieldOperationTemplateNotFound
	}
	if input.OperationType != "" && input.OperationType != templateType {
		return ErrFieldOperationTypeMismatch
	}
	input.OperationType = ""
	return nil
}

// validateAssetCompatibility verifică mașina și echipamentul față de tipurile acceptate de
// template. Un template fără tipuri, sau o operațiune fără template, acceptă orice.
func (s *FieldOperationService) validateAssetCompatibility(input *domain.FieldOperation) error {
	if input.OperationTemplateID == nil || (input.MachineID == nil && input.ImplementID == nil) {
		return nil
	}
	c, err := s.repo.GetAssetCompatibility(*input.OperationTemplateID, input.MachineID, input.ImplementID)
	if err != nil {
		return err
	}
	if !typeAllowed(c.TemplateMachineTypes, c.MachineType) {
		return ErrFieldOperationMachineIncompatible
	}
	if !typeAllowed(c.TemplateImplementTypes, c.ImplementType) {
		return ErrFieldOperationImplementIncompatible
	}
	return nil
}

// validateActiveReferences refuză un teren, template, mașină, echipament sau operator șters
// (arhivat), din oricare echipaj. La editare se verifică doar ce se adaugă: o lucrare veche rămâne
// editabilă și după ce mașina ei a fost scoasă din flotă.
func (s *FieldOperationService) validateActiveReferences(input *domain.FieldOperation, existing *dto.FieldOperationResponse) error {
	chosen := crewResources(input, existing)
	refs := repository.FieldOperationReferences{
		FieldID:      input.FieldID,
		TemplateID:   input.OperationTemplateID,
		MachineIDs:   chosen.MachineIDs,
		ImplementIDs: chosen.ImplementIDs,
		OperatorIDs:  chosen.OperatorIDs,
	}
	if existing != nil {
		if refs.FieldID == existing.FieldID {
			refs.FieldID = ""
		}
		refs.TemplateID = changedID(refs.TemplateID, existing.OperationTemplateID)
		saved := savedCrewResources(existing)
		refs.MachineIDs = addedIDs(refs.MachineIDs, saved.MachineIDs)
		refs.ImplementIDs = addedIDs(refs.ImplementIDs, saved.ImplementIDs)
		refs.OperatorIDs = addedIDs(refs.OperatorIDs, saved.OperatorIDs)
	}
	archived, err := s.repo.ArchivedReferences(refs)
	if err != nil {
		return err
	}
	if len(archived) > 0 {
		return fmt.Errorf("%w: %s", ErrFieldOperationArchivedReference, strings.Join(archived, ", "))
	}
	// doar operatorii adăugați acum: o lucrare veche cu alt cont în echipaj rămâne editabilă
	notOperators, err := s.repo.NonOperators(refs.OperatorIDs)
	if err != nil {
		return err
	}
	if len(notOperators) > 0 {
		return fmt.Errorf("%w; nu sunt operatori: %s", ErrFieldOperationNotOperator, strings.Join(notOperators, ", "))
	}
	return nil
}

// ErrFieldOperationNotOperator: în echipaje intră doar conturile cu rolul operator (T101). Interfața
// oferă doar operatori, dar API-ul primea orice cont (ex. managerul).
var ErrFieldOperationNotOperator = errors.New("în echipaje se pot pune doar utilizatori cu rolul de operator")

// changedID întoarce id-ul nou doar dacă diferă de cel existent.
func changedID(next, current *int64) *int64 {
	if next != nil && current != nil && *next == *current {
		return nil
	}
	return next
}

// addedIDs sunt id-urile din next care nu erau deja în current.
func addedIDs(next, current []int64) []int64 {
	added := make([]int64, 0, len(next))
	for _, id := range next {
		if !slices.Contains(current, id) {
			added = append(added, id)
		}
	}
	return added
}

func typeAllowed(allowed []string, assetType string) bool {
	return assetType == "" || len(allowed) == 0 || slices.Contains(allowed, assetType)
}

func validateStartReadiness(operation *dto.FieldOperationResponse) error {
	if operation.Status != string(domain.FieldOperationStatusPlanned) &&
		operation.Status != string(domain.FieldOperationStatusInProgress) {
		return ErrFieldOperationCannotStart
	}
	if operation.MachineID != nil && !isActiveAssetStatus(operation.MachineStatus) {
		return ErrFieldOperationResourcesUnavailable
	}
	if operation.ImplementID != nil && !isActiveAssetStatus(operation.ImplementStatus) {
		return ErrFieldOperationResourcesUnavailable
	}
	// toate utilajele pornesc odată cu lucrarea, deci și cele de sprijin trebuie să fie active
	for _, crew := range operation.SupportCrews {
		if crew.MachineID != nil && !isActiveAssetStatus(crew.MachineStatus) {
			return ErrFieldOperationResourcesUnavailable
		}
		if crew.ImplementID != nil && !isActiveAssetStatus(crew.ImplementStatus) {
			return ErrFieldOperationResourcesUnavailable
		}
	}
	return nil
}

func isActiveAssetStatus(status *string) bool {
	return status != nil && *status == string(domain.AssetStatusActive)
}

func isValidFieldOperationStatus(status domain.FieldOperationStatus) bool {
	switch status {
	case domain.FieldOperationStatusPlanned,
		domain.FieldOperationStatusInProgress,
		domain.FieldOperationStatusCompleted,
		domain.FieldOperationStatusCanceled:
		return true
	default:
		return false
	}
}

// Reschedule mută o lucrare planificată pe alt interval (calendarul, T78). Suprapunerile rămân
// doar avertisment, ca la planificarea din formular; pornirea le verifică oricum.
func (s *FieldOperationService) Reschedule(id int64, start time.Time, end *time.Time) (*dto.FieldOperationResponse, error) {
	existing, err := s.repo.GetByID(id)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, ErrFieldOperationNotFound
	}
	if existing.Status != string(domain.FieldOperationStatusPlanned) {
		return nil, ErrFieldOperationNotPlanned
	}
	if end != nil && end.Before(start) {
		return nil, ErrFieldOperationBadDates
	}
	if err := s.repo.UpdateSchedule(id, start, end); err != nil {
		return nil, err
	}
	return s.repo.GetByID(id)
}
