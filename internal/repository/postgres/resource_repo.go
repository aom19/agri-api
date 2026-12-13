package postgres

import (
	"agri-api/internal/domain"
	"agri-api/internal/repository"
	"database/sql"
	"errors"
	"fmt"
	"math"

	"github.com/lib/pq"
	"strings"
)

type ResourceRepo struct {
	db *sql.DB
}

func NewResourceRepo(db *sql.DB) *ResourceRepo {
	return &ResourceRepo{db: db}
}

// resourceInProgressExpr e cantitatea dată la lucrări aflate în curs și nereturnată încă:
// consumul minus returul, pe lucrările cu statusul in_progress.
const resourceInProgressExpr = `COALESCE((
		SELECT -SUM(ip.quantity_delta)
		FROM stock_movements ip
		JOIN field_operations ipo ON ipo.id = ip.field_operation_id AND ipo.status = 'in_progress'
		WHERE ip.resource_id = r.id AND ip.reason IN ('consumption', 'return')
	), 0)`

// resourceSelect citește resursa cu valoarea stocului, ultimul preț de achiziție (fără anulări)
// și cantitatea aflată la lucrări în curs.
const resourceSelect = `
	SELECT r.id, r.name, r.category, r.unit, r.price_per_unit, r.quantity, r.minimum_quantity,
	       COALESCE(r.notes, ''), r.created_at, r.updated_at,
	       ROUND(r.quantity * r.price_per_unit, 2),
	       (SELECT lp.document_unit_price FROM stock_movements lp
	        WHERE lp.resource_id = r.id AND lp.reason = 'purchase' AND lp.movement_type = 'in' AND lp.reversal_of_id IS NULL
	          AND NOT EXISTS (SELECT 1 FROM stock_movements rv WHERE rv.reversal_of_id = lp.id)
	        ORDER BY lp.operation_date DESC, lp.created_at DESC, lp.id DESC LIMIT 1),
	       ` + resourceInProgressExpr + `,
	       EXISTS (SELECT 1 FROM stock_movements hm WHERE hm.resource_id = r.id)
	FROM resources r`

func scanResource(scanner interface {
	Scan(...any) error
}) (domain.Resource, error) {
	var (
		res       domain.Resource
		lastPrice sql.NullFloat64
	)
	err := scanner.Scan(
		&res.ID, &res.Name, &res.Category, &res.Unit, &res.PricePerUnit, &res.Quantity, &res.MinimumQuantity,
		&res.Notes, &res.CreatedAt, &res.UpdatedAt,
		&res.StockValue, &lastPrice, &res.InProgressQuantity, &res.HasMovements,
	)
	if err != nil {
		return domain.Resource{}, err
	}
	res.LastPurchasePrice = nullFloatPtr(lastPrice)
	return res, nil
}

// resourceCategoryLabelExpr dă eticheta românească a categoriei (r.category), ca textul căutat
// „combustibil” să găsească motorina; e generat din domain, deci nu se poate desincroniza.
var resourceCategoryLabelExpr = func() string {
	var b strings.Builder
	b.WriteString("CASE r.category")
	for _, category := range domain.ResourceCategories {
		fmt.Fprintf(&b, " WHEN '%s' THEN '%s'", category, category.Label())
	}
	b.WriteString(" ELSE r.category END")
	return b.String()
}()

func (r *ResourceRepo) GetAll() ([]domain.Resource, error) {
	return r.List(domain.ResourceFilter{})
}

// resourceFilterClause construiește WHERE-ul listei de resurse (alias `r`).
func resourceFilterClause(filter domain.ResourceFilter, args *[]interface{}) string {
	clauses := []string{"TRUE"}
	if category := strings.TrimSpace(filter.Category); category != "" {
		*args = append(*args, category)
		clauses = append(clauses, fmt.Sprintf("r.category = $%d", len(*args)))
	}
	if query := strings.TrimSpace(filter.Query); query != "" {
		*args = append(*args, "%"+query+"%")
		n := len(*args)
		clauses = append(clauses, fmt.Sprintf("(r.name ILIKE $%d OR r.unit ILIKE $%d OR r.category ILIKE $%d OR %s ILIKE $%d)", n, n, n, resourceCategoryLabelExpr, n))
	}
	if filter.BelowMinimum {
		clauses = append(clauses, "r.minimum_quantity > 0 AND r.quantity <= r.minimum_quantity")
	}
	return strings.Join(clauses, " AND ")
}

func (r *ResourceRepo) List(filter domain.ResourceFilter) ([]domain.Resource, error) {
	items, _, err := r.ListPage(filter, nil)
	return items, err
}

// ListPage întoarce resursele filtrate (categorie, text) după nume; cu page, doar pagina cerută și totalul.
func (r *ResourceRepo) ListPage(filter domain.ResourceFilter, page *domain.PageRequest) ([]domain.Resource, int, error) {
	args := []interface{}{}
	where := resourceFilterClause(filter, &args)
	orderBy := "r.name, r.id"
	if filter.BelowMinimum {
		// cele mai golite primele: epuizate, apoi cât mai departe sub minim
		orderBy = "r.quantity / NULLIF(r.minimum_quantity, 0), r.name, r.id"
	}
	return listPage(r.db, resourceSelect+` WHERE `+where, args, orderBy, page, func(rows *sql.Rows) (domain.Resource, error) {
		return scanResource(rows)
	})
}

