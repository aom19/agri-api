package postgres

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/lib/pq"

	"agri-api/internal/domain"
	"agri-api/internal/repository"
)

type StockMovementRepo struct {
	db *sql.DB
}

func NewStockMovementRepo(db *sql.DB) *StockMovementRepo {
	return &StockMovementRepo{db: db}
}

func (repo *StockMovementRepo) LockStock(tx *sql.Tx, resourceID int64) (*repository.StockLock, error) {
	lock := &repository.StockLock{}
	err := tx.QueryRow(`
		SELECT r.id, r.name, r.quantity, r.minimum_quantity, r.price_per_unit, r.category
		FROM resources r
		WHERE r.id = $1
		FOR UPDATE OF r`, resourceID,
	).Scan(&lock.ResourceID, &lock.ResourceName, &lock.Quantity, &lock.Minimum, &lock.PriceUnit, &lock.Category)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return lock, nil
}

func (repo *StockMovementRepo) ApplyMovement(tx *sql.Tx, movement *domain.StockMovement) error {
	if _, err := tx.Exec(`
		UPDATE resources
		SET quantity = $1, price_per_unit = COALESCE($2, price_per_unit), updated_at = NOW()
		WHERE id = $3`,
		movement.ResultingQuantity, movement.ResultingAveragePrice, movement.ResourceID,
	); err != nil {
		return err
	}

	var operationDate time.Time
	err := tx.QueryRow(`
		INSERT INTO stock_movements (
			resource_id, field_operation_id, movement_type, reason, operation_date,
			quantity_delta, resulting_quantity, unit_cost, total_cost, resulting_average_price,
			counterparty, document_number, document_unit_price, document_total,
			notes, actor_id, field_crop_id, reversal_of_id
		) VALUES ($1, $2, $3, $4, COALESCE(NULLIF($5, '')::date, CURRENT_DATE), $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18)
		RETURNING id, operation_date, created_at`,
		movement.ResourceID,
		movement.FieldOperationID,
		movement.MovementType,
		movement.Reason,
		movement.OperationDate,
		movement.QuantityDelta,
		movement.ResultingQuantity,
		movement.UnitCost,
		movement.TotalCost,
		movement.ResultingAveragePrice,
		movement.Counterparty,
		movement.DocumentNumber,
		movement.DocumentUnitPrice,
		movement.DocumentTotal,
		movement.Notes,
		movement.ActorID,
		movement.FieldCropID,
		movement.ReversalOfID,
	).Scan(&movement.ID, &operationDate, &movement.CreatedAt)
	var pqErr *pq.Error
	if errors.As(err, &pqErr) && pqErr.Code == "23503" {
		return repository.ErrForeignKeyViolation
	}
	if err == nil {
		movement.OperationDate = operationDate.Format("2006-01-02")
	}
	return err
}

func (repo *StockMovementRepo) LockMovement(tx *sql.Tx, movementID int64) (*domain.StockMovement, error) {
	items, err := scanStockMovements(tx.Query(stockMovementSelect+`
		WHERE sm.id = $1
		FOR UPDATE OF sm`, movementID))
	if err != nil || len(items) == 0 {
		return nil, err
	}
	return &items[0], nil
}

func (repo *StockMovementRepo) List(filter domain.StockMovementFilter) ([]domain.StockMovement, error) {
	limit := filter.Limit
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	items, _, err := repo.ListPage(filter, &domain.PageRequest{Page: 1, PageSize: limit})
	return items, err
}

// stockMovementSelect citește mișcarea cu numele resursei, eticheta lucrării sau a culturii,
// autorul și anularea ei, dacă există.
var stockMovementSelect = `
		SELECT
			sm.id, sm.resource_id, r.name, r.category, r.unit,
			sm.field_operation_id,
			CASE
				WHEN fo.id IS NOT NULL THEN CONCAT_WS(' - ', ` + fieldOperationTypeNameExpr + `, f.name)
				-- recolta pe resursa culturii; orice altă intrare legată de cultură e un produs secundar
				WHEN hc.id IS NOT NULL AND hcr.harvest_resource_id = sm.resource_id THEN CONCAT_WS(' - ', 'Recoltă ' || hcr.name, hf.name)
				WHEN hc.id IS NOT NULL THEN CONCAT_WS(' - ', hcr.name, hf.name)
				ELSE NULL
			END,
			sm.field_crop_id,
			sm.movement_type, sm.reason, sm.operation_date,
			sm.quantity_delta, sm.resulting_quantity, sm.unit_cost, sm.total_cost, sm.resulting_average_price,
			sm.counterparty, sm.document_number, sm.document_unit_price, sm.document_total,
			sm.reversal_of_id, (SELECT rev.id FROM stock_movements rev WHERE rev.reversal_of_id = sm.id),
			sm.notes, sm.actor_id,
			-- numele din profil sau, fără profil completat, e-mailul contului
			COALESCE(NULLIF(BTRIM(CONCAT_WS(' ', up.first_name, up.last_name)), ''), au.email),
			sm.created_at
		FROM stock_movements sm
		JOIN resources r ON r.id = sm.resource_id
		LEFT JOIN field_operations fo ON fo.id = sm.field_operation_id
		LEFT JOIN fields f ON f.id = fo.field_id
		LEFT JOIN users au ON au.id = sm.actor_id
		LEFT JOIN user_profiles up ON up.user_id = sm.actor_id
		LEFT JOIN field_crops hc ON hc.id = sm.field_crop_id
		LEFT JOIN crops hcr ON hcr.id = hc.crop_id
		LEFT JOIN fields hf ON hf.id = hc.field_id`

