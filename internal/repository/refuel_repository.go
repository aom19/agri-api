package repository

import (
	"database/sql"
	"time"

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
	// MeterBounds întoarce citirile de bord vecine momentului dat (alimentări neanulate, fără
	// excludeID): ultima dinainte și prima de după; nil unde nu există.
	MeterBounds(tx *sql.Tx, machineID int64, at time.Time, excludeID int64) (before, after *float64, err error)
	// Correct mută alimentarea la alt moment, cu altă citire de bord, și data mișcării de stoc (T72).
	Correct(tx *sql.Tx, id int64, at time.Time, hourMeter *float64) error
	// KeepMeterBase reține, la prima citire de pe bord a utilajului, orele lui de dinainte (T136).
	// Se apelează după salvarea citirii și înainte de RefreshMachineMeter.
	KeepMeterBase(tx *sql.Tx, refuelID int64) error
	// RefreshMachineMeter reface contorul utilajului: ultima citire neanulată de pe bord plus orele
	// lucrărilor finalizate de după ea; fără citiri, orele de dinaintea primei citiri plus toate
	// orele lucrate (T136). Utilajul trebuie blocat înainte, cu GetMachine.
	RefreshMachineMeter(tx *sql.Tx, machineID int64) error
	// LockForCancel citește alimentarea cu FOR UPDATE; nil dacă nu există.
	LockForCancel(tx *sql.Tx, id int64) (*domain.Refuel, error)
	MarkCancelled(tx *sql.Tx, id, cancelMovementID int64, cancelledBy *int64) error
	GetByID(id int64) (*domain.Refuel, error)
	List(filter domain.RefuelFilter, page *domain.PageRequest) ([]domain.Refuel, int, error)
	Summary(filter domain.RefuelFilter) (domain.RefuelSummary, error)
}
