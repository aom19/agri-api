package usecase

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/repository"
)

var (
	ErrInvalidStockMovement  = errors.New("mișcare de stoc invalidă")
	ErrStockMovementNotFound = errors.New("mișcarea de stoc nu există")
)

// manualReasons sunt motivele care se pot înregistra direct din API. Returul de la lucrare (T63)
// și alimentarea (T62) vor avea fluxurile lor.
var manualReasons = map[domain.StockMovementReason]bool{
	domain.ReasonPurchase:    true,
	domain.ReasonSale:        true,
	domain.ReasonConsumption: true,
	domain.ReasonHarvest:     true,
	domain.ReasonInventory:   true,
}

type StockMovementService struct {
	db   *sql.DB
	repo repository.StockMovementRepository
	// now se poate înlocui în teste
	now func() time.Time
}

func NewStockMovementService(db *sql.DB, repo repository.StockMovementRepository) *StockMovementService {
	return &StockMovementService{db: db, repo: repo, now: time.Now}
}

func (service *StockMovementService) List(filter domain.StockMovementFilter) ([]domain.StockMovement, error) {
	return service.repo.List(filter)
}

// ListPage întoarce mișcările filtrate; cu page, doar pagina cerută și totalul.
func (service *StockMovementService) ListPage(filter domain.StockMovementFilter, page *domain.PageRequest) ([]domain.StockMovement, int, error) {
	return service.repo.ListPage(filter, page)
}

// Summary adună mișcările care trec de filtru, pentru totalurile de sub tabel.
func (service *StockMovementService) Summary(filter domain.StockMovementFilter) (*domain.StockMovementSummary, error) {
	return service.repo.Summary(filter)
}

// FilterOptions întoarce partenerii și autorii folosiți deja (pentru filtrele paginilor).
func (service *StockMovementService) FilterOptions(reasons []domain.StockMovementReason) (*domain.StockMovementFilterOptions, error) {
	return service.repo.FilterOptions(reasons)
}

// stockHistoryLimit e numărul maxim de puncte din graficele unei resurse.
const stockHistoryLimit = 2000

// History întoarce evoluția stocului și a prețului mediu al resursei în perioada [from, to).
func (service *StockMovementService) History(resourceID int64, from, to *time.Time) (*domain.StockHistory, error) {
	if resourceID <= 0 {
		return nil, ErrResourceNotFound
	}
	if from != nil && to != nil && !from.Before(*to) {
		return nil, fmt.Errorf("%w: perioada trebuie să înceapă înainte să se termine", ErrInvalidStockMovement)
	}
	return service.repo.History(resourceID, from, to, stockHistoryLimit)
}

// stockBatchMaxLines limitează un document cu mai multe produse.
const stockBatchMaxLines = 50

