package postgres

import (
	"database/sql"
	"encoding/json"

	"agri-api/internal/domain"
)

type AiAnalysisRepo struct {
	db *sql.DB
}

func NewAiAnalysisRepo(db *sql.DB) *AiAnalysisRepo {
	return &AiAnalysisRepo{db: db}
}

// Lucrările analizate (alias `fo`, `fc`): finalizate, neșterse, ale culturilor din sezonul $1.
const aiSeasonWorksFrom = `
	FROM field_operations fo
	JOIN field_crops fc ON fc.id = fo.field_crop_id
	WHERE fc.season_id = $1 AND fo.deleted_at IS NULL AND fo.status = 'completed'`

// Categoriile de resurse analizate (resource_types.category); recolta și „altele” nu sunt consumuri.
const aiAnalysedCategories = `('fuel', 'fertilizer', 'seed', 'pesticide', 'water')`

func (repo *AiAnalysisRepo) GetSeasonRows(seasonID int64) (*domain.AiSeasonRows, error) {
	rows := &domain.AiSeasonRows{}
	var err error
	if rows.FieldCrops, err = repo.fieldCrops(seasonID); err != nil {
		return nil, err
	}
	if rows.Consumption, err = repo.consumption(seasonID); err != nil {
		return nil, err
	}
	if rows.Norms, err = repo.norms(seasonID); err != nil {
		return nil, err
	}
	if rows.Works, err = repo.works(seasonID); err != nil {
		return nil, err
	}
	if rows.Machines, err = repo.machines(seasonID); err != nil {
		return nil, err
	}
	if rows.Implements, err = repo.implements(seasonID); err != nil {
		return nil, err
	}
	return rows, nil
}

