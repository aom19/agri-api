package postgres

import (
	"agri-api/internal/domain"
	"database/sql"

	"github.com/lib/pq"
)

type OperationTemplateRepo struct {
	db *sql.DB
}

func NewOperationTemplateRepo(db *sql.DB) *OperationTemplateRepo {
	return &OperationTemplateRepo{db: db}
}

func (r *OperationTemplateRepo) GetAll() ([]domain.OperationTemplate, error) {
	templates, _, err := r.List(domain.ListFilter{}, nil)
	return templates, err
}

// List întoarce template-urile filtrate după text (nume, unitate, tipul operațiunii), ordonate după
// nume, cu resursele și tipurile de mașini și echipamente; cu page, doar pagina cerută și totalul.
func (r *OperationTemplateRepo) List(filter domain.ListFilter, page *domain.PageRequest) ([]domain.OperationTemplate, int, error) {
	var args []interface{}
	query := `SELECT t.id, t.operation_type, t.name, COALESCE(t.description, ''), t.unit, t.crop_id, c.name,
		        t.created_at, t.updated_at, t.weather_max_precipitation_mm, t.weather_max_wind_kmh,
		        t.weather_min_temperature_c, t.weather_max_temperature_c
		 FROM operation_templates t
		 LEFT JOIN crops c ON c.id = t.crop_id
		 WHERE t.deleted_at IS NULL` + textSearchClause(filter.Query, &args, "t.name", "t.unit", operationTypeNameExpr("t.operation_type"))
	result, total, err := listPage(r.db, query, args, "t.name, t.id", page, func(rows *sql.Rows) (domain.OperationTemplate, error) {
		var t domain.OperationTemplate
		err := rows.Scan(&t.ID, &t.OperationType, &t.Name, &t.Description, &t.Unit, &t.CropID, &t.CropName, &t.CreatedAt, &t.UpdatedAt,
			&t.WeatherLimits.MaxPrecipitationMM, &t.WeatherLimits.MaxWindKmh, &t.WeatherLimits.MinTemperatureC, &t.WeatherLimits.MaxTemperatureC)
		t.Resources = []domain.TemplateResource{}
		t.MachineTypes = []string{}
		t.ImplementTypes = []string{}
		t.SupportCrews = []domain.TemplateCrew{}
		return t, err
	})
	if err != nil || len(result) == 0 {
		return result, total, err
	}
	byID := make(map[int64]*domain.OperationTemplate, len(result))
	for i := range result {
		byID[result[i].ID] = &result[i]
	}
	if err := r.attachResources(byID); err != nil {
		return nil, 0, err
	}
	if err := r.attachMachineTypes(byID); err != nil {
		return nil, 0, err
	}
	if err := r.attachImplementTypes(byID); err != nil {
		return nil, 0, err
	}
	if err := r.attachSupportCrews(byID); err != nil {
		return nil, 0, err
	}
	return result, total, nil
}

func (r *OperationTemplateRepo) attachResources(byID map[int64]*domain.OperationTemplate) error {
	rows, err := r.db.Query(
		`SELECT tr.id, tr.template_id, tr.resource_id, tr.quantity_per_unit, COALESCE(tr.notes, ''),
		        tr.created_at, tr.updated_at,
		        res.id, res.name, res.category, res.unit, res.price_per_unit, COALESCE(res.notes, ''),
		        res.created_at, res.updated_at
		 FROM template_resources tr
		 JOIN resources res ON res.id = tr.resource_id
		 JOIN operation_templates t ON t.id = tr.template_id
		 WHERE t.deleted_at IS NULL
		 ORDER BY res.name`)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		var tr domain.TemplateResource
		var res domain.Resource
		if err := rows.Scan(
			&tr.ID, &tr.TemplateID, &tr.ResourceID, &tr.QuantityPerUnit, &tr.Notes,
			&tr.CreatedAt, &tr.UpdatedAt,
			&res.ID, &res.Name, &res.Category, &res.Unit, &res.PricePerUnit, &res.Notes,
			&res.CreatedAt, &res.UpdatedAt,
		); err != nil {
			return err
		}
		tr.Resource = &res
		if tpl, ok := byID[tr.TemplateID]; ok {
			tpl.Resources = append(tpl.Resources, tr)
		}
	}
	return rows.Err()
}

