package postgres

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/repository"
)

type RefuelRepo struct {
	db *sql.DB
}

func NewRefuelRepo(db *sql.DB) *RefuelRepo {
	return &RefuelRepo{db: db}
}

func (repo *RefuelRepo) GetMachine(tx *sql.Tx, machineID int64) (*repository.RefuelMachine, error) {
	machine := &repository.RefuelMachine{}
	var fuelType sql.NullString
	err := tx.QueryRow(`
		SELECT id, name, asset_status, fuel_type FROM machines
		WHERE id = $1 AND deleted_at IS NULL
		FOR UPDATE`, machineID,
	).Scan(&machine.ID, &machine.Name, &machine.Status, &fuelType)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	machine.FuelType = nullStringPtr(fuelType)
	return machine, nil
}

func (repo *RefuelRepo) MeterBounds(tx *sql.Tx, machineID int64, at time.Time, excludeID int64) (*float64, *float64, error) {
	var before, after sql.NullFloat64
	err := tx.QueryRow(`
		SELECT
			(SELECT hour_meter::float8 FROM machine_refuels
			 WHERE machine_id = $1 AND cancelled_at IS NULL AND hour_meter IS NOT NULL AND refueled_at <= $2 AND id <> $3
			 ORDER BY refueled_at DESC, id DESC LIMIT 1),
			(SELECT hour_meter::float8 FROM machine_refuels
			 WHERE machine_id = $1 AND cancelled_at IS NULL AND hour_meter IS NOT NULL AND refueled_at > $2 AND id <> $3
			 ORDER BY refueled_at, id LIMIT 1)`, machineID, at, excludeID).Scan(&before, &after)
	if err != nil {
		return nil, nil, err
	}
	return nullFloatPtr(before), nullFloatPtr(after), nil
}

func (repo *RefuelRepo) Correct(tx *sql.Tx, id int64, at time.Time, hourMeter *float64) error {
	if _, err := tx.Exec(`UPDATE machine_refuels SET refueled_at = $2, hour_meter = $3 WHERE id = $1`, id, at, hourMeter); err != nil {
		return err
	}
	_, err := tx.Exec(`
		UPDATE stock_movements SET operation_date = $2
		WHERE id = (SELECT stock_movement_id FROM machine_refuels WHERE id = $1)`,
		id, at.In(domain.FarmLocation()).Format("2006-01-02"))
	return err
}

// completedMachineHours sunt orele cu care lucrările finalizate au crescut contorul utilajului $1,
// după momentul since (expresie SQL). Orele corectate sau tastate la finalizare au întâietate față
// de zilele de lucru, ca la finalizare; la o lucrare începută înainte de since contează partea de după.
func completedMachineHours(since string) string {
	return `(
		SELECT COALESCE(SUM(ROUND((CASE
			WHEN w.typed IS NULL THEN w.after_seconds / 3600
			WHEN w.seconds > 0 THEN w.typed * w.after_seconds / w.seconds
			WHEN w.ended_at > ` + since + ` THEN w.typed
			ELSE 0 END)::numeric, 2)), 0)
		FROM (
			SELECT COALESCE(c.machine_hours, fo.machine_hours) AS typed, fo.actual_end_at AS ended_at, s.seconds, s.after_seconds
			FROM field_operation_crews c
			JOIN field_operations fo ON fo.id = c.field_operation_id AND fo.deleted_at IS NULL AND fo.status = 'completed'
			CROSS JOIN LATERAL (
				SELECT COALESCE(SUM(LEAST(EXTRACT(EPOCH FROM ws.ended_at - ws.started_at), 86400)), 0) AS seconds,
				       COALESCE(SUM(LEAST(EXTRACT(EPOCH FROM ws.ended_at - GREATEST(ws.started_at, ` + since + `)), 86400))
				                FILTER (WHERE ws.ended_at > ` + since + `), 0) AS after_seconds
				FROM field_operation_sessions ws
				WHERE ws.field_operation_id = fo.id AND ws.ended_at IS NOT NULL
			) s
			WHERE c.machine_id = $1
		) w
	)`
}

func (repo *RefuelRepo) KeepMeterBase(tx *sql.Tx, refuelID int64) error {
	var machineID int64
	if err := tx.QueryRow(`SELECT machine_id FROM machine_refuels WHERE id = $1`, refuelID).Scan(&machineID); err != nil {
		return err
	}
	_, err := tx.Exec(`
		UPDATE machine_refuels mr
		SET meter_base = COALESCE(m.operating_hours, 0)::numeric - `+completedMachineHours(`'-infinity'::timestamptz`)+`
		FROM machines m
		WHERE mr.id = $2 AND m.id = $1 AND NOT EXISTS (
			SELECT 1 FROM machine_refuels other
			WHERE other.machine_id = $1 AND other.id <> $2
			  AND (other.meter_base IS NOT NULL OR (other.hour_meter IS NOT NULL AND other.cancelled_at IS NULL))
		)`, machineID, refuelID)
	return err
}

