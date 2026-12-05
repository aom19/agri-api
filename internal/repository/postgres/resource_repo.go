package postgres

import (
	"agri-api/internal/domain"
	"database/sql"
	"errors"
	"fmt"

	"github.com/lib/pq"
	"strings"
)

type ResourceRepo struct {
	db *sql.DB
}

func NewResourceRepo(db *sql.DB) *ResourceRepo {
	return &ResourceRepo{db: db}
}

const resourceSelect = `
	SELECT r.id, r.name, r.category, r.unit, r.price_per_unit, r.quantity, r.minimum_quantity,
	       COALESCE(r.notes, ''), r.created_at, r.updated_at
	FROM resources r`

func scanResource(scanner interface {
	Scan(...any) error
}) (domain.Resource, error) {
	var res domain.Resource
	err := scanner.Scan(
		&res.ID, &res.Name, &res.Category, &res.Unit, &res.PricePerUnit, &res.Quantity, &res.MinimumQuantity,
		&res.Notes, &res.CreatedAt, &res.UpdatedAt,
	)
	if err != nil {
		return domain.Resource{}, err
	}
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
	return listPage(r.db, resourceSelect+` WHERE `+where, args, "r.name, r.id", page, func(rows *sql.Rows) (domain.Resource, error) {
		return scanResource(rows)
	})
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
	return r.db.QueryRow(
		`INSERT INTO resources (name, category, unit, minimum_quantity, notes)
		 VALUES ($1, $2, $3, $4, $5)
		 RETURNING id, created_at, updated_at`,
		res.Name, res.Category, res.Unit, res.MinimumQuantity, res.Notes,
	).Scan(&res.ID, &res.CreatedAt, &res.UpdatedAt)
}

func (r *ResourceRepo) Update(id int64, res *domain.Resource) error {
	_, err := r.db.Exec(
		`UPDATE resources
		 SET name=$1, category=$2, unit=$3, minimum_quantity=$4, notes=$5, updated_at=NOW()
		 WHERE id=$6`,
		res.Name, res.Category, res.Unit, res.MinimumQuantity, res.Notes, id,
	)
	return err
}

func (r *ResourceRepo) Delete(id int64) error {
	_, err := r.db.Exec(`DELETE FROM resources WHERE id=$1`, id)
	var pqErr *pq.Error
	if errors.As(err, &pqErr) && pqErr.Code == "23503" {
		return fmt.Errorf("resursa are mișcări de stoc sau e folosită în template-uri și nu poate fi ștearsă")
	}
	return err
}