func (r *OperationTemplateRepo) attachMachineTypes(byID map[int64]*domain.OperationTemplate) error {
	rows, err := r.db.Query(
		`SELECT tmt.template_id, tmt.machine_type
		 FROM template_machine_types tmt
		 JOIN operation_templates t ON t.id = tmt.template_id
		 WHERE t.deleted_at IS NULL
		 ORDER BY tmt.machine_type`)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		var templateID int64
		var mt string
		if err := rows.Scan(&templateID, &mt); err != nil {
			return err
		}
		if tpl, ok := byID[templateID]; ok {
			tpl.MachineTypes = append(tpl.MachineTypes, mt)
		}
	}
	return rows.Err()
}

func (r *OperationTemplateRepo) attachImplementTypes(byID map[int64]*domain.OperationTemplate) error {
	rows, err := r.db.Query(
		`SELECT tit.template_id, tit.implement_type
		 FROM template_implement_types tit
		 JOIN operation_templates t ON t.id = tit.template_id
		 WHERE t.deleted_at IS NULL
		 ORDER BY tit.implement_type`)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		var templateID int64
		var it string
		if err := rows.Scan(&templateID, &it); err != nil {
			return err
		}
		if tpl, ok := byID[templateID]; ok {
			tpl.ImplementTypes = append(tpl.ImplementTypes, it)
		}
	}
	return rows.Err()
}

