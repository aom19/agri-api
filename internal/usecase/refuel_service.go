package usecase

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/repository"
)

var (
	ErrInvalidRefuel  = errors.New("alimentare invalidă")
	ErrRefuelNotFound = errors.New("alimentarea nu există")
)

const (
	// maxRefuelLiters prinde greșelile de tastare (un zero în plus); o combină are ~1000 L.
	maxRefuelLiters = 3000
	// Alimentările se pot trece și pentru zilele trecute (uitate), dar nu în viitor.
	maxRefuelAge        = 31 * 24 * time.Hour
	refuelFutureLeeway  = 10 * time.Minute
	maxRefuelNoteLength = 500
	maxHourMeter        = 100000
)

// RefuelService înregistrează alimentările utilajelor (T59): mișcarea de stoc (motiv „refuel”,
// la prețul mediu) și alimentarea se scriu în aceeași tranzacție.
type RefuelService struct {
	db        *sql.DB
	refuels   repository.RefuelRepository
	movements repository.StockMovementRepository
	now       func() time.Time
}

func NewRefuelService(db *sql.DB, refuels repository.RefuelRepository, movements repository.StockMovementRepository) *RefuelService {
	return &RefuelService{db: db, refuels: refuels, movements: movements, now: time.Now}
}

// RefuelResult este alimentarea salvată și mișcarea ei, pentru alerta de stoc sub minim.
type RefuelResult struct {
	Refuel   *domain.Refuel
	Movement *StockMovementResult
}

// RefuelValidationError spune ce e greșit; errors.Is(err, ErrInvalidRefuel) e adevărat.
type RefuelValidationError struct {
	Message string
}

func (err *RefuelValidationError) Error() string { return err.Message }

func (err *RefuelValidationError) Is(target error) bool { return target == ErrInvalidRefuel }

func refuelInvalid(message string) error {
	runes := []rune(message)
	if len(runes) > 0 {
		runes[0] = []rune(strings.ToUpper(string(runes[0])))[0]
	}
	return &RefuelValidationError{Message: string(runes)}
}

func (service *RefuelService) Create(input domain.RefuelInput) (*RefuelResult, error) {
	refueledAt, err := service.validate(&input)
	if err != nil {
		return nil, err
	}

	tx, err := service.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	machine, err := service.refuels.GetMachine(tx, input.MachineID)
	if err != nil {
		return nil, err
	}
	if machine == nil {
		return nil, refuelInvalid("utilajul nu există")
	}
	if machine.FuelType != nil && *machine.FuelType == string(domain.FuelTypeElectric) {
		return nil, refuelInvalid(fmt.Sprintf("„%s” este electric și nu se alimentează cu combustibil", machine.Name))
	}

	if err := service.checkHourMeter(tx, machine.ID, refueledAt, input.HourMeter, 0); err != nil {
		return nil, err
	}

	lock, err := service.movements.LockStock(tx, input.ResourceID)
	if err != nil {
		return nil, err
	}
	if lock == nil {
		return nil, ErrResourceNotFound
	}
	if lock.Category != "fuel" {
		return nil, refuelInvalid(fmt.Sprintf("„%s” nu este combustibil", lock.ResourceName))
	}

	notes := "Alimentare " + machine.Name
	if input.Notes != "" {
		notes += ": " + input.Notes
	}
	machineID := machine.ID
	movement, err := buildMovement(lock, movementSpec{
		Reason:        domain.ReasonRefuel,
		Direction:     domain.StockMovementOut,
		Quantity:      input.Liters,
		MachineID:     &machineID,
		OperationDate: refueledAt.In(farmLocation()).Format("2006-01-02"),
		Notes:         notes,
		ActorID:       input.ActorID,
	})
	if err != nil {
		if errors.Is(err, ErrInvalidStockMovement) {
			return nil, refuelInvalid(fmt.Sprintf("în stoc sunt doar %s %s de „%s”", formatQuantity(lock.Quantity), "L", lock.ResourceName))
		}
		return nil, err
	}
	if err := service.movements.ApplyMovement(tx, movement); err != nil {
		return nil, err
	}

	refuel := &domain.Refuel{
		MachineID:       machine.ID,
		ResourceID:      lock.ResourceID,
		Liters:          input.Liters,
		RefueledAt:      refueledAt,
		HourMeter:       input.HourMeter,
		Notes:           input.Notes,
		StockMovementID: movement.ID,
		CreatedBy:       input.ActorID,
	}
	if err := service.refuels.Insert(tx, refuel); err != nil {
		return nil, err
	}
	if err := service.refreshMeter(tx, refuel, nil, input.HourMeter); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	saved, err := service.refuels.GetByID(refuel.ID)
	if err != nil {
		return nil, err
	}
	return &RefuelResult{Refuel: saved, Movement: newStockMovementResult(lock, movement)}, nil
}

