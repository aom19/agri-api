package postgres

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"agri-api/internal/domain"
	"agri-api/internal/repository"

	"github.com/lib/pq"
)

func wrapUnique(err error) error {
	var pqErr *pq.Error
	if errors.As(err, &pqErr) && pqErr.Code == "23505" {
		return repository.ErrDuplicateEntry
	}
	return err
}

// wrapInUse traduce o ștergere refuzată de o cheie străină (rândul are istoric) în motivul dat.
func wrapInUse(err error, reason string) error {
	var pqErr *pq.Error
	if errors.As(err, &pqErr) && pqErr.Code == "23503" {
		return &repository.InUseError{Reason: reason}
	}
	return err
}

type CropRepo struct {
	db *sql.DB
}

func NewCropRepo(db *sql.DB) *CropRepo {
	return &CropRepo{db: db}
}

// ─── Seasons ─────────────────────────────────────────────────────────────────

const seasonSelect = `
	SELECT id, name, to_char(start_date, 'YYYY-MM-DD'), to_char(end_date, 'YYYY-MM-DD'), is_active, notes, created_at, updated_at
	FROM seasons`

func scanSeason(row interface {
	Scan(dest ...interface{}) error
}) (*domain.Season, error) {
	var (
		season domain.Season
		end    sql.NullString
	)
	if err := row.Scan(&season.ID, &season.Name, &season.StartDate, &end, &season.IsActive, &season.Notes, &season.CreatedAt, &season.UpdatedAt); err != nil {
		return nil, err
	}
	season.EndDate = nullStringPtr(end)
	return &season, nil
}

func (repo *CropRepo) GetSeasons() ([]domain.Season, error) {
	items, _, err := repo.ListSeasons(nil)
	return items, err
}

// ListSeasons întoarce sezoanele, cele mai recente primele; cu page, doar pagina cerută și totalul.
func (repo *CropRepo) ListSeasons(page *domain.PageRequest) ([]domain.Season, int, error) {
	return listPage(repo.db, seasonSelect, nil, "start_date DESC, id DESC", page, func(rows *sql.Rows) (domain.Season, error) {
		season, err := scanSeason(rows)
		if err != nil {
			return domain.Season{}, err
		}
		return *season, nil
	})
}

func (repo *CropRepo) GetSeasonByID(id int64) (*domain.Season, error) {
	season, err := scanSeason(repo.db.QueryRow(seasonSelect+" WHERE id = $1", id))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return season, err
}

func (repo *CropRepo) GetActiveOrLatestSeason() (*domain.Season, error) {
	season, err := scanSeason(repo.db.QueryRow(seasonSelect + " ORDER BY is_active DESC, start_date DESC, id DESC LIMIT 1"))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return season, err
}

func (repo *CropRepo) CreateSeason(season *domain.Season) error {
	tx, err := repo.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if season.IsActive {
		if _, err := tx.Exec(`UPDATE seasons SET is_active = FALSE, updated_at = NOW() WHERE is_active`); err != nil {
			return err
		}
	}
	err = tx.QueryRow(`
		INSERT INTO seasons (name, start_date, end_date, is_active, notes)
		VALUES ($1, $2::date, NULLIF($3, '')::date, $4, $5)
		RETURNING id, created_at, updated_at`,
		season.Name, season.StartDate, derefString(season.EndDate), season.IsActive, season.Notes,
	).Scan(&season.ID, &season.CreatedAt, &season.UpdatedAt)
	if err != nil {
		return wrapUnique(err)
	}
	return tx.Commit()
}

func (repo *CropRepo) UpdateSeason(id int64, season *domain.Season) error {
	tx, err := repo.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if season.IsActive {
		if _, err := tx.Exec(`UPDATE seasons SET is_active = FALSE, updated_at = NOW() WHERE is_active AND id <> $1`, id); err != nil {
			return err
		}
	}
	result, err := tx.Exec(`
		UPDATE seasons
		SET name = $1, start_date = $2::date, end_date = NULLIF($3, '')::date, is_active = $4, notes = $5, updated_at = NOW()
		WHERE id = $6`,
		season.Name, season.StartDate, derefString(season.EndDate), season.IsActive, season.Notes, id,
	)
	if err != nil {
		return wrapUnique(err)
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return sql.ErrNoRows
	}
	return tx.Commit()
}