func (r *OperationTemplateRepo) GetByID(id int64) (*domain.OperationTemplate, error) {
	var t domain.OperationTemplate

	err := r.db.QueryRow(
		`SELECT t.id, t.operation_type, t.name, COALESCE(t.description, ''), t.unit, t.crop_id, c.name,
		        t.created_at, t.updated_at, t.weather_max_precipitation_mm, t.weather_max_wind_kmh,
		        t.weather_min_temperature_c, t.weather_max_temperature_c
		 FROM operation_templates t
		 LEFT JOIN crops c ON c.id = t.crop_id
		 WHERE t.id = $1 AND t.deleted_at IS NULL`, id,
	).Scan(
		&t.ID, &t.OperationType, &t.Name, &t.Description, &t.Unit, &t.CropID, &t.CropName,
		&t.CreatedAt, &t.UpdatedAt, &t.WeatherLimits.MaxPrecipitationMM, &t.WeatherLimits.MaxWindKmh,
		&t.WeatherLimits.MinTemperatureC, &t.WeatherLimits.MaxTemperatureC,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	// Load resources
	resources, err := r.loadResources(id)
	if err != nil {
		return nil, err
	}
	t.Resources = resources

	// Load machine types
	machineTypes, err := r.loadMachineTypes(id)
	if err != nil {
		return nil, err
	}
	t.MachineTypes = machineTypes

	// Load implement types
	implementTypes, err := r.loadImplementTypes(id)
	if err != nil {
		return nil, err
	}
	t.ImplementTypes = implementTypes

	crews := map[int64]*domain.OperationTemplate{id: &t}
	t.SupportCrews = []domain.TemplateCrew{}
	if err := r.attachSupportCrews(crews); err != nil {
		return nil, err
	}

	return &t, nil
}

func (r *OperationTemplateRepo) Create(t *domain.OperationTemplate) error {
	return r.db.QueryRow(
		`INSERT INTO operation_templates (operation_type, name, description, unit, crop_id,
		        weather_max_precipitation_mm, weather_max_wind_kmh, weather_min_temperature_c, weather_max_temperature_c)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		 RETURNING id, created_at, updated_at`,
		t.OperationType, t.Name, t.Description, t.Unit, t.CropID, t.WeatherLimits.MaxPrecipitationMM,
		t.WeatherLimits.MaxWindKmh, t.WeatherLimits.MinTemperatureC, t.WeatherLimits.MaxTemperatureC,
	).Scan(&t.ID, &t.CreatedAt, &t.UpdatedAt)
}

func (r *OperationTemplateRepo) Update(id int64, t *domain.OperationTemplate) error {
	return r.db.QueryRow(
		`UPDATE operation_templates
		 SET operation_type=$1, name=$2, description=$3, unit=$4, crop_id=$6,
		     weather_max_precipitation_mm=$7, weather_max_wind_kmh=$8, weather_min_temperature_c=$9,
		     weather_max_temperature_c=$10, updated_at=NOW()
		 WHERE id=$5 AND deleted_at IS NULL
		 RETURNING updated_at`,
		t.OperationType, t.Name, t.Description, t.Unit, id, t.CropID, t.WeatherLimits.MaxPrecipitationMM,
		t.WeatherLimits.MaxWindKmh, t.WeatherLimits.MinTemperatureC, t.WeatherLimits.MaxTemperatureC,
	).Scan(&t.UpdatedAt)
}

func (r *OperationTemplateRepo) Delete(id int64) error {
	_, err := r.db.Exec(
		`UPDATE operation_templates SET deleted_at=NOW() WHERE id=$1 AND deleted_at IS NULL`, id)
	return err
}

func (r *OperationTemplateRepo) SetResources(templateID int64, resources []domain.TemplateResource) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`DELETE FROM template_resources WHERE template_id = $1`, templateID); err != nil {
		return err
	}

	for i := range resources {
		err := tx.QueryRow(
			`INSERT INTO template_resources (template_id, resource_id, quantity_per_unit, notes)
			 VALUES ($1, $2, $3, $4)
			 RETURNING id, created_at, updated_at`,
			templateID, resources[i].ResourceID, resources[i].QuantityPerUnit, resources[i].Notes,
		).Scan(&resources[i].ID, &resources[i].CreatedAt, &resources[i].UpdatedAt)
		if err != nil {
			return err
		}
	}

	return tx.Commit()
}

func (r *OperationTemplateRepo) SetMachineTypes(templateID int64, machineTypes []string) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`DELETE FROM template_machine_types WHERE template_id = $1`, templateID); err != nil {
		return err
	}

	if len(machineTypes) > 0 {
		stmt, err := tx.Prepare(
			`INSERT INTO template_machine_types (template_id, machine_type) VALUES ($1, $2)`)
		if err != nil {
			return err
		}
		defer func() { _ = stmt.Close() }()

		for _, mt := range machineTypes {
			if _, err := stmt.Exec(templateID, mt); err != nil {
				return err
			}
		}
	}

	return tx.Commit()
}

func (r *OperationTemplateRepo) SetImplementTypes(templateID int64, implementTypes []string) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`DELETE FROM template_implement_types WHERE template_id = $1`, templateID); err != nil {
		return err
	}

	if len(implementTypes) > 0 {
		stmt, err := tx.Prepare(
			`INSERT INTO template_implement_types (template_id, implement_type) VALUES ($1, $2)`)
		if err != nil {
			return err
		}
		defer func() { _ = stmt.Close() }()

		for _, it := range implementTypes {
			if _, err := stmt.Exec(templateID, it); err != nil {
				return err
			}
		}
	}

	return tx.Commit()
}