// Cancel anulează o alimentare greșită: combustibilul se întoarce în stoc la prețul cu care a
// ieșit, printr-o mișcare inversă. Alimentarea rămâne în listă, marcată anulată, iar citirea ei de
// pe bord nu mai contează la orele utilajului (T136).
func (service *RefuelService) Cancel(id int64, actorID *int64) (*RefuelResult, error) {
	tx, err := service.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	refuel, err := service.refuels.LockForCancel(tx, id)
	if err != nil {
		return nil, err
	}
	if refuel == nil {
		return nil, ErrRefuelNotFound
	}
	if refuel.CancelMovementID != nil {
		return nil, refuelInvalid("alimentarea a fost deja anulată")
	}

	// utilajul se blochează înaintea stocului, ca la alimentare și la finalizarea unei lucrări
	if _, err := service.refuels.GetMachine(tx, refuel.MachineID); err != nil {
		return nil, err
	}
	original, err := service.movements.LockMovement(tx, refuel.StockMovementID)
	if err != nil {
		return nil, err
	}
	if original == nil {
		return nil, ErrStockMovementNotFound
	}
	lock, err := service.movements.LockStock(tx, refuel.ResourceID)
	if err != nil {
		return nil, err
	}
	if lock == nil {
		return nil, ErrResourceNotFound
	}

	cost := lock.PriceUnit
	if original.UnitCost != nil {
		cost = *original.UnitCost
	}
	machineID := refuel.MachineID
	movement, err := buildMovement(lock, movementSpec{
		Reason:         domain.ReasonRefuel,
		Direction:      domain.StockMovementIn,
		Quantity:       refuel.Liters,
		UnitCost:       &cost,
		AffectsAverage: true,
		MachineID:      &machineID,
		OperationDate:  service.now().In(farmLocation()).Format("2006-01-02"),
		Notes:          fmt.Sprintf("Anulare alimentare #%d", refuel.ID),
		ActorID:        actorID,
		ReversalOfID:   &original.ID,
	})
	if err != nil {
		return nil, err
	}
	if err := service.movements.ApplyMovement(tx, movement); err != nil {
		return nil, err
	}
	if err := service.refuels.MarkCancelled(tx, refuel.ID, movement.ID, actorID); err != nil {
		return nil, err
	}
	if err := service.refreshMeter(tx, refuel, refuel.HourMeter, nil); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	saved, err := service.refuels.GetByID(refuel.ID)
	if err != nil {
		return nil, err
	}
	return &RefuelResult{Refuel: saved, Movement: newStockMovementResult(lock, movement)}, nil
}

func (service *RefuelService) GetByID(id int64) (*domain.Refuel, error) {
	refuel, err := service.refuels.GetByID(id)
	if err != nil {
		return nil, err
	}
	if refuel == nil {
		return nil, ErrRefuelNotFound
	}
	return refuel, nil
}

func (service *RefuelService) List(filter domain.RefuelFilter, page *domain.PageRequest) (*domain.RefuelPage, error) {
	items, total, err := service.refuels.List(filter, page)
	if err != nil {
		return nil, err
	}
	summary, err := service.refuels.Summary(filter)
	if err != nil {
		return nil, err
	}
	request := domain.PageRequest{Page: 1, PageSize: len(items)}
	if page != nil {
		request = *page
	}
	return &domain.RefuelPage{Page: domain.NewPage(items, total, request), Summary: summary}, nil
}

// Correct mută o alimentare la momentul corect (T72): operatorul a trecut-o mai târziu sau
// managerul introduce zilele în urmă. Mișcarea de stoc primește data nouă; litrii lucrărilor se
// recalculează singuri, pentru că se împart după momentul alimentărilor (T62).
func (service *RefuelService) Correct(id int64, input domain.RefuelCorrection) (*RefuelResult, error) {
	if input.HourMeter != nil && (*input.HourMeter < 0 || *input.HourMeter > maxHourMeter) {
		return nil, refuelInvalid("orele de pe bord sunt în afara intervalului")
	}
	refueledAt, err := service.checkTime(&input.RefueledAt)
	if err != nil {
		return nil, err
	}

	tx, err := service.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	refuel, err := service.refuels.LockForCancel(tx, id)
	if err != nil {
		return nil, err
	}
	if refuel == nil {
		return nil, ErrRefuelNotFound
	}
	if refuel.CancelMovementID != nil {
		return nil, refuelInvalid("alimentarea a fost anulată și nu se mai corectează")
	}
	if _, err := service.refuels.GetMachine(tx, refuel.MachineID); err != nil {
		return nil, err
	}
	if err := service.checkHourMeter(tx, refuel.MachineID, refueledAt, input.HourMeter, refuel.ID); err != nil {
		return nil, err
	}
	if err := service.refuels.Correct(tx, refuel.ID, refueledAt, input.HourMeter); err != nil {
		return nil, err
	}
	if err := service.refreshMeter(tx, refuel, refuel.HourMeter, input.HourMeter); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	saved, err := service.refuels.GetByID(refuel.ID)
	if err != nil {
		return nil, err
	}
	return &RefuelResult{Refuel: saved}, nil
}

