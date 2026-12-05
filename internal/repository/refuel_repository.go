package repository

import (
	"database/sql"

	"agri-api/internal/domain"
)

// RefuelMachine este utilajul unei alimentări, citit la înregistrare.
type RefuelMachine struct {
	ID       int64
	Name     string
	Status   string
	FuelType *string
}

// RefuelRepository păstrează alimentările (T59); mișcarea de stoc o aplică StockMovementRepository,
// în aceeași tranzacție.
type RefuelRepository interface {
	// GetMachine întoarce utilajul; nil dacă nu există sau e șters.
	GetMachine(tx *sql.Tx, machineID int64) (*RefuelMachine, error)
	Insert(tx *sql.Tx, refuel *domain.Refuel) error
	// LockForCancel citește alimentarea cu FOR UPDATE; nil dacă nu există.
	LockForCancel(tx *sql.Tx, id int64) (*domain.Refuel, error)
	MarkCancelled(tx *sql.Tx, id, cancelMovementID int64, cancelledBy *int64) error
	GetByID(id int64) (*domain.Refuel, error)
	List(filter domain.RefuelFilter, page *domain.PageRequest) ([]domain.Refuel, int, error)
	Summary(filter domain.RefuelFilter) (domain.RefuelSummary, error)
}
