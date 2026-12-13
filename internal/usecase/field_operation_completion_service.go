package usecase

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/dto"
	"agri-api/internal/repository"
)

var ErrFieldOperationNotCompletable = errors.New("operațiunea nu poate fi finalizată")

// FieldOperationCompletionService finalizează o operațiune pe teren înregistrând datele
// reale (timp, suprafață, combustibil, ore mașină) și consumul de resurse din stoc,
// totul într-o singură tranzacție.
type FieldOperationCompletionService struct {
	db        *sql.DB
	ops       repository.FieldOperationRepository
	movements repository.StockMovementRepository
}

func NewFieldOperationCompletionService(
	db *sql.DB,
	ops repository.FieldOperationRepository,
	movements repository.StockMovementRepository,
) *FieldOperationCompletionService {
	return &FieldOperationCompletionService{db: db, ops: ops, movements: movements}
}

// CompletionResult conține operațiunea actualizată și mișcările de stoc generate.
type CompletionResult struct {
	Operation *dto.FieldOperationResponse
	Movements []domain.StockMovement
	// Stocurile care au ajuns sub pragul minim după consum.
	LowStocks []repository.StockLock
}

func (service *FieldOperationCompletionService) Complete(id int64, completion domain.FieldOperationCompletion, actorID *int64) (*CompletionResult, error) {
	existing, err := service.ops.GetByID(id)
	if err != nil {
		return nil, err
	}
	return service.complete(existing, completion, actorID, func() (*dto.FieldOperationResponse, error) {
		return service.ops.GetByID(id)
	})
}

func (service *FieldOperationCompletionService) CompleteForAssignedUser(id int64, userID int64, completion domain.FieldOperationCompletion, actorID *int64) (*CompletionResult, error) {
	existing, err := service.ops.GetByIDForAssignedUser(id, userID)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		if err := ensureMainOperator(existing, userID); err != nil {
			return nil, err
		}
	}
	return service.complete(existing, completion, actorID, func() (*dto.FieldOperationResponse, error) {
		return service.ops.GetByIDForAssignedUser(id, userID)
	})
}