// CreateBatch înregistrează un document cu mai multe produse (achiziție sau vânzare) într-o
// singură tranzacție: ori intră toate liniile, ori niciuna. Resursele se blochează în ordinea
// id-urilor, ca două documente simultane să nu se blocheze reciproc; aceeași resursă poate
// apărea pe mai multe linii, iar fiecare linie pornește de la stocul lăsat de cea dinainte.
func (service *StockMovementService) CreateBatch(input domain.StockMovementBatchInput) ([]*StockMovementResult, error) {
	invalid := func(message string) error {
		return fmt.Errorf("%w: %s", ErrInvalidStockMovement, message)
	}
	if !input.Reason.HasDocumentPrice() {
		return nil, invalid("un document cu mai multe produse e o achiziție sau o vânzare")
	}
	if len(input.Lines) == 0 {
		return nil, invalid("documentul are cel puțin un produs")
	}
	if len(input.Lines) > stockBatchMaxLines {
		return nil, invalid(fmt.Sprintf("documentul are cel mult %d produse", stockBatchMaxLines))
	}
	specs := make([]movementSpec, len(input.Lines))
	resourceIDs := []int64{}
	seen := map[int64]bool{}
	for i, line := range input.Lines {
		notes := strings.TrimSpace(line.Notes)
		if notes == "" {
			notes = input.Notes
		}
		spec, err := service.validateInput(domain.StockMovementInput{
			ResourceID:     line.ResourceID,
			Reason:         input.Reason,
			Quantity:       line.Quantity,
			UnitPrice:      line.UnitPrice,
			OperationDate:  input.OperationDate,
			Counterparty:   input.Counterparty,
			DocumentNumber: input.DocumentNumber,
			Notes:          notes,
			ActorID:        input.ActorID,
		})
		if err != nil {
			return nil, fmt.Errorf("linia %d: %w", i+1, err)
		}
		specs[i] = spec
		if !seen[line.ResourceID] {
			seen[line.ResourceID] = true
			resourceIDs = append(resourceIDs, line.ResourceID)
		}
	}
	sort.Slice(resourceIDs, func(a, b int) bool { return resourceIDs[a] < resourceIDs[b] })

	tx, err := service.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	locks := make(map[int64]*repository.StockLock, len(resourceIDs))
	for _, id := range resourceIDs {
		lock, err := service.repo.LockStock(tx, id)
		if err != nil {
			return nil, err
		}
		if lock == nil {
			return nil, ErrResourceNotFound
		}
		locks[id] = lock
	}

	results := make([]*StockMovementResult, len(specs))
	for i, spec := range specs {
		lock := locks[input.Lines[i].ResourceID]
		movement, err := buildMovement(lock, spec)
		if err != nil {
			return nil, fmt.Errorf("linia %d (%s): %w", i+1, lock.ResourceName, err)
		}
		if err := service.repo.ApplyMovement(tx, movement); err != nil {
			return nil, err
		}
		// linia următoare pe aceeași resursă pornește de la stocul și prețul mediu de acum
		lock.Quantity = movement.ResultingQuantity
		if movement.ResultingAveragePrice != nil {
			lock.PriceUnit = *movement.ResultingAveragePrice
		}
		results[i] = newStockMovementResult(lock, movement)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return results, nil
}

// StockMovementResult conține mișcarea înregistrată și starea stocului față de pragul minim.
type StockMovementResult struct {
	Movement     *domain.StockMovement
	Minimum      float64
	BelowMinimum bool
}

// Create înregistrează o mișcare manuală: achiziție, vânzare, consum, recoltă sau inventar.
func (service *StockMovementService) Create(input domain.StockMovementInput) (*StockMovementResult, error) {
	spec, err := service.validateInput(input)
	if err != nil {
		return nil, err
	}

	tx, err := service.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	lock, err := service.repo.LockStock(tx, input.ResourceID)
	if err != nil {
		return nil, err
	}
	if lock == nil {
		return nil, ErrResourceNotFound
	}

	movement, err := buildMovement(lock, spec)
	if err != nil {
		return nil, err
	}
	if err := service.repo.ApplyMovement(tx, movement); err != nil {
		if errors.Is(err, repository.ErrForeignKeyViolation) {
			return nil, fmt.Errorf("%w: cultura pe teren sau lucrarea indicată nu există", ErrInvalidStockMovement)
		}
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return newStockMovementResult(lock, movement), nil
}

// Reverse anulează o achiziție sau o vânzare printr-o mișcare inversă, cu aceleași date de
// document. Mișcarea originală rămâne neschimbată; o mișcare se poate anula o singură dată.
func (service *StockMovementService) Reverse(movementID int64, notes string, actorID *int64) (*StockMovementResult, error) {
	tx, err := service.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	original, err := service.repo.LockMovement(tx, movementID)
	if err != nil {
		return nil, err
	}
	if original == nil {
		return nil, ErrStockMovementNotFound
	}
	if !original.Reason.HasDocumentPrice() {
		return nil, fmt.Errorf("%w: se pot anula doar achizițiile și vânzările", ErrInvalidStockMovement)
	}
	if original.ReversalOfID != nil {
		return nil, fmt.Errorf("%w: mișcarea este deja o anulare", ErrInvalidStockMovement)
	}
	if original.ReversedByID != nil {
		return nil, fmt.Errorf("%w: mișcarea a fost deja anulată", ErrInvalidStockMovement)
	}

	lock, err := service.repo.LockStock(tx, original.ResourceID)
	if err != nil {
		return nil, err
	}
	if lock == nil {
		return nil, ErrResourceNotFound
	}

	quantity := math.Abs(original.QuantityDelta)
	direction := domain.StockMovementIn
	if original.MovementType == domain.StockMovementIn {
		direction = domain.StockMovementOut
	}
	// Achiziția anulată iese din stoc la prețul cu care a intrat; vânzarea anulată se întoarce
	// la costul cu care a ieșit.
	cost := 0.0
	if original.UnitCost != nil {
		cost = *original.UnitCost
	}
	text := strings.TrimSpace(notes)
	if text == "" {
		text = fmt.Sprintf("Anulare %s #%d", strings.ToLower(original.Reason.Label()), original.ID)
	}
	spec := movementSpec{
		Reason:         original.Reason,
		Direction:      direction,
		Quantity:       quantity,
		UnitCost:       &cost,
		AffectsAverage: true,
		DocumentPrice:  original.DocumentUnitPrice,
		DocumentSign:   -1,
		OperationDate:  service.today(),
		Counterparty:   original.Counterparty,
		DocumentNumber: original.DocumentNumber,
		Notes:          text,
		ActorID:        actorID,
		ReversalOfID:   &original.ID,
	}
	movement, err := buildMovement(lock, spec)
	if err != nil {
		return nil, err
	}
	if err := service.repo.ApplyMovement(tx, movement); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return newStockMovementResult(lock, movement), nil
}

func newStockMovementResult(lock *repository.StockLock, movement *domain.StockMovement) *StockMovementResult {
	return &StockMovementResult{
		Movement:     movement,
		Minimum:      lock.Minimum,
		BelowMinimum: lock.Minimum > 0 && movement.ResultingQuantity <= lock.Minimum,
	}
}

func (service *StockMovementService) today() string {
	return service.now().In(farmLocation()).Format("2006-01-02")
}

// validateInput verifică cererea și o transformă în specificația mișcării.
func (service *StockMovementService) validateInput(input domain.StockMovementInput) (movementSpec, error) {
	invalid := func(message string) (movementSpec, error) {
		return movementSpec{}, fmt.Errorf("%w: %s", ErrInvalidStockMovement, message)
	}
	if input.ResourceID <= 0 {
		return invalid("resursa este obligatorie")
	}
	if !input.Reason.IsValid() {
		return invalid("motivul trebuie să fie purchase, sale, consumption, harvest sau inventory")
	}
	if !manualReasons[input.Reason] {
		return invalid(fmt.Sprintf("„%s” nu se înregistrează manual", input.Reason.Label()))
	}
	if input.Reason == domain.ReasonInventory {
		if input.Quantity < 0 {
			return invalid("nivelul din inventar nu poate fi negativ")
		}
	} else if input.Quantity <= 0 {
		return invalid("cantitatea trebuie să fie pozitivă")
	}
	if input.Reason.HasDocumentPrice() {
		if input.UnitPrice == nil {
			return invalid(fmt.Sprintf("prețul unitar este obligatoriu la %s", strings.ToLower(input.Reason.Label())))
		}
		if *input.UnitPrice < 0 {
			return invalid("prețul unitar nu poate fi negativ")
		}
	}
	if input.FieldOperationID != nil && input.Reason != domain.ReasonConsumption {
		return invalid("doar consumul se leagă de o lucrare")
	}
	if input.FieldCropID != nil && input.Reason != domain.ReasonHarvest {
		return invalid("doar recolta se leagă de o cultură pe teren")
	}

	today := service.today()
	date := strings.TrimSpace(input.OperationDate)
	if date == "" {
		date = today
	}
	if _, err := time.Parse("2006-01-02", date); err != nil {
		return invalid("data operațiunii trebuie să fie YYYY-MM-DD")
	}
	if date > today {
		return invalid("data operațiunii nu poate fi în viitor")
	}
	counterparty := strings.TrimSpace(input.Counterparty)
	document := strings.TrimSpace(input.DocumentNumber)
	if len([]rune(counterparty)) > 200 {
		return invalid("furnizorul sau clientul are cel mult 200 de caractere")
	}
	if len([]rune(document)) > 100 {
		return invalid("numărul documentului are cel mult 100 de caractere")
	}

	spec := movementSpec{
		Reason:           input.Reason,
		Direction:        input.Reason.Direction(),
		Quantity:         input.Quantity,
		FieldOperationID: input.FieldOperationID,
		FieldCropID:      input.FieldCropID,
		OperationDate:    date,
		Counterparty:     counterparty,
		DocumentNumber:   document,
		Notes:            strings.TrimSpace(input.Notes),
		ActorID:          input.ActorID,
	}
	switch input.Reason {
	case domain.ReasonPurchase:
		// achiziția intră la prețul din document și mută prețul mediu
		spec.UnitCost = input.UnitPrice
		spec.AffectsAverage = true
		spec.DocumentPrice = input.UnitPrice
	case domain.ReasonSale:
		// vânzarea iese la prețul mediu; prețul de vânzare rămâne pe document
		spec.DocumentPrice = input.UnitPrice
	}
	return spec, nil
}

// movementSpec descrie o mișcare înainte de a fi aplicată pe stocul blocat.
type movementSpec struct {
	Reason    domain.StockMovementReason
	Direction domain.StockMovementType
	// Quantity: cantitatea mutată; la inventar, noul nivel.
	Quantity float64
	// UnitCost: costul unitar în stoc; fără el, prețul mediu curent.
	UnitCost *float64
	// AffectsAverage: mișcarea intră (sau iese) în prețul mediu cu costul ei — achizițiile
	// și anulările lor. Celelalte mișcări folosesc prețul mediu și nu îl schimbă.
	AffectsAverage bool
	// DocumentPrice / DocumentSign: prețul din document; o anulare are totalul negativ.
	DocumentPrice    *float64
	DocumentSign     float64
	FieldOperationID *int64
	FieldCropID      *int64
	// MachineID: utilajul alimentat (doar la motivul refuel, T59).
	MachineID      *int64
	OperationDate  string
	Counterparty   string
	DocumentNumber string
	Notes          string
	ActorID        *int64
	ReversalOfID   *int64
}

// systemMovement e o mișcare generată de aplicație (consum la finalizare, recoltă, stoc inițial),
// datată azi și evaluată la prețul mediu.
func systemMovement(reason domain.StockMovementReason, direction domain.StockMovementType, quantity float64, fieldOperationID *int64, notes string, actorID *int64) movementSpec {
	return movementSpec{
		Reason:           reason,
		Direction:        direction,
		Quantity:         quantity,
		FieldOperationID: fieldOperationID,
		OperationDate:    time.Now().In(farmLocation()).Format("2006-01-02"),
		Notes:            notes,
		ActorID:          actorID,
	}
}

// buildMovement calculează variația, cantitatea rezultată, costul și noul preț mediu pentru
// stocul blocat al unei resurse.
//
// Prețul mediu ponderat se schimbă doar la achiziții (și la anularea lor):
//
//	nou = (stoc × preț mediu ± cantitate × preț achiziție) / (stoc ± cantitate)
//
// Ieșirile se evaluează la prețul mediu din acel moment, iar inventarul și recolta nu îl schimbă.
func buildMovement(lock *repository.StockLock, spec movementSpec) (*domain.StockMovement, error) {
	var delta float64
	switch spec.Direction {
	case domain.StockMovementIn:
		delta = spec.Quantity
	case domain.StockMovementOut:
		delta = -spec.Quantity
	case domain.StockMovementAdjustment:
		delta = spec.Quantity - lock.Quantity
	default:
		return nil, ErrInvalidStockMovement
	}
	delta = roundQuantity(delta)

	resulting := roundQuantity(lock.Quantity + delta)
	if resulting < 0 {
		return nil, fmt.Errorf("%w: stoc insuficient (disponibil %.3f, necesar %.3f)", ErrInvalidStockMovement, lock.Quantity, spec.Quantity)
	}

	cost := lock.PriceUnit
	if spec.UnitCost != nil && *spec.UnitCost >= 0 {
		cost = *spec.UnitCost
	}
	total := roundMoney(math.Abs(delta) * cost)

	average := lock.PriceUnit
	if spec.AffectsAverage {
		average = weightedAverage(lock.Quantity, lock.PriceUnit, delta, cost)
	}

	movement := &domain.StockMovement{
		ResourceID:            lock.ResourceID,
		ResourceName:          lock.ResourceName,
		Category:              lock.Category,
		FieldOperationID:      spec.FieldOperationID,
		FieldCropID:           spec.FieldCropID,
		MachineID:             spec.MachineID,
		MovementType:          spec.Direction,
		Reason:                spec.Reason,
		ReasonLabel:           spec.Reason.Label(),
		OperationDate:         spec.OperationDate,
		QuantityDelta:         delta,
		ResultingQuantity:     resulting,
		UnitCost:              &cost,
		TotalCost:             &total,
		ResultingAveragePrice: &average,
		Counterparty:          spec.Counterparty,
		DocumentNumber:        spec.DocumentNumber,
		Notes:                 spec.Notes,
		ActorID:               spec.ActorID,
		ReversalOfID:          spec.ReversalOfID,
	}
	if spec.DocumentPrice != nil {
		price := *spec.DocumentPrice
		sign := spec.DocumentSign
		if sign == 0 {
			sign = 1
		}
		documentTotal := roundMoney(sign * math.Abs(delta) * price)
		movement.DocumentUnitPrice = &price
		movement.DocumentTotal = &documentTotal
	}
	return movement, nil
}

// weightedAverage este prețul mediu după ce intră (delta > 0) sau iese (delta < 0) o cantitate
// cu costul ei. Fără stoc rămas, prețul mediu nu se schimbă (sau devine prețul intrării).
func weightedAverage(stock, average, delta, cost float64) float64 {
	resulting := stock + delta
	if resulting <= 0 {
		if delta > 0 {
			return roundPrice(cost)
		}
		return roundPrice(average)
	}
	if stock <= 0 {
		return roundPrice(cost)
	}
	value := stock*average + delta*cost
	return roundPrice(math.Max(value/resulting, 0))
}

// roundQuantity rotunjește la precizia coloanelor de cantitate (4 zecimale), ca suma
// variațiilor salvate să fie egală cu cantitatea salvată a resursei.
func roundQuantity(value float64) float64 {
	return math.Round(value*10000) / 10000
}

// roundPrice rotunjește la precizia prețului (NUMERIC(14,4)).
func roundPrice(value float64) float64 {
	return math.Round(value*10000) / 10000
}

// roundMoney rotunjește la bani (NUMERIC(16,2)).
func roundMoney(value float64) float64 {
	return math.Round(value*100) / 100
}

// farmLocation e fusul orar al fermei; data operațiunii e ziua de acolo.
func farmLocation() *time.Location {
	if location, err := time.LoadLocation("Europe/Chisinau"); err == nil {
		return location
	}
	return time.UTC
}
