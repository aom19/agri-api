package postgres

import (
	"agri-api/internal/domain"
	"agri-api/internal/repository"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/lib/pq"
)

// FieldRepo implementeaza repository.FieldRepository folosind PostgreSQL.
type FieldRepo struct {
	db *sql.DB
}

func NewFieldRepo(db *sql.DB) *FieldRepo {
	return &FieldRepo{db: db}
}

func (repo *FieldRepo) Create(field *domain.Field) error {
	query := `
		INSERT INTO fields (name, cadastral_number, area_ha, geometry)
		VALUES ($1, $2, $3, $4)
		RETURNING id, created_at, updated_at`

	return wrapFieldUnique(repo.db.QueryRow(query, field.Name, field.CadastralNumber, field.AreaHa, nullableJSON(field.Geometry)).Scan(
		&field.ID,
		&field.CreatedAt,
		&field.UpdatedAt,
	))
}

func (repo *FieldRepo) GetAll() ([]domain.Field, error) {
	fields, _, _, err := repo.List(domain.FieldFilter{}, nil)
	return fields, err
}

func scanField(rows *sql.Rows) (domain.Field, error) {
	var field domain.Field
	var geometry []byte
	err := rows.Scan(&field.ID, &field.Name, &field.CadastralNumber, &field.AreaHa, &geometry, &field.CreatedAt, &field.UpdatedAt)
	field.Geometry = geometry
	return field, err
}

// List întoarce terenurile filtrate (nume sau număr cadastral, interval de suprafață), în ordinea
// cerută, și suprafața totală a tuturor celor filtrate; cu page, doar pagina cerută.
func (repo *FieldRepo) List(filter domain.FieldFilter, page *domain.PageRequest) ([]domain.Field, int, float64, error) {
	var args []interface{}
	query := `
		SELECT id, name, cadastral_number, area_ha, geometry, created_at, updated_at
		FROM fields
		WHERE deleted_at IS NULL` + textSearchClause(filter.Query, &args, "name", "cadastral_number")
	if filter.MinArea != nil {
		args = append(args, *filter.MinArea)
		query += fmt.Sprintf(" AND area_ha >= $%d", len(args))
	}
	if filter.MaxArea != nil {
		args = append(args, *filter.MaxArea)
		query += fmt.Sprintf(" AND area_ha <= $%d", len(args))
	}
	direction := "ASC"
	if filter.SortDesc {
		direction = "DESC"
	}
	orderBy := "name " + direction + ", id"
	if filter.SortBy == "area" {
		orderBy = "area_ha " + direction + " NULLS LAST, name, id"
	}
	fields, total, err := listPage(repo.db, query, args, orderBy, page, scanField)
	if err != nil {
		return nil, 0, 0, err
	}
	var totalArea float64
	if err := repo.db.QueryRow("SELECT COALESCE(SUM(area_ha), 0) FROM ("+query+") AS filtered", args...).Scan(&totalArea); err != nil {
		return nil, 0, 0, err
	}
	return fields, total, totalArea, nil
}

