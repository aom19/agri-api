package postgres

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"agri-api/internal/domain"
)

type ReportRepo struct {
	db *sql.DB
}

func NewReportRepo(db *sql.DB) *ReportRepo {
	return &ReportRepo{db: db}
}

// Expresii SQL reutilizate în rapoarte (alias `fo` = field_operations).
const (
	// Data de referință a unei operațiuni: începutul planificat sau, în lipsă, data creării.
	reportOperationDateExpr = "COALESCE(fo.planned_start_at, fo.created_at)"
	// Operațiune întârziată: încă activă, dar cu sfârșitul planificat depășit.
	reportOverdueExpr = "fo.status IN ('planned', 'in_progress') AND fo.planned_end_at IS NOT NULL AND fo.planned_end_at < NOW()"
	// Alocare activă (alias `fa`): operațiune planificată sau în lucru. Starea de acum, nu a perioadei
	// raportate, la fel ca „alocări active” din dashboard.
	reportActiveAllocationExpr = "fa.deleted_at IS NULL AND fa.status IN ('planned', 'in_progress')"
	// Operațiune finalizată la timp: ultima modificare (finalizarea) nu depășește sfârșitul planificat.
	reportOnTimeExpr = "fo.status = 'completed' AND (fo.planned_end_at IS NULL OR COALESCE(fo.actual_end_at, fo.updated_at) <= fo.planned_end_at)"
	// Durata reală în minute, când există ambii timpi reali.
	reportDurationExpr = `CASE
			WHEN fo.actual_start_at IS NOT NULL AND fo.actual_end_at IS NOT NULL AND fo.actual_end_at > fo.actual_start_at
				THEN FLOOR(EXTRACT(EPOCH FROM (fo.actual_end_at - fo.actual_start_at)) / 60)::bigint
			ELSE NULL
		END`
	// Operațiune care contează la cifrele planificate: una anulată nu se mai face, deci nu se adună
	// la suprafață, la costul estimat și la consumul estimat (T138). Numărul lor se arată separat.
	reportNotCanceledExpr = "fo.status <> 'canceled'"
	// Suprafața planificată, de adunat în rapoarte (fără lucrările anulate).
	reportPlannedAreaExpr = "CASE WHEN " + reportNotCanceledExpr + " THEN COALESCE(fo.area_planned_ha, 0) ELSE 0 END"
	// Costul estimat, de adunat în rapoarte (fără lucrările anulate).
	reportEstimatedCostExpr = "CASE WHEN " + reportNotCanceledExpr + " THEN " + reportTemplateCostExpr + " ELSE 0 END"
	// Costul estimat al unei operațiuni, oricare i-ar fi statusul = suprafață planificată ×
	// Σ(cantitate pe unitate × preț unitar) din șablonul ei.
	reportTemplateCostExpr = `COALESCE(fo.area_planned_ha, 0) * COALESCE((
			SELECT SUM(tr.quantity_per_unit * r.price_per_unit)
			FROM template_resources tr
			JOIN resources r ON r.id = tr.resource_id
			WHERE tr.template_id = fo.operation_template_id
		), 0)`
	// Întârziere în minute: față de sfârșitul planificat, la finalizare sau până acum.
	reportDelayMinutesExpr = `CASE
			WHEN fo.status = 'completed' AND fo.planned_end_at IS NOT NULL AND COALESCE(fo.actual_end_at, fo.updated_at) > fo.planned_end_at
				THEN FLOOR(EXTRACT(EPOCH FROM (COALESCE(fo.actual_end_at, fo.updated_at) - fo.planned_end_at)) / 60)::bigint
			WHEN fo.status IN ('planned', 'in_progress') AND fo.planned_end_at IS NOT NULL AND fo.planned_end_at < NOW()
				THEN FLOOR(EXTRACT(EPOCH FROM (NOW() - fo.planned_end_at)) / 60)::bigint
			ELSE 0
		END`
)

// operationsWhere construiește condițiile comune pentru field_operations (alias fo),
// cu parametri numerotați începând de la `start`. Rezultatul nu începe cu AND.
// reportRealCostExpr: costul real = consumabile + combustibil (din alimentări, T62) + manoperă +
// utilaj, din orele lucrate (T61) și tarifele pe oră (T77).
var reportRealCostExpr = `(` + consumablesCostExpr + ` + ` + fuelCostExpr + ` + ` + labourCostExpr + ` + ` + machineCostExpr + `)`

func operationsWhere(filter domain.ReportFilter, start int) (string, []interface{}) {
	var sb strings.Builder
	args := make([]interface{}, 0, 6)
	idx := start

	sb.WriteString("fo.deleted_at IS NULL")
	if !filter.From.IsZero() {
		fmt.Fprintf(&sb, " AND %s >= $%d AND %s < $%d", reportOperationDateExpr, idx, reportOperationDateExpr, idx+1)
		args = append(args, filter.From, filter.To)
		idx += 2
	}
	if filter.SeasonID > 0 {
		fmt.Fprintf(&sb, " AND fo.field_crop_id IN (SELECT fc.id FROM field_crops fc WHERE fc.season_id = $%d)", idx)
		args = append(args, filter.SeasonID)
		idx++
	}

	if filter.FieldID != "" {
		fmt.Fprintf(&sb, " AND fo.field_id = $%d", idx)
		args = append(args, filter.FieldID)
		idx++
	}
	if filter.OperationType != "" {
		fmt.Fprintf(&sb, " AND %s = $%d", fieldOperationTypeExpr, idx)
		args = append(args, filter.OperationType)
		idx++
	}
	if filter.OperationGroup != "" {
		fmt.Fprintf(&sb, " AND %s IN (%s)", fieldOperationTypeExpr, operationTypesSQLList(filter.OperationGroup.Types()))
	}
	if filter.MachineID > 0 {
		fmt.Fprintf(&sb, " AND "+inAnyCrewExpr("machine_id", "$%d"), idx)
		args = append(args, filter.MachineID)
		idx++
	}
	if filter.OperatorID > 0 {
		fmt.Fprintf(&sb, " AND "+inAnyCrewExpr("operator_id", "$%d"), idx)
		args = append(args, filter.OperatorID)
	}

	return sb.String(), args
}

