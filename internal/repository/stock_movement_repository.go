package repository

import (
	"database/sql"

	"agri-api/internal/domain"
)

// StockLock este stocul unei resurse, blocat pentru actualizare în cadrul unei tranzacții.
type StockLock struct {
	ResourceID   int64
	ResourceName string
	Quantity     float64
	Minimum      float64
	// PriceUnit e prețul mediu ponderat curent.
	PriceUnit float64
	Category  string
}

type StockMovementRepository interface {
	// LockStock citește stocul resursei cu FOR UPDATE, în tranzacție; nil dacă resursa nu există.
	LockStock(tx *sql.Tx, resourceID int64) (*StockLock, error)
	// ApplyMovement inserează mișcarea și actualizează cantitatea și prețul mediu al resursei,
	// în tranzacție.
	ApplyMovement(tx *sql.Tx, movement *domain.StockMovement) error
	// LockMovement citește o mișcare cu FOR UPDATE (pentru anulare); nil dacă nu există.
	LockMovement(tx *sql.Tx, movementID int64) (*domain.StockMovement, error)
	List(filter domain.StockMovementFilter) ([]domain.StockMovement, error)
	ListPage(filter domain.StockMovementFilter, page *domain.PageRequest) ([]domain.StockMovement, int, error)
	// ListFuelStocks returnează resursele de combustibil, cu stocul lor.
	ListFuelStocks() ([]domain.FuelStock, error)
}