func (repo *RefuelRepo) RefreshMachineMeter(tx *sql.Tx, machineID int64) error {
	// fără citiri și fără orele de dinainte (citiri mai vechi de T136), contorul rămâne cum e
	_, err := tx.Exec(`
		WITH anchor AS (
			(SELECT hour_meter::numeric AS hours, refueled_at AS since, 0 AS rank
			 FROM machine_refuels
			 WHERE machine_id = $1 AND cancelled_at IS NULL AND hour_meter IS NOT NULL
			 ORDER BY refueled_at DESC, id DESC LIMIT 1)
			UNION ALL
			(SELECT meter_base, '-infinity'::timestamptz, 1
			 FROM machine_refuels
			 WHERE machine_id = $1 AND meter_base IS NOT NULL
			 ORDER BY id LIMIT 1)
			ORDER BY rank LIMIT 1
		)
		UPDATE machines
		SET operating_hours = NULLIF(anchor.hours + `+completedMachineHours("anchor.since")+`, 0), updated_at = NOW()
		FROM anchor
		WHERE machines.id = $1`, machineID)
	return err
}

func (repo *RefuelRepo) Insert(tx *sql.Tx, refuel *domain.Refuel) error {
	return tx.QueryRow(`
		INSERT INTO machine_refuels (machine_id, resource_id, liters, refueled_at, hour_meter, notes, stock_movement_id, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id, created_at`,
		refuel.MachineID, refuel.ResourceID, refuel.Liters, refuel.RefueledAt, refuel.HourMeter,
		refuel.Notes, refuel.StockMovementID, refuel.CreatedBy,
	).Scan(&refuel.ID, &refuel.CreatedAt)
}

func (repo *RefuelRepo) LockForCancel(tx *sql.Tx, id int64) (*domain.Refuel, error) {
	refuel := &domain.Refuel{}
	var cancelMovement sql.NullInt64
	var hourMeter sql.NullFloat64
	err := tx.QueryRow(`
		SELECT id, machine_id, resource_id, liters::float8, refueled_at, hour_meter::float8, stock_movement_id, cancel_movement_id
		FROM machine_refuels WHERE id = $1
		FOR UPDATE`, id,
	).Scan(&refuel.ID, &refuel.MachineID, &refuel.ResourceID, &refuel.Liters, &refuel.RefueledAt, &hourMeter,
		&refuel.StockMovementID, &cancelMovement)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	refuel.HourMeter = nullFloatPtr(hourMeter)
	if cancelMovement.Valid {
		refuel.CancelMovementID = &cancelMovement.Int64
	}
	return refuel, nil
}

func (repo *RefuelRepo) MarkCancelled(tx *sql.Tx, id, cancelMovementID int64, cancelledBy *int64) error {
	_, err := tx.Exec(`
		UPDATE machine_refuels
		SET cancel_movement_id = $2, cancelled_at = NOW(), cancelled_by = $3
		WHERE id = $1`, id, cancelMovementID, cancelledBy)
	return err
}

const refuelSelect = `
	SELECT
		mr.id, mr.machine_id, m.name, m.code, mr.resource_id, r.name, r.unit,
		mr.liters::float8, mr.refueled_at, mr.hour_meter::float8, mr.notes,
		sm.unit_cost::float8, sm.total_cost::float8,
		mr.stock_movement_id, mr.cancel_movement_id, mr.cancelled_at,
		COALESCE(NULLIF(BTRIM(CONCAT_WS(' ', cp.first_name, cp.last_name)), ''), cu.email),
		mr.created_by,
		COALESCE(NULLIF(BTRIM(CONCAT_WS(' ', ap.first_name, ap.last_name)), ''), au.email),
		mr.created_at,
		-- T62: ultima alimentare a utilajului e provizorie; una după care utilajul n-a lucrat până la
		-- următoarea rămâne nealocată
		mr.cancelled_at IS NULL AND nx.next_at IS NULL,
		mr.cancelled_at IS NULL AND nx.next_at IS NOT NULL AND machine_work_seconds(mr.machine_id, mr.refueled_at, nx.next_at) = 0
	FROM machine_refuels mr
	JOIN machines m  ON m.id = mr.machine_id
	JOIN resources r ON r.id = mr.resource_id
	JOIN stock_movements sm ON sm.id = mr.stock_movement_id
	LEFT JOIN users au ON au.id = mr.created_by
	LEFT JOIN user_profiles ap ON ap.user_id = mr.created_by
	LEFT JOIN users cu ON cu.id = mr.cancelled_by
	LEFT JOIN user_profiles cp ON cp.user_id = mr.cancelled_by
	CROSS JOIN LATERAL (SELECT refuel_next_at(mr.machine_id, mr.refueled_at, mr.id) AS next_at) nx`