func (repo *CropRepo) DeleteSeason(id int64) error {
	result, err := repo.db.Exec(`DELETE FROM seasons WHERE id = $1`, id)
	if err != nil {
		return wrapInUse(err, "sezonul are culturi pe terenuri; șterge-le întâi")
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// ─── Crops ───────────────────────────────────────────────────────────────────

const cropSelect = `SELECT id, name, code, category, yield_unit, notes, harvest_resource_id, created_at, updated_at FROM crops`

func scanCrop(row interface {
	Scan(dest ...interface{}) error
}) (*domain.Crop, error) {
	var (
		crop    domain.Crop
		code    sql.NullString
		harvest sql.NullInt64
	)
	if err := row.Scan(&crop.ID, &crop.Name, &code, &crop.Category, &crop.YieldUnit, &crop.Notes, &harvest, &crop.CreatedAt, &crop.UpdatedAt); err != nil {
		return nil, err
	}
	crop.Code = nullStringPtr(code)
	if harvest.Valid {
		value := harvest.Int64
		crop.HarvestResourceID = &value
	}
	return &crop, nil
}

func (repo *CropRepo) GetCrops() ([]domain.Crop, error) {
	items, _, err := repo.ListCrops(nil)
	return items, err
}

// ListCrops întoarce catalogul de culturi după nume; cu page, doar pagina cerută și totalul.
func (repo *CropRepo) ListCrops(page *domain.PageRequest) ([]domain.Crop, int, error) {
	return listPage(repo.db, cropSelect, nil, "name, id", page, func(rows *sql.Rows) (domain.Crop, error) {
		crop, err := scanCrop(rows)
		if err != nil {
			return domain.Crop{}, err
		}
		return *crop, nil
	})
}

func (repo *CropRepo) GetCropByID(id int64) (*domain.Crop, error) {
	crop, err := scanCrop(repo.db.QueryRow(cropSelect+" WHERE id = $1", id))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return crop, err
}

func (repo *CropRepo) CreateCrop(crop *domain.Crop) error {
	err := repo.db.QueryRow(`
		INSERT INTO crops (name, code, category, yield_unit, notes)
		VALUES ($1, NULLIF($2, ''), $3, $4, $5)
		RETURNING id, created_at, updated_at`,
		crop.Name, derefString(crop.Code), crop.Category, crop.YieldUnit, crop.Notes,
	).Scan(&crop.ID, &crop.CreatedAt, &crop.UpdatedAt)
	return wrapUnique(err)
}

func (repo *CropRepo) UpdateCrop(id int64, crop *domain.Crop) error {
	result, err := repo.db.Exec(`
		UPDATE crops
		SET name = $1, code = NULLIF($2, ''), category = $3, yield_unit = $4, notes = $5, updated_at = NOW()
		WHERE id = $6`,
		crop.Name, derefString(crop.Code), crop.Category, crop.YieldUnit, crop.Notes, id,
	)
	if err != nil {
		return wrapUnique(err)
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (repo *CropRepo) DeleteCrop(id int64) error {
	result, err := repo.db.Exec(`DELETE FROM crops WHERE id = $1`, id)
	if err != nil {
		return wrapInUse(err, "cultura este folosită pe terenuri și nu poate fi ștearsă")
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// ─── Field crops ─────────────────────────────────────────────────────────────

const fieldCropSelect = `
	SELECT
		fc.id, fc.field_id, f.name, f.area_ha,
		fc.season_id, s.name, to_char(s.start_date, 'YYYY-MM-DD'), COALESCE(to_char(s.end_date, 'YYYY-MM-DD'), ''),
		fc.crop_id, c.name, c.yield_unit,
		fc.status, to_char(fc.closed_at, 'YYYY-MM-DD'),
		fc.planted_area_ha,
		to_char(fc.planted_at, 'YYYY-MM-DD'),
		to_char(fc.harvested_at, 'YYYY-MM-DD'),
		fc.production_total, fc.expected_yield_per_ha, fc.notes,
		fc.harvest_recorded_quantity, fc.harvest_recorded_at,
		fc.created_at, fc.updated_at
	FROM field_crops fc
	JOIN fields f ON f.id = fc.field_id
	JOIN seasons s ON s.id = fc.season_id
	JOIN crops c ON c.id = fc.crop_id`

func scanFieldCrop(row interface {
	Scan(dest ...interface{}) error
}) (*domain.FieldCrop, error) {
	var (
		item        domain.FieldCrop
		fieldArea   sql.NullFloat64
		plantedArea sql.NullFloat64
		closedAt    sql.NullString
		plantedAt   sql.NullString
		harvestedAt sql.NullString
		production  sql.NullFloat64
		expected    sql.NullFloat64
		recordedQty sql.NullFloat64
		recordedAt  sql.NullTime
	)
	if err := row.Scan(
		&item.ID, &item.FieldID, &item.FieldName, &fieldArea,
		&item.SeasonID, &item.SeasonName, &item.SeasonStart, &item.SeasonEnd,
		&item.CropID, &item.CropName, &item.YieldUnit,
		&item.Status, &closedAt,
		&plantedArea, &plantedAt, &harvestedAt, &production, &expected, &item.Notes,
		&recordedQty, &recordedAt, &item.CreatedAt, &item.UpdatedAt,
	); err != nil {
		return nil, err
	}
	item.ClosedAt = nullStringPtr(closedAt)
	item.HarvestRecordedQty = nullFloatPtr(recordedQty)
	if recordedAt.Valid {
		value := recordedAt.Time
		item.HarvestRecordedAt = &value
	}
	item.FieldAreaHa = nullFloatPtr(fieldArea)
	item.PlantedAreaHa = nullFloatPtr(plantedArea)
	item.PlantedAt = nullStringPtr(plantedAt)
	item.HarvestedAt = nullStringPtr(harvestedAt)
	item.ProductionTotal = nullFloatPtr(production)
	item.ExpectedYieldPerHa = nullFloatPtr(expected)
	item.ComputeYield()
	return &item, nil
}

func (repo *CropRepo) ListFieldCrops(filter domain.FieldCropFilter) ([]domain.FieldCrop, error) {
	items, _, err := repo.ListFieldCropsPage(filter, nil)
	return items, err
}

// ListFieldCropsPage întoarce culturile pe terenuri filtrate, cele deschise primele, apoi cele mai
// recente; cu page, doar pagina cerută și totalul.
func (repo *CropRepo) ListFieldCropsPage(filter domain.FieldCropFilter, page *domain.PageRequest) ([]domain.FieldCrop, int, error) {
	var where strings.Builder
	where.WriteString(" WHERE f.deleted_at IS NULL")
	args := []interface{}{}
	if filter.SeasonID > 0 {
		args = append(args, filter.SeasonID)
		fmt.Fprintf(&where, " AND fc.season_id = $%d", len(args))
	}
	if filter.CropID > 0 {
		args = append(args, filter.CropID)
		fmt.Fprintf(&where, " AND fc.crop_id = $%d", len(args))
	}
	if filter.FieldID != "" {
		args = append(args, filter.FieldID)
		fmt.Fprintf(&where, " AND fc.field_id = $%d", len(args))
	}
	if filter.Status != "" {
		args = append(args, filter.Status)
		fmt.Fprintf(&where, " AND fc.status = $%d", len(args))
	}
	query := fieldCropSelect + where.String() + textSearchClause(filter.Query, &args, "f.name", "c.name")
	return listPage(repo.db, query, args, "(fc.status = 'open') DESC, s.start_date DESC, c.name, f.name, fc.id", page, func(rows *sql.Rows) (domain.FieldCrop, error) {
		item, err := scanFieldCrop(rows)
		if err != nil {
			return domain.FieldCrop{}, err
		}
		return *item, nil
	})
}

func (repo *CropRepo) GetFieldCropByID(id int64) (*domain.FieldCrop, error) {
	item, err := scanFieldCrop(repo.db.QueryRow(fieldCropSelect+" WHERE fc.id = $1", id))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return item, err
}

func (repo *CropRepo) CreateFieldCrop(item *domain.FieldCrop) error {
	err := repo.db.QueryRow(`
		INSERT INTO field_crops (field_id, season_id, crop_id, planted_area_ha, planted_at, harvested_at, production_total, expected_yield_per_ha, notes, status, closed_at)
		VALUES ($1, $2, $3, $4, NULLIF($5, '')::date, NULLIF($6, '')::date, $7, $8, $9, $10, NULLIF($11, '')::date)
		RETURNING id, created_at, updated_at`,
		item.FieldID, item.SeasonID, item.CropID, item.PlantedAreaHa,
		derefString(item.PlantedAt), derefString(item.HarvestedAt),
		item.ProductionTotal, item.ExpectedYieldPerHa, item.Notes,
		item.Status, derefString(item.ClosedAt),
	).Scan(&item.ID, &item.CreatedAt, &item.UpdatedAt)
	return wrapUnique(err)
}

// GetOpenFieldCrop întoarce cultura deschisă a terenului, sau nil.
func (repo *CropRepo) GetOpenFieldCrop(fieldID string) (*domain.FieldCrop, error) {
	item, err := scanFieldCrop(repo.db.QueryRow(fieldCropSelect+" WHERE fc.field_id = $1 AND fc.status = 'open'", fieldID))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return item, err
}

// CloseFieldCrop închide cultura (closed sau compromised). Nu atinge nicio lucrare: lucrările
// păstrează field_crop_id; doar lucrările noi de pe teren nu mai merg la această cultură.
func (repo *CropRepo) CloseFieldCrop(tx *sql.Tx, id int64, input domain.FieldCropClose) error {
	result, err := tx.Exec(`
		UPDATE field_crops
		SET status           = $1,
		    closed_at        = $2::date,
		    harvested_at     = CASE WHEN $1 = 'closed' THEN COALESCE(harvested_at, $2::date) ELSE harvested_at END,
		    production_total = COALESCE($3, production_total),
		    notes            = COALESCE($4, notes),
		    updated_at       = NOW()
		WHERE id = $5`,
		input.Status, input.ClosedAt, input.ProductionTotal, input.Notes, id,
	)
	if err != nil {
		return err
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// ReopenFieldCrop redeschide cultura; indexul unic parțial refuză dacă terenul are deja una deschisă.
func (repo *CropRepo) ReopenFieldCrop(id int64) error {
	result, err := repo.db.Exec(`
		UPDATE field_crops
		SET status = 'open', closed_at = NULL, updated_at = NOW()
		WHERE id = $1`, id)
	if err != nil {
		return wrapUnique(err)
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (repo *CropRepo) UpdateFieldCrop(id int64, item *domain.FieldCrop) error {
	result, err := repo.db.Exec(`
		UPDATE field_crops
		SET field_id = $1, season_id = $2, crop_id = $3, planted_area_ha = $4,
		    planted_at = NULLIF($5, '')::date, harvested_at = NULLIF($6, '')::date,
		    production_total = $7, expected_yield_per_ha = $8, notes = $9, updated_at = NOW()
		WHERE id = $10
		  AND (crop_id = $3 OR COALESCE(harvest_recorded_quantity, 0) = 0)`,
		item.FieldID, item.SeasonID, item.CropID, item.PlantedAreaHa,
		derefString(item.PlantedAt), derefString(item.HarvestedAt),
		item.ProductionTotal, item.ExpectedYieldPerHa, item.Notes, id,
	)
	if err != nil {
		return wrapUnique(err)
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		var exists bool
		if err := repo.db.QueryRow(`SELECT EXISTS (SELECT 1 FROM field_crops WHERE id = $1)`, id).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return repository.ErrHarvestInStock
		}
		return sql.ErrNoRows
	}
	return nil
}

func (repo *CropRepo) DeleteFieldCrop(id int64) error {
	result, err := repo.db.Exec(`DELETE FROM field_crops WHERE id = $1`, id)
	if err != nil {
		return wrapInUse(err, "recolta culturii e înregistrată în stoc, deci cultura nu mai poate fi ștearsă; corectează producția")
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func derefString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func nullFloatPtr(value sql.NullFloat64) *float64 {
	if !value.Valid {
		return nil
	}
	result := value.Float64
	return &result
}

// LockFieldCropHarvest blochează cultura pe teren până la finalul tranzacției și întoarce
// producția și cantitatea deja mutată în stoc (0 dacă recolta nu a fost înregistrată).
func (repo *CropRepo) LockFieldCropHarvest(tx *sql.Tx, fieldCropID int64) (*repository.FieldCropHarvest, error) {
	var harvest repository.FieldCropHarvest
	var production, recorded sql.NullFloat64
	err := tx.QueryRow(`
		SELECT crop_id, production_total, harvest_recorded_quantity
		FROM field_crops
		WHERE id = $1
		FOR UPDATE`, fieldCropID).Scan(&harvest.CropID, &production, &recorded)
	if err != nil {
		return nil, err
	}
	harvest.Production, harvest.Recorded = nullFloatPtr(production), recorded.Float64
	return &harvest, nil
}

// EnsureHarvestResource garantează că cultura are o resursă de stoc pentru recoltă
// (tip de resursă cu categoria "harvest" și unitatea culturii) și întoarce id-ul resursei.
func (repo *CropRepo) EnsureHarvestResource(tx *sql.Tx, crop *domain.Crop) (int64, error) {
	// Rândul culturii e blocat: cererile simultane pentru aceeași cultură așteaptă aici și
	// găsesc resursa creată de prima, în loc să creeze fiecare câte una.
	var current sql.NullInt64
	if err := tx.QueryRow(`SELECT harvest_resource_id FROM crops WHERE id = $1 FOR UPDATE`, crop.ID).Scan(&current); err != nil {
		return 0, err
	}
	if current.Valid {
		var exists int64
		err := tx.QueryRow(`SELECT id FROM resources WHERE id = $1`, current.Int64).Scan(&exists)
		if err == nil {
			return exists, nil
		}
		if err != sql.ErrNoRows {
			return 0, err
		}
	}

	unit := strings.TrimSpace(crop.YieldUnit)
	if unit == "" {
		unit = "t"
	}
	resourceID, err := harvestResourceNamed(tx, "Recoltă "+strings.TrimSpace(crop.Name), unit)
	if err != nil {
		return 0, err
	}
	if _, err := tx.Exec(`UPDATE crops SET harvest_resource_id = $1, updated_at = NOW() WHERE id = $2`, resourceID, crop.ID); err != nil {
		return 0, err
	}
	return resourceID, nil
}

// harvestResourceNamed întoarce resursa de recoltă cu numele dat. Numele resurselor e unic (T143):
// o resursă de recoltă cu același nume și aceeași unitate, pe care n-o folosește altă cultură, se
// preia; dacă numele e ocupat altfel, resursa nouă primește un număr („Recoltă Grâu 2”).
func harvestResourceNamed(tx *sql.Tx, name, unit string) (int64, error) {
	var id int64
	err := tx.QueryRow(`
		SELECT r.id FROM resources r
		WHERE LOWER(BTRIM(r.name)) = LOWER($1) AND r.category = 'harvest' AND r.unit = $2
		  AND NOT EXISTS (SELECT 1 FROM crops c WHERE c.harvest_resource_id = r.id)`, name, unit).Scan(&id)
	if err != sql.ErrNoRows {
		return id, err
	}
	err = tx.QueryRow(`
		INSERT INTO resources (name, category, unit, price_per_unit, notes)
		SELECT free.name, 'harvest', $2, 0, $3
		FROM (
			SELECT n, CASE WHEN n = 1 THEN $1 ELSE $1 || ' ' || n END AS name
			FROM generate_series(1, (SELECT COUNT(*) + 1 FROM resources)) AS n
		) free
		WHERE NOT EXISTS (SELECT 1 FROM resources r WHERE LOWER(BTRIM(r.name)) = LOWER(free.name))
		ORDER BY free.n
		LIMIT 1
		RETURNING id`,
		name, unit, "Creată automat la înregistrarea recoltei. Setează prețul unitar pentru valoarea stocului.",
	).Scan(&id)
	return id, err
}

func (repo *CropRepo) MarkHarvestRecorded(tx *sql.Tx, fieldCropID int64, quantity float64) error {
	_, err := tx.Exec(`
		UPDATE field_crops
		SET harvest_recorded_quantity = $1, harvest_recorded_at = NOW(), updated_at = NOW()
		WHERE id = $2`, quantity, fieldCropID)
	return err
}
