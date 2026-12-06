package postgres

import (
	"database/sql"
	"encoding/json"
	"time"

	"agri-api/internal/domain"

	"github.com/lib/pq"
)

type MapRepo struct {
	db *sql.DB
}

func NewMapRepo(db *sql.DB) *MapRepo {
	return &MapRepo{db: db}
}

// mapWorkStartExpr este începutul unei lucrări (alias `fo`): real când există, altfel planificat.
// O lucrare fără niciun timp contează din ziua creării.
const mapWorkStartExpr = "COALESCE(fo.actual_start_at, fo.planned_start_at, fo.created_at)"

const mapFieldSelect = `
	SELECT f.id, f.name, f.area_ha, f.geometry
	FROM fields f
	WHERE f.deleted_at IS NULL AND f.geometry IS NOT NULL`

func scanMapField(row interface{ Scan(...any) error }) (domain.MapField, error) {
	var field domain.MapField
	var area sql.NullFloat64
	var geometry []byte
	if err := row.Scan(&field.ID, &field.Name, &area, &geometry); err != nil {
		return field, err
	}
	if area.Valid {
		field.AreaHa = &area.Float64
	}
	field.Geometry = json.RawMessage(geometry)
	return field, nil
}

func (repo *MapRepo) ListFields() ([]domain.MapField, error) {
	rows, err := repo.db.Query(mapFieldSelect + " ORDER BY f.name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	fields := []domain.MapField{}
	for rows.Next() {
		field, err := scanMapField(rows)
		if err != nil {
			return nil, err
		}
		fields = append(fields, field)
	}
	return fields, rows.Err()
}

func (repo *MapRepo) GetField(id string) (*domain.MapField, error) {
	field, err := scanMapField(repo.db.QueryRow(mapFieldSelect+" AND f.id::text = $1", id))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &field, nil
}

// ListSeasonFieldCrops alege, pentru fiecare teren, cultura deschisă din sezon sau, în lipsă,
// pe cea semănată ultima (un teren poate avea mai multe culturi închise într-un sezon).
func (repo *MapRepo) ListSeasonFieldCrops(seasonID int64) ([]domain.MapFieldCrop, error) {
	rows, err := repo.db.Query(`
		SELECT DISTINCT ON (fc.field_id)
			fc.field_id, c.id, c.name, c.color, fc.planted_at
		FROM field_crops fc
		JOIN crops c  ON c.id = fc.crop_id
		JOIN fields f ON f.id = fc.field_id AND f.deleted_at IS NULL
		WHERE fc.season_id = $1
		ORDER BY fc.field_id, (fc.status = 'open') DESC, fc.planted_at DESC NULLS LAST, fc.id DESC`,
		seasonID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	crops := []domain.MapFieldCrop{}
	for rows.Next() {
		var crop domain.MapFieldCrop
		var color sql.NullString
		var planted sql.NullTime
		if err := rows.Scan(&crop.FieldID, &crop.CropID, &crop.CropName, &color, &planted); err != nil {
			return nil, err
		}
		if color.Valid {
			crop.Color = &color.String
		}
		if planted.Valid {
			crop.PlantedAt = &planted.Time
		}
		crops = append(crops, crop)
	}
	return crops, rows.Err()
}

// mapWorkDoneDateExpr este data la care s-a lucrat pe teren (alias `fo`): o lucrare finalizată
// contează de la sfârșitul ei, una în lucru de la început; timpii reali au prioritate.
const mapWorkDoneDateExpr = `CASE WHEN fo.status = 'completed'
		THEN COALESCE(fo.actual_end_at, fo.planned_end_at, fo.actual_start_at, fo.planned_start_at, fo.created_at)
		ELSE COALESCE(fo.actual_start_at, fo.planned_start_at, fo.created_at)
	END`

func (repo *MapRepo) ListLastWorks(until *time.Time) ([]domain.MapLastWork, error) {
	rows, err := repo.db.Query(`
		SELECT DISTINCT ON (fo.field_id)
			fo.field_id, `+fieldOperationTypeExpr+`, `+mapWorkDoneDateExpr+` AS work_date
		FROM field_operations fo
		WHERE fo.deleted_at IS NULL AND fo.status IN ('in_progress', 'completed')
		  AND `+mapWorkDoneDateExpr+` <= NOW()
		  AND ($1::timestamptz IS NULL OR `+mapWorkDoneDateExpr+` < $1)
		ORDER BY fo.field_id, work_date DESC, fo.id DESC`, until)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	works := []domain.MapLastWork{}
	for rows.Next() {
		var work domain.MapLastWork
		var opType sql.NullString
		if err := rows.Scan(&work.FieldID, &opType, &work.Date); err != nil {
			return nil, err
		}
		work.Type = domain.OperationType(opType.String)
		works = append(works, work)
	}
	return works, rows.Err()
}

// ListStageOperations alege, pe fiecare teren și stare, o singură lucrare: în desfășurare și
// finalizată cea mai recentă (după mapWorkDoneDateExpr), planificată cea mai apropiată.
func (repo *MapRepo) ListStageOperations() ([]domain.MapStageOperation, error) {
	rows, err := repo.db.Query(`
		SELECT DISTINCT ON (fo.field_id, fo.status)
			fo.field_id, fo.status, ` + fieldOperationTypeExpr + `, ` + mapWorkDoneDateExpr + `
		FROM field_operations fo
		JOIN fields f ON f.id = fo.field_id AND f.deleted_at IS NULL
		WHERE fo.deleted_at IS NULL AND fo.status IN ('in_progress', 'completed', 'planned')
		ORDER BY fo.field_id, fo.status,
			CASE WHEN fo.status = 'planned' THEN ` + mapWorkDoneDateExpr + ` END ASC,
			CASE WHEN fo.status <> 'planned' THEN ` + mapWorkDoneDateExpr + ` END DESC,
			fo.id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	ops := []domain.MapStageOperation{}
	for rows.Next() {
		var op domain.MapStageOperation
		var opType sql.NullString
		if err := rows.Scan(&op.FieldID, &op.Status, &opType, &op.Date); err != nil {
			return nil, err
		}
		op.Type = domain.OperationType(opType.String)
		ops = append(ops, op)
	}
	return ops, rows.Err()
}

func (repo *MapRepo) ListFieldWorks(fieldID string, limit int) ([]domain.MapFieldWork, error) {

	rows, err := repo.db.Query(`
		SELECT fo.id, `+fieldOperationTypeExpr+`, `+fieldOperationTypeNameExpr+`, t.name, fo.status,
			fo.planned_start_at, fo.planned_end_at, fo.actual_start_at, fo.actual_end_at,
			m.name, imp.name, CASE WHEN mc.operator_id IS NULL THEN NULL ELSE `+operatorNameExpr+` END
		FROM field_operations fo
		LEFT JOIN operation_templates t ON t.id = fo.operation_template_id
		`+mainCrewJoin+`
		LEFT JOIN machines m            ON m.id = mc.machine_id
		LEFT JOIN implements imp        ON imp.id = mc.implement_id
		`+operatorJoin+`
		WHERE fo.deleted_at IS NULL AND fo.status <> 'canceled' AND fo.field_id::text = $1
		ORDER BY `+mapWorkStartExpr+` DESC, fo.id DESC
		LIMIT $2`, fieldID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	works := []domain.MapFieldWork{}
	index := map[int64]int{}
	ids := []int64{}
	for rows.Next() {
		var work domain.MapFieldWork
		var opType, typeLabel, template, machine, implement, operator sql.NullString
		var plannedStart, plannedEnd, actualStart, actualEnd sql.NullTime
		if err := rows.Scan(&work.ID, &opType, &typeLabel, &template, &work.Status,
			&plannedStart, &plannedEnd, &actualStart, &actualEnd,
			&machine, &implement, &operator); err != nil {
			return nil, err
		}
		work.Type = domain.OperationType(opType.String)
		work.TypeLabel = typeLabel.String
		work.TemplateName = nullStringPtr(template)
		work.PlannedStart = nullTimePtr(plannedStart)
		work.PlannedEnd = nullTimePtr(plannedEnd)
		work.ActualStart = nullTimePtr(actualStart)
		work.ActualEnd = nullTimePtr(actualEnd)
		work.MachineName = nullStringPtr(machine)
		work.ImplementName = nullStringPtr(implement)
		work.OperatorName = nullStringPtr(operator)
		work.Resources = []domain.MapWorkResource{}
		index[work.ID] = len(works)
		ids = append(ids, work.ID)
		works = append(works, work)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return works, nil
	}

	// Consumurile = ieșirile din stoc ale lucrării, aceeași sursă ca stocul și rapoartele, plus
	// motorina atribuită din alimentări (T62), pe combustibilul ultimei alimentări a utilajelor.
	resRows, err := repo.db.Query(`
		SELECT sm.field_operation_id, r.id, r.name, -SUM(sm.quantity_delta), r.unit, SUM(sm.total_cost)
		FROM stock_movements sm
		JOIN resources r       ON r.id = sm.resource_id
		WHERE sm.movement_type = 'out' AND sm.field_operation_id = ANY($1)
		GROUP BY sm.field_operation_id, r.id, r.name, r.unit
		UNION ALL
		SELECT fo.id, fr.id, fr.name, ofu.liters, fr.unit, ofu.cost
		FROM field_operations fo
		CROSS JOIN LATERAL operation_fuel(fo.id) ofu
		CROSS JOIN LATERAL (
			SELECT r.id, r.name, r.unit
			FROM machine_refuels mr
			JOIN field_operation_crews c ON c.machine_id = mr.machine_id AND c.field_operation_id = fo.id
			JOIN resources r ON r.id = mr.resource_id
			WHERE mr.cancelled_at IS NULL
			ORDER BY mr.refueled_at DESC
			LIMIT 1
		) fr
		WHERE fo.id = ANY($1) AND ofu.liters IS NOT NULL AND `+legacyFuelExpr+` IS NULL
		ORDER BY 3`, pq.Array(ids))
	if err != nil {
		return nil, err
	}
	defer resRows.Close()

	for resRows.Next() {
		var opID int64
		var res domain.MapWorkResource
		var cost sql.NullFloat64
		if err := resRows.Scan(&opID, &res.ResourceID, &res.ResourceName, &res.Quantity, &res.Unit, &cost); err != nil {
			return nil, err
		}
		if cost.Valid {
			res.Cost = &cost.Float64
		}
		work := &works[index[opID]]
		work.Resources = append(work.Resources, res)
	}
	return works, resRows.Err()
}

func nullTimePtr(value sql.NullTime) *time.Time {
	if !value.Valid {
		return nil
	}
	result := value.Time
	return &result
}