// Summary calculează cifrele paginii Stocuri; luna curentă e cea din fusul orar al fermei.
func (r *ResourceRepo) Summary() (*domain.StockSummary, error) {
	summary := &domain.StockSummary{}
	err := r.db.QueryRow(`
		SELECT
			COALESCE(SUM(r.quantity * r.price_per_unit), 0),
			COUNT(*) FILTER (WHERE r.minimum_quantity > 0 AND r.quantity <= r.minimum_quantity),
			COALESCE((
				SELECT SUM(CASE WHEN ip.quantity_delta < 0 THEN ip.total_cost ELSE -ip.total_cost END)
				FROM stock_movements ip
				JOIN field_operations ipo ON ipo.id = ip.field_operation_id AND ipo.status = 'in_progress'
				WHERE ip.reason IN ('consumption', 'return')
			), 0),
			COALESCE((
				SELECT SUM(mp.document_total) FROM stock_movements mp
				WHERE mp.reason = 'purchase'
				  AND mp.operation_date >= date_trunc('month', NOW() AT TIME ZONE 'Europe/Chisinau')::date
			), 0)
		FROM resources r`,
	).Scan(&summary.TotalValue, &summary.BelowMinimumCount, &summary.InProgressValue, &summary.MonthPurchases)
	if err != nil {
		return nil, err
	}
	summary.TotalValue = roundMoney(summary.TotalValue)
	summary.InProgressValue = roundMoney(summary.InProgressValue)
	summary.MonthPurchases = roundMoney(summary.MonthPurchases)
	return summary, nil
}

func roundMoney(value float64) float64 {
	return math.Round(value*100) / 100
}

func (r *ResourceRepo) CountByCategory() (*domain.CategoryCounts, error) {
	return countByCategory(r.db, `
		SELECT category, COUNT(*) FROM resources GROUP BY category ORDER BY category`)
}

// countByCategory rulează o interogare (categorie, număr) și întoarce totalul și repartiția.
func countByCategory(db *sql.DB, query string) (*domain.CategoryCounts, error) {
	rows, err := db.Query(query)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	result := &domain.CategoryCounts{ByCategory: []domain.CategoryCount{}}
	for rows.Next() {
		var item domain.CategoryCount
		if err := rows.Scan(&item.Category, &item.Count); err != nil {
			return nil, err
		}
		result.ByCategory = append(result.ByCategory, item)
		result.Total += item.Count
	}
	return result, rows.Err()
}

func (r *ResourceRepo) GetByID(id int64) (*domain.Resource, error) {
	res, err := scanResource(r.db.QueryRow(resourceSelect+` WHERE r.id = $1`, id))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &res, nil
}

// Create inserează resursa fără stoc și fără preț: stocul și prețul mediu vin din achiziții.
func (r *ResourceRepo) Create(res *domain.Resource) error {
	return wrapResourceName(r.db.QueryRow(
		`INSERT INTO resources (name, category, unit, minimum_quantity, notes)
		 VALUES ($1, $2, $3, $4, $5)
		 RETURNING id, created_at, updated_at`,
		res.Name, res.Category, res.Unit, res.MinimumQuantity, res.Notes,
	).Scan(&res.ID, &res.CreatedAt, &res.UpdatedAt))
}

// resourceNameIndex e indexul unic pe numele resurselor (migrația 000085, T143).
const resourceNameIndex = "idx_resources_name_unique"

func wrapResourceName(err error) error {
	var pqErr *pq.Error
	if errors.As(err, &pqErr) && pqErr.Code == "23505" && pqErr.Constraint == resourceNameIndex {
		return repository.ErrResourceNameTaken
	}
	return err
}

func (r *ResourceRepo) Update(id int64, res *domain.Resource) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	// rândul blocat oprește o mișcare simultană: prima mișcare fixează unitatea și categoria (T137)
	var category, unit string
	err = tx.QueryRow(`SELECT category, unit FROM resources WHERE id = $1 FOR UPDATE`, id).Scan(&category, &unit)
	if err != nil {
		return err
	}
	if category != string(res.Category) || unit != res.Unit {
		var used bool
		if err := tx.QueryRow(`SELECT EXISTS (SELECT 1 FROM stock_movements WHERE resource_id = $1)`, id).Scan(&used); err != nil {
			return err
		}
		if used {
			return repository.ErrResourceHasMovements
		}
	}
	if _, err := tx.Exec(
		`UPDATE resources
		 SET name=$1, category=$2, unit=$3, minimum_quantity=$4, notes=$5, updated_at=NOW()
		 WHERE id=$6`,
		res.Name, res.Category, res.Unit, res.MinimumQuantity, res.Notes, id,
	); err != nil {
		return wrapResourceName(err)
	}
	return tx.Commit()
}

func (r *ResourceRepo) Delete(id int64) error {
	_, err := r.db.Exec(`DELETE FROM resources WHERE id=$1`, id)
	var pqErr *pq.Error
	if errors.As(err, &pqErr) && pqErr.Code == "23503" {
		return fmt.Errorf("resursa are mișcări de stoc sau e folosită în template-uri și nu poate fi ștearsă")
	}
	return err
}