func (service *FieldOperationCompletionService) complete(
	existing *dto.FieldOperationResponse,
	completion domain.FieldOperationCompletion,
	actorID *int64,
	reload func() (*dto.FieldOperationResponse, error),
) (*CompletionResult, error) {
	if existing == nil {
		return nil, ErrFieldOperationNotFound
	}
	if err := ensureCompletable(existing.Status); err != nil {
		return nil, err
	}
	if err := validateCompletion(completion); err != nil {
		return nil, err
	}
	if completion.AreaCompletedHa != nil {
		if err := checkAreaWithinField(service.ops, existing.FieldID, *completion.AreaCompletedHa, "realizată"); err != nil {
			return nil, fmt.Errorf("%w: %w", ErrFieldOperationNotCompletable, err)
		}
	}
	crewHours, err := supportCrewHours(existing, completion)
	if err != nil {
		return nil, err
	}

	now := time.Now()
	endAt := now
	if completion.ActualEndAt != nil {
		// aceeași toleranță de ceas ca la zilele de lucru (T143); data ajunge și pe mișcarea de stoc
		if completion.ActualEndAt.After(now.Add(pressClockSkew)) {
			return nil, fmt.Errorf("%w: sfârșitul real este în viitor; verifică data și ceasul", ErrFieldOperationNotCompletable)
		}
		if completion.ActualEndAt.Before(now) {
			endAt = *completion.ActualEndAt
		}
	} else {
		// fără zi deschisă, lucrarea s-a terminat la sfârșitul ultimei zile de lucru (T72):
		// „Am terminat” apăsat a doua zi sau zile introduse în urmă
		last, err := service.ops.LastWorkEnd(existing.ID)
		if err != nil {
			return nil, err
		}
		if last != nil {
			endAt = *last
		}
	}
	if existing.ActualStartAt != nil && endAt.Before(*existing.ActualStartAt) {
		return nil, fmt.Errorf("%w: sfârșitul real este înaintea pornirii", ErrFieldOperationNotCompletable)
	}

	usages, err := service.resolveResourceUsage(existing, completion)
	if err != nil {
		return nil, err
	}

	tx, err := service.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	if err := service.ops.Complete(tx, existing.ID, completion, endAt); err != nil {
		if errors.Is(err, repository.ErrFieldOperationNotActive) {
			// altă finalizare (sau o anulare) a ajuns înaintea acesteia: nimic nu se scade (T96)
			return nil, service.notActiveAnymore(reload)
		}
		return nil, err
	}
	// contorul utilajelor crește cu orele din zilele de lucru de după ultima citire de pe bord
	// (T61); orele tastate rămân doar pentru clienții vechi
	machineHours := func(machineID int64) (float64, error) {
		if completion.MachineHours != nil {
			return *completion.MachineHours, nil
		}
		return service.ops.WorkedHoursSinceMeter(tx, existing.ID, machineID)
	}
	if existing.MachineID != nil {
		hours, err := machineHours(*existing.MachineID)
		if err != nil {
			return nil, err
		}
		if hours > 0 {
			if err := service.ops.AddMachineHours(tx, *existing.MachineID, hours); err != nil {
				return nil, err
			}
		}
	}
	for _, crew := range crewHours {
		if crew.corrected {
			if err := service.ops.SetCrewHours(tx, existing.ID, crew.crewID, crew.hours); err != nil {
				return nil, err
			}
		}
		if crew.machineID == nil {
			continue
		}
		hours := crew.hours
		if !crew.corrected {
			if hours, err = machineHours(*crew.machineID); err != nil {
				return nil, err
			}
		}
		if hours > 0 {
			if err := service.ops.AddMachineHours(tx, *crew.machineID, hours); err != nil {
				return nil, err
			}
		}
	}

	result := &CompletionResult{Movements: []domain.StockMovement{}, LowStocks: []repository.StockLock{}}
	consume := func(usage domain.FieldOperationResourceUsage, notes string) error {
		if usage.Quantity <= 0 {
			return nil
		}
		lock, err := service.movements.LockStock(tx, usage.ResourceID)
		if err != nil {
			return err
		}
		if lock == nil {
			return fmt.Errorf("%w: resursa #%d nu există", ErrFieldOperationNotCompletable, usage.ResourceID)
		}
		if lock.Category == fuelCategory {
			return fmt.Errorf("%w: „%s” nu se scade la finalizare: combustibilul vine din alimentări", ErrFieldOperationNotCompletable, lock.ResourceName)
		}
		operationID := existing.ID
		spec := systemMovement(domain.ReasonConsumption, domain.StockMovementOut, usage.Quantity, &operationID, notes, actorID)
		spec.OperationDate = endAt.In(farmLocation()).Format("2006-01-02")
		movement, err := buildMovement(lock, spec)
		if err != nil {
			return fmt.Errorf("resursa #%d: %w", usage.ResourceID, err)
		}
		if err := service.movements.ApplyMovement(tx, movement); err != nil {
			return err
		}
		result.Movements = append(result.Movements, *movement)
		if lock.Minimum > 0 && movement.ResultingQuantity <= lock.Minimum {
			lock.Quantity = movement.ResultingQuantity
			result.LowStocks = append(result.LowStocks, *lock)
		}
		return nil
	}
	for _, usage := range usages {
		if err := consume(usage, "Consum la finalizarea operațiunii"); err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	result.Operation, err = reload()
	if err != nil {
		return nil, err
	}
	return result, nil
}

// fuelCategory este categoria resurselor de combustibil.
const fuelCategory = "fuel"

func validateCompletion(completion domain.FieldOperationCompletion) error {
	if completion.AreaCompletedHa != nil && *completion.AreaCompletedHa < 0 {
		return fmt.Errorf("%w: suprafața realizată nu poate fi negativă", ErrFieldOperationNotCompletable)
	}
	// T62: combustibilul vine din alimentări; scăzut și la finalizare, ar ieși de două ori din stoc
	if completion.FuelUsedL != nil && *completion.FuelUsedL != 0 {
		return fmt.Errorf("%w: combustibilul nu se mai introduce la finalizare, vine din alimentări", ErrFieldOperationNotCompletable)
	}
	if completion.MachineHours != nil && *completion.MachineHours < 0 {
		return fmt.Errorf("%w: orele de mașină nu pot fi negative", ErrFieldOperationNotCompletable)
	}
	for _, usage := range completion.Resources {
		if usage.ResourceID <= 0 || usage.Quantity < 0 {
			return fmt.Errorf("%w: consum de resurse invalid", ErrFieldOperationNotCompletable)
		}
	}
	return nil
}

// crewMachineHours sunt orele utilajului unui echipaj de sprijin, la finalizare.
type crewMachineHours struct {
	crewID    int64
	machineID *int64
	hours     float64
	// corrected: orele au fost date explicit (altfel sunt cele ale lucrării).
	corrected bool
}

// supportCrewHours ia orele corectate la finalizare pentru echipajele de sprijin; celelalte
// primesc orele lucrării, din zilele de lucru. Orele se adaugă la contorul utilajului.
func supportCrewHours(existing *dto.FieldOperationResponse, completion domain.FieldOperationCompletion) ([]crewMachineHours, error) {
	corrections := map[int64]float64{}
	for _, item := range completion.CrewHours {
		if item.MachineHours < 0 {
			return nil, fmt.Errorf("%w: orele de mașină nu pot fi negative", ErrFieldOperationNotCompletable)
		}
		corrections[item.CrewID] = item.MachineHours
	}
	result := make([]crewMachineHours, 0, len(existing.SupportCrews))
	for _, crew := range existing.SupportCrews {
		item := crewMachineHours{crewID: crew.ID, machineID: crew.MachineID}
		if hours, ok := corrections[crew.ID]; ok {
			item.hours, item.corrected = hours, true
			delete(corrections, crew.ID)
		}
		result = append(result, item)
	}
	if len(corrections) > 0 {
		return nil, fmt.Errorf("%w: orele sunt pentru un echipaj care nu e al lucrării", ErrFieldOperationNotCompletable)
	}
	return result, nil
}

// resolveResourceUsage stabilește consumul de resurse, fără combustibilul raportat:
//   - cu consume_from_template, pornește de la normele șablonului (normă × suprafață), iar
//     resursele trimise explicit înlocuiesc norma aceleiași resurse sau se adaugă;
//   - altfel, doar resursele trimise explicit.
//
// Combustibilul nu e aici: vine din alimentări (T62).
func (service *FieldOperationCompletionService) resolveResourceUsage(existing *dto.FieldOperationResponse, completion domain.FieldOperationCompletion) ([]domain.FieldOperationResourceUsage, error) {
	usages := []domain.FieldOperationResourceUsage{}
	if completion.ConsumeFromTemplate {
		estimate, err := service.estimateUsage(existing, completion.AreaCompletedHa)
		if err != nil {
			return nil, err
		}
		for _, item := range estimate {
			usages = append(usages, domain.FieldOperationResourceUsage{ResourceID: item.ResourceID, Quantity: item.Quantity})
		}
	}
	for _, explicit := range completion.Resources {
		usages = overrideUsage(usages, explicit)
	}
	return usages, nil
}

// overrideUsage înlocuiește cantitatea resursei deja prezente sau o adaugă.
func overrideUsage(usages []domain.FieldOperationResourceUsage, explicit domain.FieldOperationResourceUsage) []domain.FieldOperationResourceUsage {
	replaced := false
	for i := range usages {
		if usages[i].ResourceID == explicit.ResourceID {
			usages[i].Quantity = explicit.Quantity
			replaced = true
		}
	}
	if !replaced {
		usages = append(usages, explicit)
	}
	return usages
}

// operationArea este suprafața pe care se aplică normele: cea realizată sau, în lipsă, cea planificată.
func operationArea(existing *dto.FieldOperationResponse, areaCompleted *float64) float64 {
	if areaCompleted != nil {
		return *areaCompleted
	}
	if existing.AreaPlannedHa != nil {
		return *existing.AreaPlannedHa
	}
	return 0
}

// estimateUsage calculează consumul din normele șablonului: normă pe hectar × suprafață, fără
// combustibil, care vine din alimentări (T62); norma lui rămâne pentru comparație. Este singurul
// loc din aplicație unde se face acest calcul pentru o operațiune.
func (service *FieldOperationCompletionService) estimateUsage(existing *dto.FieldOperationResponse, areaCompleted *float64) ([]domain.ConsumptionEstimateItem, error) {
	items := []domain.ConsumptionEstimateItem{}
	if existing.OperationTemplateID == nil {
		return items, nil
	}
	norms, err := service.ops.GetTemplateResources(*existing.OperationTemplateID)
	if err != nil {
		return nil, err
	}
	area := operationArea(existing, areaCompleted)
	if area < 0 {
		area = 0
	}
	for _, norm := range norms {
		if norm.Category == fuelCategory {
			continue
		}
		items = append(items, domain.ConsumptionEstimateItem{
			ResourceID:      norm.ResourceID,
			ResourceName:    norm.ResourceName,
			Category:        norm.Category,
			Unit:            norm.Unit,
			QuantityPerUnit: norm.QuantityPerUnit,
			Quantity:        roundQuantity(norm.QuantityPerUnit * area),
		})
	}
	return items, nil
}

// Estimate întoarce previzualizarea consumului la finalizare, pentru suprafața dată
// (sau cea planificată).
func (service *FieldOperationCompletionService) Estimate(id int64, areaCompleted *float64) (*domain.ConsumptionEstimate, error) {
	existing, err := service.ops.GetByID(id)
	if err != nil {
		return nil, err
	}
	return service.estimate(existing, areaCompleted)
}

func (service *FieldOperationCompletionService) EstimateForAssignedUser(id, userID int64, areaCompleted *float64) (*domain.ConsumptionEstimate, error) {
	existing, err := service.ops.GetByIDForAssignedUser(id, userID)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		if err := ensureMainOperator(existing, userID); err != nil {
			return nil, err
		}
	}
	return service.estimate(existing, areaCompleted)
}