func (repo *ReportRepo) GetOperationsMetrics(filter domain.ReportFilter) (*domain.ReportOperationsMetrics, error) {
	where, args := operationsWhere(filter, 1)
	query := fmt.Sprintf(`
		SELECT
			COUNT(*),
			COUNT(*) FILTER (WHERE fo.status = 'planned'),
			COUNT(*) FILTER (WHERE fo.status = 'in_progress'),
			COUNT(*) FILTER (WHERE fo.status = 'completed'),
			COUNT(*) FILTER (WHERE fo.status = 'canceled'),
			COUNT(*) FILTER (WHERE %s),
			COUNT(*) FILTER (WHERE %s),
			COALESCE(SUM(`+reportPlannedAreaExpr+`), 0),
			COALESCE(SUM(fo.area_planned_ha) FILTER (WHERE fo.status = 'completed'), 0),
			COALESCE(SUM(%s), 0),
			COUNT(DISTINCT fo.field_id),
			(SELECT COUNT(DISTINCT c.machine_id) FROM field_operation_crews c WHERE c.field_operation_id = ANY(ARRAY_AGG(fo.id))),
			(SELECT COUNT(DISTINCT c.operator_id) FROM field_operation_crews c WHERE c.field_operation_id = ANY(ARRAY_AGG(fo.id))),
			COUNT(*) FILTER (WHERE fo.status = 'completed' AND fo.actual_start_at IS NOT NULL AND fo.actual_end_at IS NOT NULL),
			COALESCE(SUM(%s), 0),
			COALESCE(SUM(fo.area_completed_ha) FILTER (WHERE fo.status = 'completed'), 0),
			COALESCE(SUM(%s), 0),
			COALESCE(SUM(`+machineHoursExpr+`), 0),
			COALESCE(SUM(%s), 0)
		FROM field_operations fo
		WHERE %s`, reportOverdueExpr, reportOnTimeExpr, reportEstimatedCostExpr, reportDurationExpr, fuelUsedExpr, reportRealCostExpr, where)

	metrics := &domain.ReportOperationsMetrics{}
	err := repo.db.QueryRow(query, args...).Scan(
		&metrics.OperationsTotal,
		&metrics.OperationsPlanned,
		&metrics.OperationsInProgress,
		&metrics.OperationsCompleted,
		&metrics.OperationsCanceled,
		&metrics.OverdueOperations,
		&metrics.OnTimeCompleted,
		&metrics.PlannedAreaHa,
		&metrics.CompletedAreaHa,
		&metrics.EstimatedCost,
		&metrics.FieldsWorked,
		&metrics.MachinesUsed,
		&metrics.OperatorsUsed,
		&metrics.CompletedWithActuals,
		&metrics.ActualDurationMinutes,
		&metrics.RealizedAreaHa,
		&metrics.FuelUsedL,
		&metrics.MachineHours,
		&metrics.RealCost,
	)
	if err != nil {
		return nil, err
	}
	return metrics, nil
}

func (repo *ReportRepo) GetInventorySnapshot() (*domain.ReportInventorySnapshot, error) {
	query := `
		SELECT
			(SELECT COUNT(*) FROM fields WHERE deleted_at IS NULL),
			(SELECT COALESCE(SUM(area_ha), 0) FROM fields WHERE deleted_at IS NULL),
			(SELECT COUNT(*) FROM machines WHERE deleted_at IS NULL),
			(SELECT COUNT(*) FROM machines WHERE deleted_at IS NULL AND asset_status = 'active'),
			(SELECT COUNT(*) FROM machines WHERE deleted_at IS NULL AND asset_status = 'maintenance')
				+ (SELECT COUNT(*) FROM implements WHERE deleted_at IS NULL AND status = 'maintenance'),
			(SELECT COUNT(*) FROM ` + operatorUsersFrom + `),
			(SELECT COUNT(*) FROM ` + operatorUsersFrom + ` WHERE u.deleted_at IS NULL),
			(SELECT COUNT(*) FROM resources),
			(SELECT COUNT(*) FROM resources WHERE minimum_quantity > 0 AND quantity <= minimum_quantity),
			(SELECT COALESCE(SUM(quantity * price_per_unit), 0) FROM resources)
	`

	snapshot := &domain.ReportInventorySnapshot{}
	err := repo.db.QueryRow(query).Scan(
		&snapshot.TotalFields,
		&snapshot.TotalAreaHa,
		&snapshot.TotalMachines,
		&snapshot.ActiveMachines,
		&snapshot.MaintenanceAssets,
		&snapshot.TotalOperators,
		&snapshot.ActiveOperators,
		&snapshot.TotalStocks,
		&snapshot.LowStocks,
		&snapshot.StockValue,
	)
	if err != nil {
		return nil, err
	}
	return snapshot, nil
}

func (repo *ReportRepo) GetOperationsTimeline(filter domain.ReportFilter, granularity string) ([]domain.ReportTimeBucket, error) {
	where, filterArgs := operationsWhere(filter, 2)
	args := append([]interface{}{granularity}, filterArgs...)
	query := fmt.Sprintf(`
		SELECT
			to_char(date_trunc($1, (%s) AT TIME ZONE '`+domain.FarmTimeZone+`'), 'YYYY-MM-DD'),
			COUNT(*) FILTER (WHERE fo.status = 'planned'),
			COUNT(*) FILTER (WHERE fo.status = 'in_progress'),
			COUNT(*) FILTER (WHERE fo.status = 'completed'),
			COUNT(*) FILTER (WHERE fo.status = 'canceled'),
			COALESCE(SUM(`+reportPlannedAreaExpr+`), 0)
		FROM field_operations fo
		WHERE %s
		GROUP BY 1
		ORDER BY 1`, reportOperationDateExpr, where)

	rows, err := repo.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	buckets := []domain.ReportTimeBucket{}
	for rows.Next() {
		var bucket domain.ReportTimeBucket
		if err := rows.Scan(&bucket.Bucket, &bucket.Planned, &bucket.InProgress, &bucket.Completed, &bucket.Canceled, &bucket.AreaHa); err != nil {
			return nil, err
		}
		buckets = append(buckets, bucket)
	}
	return buckets, rows.Err()
}