func (repo *AiAnalysisRepo) fieldCrops(seasonID int64) ([]domain.AiFieldCropRow, error) {
	rows, err := repo.db.Query(`
		SELECT fc.id, f.id::text, f.name, c.name, COALESCE(fc.planted_area_ha, f.area_ha, 0), fc.production_total
		FROM field_crops fc
		JOIN fields f ON f.id = fc.field_id
		JOIN crops c  ON c.id = fc.crop_id
		WHERE fc.season_id = $1
		ORDER BY f.name, fc.id`, seasonID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []domain.AiFieldCropRow{}
	for rows.Next() {
		var item domain.AiFieldCropRow
		var production sql.NullFloat64
		if err := rows.Scan(&item.FieldCropID, &item.FieldID, &item.FieldName, &item.CropName, &item.AreaHa, &production); err != nil {
			return nil, err
		}
		if production.Valid {
			item.ProductionTotal = &production.Float64
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// consumption este consumul real: ieșirile din stoc ale lucrărilor finalizate, pe categorie.
func (repo *AiAnalysisRepo) consumption(seasonID int64) ([]domain.AiConsumptionRow, error) {
	rows, err := repo.db.Query(`
		SELECT fo.field_crop_id, rt.category, rt.default_unit, SUM(-sm.quantity_delta), COALESCE(SUM(sm.total_cost), 0)
		FROM stock_movements sm
		JOIN field_operations fo ON fo.id = sm.field_operation_id
		JOIN field_crops fc      ON fc.id = fo.field_crop_id
		JOIN resources r         ON r.id = sm.resource_id
		JOIN resource_types rt   ON rt.id = r.resource_type_id
		WHERE fc.season_id = $1 AND fo.deleted_at IS NULL AND fo.status = 'completed'
		  AND sm.movement_type = 'out' AND rt.category IN `+aiAnalysedCategories+`
		GROUP BY fo.field_crop_id, rt.category, rt.default_unit`, seasonID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []domain.AiConsumptionRow{}
	for rows.Next() {
		var item domain.AiConsumptionRow
		var category string
		if err := rows.Scan(&item.FieldCropID, &category, &item.Unit, &item.Quantity, &item.CostLei); err != nil {
			return nil, err
		}
		item.Category, _ = domain.AiCategoryOfResource(category)
		items = append(items, item)
	}
	return items, rows.Err()
}

// norms compară, pe fiecare lucrare cu șablon pe hectar, consumul normat (normă × suprafața
// lucrată) cu ieșirile reale din stoc ale aceleiași lucrări, din aceeași categorie.
func (repo *AiAnalysisRepo) norms(seasonID int64) ([]domain.AiNormRow, error) {
	rows, err := repo.db.Query(`
		WITH op AS (
			SELECT fo.id, fo.field_crop_id, fo.operation_template_id,
				COALESCE(fo.area_completed_ha, fo.area_planned_ha, 0) AS area
			`+aiSeasonWorksFrom+`
			  AND EXISTS (SELECT 1 FROM operation_templates t WHERE t.id = fo.operation_template_id AND t.unit = 'ha')
		), norm AS (
			SELECT op.id, op.field_crop_id, rt.category, rt.default_unit AS unit, SUM(tr.quantity_per_unit * op.area) AS qty
			FROM op
			JOIN template_resources tr ON tr.template_id = op.operation_template_id
			JOIN resources r           ON r.id = tr.resource_id
			JOIN resource_types rt     ON rt.id = r.resource_type_id
			WHERE rt.category IN `+aiAnalysedCategories+`
			GROUP BY op.id, op.field_crop_id, rt.category, rt.default_unit
		), actual AS (
			SELECT sm.field_operation_id AS id, rt.category, rt.default_unit AS unit,
				SUM(-sm.quantity_delta) AS qty, COALESCE(SUM(sm.total_cost), 0) AS cost
			FROM stock_movements sm
			JOIN resources r       ON r.id = sm.resource_id
			JOIN resource_types rt ON rt.id = r.resource_type_id
			WHERE sm.movement_type = 'out' AND sm.field_operation_id IN (SELECT id FROM op)
			GROUP BY sm.field_operation_id, rt.category, rt.default_unit
		)
		SELECT norm.field_crop_id, norm.category, norm.unit,
			SUM(norm.qty), COALESCE(SUM(actual.qty), 0), COALESCE(SUM(actual.cost), 0)
		FROM norm
		LEFT JOIN actual ON actual.id = norm.id AND actual.category = norm.category AND actual.unit = norm.unit
		GROUP BY norm.field_crop_id, norm.category, norm.unit`, seasonID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []domain.AiNormRow{}
	for rows.Next() {
		var item domain.AiNormRow
		var category string
		if err := rows.Scan(&item.FieldCropID, &category, &item.Unit, &item.NormQuantity, &item.ActualQuantity, &item.ActualCostLei); err != nil {
			return nil, err
		}
		item.Category, _ = domain.AiCategoryOfResource(category)
		items = append(items, item)
	}
	return items, rows.Err()
}

func (repo *AiAnalysisRepo) works(seasonID int64) ([]domain.AiWorkRow, error) {
	rows, err := repo.db.Query(`
		SELECT fo.field_crop_id, `+fieldOperationTypeExpr+` AS work_type, COUNT(*)
		`+aiSeasonWorksFrom+`
		GROUP BY fo.field_crop_id, work_type
		ORDER BY fo.field_crop_id, work_type`, seasonID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []domain.AiWorkRow{}
	for rows.Next() {
		var item domain.AiWorkRow
		var workType sql.NullString
		if err := rows.Scan(&item.FieldCropID, &workType, &item.Count); err != nil {
			return nil, err
		}
		item.WorkType = domain.OperationType(workType.String)
		items = append(items, item)
	}
	return items, rows.Err()
}

func (repo *AiAnalysisRepo) machines(seasonID int64) ([]domain.AiMachineRow, error) {
	rows, err := repo.db.Query(`
		SELECT DISTINCT fo.field_crop_id, m.name, m.type, m.year, m.operating_hours
		FROM field_operations fo
		JOIN field_crops fc ON fc.id = fo.field_crop_id
		JOIN machines m     ON m.id = fo.machine_id
		WHERE fc.season_id = $1 AND fo.deleted_at IS NULL AND fo.status = 'completed'
		ORDER BY fo.field_crop_id, m.name`, seasonID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []domain.AiMachineRow{}
	for rows.Next() {
		var item domain.AiMachineRow
		var year sql.NullInt64
		var hours sql.NullFloat64
		if err := rows.Scan(&item.FieldCropID, &item.Name, &item.Type, &year, &hours); err != nil {
			return nil, err
		}
		if year.Valid {
			y := int(year.Int64)
			item.Year = &y
		}
		if hours.Valid {
			item.OperatingHours = &hours.Float64
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (repo *AiAnalysisRepo) implements(seasonID int64) ([]domain.AiImplementRow, error) {
	rows, err := repo.db.Query(`
		SELECT DISTINCT fo.field_crop_id, imp.name, imp.type, imp.working_width
		FROM field_operations fo
		JOIN field_crops fc    ON fc.id = fo.field_crop_id
		JOIN implements imp    ON imp.id = fo.implement_id
		WHERE fc.season_id = $1 AND fo.deleted_at IS NULL AND fo.status = 'completed'
		ORDER BY fo.field_crop_id, imp.name`, seasonID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []domain.AiImplementRow{}
	for rows.Next() {
		var item domain.AiImplementRow
		var width sql.NullFloat64
		if err := rows.Scan(&item.FieldCropID, &item.Name, &item.Type, &width); err != nil {
			return nil, err
		}
		if width.Valid {
			item.WorkingWidthM = &width.Float64
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (repo *AiAnalysisRepo) GetPreviousSeason(seasonID int64) (*domain.Season, error) {
	season, err := scanSeason(repo.db.QueryRow(seasonSelect+`
		WHERE start_date < (SELECT start_date FROM seasons WHERE id = $1)
		ORDER BY start_date DESC, id DESC LIMIT 1`, seasonID))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return season, err
}

func (repo *AiAnalysisRepo) Create(analysis *domain.AiAnalysis, createdBy *int64) error {
	result, err := json.Marshal(analysis.Result)
	if err != nil {
		return err
	}
	return repo.db.QueryRow(`
		INSERT INTO ai_analyses (
			season_id, analysis_type, tier, model, input_data, result,
			input_tokens, output_tokens, cache_read_tokens, cache_write_tokens, cost_usd, duration_ms, created_by
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
		RETURNING id, created_at`,
		analysis.SeasonID, analysis.AnalysisType, analysis.Tier, analysis.Model, []byte(analysis.InputData), result,
		analysis.InputTokens, analysis.OutputTokens, analysis.CacheReadTokens, analysis.CacheWriteTokens,
		analysis.CostUSD, analysis.DurationMs, createdBy,
	).Scan(&analysis.ID, &analysis.CreatedAt)
}

const aiAnalysisSelect = `
	SELECT a.id, a.season_id, s.name, a.analysis_type, a.tier, a.model, a.result,
		a.input_tokens, a.output_tokens, a.cache_read_tokens, a.cache_write_tokens, a.cost_usd, a.duration_ms,
		CASE WHEN u.id IS NULL THEN NULL
			ELSE COALESCE(NULLIF(BTRIM(CONCAT_WS(' ', up.first_name, up.last_name)), ''), u.email) END,
		a.created_at`

const aiAnalysisFrom = `
	FROM ai_analyses a
	JOIN seasons s ON s.id = a.season_id
	LEFT JOIN users u          ON u.id = a.created_by
	LEFT JOIN user_profiles up ON up.user_id = u.id`

func scanAiAnalysis(row interface{ Scan(...any) error }, extra ...any) (*domain.AiAnalysis, error) {
	var analysis domain.AiAnalysis
	var result []byte
	var cost sql.NullFloat64
	var creator sql.NullString
	dest := []any{
		&analysis.ID, &analysis.SeasonID, &analysis.SeasonName, &analysis.AnalysisType, &analysis.Tier, &analysis.Model, &result,
		&analysis.InputTokens, &analysis.OutputTokens, &analysis.CacheReadTokens, &analysis.CacheWriteTokens, &cost,
		&analysis.DurationMs, &creator, &analysis.CreatedAt,
	}
	if err := row.Scan(append(dest, extra...)...); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(result, &analysis.Result); err != nil {
		return nil, err
	}
	if cost.Valid {
		analysis.CostUSD = &cost.Float64
	}
	analysis.CreatedByName = nullStringPtr(creator)
	return &analysis, nil
}

func (repo *AiAnalysisRepo) List(seasonID int64) ([]domain.AiAnalysis, error) {
	rows, err := repo.db.Query(aiAnalysisSelect+aiAnalysisFrom+`
		WHERE $1 = 0 OR a.season_id = $1
		ORDER BY a.created_at DESC, a.id DESC
		LIMIT 100`, seasonID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []domain.AiAnalysis{}
	for rows.Next() {
		analysis, err := scanAiAnalysis(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *analysis)
	}
	return items, rows.Err()
}

func (repo *AiAnalysisRepo) GetByID(id int64) (*domain.AiAnalysis, error) {
	var input []byte
	analysis, err := scanAiAnalysis(repo.db.QueryRow(aiAnalysisSelect+", a.input_data"+aiAnalysisFrom+" WHERE a.id = $1", id), &input)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	analysis.InputData = json.RawMessage(input)
	return analysis, nil
}