// attachSupportCrews adaugă echipajele de sprijin, în ordinea din template.
func (r *OperationTemplateRepo) attachSupportCrews(byID map[int64]*domain.OperationTemplate) error {
	ids := make([]int64, 0, len(byID))
	for id := range byID {
		ids = append(ids, id)
	}
	rows, err := r.db.Query(
		`SELECT id, template_id, role, machine_types, implement_types, min_count, max_count
		 FROM template_crews
		 WHERE template_id = ANY($1)
		 ORDER BY template_id, position, id`, pq.Array(ids))
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var crew domain.TemplateCrew
		var templateID int64
		if err := rows.Scan(&crew.ID, &templateID, &crew.Role, pq.Array(&crew.MachineTypes),
			pq.Array(&crew.ImplementTypes), &crew.MinCount, &crew.MaxCount); err != nil {
			return err
		}
		if crew.MachineTypes == nil {
			crew.MachineTypes = []string{}
		}
		if crew.ImplementTypes == nil {
			crew.ImplementTypes = []string{}
		}
		if tpl, ok := byID[templateID]; ok {
			tpl.SupportCrews = append(tpl.SupportCrews, crew)
		}
	}
	return rows.Err()
}

func (r *OperationTemplateRepo) SetSupportCrews(templateID int64, crews []domain.TemplateCrew) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`DELETE FROM template_crews WHERE template_id = $1`, templateID); err != nil {
		return err
	}
	for i, crew := range crews {
		if _, err := tx.Exec(
			`INSERT INTO template_crews (template_id, role, machine_types, implement_types, min_count, max_count, position)
			 VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			templateID, crew.Role, pq.Array(nonNilStrings(crew.MachineTypes)), pq.Array(nonNilStrings(crew.ImplementTypes)),
			crew.MinCount, crew.MaxCount, i,
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func nonNilStrings(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

func (r *OperationTemplateRepo) loadResources(templateID int64) ([]domain.TemplateResource, error) {
	rows, err := r.db.Query(
		`SELECT tr.id, tr.template_id, tr.resource_id, tr.quantity_per_unit, COALESCE(tr.notes, ''),
		        tr.created_at, tr.updated_at,
		        res.id, res.name, res.category, res.unit, res.price_per_unit, COALESCE(res.notes, ''),
		        res.created_at, res.updated_at
		 FROM template_resources tr
		 JOIN resources res ON res.id = tr.resource_id
		 WHERE tr.template_id = $1
		 ORDER BY res.name`, templateID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var result []domain.TemplateResource
	for rows.Next() {
		var tr domain.TemplateResource
		var res domain.Resource
		if err := rows.Scan(
			&tr.ID, &tr.TemplateID, &tr.ResourceID, &tr.QuantityPerUnit, &tr.Notes,
			&tr.CreatedAt, &tr.UpdatedAt,
			&res.ID, &res.Name, &res.Category, &res.Unit, &res.PricePerUnit, &res.Notes,
			&res.CreatedAt, &res.UpdatedAt,
		); err != nil {
			return nil, err
		}
		tr.Resource = &res
		result = append(result, tr)
	}
	return result, rows.Err()
}

func (r *OperationTemplateRepo) loadMachineTypes(templateID int64) ([]string, error) {
	rows, err := r.db.Query(
		`SELECT machine_type FROM template_machine_types WHERE template_id = $1 ORDER BY machine_type`,
		templateID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var result []string
	for rows.Next() {
		var mt string
		if err := rows.Scan(&mt); err != nil {
			return nil, err
		}
		result = append(result, mt)
	}
	return result, rows.Err()
}

func (r *OperationTemplateRepo) loadImplementTypes(templateID int64) ([]string, error) {
	rows, err := r.db.Query(
		`SELECT implement_type FROM template_implement_types WHERE template_id = $1 ORDER BY implement_type`,
		templateID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var result []string
	for rows.Next() {
		var it string
		if err := rows.Scan(&it); err != nil {
			return nil, err
		}
		result = append(result, it)
	}
	return result, rows.Err()
}

// Ensure interface compliance
var _ interface {
	GetAll() ([]domain.OperationTemplate, error)
} = (*OperationTemplateRepo)(nil)