func scanRefuel(rows interface{ Scan(...interface{}) error }) (domain.Refuel, error) {
	var (
		refuel                   domain.Refuel
		hourMeter, unit, total   sql.NullFloat64
		cancelMovement           sql.NullInt64
		cancelledAt              sql.NullTime
		cancelledBy, createdName sql.NullString
		createdBy                sql.NullInt64
	)
	err := rows.Scan(
		&refuel.ID, &refuel.MachineID, &refuel.MachineName, &refuel.MachineCode,
		&refuel.ResourceID, &refuel.ResourceName, &refuel.Unit,
		&refuel.Liters, &refuel.RefueledAt, &hourMeter, &refuel.Notes,
		&unit, &total,
		&refuel.StockMovementID, &cancelMovement, &cancelledAt, &cancelledBy,
		&createdBy, &createdName, &refuel.CreatedAt,
		&refuel.Provisional, &refuel.Unallocated,
	)
	if err != nil {
		return refuel, err
	}
	refuel.HourMeter = nullFloatPtr(hourMeter)
	refuel.UnitCost = nullFloatPtr(unit)
	refuel.TotalCost = nullFloatPtr(total)
	if cancelMovement.Valid {
		refuel.CancelMovementID = &cancelMovement.Int64
	}
	if cancelledAt.Valid {
		refuel.CancelledAt = &cancelledAt.Time
		refuel.CancelledByName = nullStringPtr(cancelledBy)
	}
	if createdBy.Valid {
		refuel.CreatedBy = &createdBy.Int64
	}
	refuel.CreatedByName = nullStringPtr(createdName)
	return refuel, nil
}

func (repo *RefuelRepo) GetByID(id int64) (*domain.Refuel, error) {
	refuel, err := scanRefuel(repo.db.QueryRow(refuelSelect+` WHERE mr.id = $1`, id))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &refuel, nil
}

func refuelWhere(filter domain.RefuelFilter) (string, []interface{}) {
	clauses := []string{"1=1"}
	args := []interface{}{}
	add := func(clause string, value interface{}) {
		args = append(args, value)
		clauses = append(clauses, fmt.Sprintf(clause, len(args)))
	}
	if filter.MachineID > 0 {
		add("mr.machine_id = $%d", filter.MachineID)
	}
	if filter.ResourceID > 0 {
		add("mr.resource_id = $%d", filter.ResourceID)
	}
	if filter.From != nil {
		add("mr.refueled_at >= $%d", *filter.From)
	}
	if filter.To != nil {
		add("mr.refueled_at < $%d", *filter.To)
	}
	if !filter.IncludeCancelled {
		clauses = append(clauses, "mr.cancelled_at IS NULL")
	}
	return strings.Join(clauses, " AND "), args
}

// List întoarce alimentările, cele mai recente primele; cu page, doar pagina și totalul.
func (repo *RefuelRepo) List(filter domain.RefuelFilter, page *domain.PageRequest) ([]domain.Refuel, int, error) {
	where, args := refuelWhere(filter)
	return listPage(repo.db, refuelSelect+` WHERE `+where, args, "mr.refueled_at DESC, mr.id DESC", page,
		func(rows *sql.Rows) (domain.Refuel, error) { return scanRefuel(rows) })
}

// Summary adună doar alimentările neanulate, chiar dacă lista le include și pe cele anulate.
func (repo *RefuelRepo) Summary(filter domain.RefuelFilter) (domain.RefuelSummary, error) {
	filter.IncludeCancelled = false
	where, args := refuelWhere(filter)
	var summary domain.RefuelSummary
	err := repo.db.QueryRow(`
		SELECT COUNT(*), COALESCE(SUM(mr.liters), 0)::float8, COALESCE(SUM(sm.total_cost), 0)::float8,
		       COUNT(DISTINCT mr.machine_id)
		FROM machine_refuels mr
		JOIN stock_movements sm ON sm.id = mr.stock_movement_id
		WHERE `+where, args...,
	).Scan(&summary.Count, &summary.Liters, &summary.TotalCost, &summary.Machines)
	return summary, err
}