func (repo *ReportRepo) GetOperationsByType(filter domain.ReportFilter) ([]domain.ReportOperationTypeStat, error) {
	where, args := operationsWhere(filter, 1)
	query := fmt.Sprintf(`
		SELECT
			%s,
			%s,
			COUNT(*),
			COUNT(*) FILTER (WHERE fo.status = 'completed'),
			COUNT(*) FILTER (WHERE fo.status = 'canceled'),
			COALESCE(SUM(`+reportPlannedAreaExpr+`), 0),
			COALESCE(SUM(%s), 0)
		FROM field_operations fo
		WHERE %s
		GROUP BY 1, 2
		ORDER BY COUNT(*) DESC, 2`, fieldOperationTypeExpr, fieldOperationTypeNameExpr, reportEstimatedCostExpr, where)

	rows, err := repo.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	stats := []domain.ReportOperationTypeStat{}
	for rows.Next() {
		var stat domain.ReportOperationTypeStat
		if err := rows.Scan(&stat.OperationType, &stat.OperationTypeName, &stat.Total, &stat.Completed, &stat.Canceled, &stat.AreaHa, &stat.EstimatedCost); err != nil {
			return nil, err
		}
		stat.OperationGroup = stat.OperationType.Group()
		stat.OperationGroupName = stat.OperationGroup.Label()
		stats = append(stats, stat)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sortByOperationGroup(stats)
	return stats, nil
}

// operationTypesSQLList scrie codurile date ca listă SQL ('a', 'b'). Codurile vin din lista fixă
// din domain, nu din cerere; o grupă fără lucrări dă o listă care nu potrivește nimic.
func operationTypesSQLList(types []domain.OperationType) string {
	if len(types) == 0 {
		return "NULL"
	}
	quoted := make([]string, len(types))
	for i, t := range types {
		quoted[i] = "'" + strings.ReplaceAll(string(t), "'", "''") + "'"
	}
	return strings.Join(quoted, ", ")
}

// sortByOperationGroup ordonează rândurile pe grupe, în ordinea lucrărilor dintr-un sezon; în
// grupă, rămâne ordinea din interogare (cele mai multe operațiuni întâi).
func sortByOperationGroup(stats []domain.ReportOperationTypeStat) {
	sort.SliceStable(stats, func(i, j int) bool {
		return stats[i].OperationGroup.Order() < stats[j].OperationGroup.Order()
	})
}

func (repo *ReportRepo) GetOperationRows(filter domain.ReportFilter, limit int) ([]domain.ReportOperationRow, error) {
	where, args := operationsWhere(filter, 1)
	args = append(args, limit)
	query := fmt.Sprintf(`
		SELECT
			fo.id,
			fo.field_id,
			f.name,
			`+fieldOperationTypeNameExpr+`,
			tpl.name,
			m.name,
			i.name,
			`+operatorNameExpr+`,
			fo.planned_start_at,
			fo.planned_end_at,
			fo.area_planned_ha,
			fo.status,
			%s,
			%s,
			fo.actual_start_at,
			fo.actual_end_at,
			%s,
			fo.area_completed_ha,
			%s,
			NULLIF(`+machineHoursExpr+`, 0),
			%s
		FROM field_operations fo
		JOIN fields f ON f.id = fo.field_id
		LEFT JOIN operation_templates tpl ON tpl.id = fo.operation_template_id
		`+mainCrewJoin+`
		LEFT JOIN machines m ON m.id = mc.machine_id
		LEFT JOIN implements i ON i.id = mc.implement_id
		`+operatorJoin+`
		WHERE %s
		ORDER BY %s DESC, fo.id DESC
		LIMIT $%d`, reportDelayMinutesExpr, reportTemplateCostExpr, reportDurationExpr, fuelUsedExpr, reportRealCostExpr, where, reportOperationDateExpr, len(args))

	rows, err := repo.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []domain.ReportOperationRow{}
	for rows.Next() {
		var (
			row           domain.ReportOperationRow
			templateName  sql.NullString
			machineName   sql.NullString
			implementName sql.NullString
			operatorName  sql.NullString
			plannedStart  sql.NullTime
			plannedEnd    sql.NullTime
			areaPlanned   sql.NullFloat64
			actualStart   sql.NullTime
			actualEnd     sql.NullTime
			duration      sql.NullInt64
			areaCompleted sql.NullFloat64
			fuelUsed      sql.NullFloat64
			machineHours  sql.NullFloat64
		)
		if err := rows.Scan(
			&row.ID, &row.FieldID, &row.FieldName, &row.OperationTypeName,
			&templateName, &machineName, &implementName, &operatorName,
			&plannedStart, &plannedEnd, &areaPlanned, &row.Status,
			&row.DelayMinutes, &row.EstimatedCost,
			&actualStart, &actualEnd, &duration, &areaCompleted, &fuelUsed, &machineHours, &row.RealCost,
		); err != nil {
			return nil, err
		}
		if actualStart.Valid {
			value := actualStart.Time
			row.ActualStartAt = &value
		}
		if actualEnd.Valid {
			value := actualEnd.Time
			row.ActualEndAt = &value
		}
		if duration.Valid {
			value := duration.Int64
			row.ActualDurationMin = &value
		}
		if areaCompleted.Valid {
			value := areaCompleted.Float64
			row.AreaCompletedHa = &value
		}
		if fuelUsed.Valid {
			value := fuelUsed.Float64
			row.FuelUsedL = &value
		}
		if machineHours.Valid {
			value := machineHours.Float64
			row.MachineHours = &value
		}
		row.TemplateName = nullStringPtr(templateName)
		row.MachineName = nullStringPtr(machineName)
		row.ImplementName = nullStringPtr(implementName)
		row.OperatorName = nullStringPtr(operatorName)
		if plannedStart.Valid {
			value := plannedStart.Time
			row.PlannedStartAt = &value
		}
		if plannedEnd.Valid {
			value := plannedEnd.Time
			row.PlannedEndAt = &value
		}
		if areaPlanned.Valid {
			value := areaPlanned.Float64
			row.AreaPlannedHa = &value
		}
		items = append(items, row)
	}
	return items, rows.Err()
}

func (repo *ReportRepo) GetFieldRows(filter domain.ReportFilter) ([]domain.ReportFieldRow, error) {
	where, args := operationsWhere(filter, 1)
	fieldClause := ""
	if filter.FieldID != "" {
		args = append(args, filter.FieldID)
		fieldClause = fmt.Sprintf(" AND f.id = $%d", len(args))
	}
	query := fmt.Sprintf(`
		SELECT
			f.id,
			f.name,
			f.cadastral_number,
			f.area_ha,
			f.geometry,
			COUNT(fo.id),
			COUNT(fo.id) FILTER (WHERE fo.status = 'completed'),
			COALESCE(SUM(`+reportPlannedAreaExpr+`), 0),
			COALESCE(SUM(%s), 0),
			COALESCE(SUM(%s), 0),
			COALESCE(SUM(fo.area_completed_ha) FILTER (WHERE fo.status = 'completed'), 0),
			COALESCE(SUM(%s), 0),
			MAX(%s)
		FROM fields f
		LEFT JOIN field_operations fo ON fo.field_id = f.id AND %s
		WHERE f.deleted_at IS NULL%s
		GROUP BY f.id, f.name, f.cadastral_number, f.area_ha, f.geometry
		ORDER BY COUNT(fo.id) DESC, f.name`, reportEstimatedCostExpr, reportRealCostExpr, fuelUsedExpr, reportOperationDateExpr, where, fieldClause)

	rows, err := repo.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []domain.ReportFieldRow{}
	for rows.Next() {
		var (
			row       domain.ReportFieldRow
			cadastral sql.NullString
			area      sql.NullFloat64
			geometry  []byte
			lastAt    sql.NullTime
		)
		if err := rows.Scan(
			&row.ID, &row.Name, &cadastral, &area, &geometry,
			&row.OperationsCount, &row.CompletedCount, &row.PlannedAreaHa, &row.EstimatedCost,
			&row.RealCost, &row.RealizedAreaHa, &row.FuelUsedL, &lastAt,
		); err != nil {
			return nil, err
		}
		row.CadastralNumber = nullStringPtr(cadastral)
		if area.Valid {
			value := area.Float64
			row.AreaHa = &value
		}
		if len(geometry) > 0 && json.Valid(geometry) {
			row.Geometry = json.RawMessage(geometry)
		}
		if lastAt.Valid {
			value := lastAt.Time
			row.LastOperationAt = &value
		}
		items = append(items, row)
	}
	return items, rows.Err()
}

func (repo *ReportRepo) GetMachineStatusCounts() ([]domain.ReportNamedCount, error) {
	return repo.countBy("SELECT asset_status, COUNT(*) FROM machines WHERE deleted_at IS NULL GROUP BY 1 ORDER BY 1")
}

func (repo *ReportRepo) GetImplementStatusCounts() ([]domain.ReportNamedCount, error) {
	return repo.countBy("SELECT status, COUNT(*) FROM implements WHERE deleted_at IS NULL GROUP BY 1 ORDER BY 1")
}

func (repo *ReportRepo) GetMachinesByType() ([]domain.ReportNamedCount, error) {
	return repo.countBy("SELECT type, COUNT(*) FROM machines WHERE deleted_at IS NULL GROUP BY 1 ORDER BY 2 DESC, 1")
}

func (repo *ReportRepo) GetMachinesByFuel() ([]domain.ReportNamedCount, error) {
	return repo.countBy("SELECT COALESCE(NULLIF(fuel_type, ''), 'unknown'), COUNT(*) FROM machines WHERE deleted_at IS NULL GROUP BY 1 ORDER BY 2 DESC, 1")
}

func (repo *ReportRepo) GetMachinesByYear() ([]domain.ReportNamedCount, error) {
	return repo.countBy("SELECT COALESCE(year::text, 'unknown'), COUNT(*) FROM machines WHERE deleted_at IS NULL GROUP BY year ORDER BY year NULLS LAST")
}

func (repo *ReportRepo) countBy(query string) ([]domain.ReportNamedCount, error) {
	rows, err := repo.db.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	counts := []domain.ReportNamedCount{}
	for rows.Next() {
		var item domain.ReportNamedCount
		if err := rows.Scan(&item.Key, &item.Count); err != nil {
			return nil, err
		}
		counts = append(counts, item)
	}
	return counts, rows.Err()
}

func (repo *ReportRepo) GetMachineRows(filter domain.ReportFilter) ([]domain.ReportMachineRow, error) {
	where, args := operationsWhere(filter, 1)
	machineClause := ""
	if filter.MachineID > 0 {
		args = append(args, filter.MachineID)
		machineClause = fmt.Sprintf(" AND m.id = $%d", len(args))
	}
	refuelPeriod := ""
	if !filter.From.IsZero() {
		args = append(args, filter.From, filter.To)
		refuelPeriod = fmt.Sprintf(" AND mr.refueled_at >= $%d AND mr.refueled_at < $%d", len(args)-1, len(args))
	}
	query := fmt.Sprintf(`
		SELECT
			m.id,
			m.name,
			m.code,
			m.type,
			m.asset_status,
			NULLIF(m.fuel_type, ''),
			m.year,
			m.operating_hours,
			-- lucrările, orele și combustibilul: în oricare echipaj; suprafața: doar ca utilaj principal
			(SELECT COUNT(*) FROM field_operations fo JOIN field_operation_crews c ON c.field_operation_id = fo.id
				WHERE c.machine_id = m.id AND %[1]s),
			(SELECT COALESCE(SUM(`+reportPlannedAreaExpr+`), 0) FROM field_operations fo JOIN field_operation_crews c ON c.field_operation_id = fo.id
				WHERE c.machine_id = m.id AND c.role = 'main' AND %[1]s),
			(SELECT COUNT(*) FROM field_operations fa JOIN field_operation_crews c ON c.field_operation_id = fa.id
				WHERE c.machine_id = m.id AND %[3]s),
			-- combustibilul: din alimentările utilajului, împărțite pe lucrări (T62)
			(SELECT COALESCE(SUM(`+machineFuelExpr("m.id")+`), 0) FROM field_operations fo JOIN field_operation_crews c ON c.field_operation_id = fo.id
				WHERE c.machine_id = m.id AND %[1]s),
			-- orele: din zilele de lucru ale lucrării sau corectate pe echipaj (T61)
			(SELECT COALESCE(SUM(COALESCE(c.machine_hours, `+machineHoursExpr+`)), 0) FROM field_operations fo JOIN field_operation_crews c ON c.field_operation_id = fo.id
				WHERE c.machine_id = m.id AND %[1]s),
			-- orele de pe bord: diferența dintre prima și ultima citire de la alimentări, în perioadă
			(SELECT CASE WHEN COUNT(mr.hour_meter) >= 2 THEN (MAX(mr.hour_meter) - MIN(mr.hour_meter))::float8 END
				FROM machine_refuels mr
				WHERE mr.machine_id = m.id AND mr.cancelled_at IS NULL AND mr.hour_meter IS NOT NULL%[4]s),
			-- litrii alimentați în perioadă și cei nealocați: alimentări (nu ultima, care e provizorie)
			-- după care utilajul n-a lucrat nimic până la următoarea
			(SELECT COALESCE(SUM(mr.liters), 0)::float8 FROM machine_refuels mr
				WHERE mr.machine_id = m.id AND mr.cancelled_at IS NULL%[4]s),
			(SELECT COALESCE(SUM(mr.liters), 0)::float8 FROM machine_refuels mr
				CROSS JOIN LATERAL (SELECT refuel_next_at(mr.machine_id, mr.refueled_at, mr.id) AS next_at) n
				WHERE mr.machine_id = m.id AND mr.cancelled_at IS NULL%[4]s
				  AND n.next_at IS NOT NULL AND machine_work_seconds(mr.machine_id, mr.refueled_at, n.next_at) = 0)
		FROM machines m
		WHERE m.deleted_at IS NULL%[2]s
		ORDER BY 9 DESC, m.name`, where, machineClause, reportActiveAllocationExpr, refuelPeriod)

	rows, err := repo.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []domain.ReportMachineRow{}
	for rows.Next() {
		var (
			row      domain.ReportMachineRow
			fuelType sql.NullString
			year     sql.NullInt64
			hours    sql.NullFloat64
			meter    sql.NullFloat64
		)
		if err := rows.Scan(
			&row.ID, &row.Name, &row.Code, &row.Type, &row.Status, &fuelType, &year, &hours,
			&row.OperationsCount, &row.PlannedAreaHa, &row.ActiveAssignments, &row.FuelUsedL, &row.HoursInPeriod, &meter,
			&row.RefueledL, &row.UnallocatedL,
		); err != nil {
			return nil, err
		}
		row.FuelType = nullStringPtr(fuelType)
		if year.Valid {
			value := int(year.Int64)
			row.Year = &value
		}
		if hours.Valid {
			value := hours.Float64
			row.OperatingHours = &value
		}
		if meter.Valid {
			value := meter.Float64
			row.MeterHours = &value
		}
		items = append(items, row)
	}
	return items, rows.Err()
}

func (repo *ReportRepo) GetImplementRows(filter domain.ReportFilter) ([]domain.ReportImplementRow, error) {
	where, args := operationsWhere(filter, 1)
	query := fmt.Sprintf(`
		SELECT
			i.id,
			i.name,
			i.code,
			i.type,
			i.status,
			i.working_width,
			(SELECT COUNT(*) FROM field_operations fo JOIN field_operation_crews c ON c.field_operation_id = fo.id
				WHERE c.implement_id = i.id AND %s)
		FROM implements i
		WHERE i.deleted_at IS NULL
		ORDER BY 7 DESC, i.name`, where)

	rows, err := repo.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []domain.ReportImplementRow{}
	for rows.Next() {
		var (
			row   domain.ReportImplementRow
			width sql.NullFloat64
		)
		if err := rows.Scan(&row.ID, &row.Name, &row.Code, &row.Type, &row.Status, &width, &row.OperationsCount); err != nil {
			return nil, err
		}
		if width.Valid {
			value := width.Float64
			row.WorkingWidth = &value
		}
		items = append(items, row)
	}
	return items, rows.Err()
}

func (repo *ReportRepo) GetOperatorRows(filter domain.ReportFilter) ([]domain.ReportOperatorRow, error) {
	where, args := operationsWhere(filter, 1)
	operatorClause := ""
	if filter.OperatorID > 0 {
		args = append(args, filter.OperatorID)
		operatorClause = fmt.Sprintf(" AND ou.id = $%d", len(args))
	}
	// Operatorii sunt conturile cu rolul operator (alias-uri ou/oup, ca operatorJoin).
	query := fmt.Sprintf(`
		SELECT
			ou.id,
			`+operatorNameExpr+`,
			CASE WHEN ou.deleted_at IS NULL THEN 'active' ELSE 'inactive' END,
			COUNT(fo.id),
			COUNT(fo.id) FILTER (WHERE fo.status = 'completed'),
			COUNT(fo.id) FILTER (WHERE fo.status = 'in_progress'),
			COUNT(fo.id) FILTER (WHERE fo.status = 'planned'),
			COUNT(fo.id) FILTER (WHERE %s),
			COUNT(fo.id) FILTER (WHERE %s),
			-- suprafața doar pentru lucrările în care e operatorul principal
			COALESCE(SUM(`+reportPlannedAreaExpr+`) FILTER (WHERE oc.role = 'main'), 0),
			(SELECT COUNT(*) FROM field_operations fa JOIN field_operation_crews c ON c.field_operation_id = fa.id
				WHERE c.operator_id = ou.id AND %s),
			-- orele lucrate: din zilele de lucru ale lucrărilor lui, fără să le tasteze cineva (T61)
			COALESCE(SUM(`+operationHoursExpr+`) FILTER (WHERE fo.id IS NOT NULL), 0)
		FROM users ou
		JOIN roles our ON our.id = ou.role_id AND our.data_scope = 'own'
		LEFT JOIN user_profiles oup ON oup.user_id = ou.id
		-- lucrările operatorului, din oricare echipaj (un operator e cel mult o dată într-o lucrare)
		LEFT JOIN (field_operation_crews oc JOIN field_operations fo ON fo.id = oc.field_operation_id AND %s)
			ON oc.operator_id = ou.id
		WHERE TRUE%s
		GROUP BY ou.id, ou.email, ou.deleted_at, oup.first_name, oup.last_name
		ORDER BY COUNT(fo.id) DESC, 2`, reportOnTimeExpr, reportOverdueExpr, reportActiveAllocationExpr, where, operatorClause)

	rows, err := repo.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []domain.ReportOperatorRow{}
	for rows.Next() {
		var row domain.ReportOperatorRow
		if err := rows.Scan(
			&row.ID, &row.Name, &row.Status,
			&row.OperationsCount, &row.CompletedCount, &row.InProgressCount, &row.PlannedCount,
			&row.OnTimeCount, &row.OverdueCount, &row.PlannedAreaHa, &row.ActiveAssignments, &row.HoursWorked,
		); err != nil {
			return nil, err
		}
		items = append(items, row)
	}
	return items, rows.Err()
}

func (repo *ReportRepo) GetStockRows() ([]domain.ReportStockRow, error) {
	query := `
		SELECT
			r.id,
			r.name,
			r.category,
			r.unit,
			r.quantity,
			r.minimum_quantity,
			r.price_per_unit,
			r.quantity * r.price_per_unit,
			(r.minimum_quantity > 0 AND r.quantity <= r.minimum_quantity)
		FROM resources r
		ORDER BY (r.minimum_quantity > 0 AND r.quantity <= r.minimum_quantity) DESC, r.name`

	rows, err := repo.db.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []domain.ReportStockRow{}
	for rows.Next() {
		var row domain.ReportStockRow
		if err := rows.Scan(
			&row.ID, &row.ResourceName, &row.Category, &row.Unit,
			&row.Quantity, &row.MinimumQuantity, &row.PricePerUnit, &row.Value, &row.BelowMinimum,
		); err != nil {
			return nil, err
		}
		items = append(items, row)
	}
	return items, rows.Err()
}

func (repo *ReportRepo) GetEstimatedConsumption(filter domain.ReportFilter) ([]domain.ReportResourceConsumption, error) {
	where, args := operationsWhere(filter, 1)
	query := fmt.Sprintf(`
		SELECT
			r.id,
			r.name,
			r.category,
			r.unit,
			COALESCE(SUM(tr.quantity_per_unit * COALESCE(fo.area_planned_ha, 0)), 0),
			COALESCE(SUM(tr.quantity_per_unit * COALESCE(fo.area_planned_ha, 0) * r.price_per_unit), 0),
			r.quantity
		FROM field_operations fo
		JOIN template_resources tr ON tr.template_id = fo.operation_template_id
		JOIN resources r ON r.id = tr.resource_id
		WHERE %s AND `+reportNotCanceledExpr+`
		GROUP BY r.id, r.name, r.category, r.unit
		ORDER BY 6 DESC, r.name`, where)

	rows, err := repo.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []domain.ReportResourceConsumption{}
	for rows.Next() {
		var (
			row   domain.ReportResourceConsumption
			stock float64
		)
		if err := rows.Scan(&row.ResourceID, &row.ResourceName, &row.Category, &row.Unit, &row.Quantity, &row.Cost, &stock); err != nil {
			return nil, err
		}
		row.StockQuantity = &stock
		items = append(items, row)
	}
	return items, rows.Err()
}

func nullStringPtr(value sql.NullString) *string {
	if !value.Valid || value.String == "" {
		return nil
	}
	result := value.String
	return &result
}

// reportMovementPeriodExpr: mișcările (alias sm) din perioadă, după data operațiunii. O mișcare anulată
// lipsește cu totul, împreună cu anularea ei: altfel, o alimentare din noiembrie anulată în decembrie
// ar rămâne în noiembrie și ar scădea din decembrie (T129).
const reportMovementPeriodExpr = `sm.operation_date >= $1::date AND sm.operation_date < $2::date
		  AND sm.reversal_of_id IS NULL
		  AND NOT EXISTS (SELECT 1 FROM stock_movements rev WHERE rev.reversal_of_id = sm.id)`

func reportMovementPeriodArgs(filter domain.ReportFilter) []interface{} {
	return []interface{}{filter.From.Format("2006-01-02"), filter.To.Format("2006-01-02")}
}

// GetRealConsumption returnează consumul efectiv din interval, pe resursă: lucrările și alimentările,
// minus retururile. Vânzările și corecțiile de inventar nu sunt consum.
//
// Cu un filtru de entitate, materialele sunt ieșirile legate de lucrările filtrate, după data
// consumului. Motorina nu e legată de o lucrare, ci de utilaj, așa că vine din împărțirea
// alimentărilor pe lucrările filtrate din perioadă (T145): aceiași litri ca „Combustibil consumat”
// din Sumar (fuelUsedExpr), dar pe resursă.
func (repo *ReportRepo) GetRealConsumption(filter domain.ReportFilter) ([]domain.ReportResourceConsumption, error) {
	args := reportMovementPeriodArgs(filter)
	consumed := `
		SELECT sm.resource_id, -sm.quantity_delta AS quantity,
		       CASE WHEN sm.movement_type = 'in' THEN -sm.total_cost ELSE sm.total_cost END AS cost
		FROM stock_movements sm
		JOIN resources r ON r.id = sm.resource_id
		WHERE sm.reason IN ('consumption', 'refuel', 'return') AND ` + reportMovementPeriodExpr
	if filter.FieldID != "" || filter.OperationType != "" || filter.OperationGroup != "" || filter.MachineID > 0 || filter.OperatorID > 0 {
		// perioada materialelor se aplică pe data consumului, nu și pe cea planificată a lucrării
		entities := filter
		entities.From, entities.To = time.Time{}, time.Time{}
		materialsWhere, materialsArgs := operationsWhere(entities, len(args)+1)
		args = append(args, materialsArgs...)
		fuelWhere, fuelArgs := operationsWhere(filter, len(args)+1)
		args = append(args, fuelArgs...)
		consumed = fmt.Sprintf(`%s
			AND r.category <> 'fuel'
			AND sm.field_operation_id IN (SELECT fo.id FROM field_operations fo WHERE %s)
		UNION ALL
		(WITH ops AS (
			SELECT fo.id, %s IS NOT NULL AS legacy FROM field_operations fo WHERE %s
		)
		SELECT sm.resource_id, -sm.quantity_delta, sm.total_cost
		FROM ops
		JOIN stock_movements sm ON sm.field_operation_id = ops.id AND sm.movement_type = 'out'
		JOIN resources r ON r.id = sm.resource_id AND r.category = 'fuel'
		WHERE ops.legacy
		UNION ALL
		SELECT share.resource_id, share.liters, share.cost
		FROM ops
		CROSS JOIN LATERAL operation_refuel_shares(ops.id) share
		WHERE NOT ops.legacy)`, consumed, materialsWhere, legacyFuelExpr, fuelWhere)
	}
	query := fmt.Sprintf(`
		SELECT
			r.id,
			r.name,
			r.category,
			r.unit,
			COALESCE(SUM(used.quantity), 0),
			COALESCE(SUM(used.cost), 0),
			r.quantity
		FROM (%s) used
		JOIN resources r ON r.id = used.resource_id
		GROUP BY r.id, r.name, r.category, r.unit
		ORDER BY 6 DESC, r.name`, consumed)

	rows, err := repo.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []domain.ReportResourceConsumption{}
	for rows.Next() {
		var (
			row   domain.ReportResourceConsumption
			stock float64
		)
		if err := rows.Scan(&row.ResourceID, &row.ResourceName, &row.Category, &row.Unit, &row.Quantity, &row.Cost, &stock); err != nil {
			return nil, err
		}
		row.StockQuantity = &stock
		items = append(items, row)
	}
	return items, rows.Err()
}

// GetMovementTotals numără toate intrările și ieșirile din stoc din interval, inclusiv vânzările.
func (repo *ReportRepo) GetMovementTotals(filter domain.ReportFilter) (*domain.ReportMovementTotals, error) {
	totals := &domain.ReportMovementTotals{}
	err := repo.db.QueryRow(`
		SELECT
			COUNT(*) FILTER (WHERE sm.movement_type = 'in'),
			COALESCE(SUM(sm.total_cost) FILTER (WHERE sm.movement_type = 'in'), 0),
			COUNT(*) FILTER (WHERE sm.movement_type = 'out'),
			COALESCE(SUM(sm.total_cost) FILTER (WHERE sm.movement_type = 'out'), 0)
		FROM stock_movements sm
		WHERE `+reportMovementPeriodExpr, reportMovementPeriodArgs(filter)...,
	).Scan(&totals.InCount, &totals.InValue, &totals.OutCount, &totals.OutValue)
	if err != nil {
		return nil, err
	}
	return totals, nil
}

// GetFieldCropRows returnează culturile pe terenuri dintr-un sezon, cu numărul de operațiuni
// și costurile (estimat și real) ale operațiunilor din intervalul sezonului pe fiecare teren.
// GetHarvestSales întoarce, pe resursă de recoltă, încasările din vânzări (prețul din document,
// fără vânzările anulate) ale sezonului (T77). Sezoanele se suprapun (rapița se seamănă în august,
// grâul de anul trecut se vinde în noiembrie), așa că o vânzare ține de sezonul ultimei recolte a
// aceleiași resurse înregistrate până la ea; fără nicio recoltă înainte (stoc vechi, date
// introduse de mână), de ultimul sezon început până la data vânzării.
func (repo *ReportRepo) GetHarvestSales(seasonID int64) (map[int64]float64, error) {
	rows, err := repo.db.Query(`
		SELECT sm.resource_id,
		       SUM(COALESCE(sm.document_total, -sm.quantity_delta * sm.document_unit_price, 0))::float8
		FROM stock_movements sm
		WHERE sm.reason = 'sale'
		  AND sm.resource_id IN (SELECT harvest_resource_id FROM crops WHERE harvest_resource_id IS NOT NULL)
		  AND COALESCE(
		        (SELECT fc.season_id
		         FROM stock_movements h
		         JOIN field_crops fc ON fc.id = h.field_crop_id
		         WHERE h.reason = 'harvest' AND h.resource_id = sm.resource_id AND h.quantity_delta > 0
		           AND h.operation_date <= sm.operation_date
		         ORDER BY h.operation_date DESC, h.id DESC
		         LIMIT 1),
		        (SELECT s.id FROM seasons s WHERE s.start_date <= sm.operation_date ORDER BY s.start_date DESC, s.id DESC LIMIT 1)
		      ) = $1
		GROUP BY sm.resource_id`, seasonID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	sales := map[int64]float64{}
	for rows.Next() {
		var resourceID int64
		var total float64
		if err := rows.Scan(&resourceID, &total); err != nil {
			return nil, err
		}
		sales[resourceID] = total
	}
	return sales, rows.Err()
}

func (repo *ReportRepo) GetFieldCropRows(seasonID int64, fieldID string) ([]domain.ReportFieldCropRow, error) {
	args := []interface{}{seasonID}
	fieldClause := ""
	if fieldID != "" {
		args = append(args, fieldID)
		fieldClause = fmt.Sprintf(" AND fc.field_id = $%d", len(args))
	}
	// Operațiunile sunt legate explicit de cultura pe teren (field_operations.field_crop_id).
	seasonOps := `FROM field_operations fo
				WHERE fo.field_crop_id = fc.id AND fo.deleted_at IS NULL`
	query := fmt.Sprintf(`
		SELECT
			fc.id, fc.field_id, f.name, f.area_ha,
			fc.season_id, s.name, to_char(s.start_date, 'YYYY-MM-DD'), COALESCE(to_char(s.end_date, 'YYYY-MM-DD'), ''),
			fc.crop_id, c.name, c.yield_unit,
			fc.planted_area_ha,
			to_char(fc.planted_at, 'YYYY-MM-DD'),
			to_char(fc.harvested_at, 'YYYY-MM-DD'),
			fc.production_total, fc.expected_yield_per_ha, fc.notes,
			fc.harvest_recorded_quantity, fc.harvest_recorded_at,
			fc.created_at, fc.updated_at,
			(SELECT COUNT(*) %[1]s),
			(SELECT COALESCE(SUM(%[2]s), 0) %[1]s),
			ops.consumables, ops.fuel, ops.labour, ops.machine,
			c.harvest_resource_id,
			-- producția și suprafața culturilor din sezon cu aceeași resursă de recoltă: venitul din
			-- vânzări se împarte după ele (T77)
			(SELECT SUM(gfc.production_total) FROM field_crops gfc JOIN crops gc ON gc.id = gfc.crop_id
			 WHERE gfc.season_id = fc.season_id AND gc.harvest_resource_id = c.harvest_resource_id),
			(SELECT SUM(gfc.planted_area_ha) FROM field_crops gfc JOIN crops gc ON gc.id = gfc.crop_id
			 WHERE gfc.season_id = fc.season_id AND gc.harvest_resource_id = c.harvest_resource_id),
			fc.status, to_char(fc.closed_at, 'YYYY-MM-DD'),
			-- produse secundare: intrări manuale legate de cultură, pe altă resursă decât cea de recoltă
			(SELECT COALESCE(json_agg(json_build_object(
				'resource_id', sp.resource_id, 'resource_name', sp.name, 'unit', sp.unit,
				'quantity', sp.quantity, 'total_value', sp.total_value
			) ORDER BY sp.name), '[]'::json)
			 FROM (
				SELECT sm.resource_id, r.name, r.unit AS unit,
				       SUM(sm.quantity_delta) AS quantity, COALESCE(SUM(sm.total_cost), 0) AS total_value
				FROM stock_movements sm
				JOIN resources r ON r.id = sm.resource_id
				WHERE sm.field_crop_id = fc.id AND sm.movement_type = 'in'
				  AND sm.resource_id IS DISTINCT FROM c.harvest_resource_id
				GROUP BY sm.resource_id, r.name, r.unit
			 ) sp)
		FROM field_crops fc
		JOIN fields f ON f.id = fc.field_id
		JOIN seasons s ON s.id = fc.season_id
		JOIN crops c ON c.id = fc.crop_id
		CROSS JOIN LATERAL (
			SELECT COALESCE(SUM(%[3]s), 0) AS consumables, COALESCE(SUM(%[5]s), 0) AS fuel,
			       COALESCE(SUM(%[6]s), 0) AS labour, COALESCE(SUM(%[7]s), 0) AS machine
			%[1]s
		) ops
		WHERE fc.season_id = $1 AND f.deleted_at IS NULL%[4]s
		ORDER BY c.name, f.name`, seasonOps, reportEstimatedCostExpr, consumablesCostExpr, fieldClause,
		fuelCostExpr, labourCostExpr, machineCostExpr)

	rows, err := repo.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []domain.ReportFieldCropRow{}
	for rows.Next() {
		var (
			row         domain.ReportFieldCropRow
			fieldArea   sql.NullFloat64
			plantedArea sql.NullFloat64
			plantedAt   sql.NullString
			harvestedAt sql.NullString
			production  sql.NullFloat64
			expected    sql.NullFloat64
			recordedQty sql.NullFloat64
			recordedAt  sql.NullTime
			closedAt    sql.NullString
			secondary   []byte
			groupProd   sql.NullFloat64
			groupArea   sql.NullFloat64
		)
		if err := rows.Scan(
			&row.ID, &row.FieldID, &row.FieldName, &fieldArea,
			&row.SeasonID, &row.SeasonName, &row.SeasonStart, &row.SeasonEnd,
			&row.CropID, &row.CropName, &row.YieldUnit,
			&plantedArea, &plantedAt, &harvestedAt, &production, &expected, &row.Notes,
			&recordedQty, &recordedAt, &row.CreatedAt, &row.UpdatedAt,
			&row.OperationsCount, &row.EstimatedCost,
			&row.ConsumablesCost, &row.FuelCost, &row.LabourCost, &row.MachineCost,
			&row.HarvestResourceID, &groupProd, &groupArea,
			&row.Status, &closedAt, &secondary,
		); err != nil {
			return nil, err
		}
		row.RealCost = row.CostBreakdown.Total()
		row.ClosedAt = nullStringPtr(closedAt)
		row.SecondaryProducts = []domain.ReportSecondaryProduct{}
		if len(secondary) > 0 {
			if err := json.Unmarshal(secondary, &row.SecondaryProducts); err != nil {
				return nil, err
			}
		}
		row.HarvestRecordedQty = nullFloatPtr(recordedQty)
		if recordedAt.Valid {
			value := recordedAt.Time
			row.HarvestRecordedAt = &value
		}
		row.FieldAreaHa = nullFloatPtr(fieldArea)
		row.PlantedAreaHa = nullFloatPtr(plantedArea)
		row.PlantedAt = nullStringPtr(plantedAt)
		row.HarvestedAt = nullStringPtr(harvestedAt)
		row.ProductionTotal = nullFloatPtr(production)
		row.ExpectedYieldPerHa = nullFloatPtr(expected)
		row.ComputeYield()
		row.SetRevenueShare(groupProd.Float64, groupArea.Float64)
		if row.PlantedAreaHa != nil && *row.PlantedAreaHa > 0 {
			cost := row.RealCost
			if cost <= 0 {
				cost = row.EstimatedCost
			}
			perHa := cost / *row.PlantedAreaHa
			row.CostPerHa = &perHa
		}
		items = append(items, row)
	}
	return items, rows.Err()
}

func (repo *ReportRepo) GetCompareName(kind domain.ReportCompareKind, id int64) (string, error) {
	var query string
	switch kind {
	case domain.ReportCompareOperators:
		query = `SELECT ` + operatorNameExpr + `
			FROM users ou
			JOIN roles r ON r.id = ou.role_id AND r.data_scope = 'own'
			LEFT JOIN user_profiles oup ON oup.user_id = ou.id
			WHERE ou.id = $1`
	case domain.ReportCompareMachines:
		query = `SELECT name FROM machines WHERE id = $1`
	default:
		return "", fmt.Errorf("tip de comparație fără nume: %s", kind)
	}
	var name string
	err := repo.db.QueryRow(query, id).Scan(&name)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return name, err
}