func (service *FieldOperationCompletionService) estimate(existing *dto.FieldOperationResponse, areaCompleted *float64) (*domain.ConsumptionEstimate, error) {
	if existing == nil {
		return nil, ErrFieldOperationNotFound
	}
	if areaCompleted != nil && *areaCompleted < 0 {
		return nil, fmt.Errorf("%w: suprafața realizată nu poate fi negativă", ErrFieldOperationNotCompletable)
	}
	items, err := service.estimateUsage(existing, areaCompleted)
	if err != nil {
		return nil, err
	}
	return &domain.ConsumptionEstimate{
		AreaHa: operationArea(existing, areaCompleted),
		Items:  items,
	}, nil
}

// ensureCompletable refuză finalizarea unei lucrări deja finalizate sau anulate.
func ensureCompletable(status string) error {
	switch status {
	case string(domain.FieldOperationStatusCompleted):
		return fmt.Errorf("%w: este deja finalizată", ErrFieldOperationNotCompletable)
	case string(domain.FieldOperationStatusCanceled):
		return fmt.Errorf("%w: este anulată", ErrFieldOperationNotCompletable)
	}
	return nil
}

// notActiveAnymore explică de ce lucrarea nu mai poate fi finalizată, după statusul ei de acum.
func (service *FieldOperationCompletionService) notActiveAnymore(reload func() (*dto.FieldOperationResponse, error)) error {
	current, err := reload()
	if err != nil {
		return err
	}
	if current == nil {
		return ErrFieldOperationNotFound
	}
	if err := ensureCompletable(current.Status); err != nil {
		return err
	}
	return fmt.Errorf("%w: %v", ErrFieldOperationNotCompletable, repository.ErrFieldOperationNotActive)
}