func (repo *FieldRepo) GetByID(id string) (*domain.Field, error) {
	query := `
		SELECT id, name, cadastral_number, area_ha, geometry, created_at, updated_at
		FROM fields
		WHERE id = $1 AND deleted_at IS NULL`

	var field domain.Field
	var geometry []byte
	err := repo.db.QueryRow(query, id).Scan(
		&field.ID,
		&field.Name,
		&field.CadastralNumber,
		&field.AreaHa,
		&geometry,
		&field.CreatedAt,
		&field.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	field.Geometry = geometry
	return &field, nil
}

// Update salvează terenul. Suprafața nu poate fi micșorată sub cea a unei lucrări planificate sau
// în lucru ori a culturii deschise de pe teren (T116); altfel întoarce *repository.InUseError.
func (repo *FieldRepo) Update(id string, field *domain.Field) error {
	tx, err := repo.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var current *float64
	if err := tx.QueryRow(`SELECT area_ha FROM fields WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, id).Scan(&current); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil // arhivat între timp: nimic de salvat, ca înainte
		}
		return err
	}
	if field.AreaHa != nil && (current == nil || *field.AreaHa < *current) {
		if err := checkFieldAreaFits(tx, id, *field.AreaHa); err != nil {
			return err
		}
	}

	query := `
		UPDATE fields
		SET name = $1,
		    cadastral_number = $2,
		    area_ha = $3,
		    geometry = $4,
		    updated_at = NOW()
		WHERE id = $5 AND deleted_at IS NULL`

	if _, err := tx.Exec(query, field.Name, field.CadastralNumber, field.AreaHa, nullableJSON(field.Geometry), id); err != nil {
		return wrapFieldUnique(err)
	}
	return tx.Commit()
}

func (repo *FieldRepo) CreateMany(fields []domain.Field) error {
	tx, err := repo.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	stmt, err := tx.Prepare(`
		INSERT INTO fields (name, cadastral_number, area_ha, geometry)
		VALUES ($1, $2, $3, $4)
		RETURNING id, created_at, updated_at`)
	if err != nil {
		return err
	}
	defer func() { _ = stmt.Close() }()
	for i := range fields {
		field := &fields[i]
		if err := stmt.QueryRow(field.Name, field.CadastralNumber, field.AreaHa, nullableJSON(field.Geometry)).Scan(
			&field.ID, &field.CreatedAt, &field.UpdatedAt); err != nil {
			return wrapFieldUnique(err)
		}
	}
	return tx.Commit()
}

// activeNameIndex e indexul unic pe numele terenurilor active (migrația 000082, T106).
const activeNameIndex = "idx_fields_active_name_unique"

// wrapFieldUnique deosebește numele dublat de numărul cadastral dublat.
func wrapFieldUnique(err error) error {
	var pqErr *pq.Error
	if errors.As(err, &pqErr) && pqErr.Code == "23505" && pqErr.Constraint == activeNameIndex {
		return repository.ErrFieldNameTaken
	}
	return wrapUnique(err)
}

func (repo *FieldRepo) ExistingNames(names []string, exceptID string) ([]string, error) {
	if len(names) == 0 {
		return nil, nil
	}
	keys := make([]string, len(names))
	for i, name := range names {
		keys[i] = strings.ToLower(strings.TrimSpace(name))
	}
	rows, err := repo.db.Query(`
		SELECT name FROM fields
		WHERE deleted_at IS NULL AND LOWER(BTRIM(name)) = ANY($1) AND id::text <> $2
		ORDER BY name`, pq.Array(keys), exceptID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var found []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		found = append(found, name)
	}
	return found, rows.Err()
}

func (repo *FieldRepo) ExistingCadastralNumbers(numbers []string) ([]string, error) {
	if len(numbers) == 0 {
		return nil, nil
	}
	rows, err := repo.db.Query(`
		SELECT cadastral_number FROM fields
		WHERE deleted_at IS NULL AND cadastral_number = ANY($1)
		ORDER BY cadastral_number`, pq.Array(numbers))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var existing []string
	for rows.Next() {
		var number string
		if err := rows.Scan(&number); err != nil {
			return nil, err
		}
		existing = append(existing, number)
	}
	return existing, rows.Err()
}

// nullableJSON: un JSON lipsă se salvează NULL (terenul fără contur, T75).
func nullableJSON(raw json.RawMessage) interface{} {
	if len(raw) == 0 {
		return nil
	}
	return []byte(raw)
}

// Delete arhivează terenul, dar nu cât are lucrări planificate sau în lucru ori culturi deschise
// (T99): lucrările ar rămâne pe un teren arhivat, iar cultura n-ar mai putea fi închisă.
func (repo *FieldRepo) Delete(id string) error {
	return archiveUnlessInUse(repo.db,
		`SELECT 1 FROM fields WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`,
		`UPDATE fields SET deleted_at = NOW() WHERE id = $1 AND deleted_at IS NULL`,
		id, func(tx *sql.Tx) error {
			var operations, openCrops int
			if err := tx.QueryRow(`
				SELECT
					(SELECT COUNT(*) FROM field_operations
					 WHERE field_id = $1 AND deleted_at IS NULL AND status IN `+activeOperationStatuses+`),
					(SELECT COUNT(*) FROM field_crops WHERE field_id = $1 AND status = 'open')`,
				id).Scan(&operations, &openCrops); err != nil {
				return err
			}
			if operations == 0 && openCrops == 0 {
				return nil
			}
			return fieldInUse(operations, openCrops)
		})
}
