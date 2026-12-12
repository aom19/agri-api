package postgres

import (
	"database/sql"
	"fmt"

	"agri-api/internal/domain"

	"github.com/lib/pq"
)

type OperationPackageRepo struct {
	db *sql.DB
}

func NewOperationPackageRepo(db *sql.DB) *OperationPackageRepo {
	return &OperationPackageRepo{db: db}
}

func (repo *OperationPackageRepo) List() ([]domain.OperationPackage, error) {
	return repo.query(`WHERE p.deleted_at IS NULL`)
}

func (repo *OperationPackageRepo) GetByID(id int64) (*domain.OperationPackage, error) {
	items, err := repo.query(`WHERE p.deleted_at IS NULL AND p.id = $1`, id)
	if err != nil || len(items) == 0 {
		return nil, err
	}
	return &items[0], nil
}

// query citește pachetele și pașii lor dintr-o singură interogare (un rând pe pas).
func (repo *OperationPackageRepo) query(where string, args ...interface{}) ([]domain.OperationPackage, error) {
	rows, err := repo.db.Query(`
		SELECT p.id, p.name, p.description, p.created_at, p.updated_at,
		       s.id, s.position, s.template_id, s.offset_days, t.name, t.operation_type, t.deleted_at IS NOT NULL,
		       t.crop_id, c.name
		FROM operation_packages p
		LEFT JOIN operation_package_steps s ON s.package_id = p.id
		LEFT JOIN operation_templates t ON t.id = s.template_id
		LEFT JOIN crops c ON c.id = t.crop_id
		`+where+`
		ORDER BY LOWER(p.name), p.id, s.position`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []domain.OperationPackage{}
	index := map[int64]int{}
	for rows.Next() {
		var pkg domain.OperationPackage
		var stepID, templateID, cropID sql.NullInt64
		var position, offset sql.NullInt32
		var templateName, operationType, cropName sql.NullString
		var templateDeleted sql.NullBool
		if err := rows.Scan(&pkg.ID, &pkg.Name, &pkg.Description, &pkg.CreatedAt, &pkg.UpdatedAt,
			&stepID, &position, &templateID, &offset, &templateName, &operationType, &templateDeleted,
			&cropID, &cropName); err != nil {
			return nil, err
		}
		i, seen := index[pkg.ID]
		if !seen {
			pkg.Steps = []domain.OperationPackageStep{}
			items = append(items, pkg)
			i = len(items) - 1
			index[pkg.ID] = i
		}
		if stepID.Valid {
			opType := domain.OperationType(operationType.String)
			step := domain.OperationPackageStep{
				ID:              stepID.Int64,
				Position:        int(position.Int32),
				TemplateID:      templateID.Int64,
				OffsetDays:      int(offset.Int32),
				TemplateName:    templateName.String,
				OperationType:   opType,
				OperationLabel:  opType.Label(),
				TemplateDeleted: templateDeleted.Bool,
				CropName:        cropName.String,
			}
			if cropID.Valid {
				step.CropID = &cropID.Int64
			}
			items[i].Steps = append(items[i].Steps, step)
		}
	}
	return items, rows.Err()
}

func (repo *OperationPackageRepo) Create(pkg *domain.OperationPackage) error {
	return repo.save(pkg, func(tx *sql.Tx) error {
		return tx.QueryRow(`
			INSERT INTO operation_packages (name, description) VALUES ($1, $2)
			RETURNING id, created_at, updated_at`, pkg.Name, pkg.Description,
		).Scan(&pkg.ID, &pkg.CreatedAt, &pkg.UpdatedAt)
	})
}

func (repo *OperationPackageRepo) Update(pkg *domain.OperationPackage) error {
	return repo.save(pkg, func(tx *sql.Tx) error {
		err := tx.QueryRow(`
			UPDATE operation_packages SET name = $2, description = $3, updated_at = NOW()
			WHERE id = $1 AND deleted_at IS NULL
			RETURNING created_at, updated_at`, pkg.ID, pkg.Name, pkg.Description,
		).Scan(&pkg.CreatedAt, &pkg.UpdatedAt)
		if err != nil {
			return err
		}
		_, err = tx.Exec(`DELETE FROM operation_package_steps WHERE package_id = $1`, pkg.ID)
		return err
	})
}

// save scrie pachetul (prin write) și pașii lui, în ordinea primită, într-o tranzacție.
func (repo *OperationPackageRepo) save(pkg *domain.OperationPackage, write func(tx *sql.Tx) error) error {
	tx, err := repo.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // după Commit nu mai are efect
	if err := write(tx); err != nil {
		return wrapUnique(err)
	}
	for i := range pkg.Steps {
		step := &pkg.Steps[i]
		step.Position = i
		if err := tx.QueryRow(`
			INSERT INTO operation_package_steps (package_id, position, template_id, offset_days)
			VALUES ($1, $2, $3, $4) RETURNING id`,
			pkg.ID, step.Position, step.TemplateID, step.OffsetDays,
		).Scan(&step.ID); err != nil {
			return fmt.Errorf("pasul %d: %w", i+1, err)
		}
	}
	return tx.Commit()
}

func (repo *OperationPackageRepo) Delete(id int64) (bool, error) {
	result, err := repo.db.Exec(`
		UPDATE operation_packages SET deleted_at = NOW(), updated_at = NOW()
		WHERE id = $1 AND deleted_at IS NULL`, id)
	if err != nil {
		return false, err
	}
	affected, err := result.RowsAffected()
	return affected > 0, err
}

func (repo *OperationPackageRepo) ActiveTemplates(ids []int64) (map[int64]bool, error) {
	rows, err := repo.db.Query(`
		SELECT id FROM operation_templates WHERE id = ANY($1) AND deleted_at IS NULL`, pq.Array(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	active := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		active[id] = true
	}
	return active, rows.Err()
}