// ListPage întoarce mișcările filtrate, cele mai noi primele; cu page, doar pagina cerută și totalul.
func (repo *StockMovementRepo) ListPage(filter domain.StockMovementFilter, page *domain.PageRequest) ([]domain.StockMovement, int, error) {
	var where strings.Builder
	where.WriteString("1=1")
	args := []interface{}{}
	add := func(clause string, value interface{}) {
		args = append(args, value)
		fmt.Fprintf(&where, " AND "+clause, len(args))
	}
	if filter.ResourceID > 0 {
		add("sm.resource_id = $%d", filter.ResourceID)
	}
	if filter.FieldOperationID > 0 {
		add("sm.field_operation_id = $%d", filter.FieldOperationID)
	}
	if len(filter.Reasons) > 0 {
		reasons := make([]string, len(filter.Reasons))
		for i, reason := range filter.Reasons {
			reasons[i] = string(reason)
		}
		add("sm.reason = ANY($%d)", pq.Array(reasons))
	}
	if filter.From != nil {
		add("sm.operation_date >= $%d::date", filter.From.Format("2006-01-02"))
	}
	if filter.To != nil {
		add("sm.operation_date < $%d::date", filter.To.Format("2006-01-02"))
	}
	query := stockMovementSelect + `
		WHERE ` + where.String()
	return listPage(repo.db, query, args, "sm.created_at DESC, sm.id DESC", page, scanStockMovement)
}

func scanStockMovements(rows *sql.Rows, err error) ([]domain.StockMovement, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.StockMovement{}
	for rows.Next() {
		item, err := scanStockMovement(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func scanStockMovement(rows *sql.Rows) (domain.StockMovement, error) {
	var (
		item          domain.StockMovement
		opLabel       sql.NullString
		operationDate time.Time
		unitCost      sql.NullFloat64
		totalCost     sql.NullFloat64
		average       sql.NullFloat64
		documentPrice sql.NullFloat64
		documentTotal sql.NullFloat64
		actorName     sql.NullString
	)
	if err := rows.Scan(
		&item.ID, &item.ResourceID, &item.ResourceName, &item.Category, &item.Unit,
		&item.FieldOperationID, &opLabel, &item.FieldCropID,
		&item.MovementType, &item.Reason, &operationDate,
		&item.QuantityDelta, &item.ResultingQuantity, &unitCost, &totalCost, &average,
		&item.Counterparty, &item.DocumentNumber, &documentPrice, &documentTotal,
		&item.ReversalOfID, &item.ReversedByID,
		&item.Notes, &item.ActorID, &actorName, &item.CreatedAt,
	); err != nil {
		return item, err
	}
	item.ReasonLabel = item.Reason.Label()
	item.OperationDate = operationDate.Format("2006-01-02")
	item.FieldOperationLabel = nullStringPtr(opLabel)
	item.ActorName = nullStringPtr(actorName)
	item.UnitCost = nullFloatPtr(unitCost)
	item.TotalCost = nullFloatPtr(totalCost)
	item.ResultingAveragePrice = nullFloatPtr(average)
	item.DocumentUnitPrice = nullFloatPtr(documentPrice)
	item.DocumentTotal = nullFloatPtr(documentTotal)
	return item, nil
}

func (repo *StockMovementRepo) ListFuelStocks() ([]domain.FuelStock, error) {
	rows, err := repo.db.Query(`
		SELECT r.id, r.name, r.unit, r.quantity
		FROM resources r
		WHERE r.category = 'fuel'
		ORDER BY r.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []domain.FuelStock{}
	for rows.Next() {
		var item domain.FuelStock
		if err := rows.Scan(&item.ResourceID, &item.ResourceName, &item.Unit, &item.Quantity); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