// checkTime: momentul alimentării (lipsă = acum), nu în viitor și nu mai vechi de 31 de zile.
func (service *RefuelService) checkTime(at *time.Time) (time.Time, error) {
	now := service.now()
	refueledAt := now
	if at != nil && !at.IsZero() {
		refueledAt = *at
	}
	if refueledAt.After(now.Add(refuelFutureLeeway)) {
		return time.Time{}, refuelInvalid("alimentarea nu poate fi în viitor")
	}
	if refueledAt.Before(now.Add(-maxRefuelAge)) {
		return time.Time{}, refuelInvalid("alimentările mai vechi de 31 de zile nu se mai pot trece")
	}
	return refueledAt.Truncate(time.Minute), nil
}

// validate curăță cererea și întoarce momentul alimentării.
func (service *RefuelService) validate(input *domain.RefuelInput) (time.Time, error) {
	if input.MachineID <= 0 {
		return time.Time{}, refuelInvalid("alege utilajul")
	}
	if input.ResourceID <= 0 {
		return time.Time{}, refuelInvalid("alege combustibilul")
	}
	input.Liters = roundQuantity(input.Liters)
	if input.Liters <= 0 {
		return time.Time{}, refuelInvalid("cantitatea trebuie să fie mai mare decât zero")
	}
	if input.Liters > maxRefuelLiters {
		return time.Time{}, refuelInvalid(fmt.Sprintf("cel mult %d L la o alimentare; verifică cifra", maxRefuelLiters))
	}
	if input.HourMeter != nil && (*input.HourMeter < 0 || *input.HourMeter > maxHourMeter) {
		return time.Time{}, refuelInvalid("orele de pe bord sunt în afara intervalului")
	}
	input.Notes = strings.TrimSpace(input.Notes)
	if len([]rune(input.Notes)) > maxRefuelNoteLength {
		return time.Time{}, refuelInvalid(fmt.Sprintf("observațiile au cel mult %d de caractere", maxRefuelNoteLength))
	}

	return service.checkTime(input.RefueledAt)
}

func formatQuantity(value float64) string {
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.3f", value), "0"), ".")
}

// checkHourMeter verifică orele de pe bord (T61, opționale): nu pot fi mai mici decât la
// alimentarea anterioară a utilajului, nici mai mari decât la una ulterioară (alimentare trecută
// mai târziu).
func (service *RefuelService) checkHourMeter(tx *sql.Tx, machineID int64, at time.Time, meter *float64, excludeID int64) error {
	if meter == nil {
		return nil
	}
	before, after, err := service.refuels.MeterBounds(tx, machineID, at, excludeID)
	if err != nil {
		return err
	}
	if before != nil && *meter < *before {
		return refuelInvalid(fmt.Sprintf("orele de pe bord (%s) sunt mai mici decât la alimentarea anterioară (%s)",
			formatQuantity(*meter), formatQuantity(*before)))
	}
	if after != nil && *meter > *after {
		return refuelInvalid(fmt.Sprintf("orele de pe bord (%s) sunt mai mari decât la alimentarea următoare (%s)",
			formatQuantity(*meter), formatQuantity(*after)))
	}
	return nil
}

// refreshMeter reface orele utilajului după ce citirea de pe bord a unei alimentări s-a adăugat,
// s-a schimbat sau a fost anulată (T136). Fără citire nici înainte, nici după, contorul nu se atinge.
func (service *RefuelService) refreshMeter(tx *sql.Tx, refuel *domain.Refuel, before, after *float64) error {
	if before == nil && after == nil {
		return nil
	}
	if before == nil {
		if err := service.refuels.KeepMeterBase(tx, refuel.ID); err != nil {
			return err
		}
	}
	return service.refuels.RefreshMachineMeter(tx, refuel.MachineID)
}
