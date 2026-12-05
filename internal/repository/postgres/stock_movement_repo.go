package postgres

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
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
			notes, actor_id, field_crop_id, reversal_of_id, machine_id
		) VALUES ($1, $2, $3, $4, COALESCE(NULLIF($5, '')::date, CURRENT_DATE), $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19)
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
		refuelMachineID(movement),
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
// operatorul și utilajul lucrării, autorul, prețul mediu de dinainte și anularea ei, dacă există.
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
			sm.created_at,
			mc.operator_id, ` + operatorNameExpr + `, COALESCE(sm.machine_id, mc.machine_id), m.name,
			-- prețul mediu de dinainte: cel lăsat de mișcarea anterioară a resursei
			(SELECT prev.resulting_average_price FROM stock_movements prev
			 WHERE prev.resource_id = sm.resource_id AND (prev.created_at, prev.id) < (sm.created_at, sm.id)
			 ORDER BY prev.created_at DESC, prev.id DESC LIMIT 1)
		FROM stock_movements sm
		JOIN resources r ON r.id = sm.resource_id
		LEFT JOIN field_operations fo ON fo.id = sm.field_operation_id
		LEFT JOIN fields f ON f.id = fo.field_id` + mainCrewJoin + operatorJoin + `
		LEFT JOIN machines m ON m.id = COALESCE(sm.machine_id, mc.machine_id)
		LEFT JOIN users au ON au.id = sm.actor_id
		LEFT JOIN user_profiles up ON up.user_id = sm.actor_id
		LEFT JOIN field_crops hc ON hc.id = sm.field_crop_id
		LEFT JOIN crops hcr ON hcr.id = hc.crop_id
		LEFT JOIN fields hf ON hf.id = hc.field_id`

// stockMovementWhere construiește filtrul comun pentru jurnal, totaluri și opțiunile de filtru.
func stockMovementWhere(filter domain.StockMovementFilter) (string, []interface{}) {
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
	if len(filter.ResourceIDs) > 0 {
		add("sm.resource_id = ANY($%d)", pq.Array(filter.ResourceIDs))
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
	if filter.Category != "" {
		add("r.category = $%d", filter.Category)
	}
	// operatorul și utilajul se caută în toate echipajele lucrării
	if filter.OperatorID > 0 {
		add(inAnyCrewExpr("operator_id", "$%d"), filter.OperatorID)
	}
	if filter.MachineID > 0 {
		// utilajul alimentat (T59) sau oricare utilaj din echipajele lucrării
		add("(sm.machine_id = $%[1]d OR "+inAnyCrewExpr("machine_id", "$%[1]d")+")", filter.MachineID)
	}
	if filter.Counterparty != "" {
		add("sm.counterparty = $%d", filter.Counterparty)
	}
	if filter.ActorID > 0 {
		add("sm.actor_id = $%d", filter.ActorID)
	}
	if filter.From != nil {
		add("sm.operation_date >= $%d::date", filter.From.Format("2006-01-02"))
	}
	if filter.To != nil {
		add("sm.operation_date < $%d::date", filter.To.Format("2006-01-02"))
	}
	return where.String(), args
}

// stockMovementFrom sunt tabelele de care au nevoie filtrele (fără coloanele jurnalului).
const stockMovementFrom = `
		FROM stock_movements sm
		JOIN resources r ON r.id = sm.resource_id
		LEFT JOIN field_operations fo ON fo.id = sm.field_operation_id`

// ListPage întoarce mișcările filtrate, cele mai recente primele (după data din document, apoi
// după înregistrare); cu page, doar pagina cerută și totalul.
func (repo *StockMovementRepo) ListPage(filter domain.StockMovementFilter, page *domain.PageRequest) ([]domain.StockMovement, int, error) {
	where, args := stockMovementWhere(filter)
	query := stockMovementSelect + `
		WHERE ` + where
	return listPage(repo.db, query, args, "sm.operation_date DESC, sm.created_at DESC, sm.id DESC", page, scanStockMovement)
}

// Summary adună mișcările care trec de filtru. Un document se numără o dată (același număr,
// partener și dată), fără anulări și fără documentele anulate; partenerul principal e cel cu
// cel mai mare total din documente.
func (repo *StockMovementRepo) Summary(filter domain.StockMovementFilter) (*domain.StockMovementSummary, error) {
	where, args := stockMovementWhere(filter)
	summary := &domain.StockMovementSummary{Units: []string{}}
	var units pq.StringArray
	err := repo.db.QueryRow(`
		SELECT COUNT(*),
		       COALESCE(ARRAY_AGG(DISTINCT r.unit) FILTER (WHERE r.unit IS NOT NULL), '{}'),
		       COALESCE(SUM(sm.quantity_delta) FILTER (WHERE sm.quantity_delta > 0), 0),
		       COALESCE(-SUM(sm.quantity_delta) FILTER (WHERE sm.quantity_delta < 0), 0),
		       COALESCE(SUM(sm.total_cost) FILTER (WHERE sm.quantity_delta > 0), 0),
		       COALESCE(SUM(sm.total_cost) FILTER (WHERE sm.quantity_delta < 0), 0),
		       COALESCE(SUM(sm.document_total), 0),
		       COUNT(DISTINCT CASE
		           WHEN sm.document_total IS NOT NULL AND sm.reversal_of_id IS NULL
		                AND NOT EXISTS (SELECT 1 FROM stock_movements rev WHERE rev.reversal_of_id = sm.id)
		           THEN CASE WHEN sm.document_number <> ''
		                     THEN sm.document_number || '|' || sm.counterparty || '|' || sm.operation_date
		                     ELSE 'id:' || sm.id END
		       END)`+stockMovementFrom+`
		WHERE `+where, args...,
	).Scan(&summary.Count, &units, &summary.InQuantity, &summary.OutQuantity,
		&summary.InValue, &summary.OutValue, &summary.DocumentTotal, &summary.DocumentCount)
	if err != nil {
		return nil, err
	}
	summary.Units = []string(units)
	summary.InQuantity = roundQuantity(summary.InQuantity)
	summary.OutQuantity = roundQuantity(summary.OutQuantity)
	summary.InValue = roundMoney(summary.InValue)
	summary.OutValue = roundMoney(summary.OutValue)
	summary.DocumentTotal = roundMoney(summary.DocumentTotal)

	err = repo.db.QueryRow(`
		SELECT sm.counterparty, SUM(sm.document_total)`+stockMovementFrom+`
		WHERE `+where+` AND sm.counterparty <> '' AND sm.document_total IS NOT NULL
		GROUP BY sm.counterparty
		HAVING SUM(sm.document_total) > 0
		ORDER BY SUM(sm.document_total) DESC, sm.counterparty
		LIMIT 1`, args...,
	).Scan(&summary.TopCounterparty, &summary.TopCounterpartyTotal)
	if err != nil && err != sql.ErrNoRows {
		return nil, err
	}
	summary.TopCounterpartyTotal = roundMoney(summary.TopCounterpartyTotal)
	return summary, nil
}

func roundQuantity(value float64) float64 {
	return math.Round(value*10000) / 10000
}

// FilterOptions întoarce partenerii și autorii folosiți deja pe motivele date (toate, fără motiv).
func (repo *StockMovementRepo) FilterOptions(reasons []domain.StockMovementReason) (*domain.StockMovementFilterOptions, error) {
	where, args := stockMovementWhere(domain.StockMovementFilter{Reasons: reasons})
	options := &domain.StockMovementFilterOptions{Counterparties: []string{}, Actors: []domain.NamedOption{}}
	rows, err := repo.db.Query(`
		SELECT DISTINCT sm.counterparty`+stockMovementFrom+`
		WHERE `+where+` AND sm.counterparty <> ''
		ORDER BY sm.counterparty`, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		options.Counterparties = append(options.Counterparties, name)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	actors, err := repo.db.Query(`
		SELECT au.id, COALESCE(NULLIF(BTRIM(CONCAT_WS(' ', up.first_name, up.last_name)), ''), au.email) AS name
		FROM users au
		LEFT JOIN user_profiles up ON up.user_id = au.id
		WHERE au.id IN (SELECT sm.actor_id`+stockMovementFrom+` WHERE `+where+` AND sm.actor_id IS NOT NULL)
		ORDER BY name, au.id`, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = actors.Close() }()
	for actors.Next() {
		var option domain.NamedOption
		if err := actors.Scan(&option.ID, &option.Name); err != nil {
			return nil, err
		}
		options.Actors = append(options.Actors, option)
	}
	return options, actors.Err()
}

// History întoarce starea stocului după fiecare mișcare din perioadă (cel mult limit puncte,
// cele mai vechi primele) și starea de dinaintea perioadei. Ordinea e cea a înregistrării,
// aceeași în care s-au calculat stocul și prețul mediu rezultate.
func (repo *StockMovementRepo) History(resourceID int64, from, to *time.Time, limit int) (*domain.StockHistory, error) {
	history := &domain.StockHistory{Points: []domain.StockHistoryPoint{}}
	var conditions []string
	args := []interface{}{resourceID}
	if from != nil {
		args = append(args, from.Format("2006-01-02"))
		conditions = append(conditions, fmt.Sprintf("sm.operation_date >= $%d::date", len(args)))
	}
	if to != nil {
		args = append(args, to.Format("2006-01-02"))
		conditions = append(conditions, fmt.Sprintf("sm.operation_date < $%d::date", len(args)))
	}
	period := ""
	if len(conditions) > 0 {
		period = " AND " + strings.Join(conditions, " AND ")
	}
	args = append(args, limit+1)
	rows, err := repo.db.Query(`
		SELECT sm.created_at, sm.operation_date, sm.reason, sm.quantity_delta, sm.resulting_quantity,
		       sm.resulting_average_price,
		       CASE WHEN sm.reason = 'purchase' AND sm.reversal_of_id IS NULL THEN sm.document_unit_price END
		FROM stock_movements sm
		WHERE sm.resource_id = $1`+period+`
		ORDER BY sm.created_at, sm.id
		LIMIT $`+fmt.Sprint(len(args)), args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		point, err := scanHistoryPoint(rows)
		if err != nil {
			return nil, err
		}
		history.Points = append(history.Points, point)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(history.Points) > limit {
		history.Points = history.Points[:limit]
		history.Truncated = true
	}

	if from != nil {
		opening, err := scanHistoryPoint(repo.db.QueryRow(`
			SELECT sm.created_at, sm.operation_date, sm.reason, sm.quantity_delta, sm.resulting_quantity,
			       sm.resulting_average_price, NULL::numeric
			FROM stock_movements sm
			WHERE sm.resource_id = $1 AND sm.operation_date < $2::date
			ORDER BY sm.created_at DESC, sm.id DESC
			LIMIT 1`, resourceID, from.Format("2006-01-02")))
		if err == nil {
			history.Opening = &opening
		} else if err != sql.ErrNoRows {
			return nil, err
		}
	}
	return history, nil
}

func scanHistoryPoint(row interface{ Scan(...interface{}) error }) (domain.StockHistoryPoint, error) {
	var (
		point    domain.StockHistoryPoint
		day      time.Time
		average  sql.NullFloat64
		purchase sql.NullFloat64
	)
	if err := row.Scan(&point.At, &day, &point.Reason, &point.QuantityDelta, &point.Quantity, &average, &purchase); err != nil {
		return point, err
	}
	point.OperationDate = day.Format("2006-01-02")
	point.AveragePrice = nullFloatPtr(average)
	point.PurchasePrice = nullFloatPtr(purchase)
	return point, nil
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
		operatorName  sql.NullString
		machineName   sql.NullString
		previous      sql.NullFloat64
	)
	if err := rows.Scan(
		&item.ID, &item.ResourceID, &item.ResourceName, &item.Category, &item.Unit,
		&item.FieldOperationID, &opLabel, &item.FieldCropID,
		&item.MovementType, &item.Reason, &operationDate,
		&item.QuantityDelta, &item.ResultingQuantity, &unitCost, &totalCost, &average,
		&item.Counterparty, &item.DocumentNumber, &documentPrice, &documentTotal,
		&item.ReversalOfID, &item.ReversedByID,
		&item.Notes, &item.ActorID, &actorName, &item.CreatedAt,
		&item.OperatorID, &operatorName, &item.MachineID, &machineName, &previous,
	); err != nil {
		return item, err
	}
	item.ReasonLabel = item.Reason.Label()
	item.OperationDate = operationDate.Format("2006-01-02")
	item.FieldOperationLabel = nullStringPtr(opLabel)
	item.ActorName = nullStringPtr(actorName)
	item.OperatorName = nullStringPtr(operatorName)
	item.MachineName = nullStringPtr(machineName)
	item.PreviousAveragePrice = nullFloatPtr(previous)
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

// refuelMachineID: doar alimentările își salvează utilajul pe mișcare; la consumuri, utilajul
// vine din echipajul lucrării, la citire.
func refuelMachineID(movement *domain.StockMovement) *int64 {
	if movement.Reason != domain.ReasonRefuel {
		return nil
	}
	return movement.MachineID
}
