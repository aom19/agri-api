package postgres

import (
	"database/sql"
	"time"

	"agri-api/internal/domain"
)

type MarketPriceRepo struct {
	db *sql.DB
}

func NewMarketPriceRepo(db *sql.DB) *MarketPriceRepo {
	return &MarketPriceRepo{db: db}
}

func (repo *MarketPriceRepo) SavePrices(prices []domain.MarketPriceWeek) error {
	if len(prices) == 0 {
		return nil
	}
	tx, err := repo.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // după Commit nu mai are efect
	for _, price := range prices {
		if _, err := tx.Exec(`
			INSERT INTO market_prices (product, week_start, week_end, price_eur, source)
			VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (product, week_start)
			DO UPDATE SET week_end = EXCLUDED.week_end, price_eur = EXCLUDED.price_eur,
			              source = EXCLUDED.source, fetched_at = NOW()`,
			price.Product, price.WeekStart, price.WeekEnd, price.PriceEUR, price.Source); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (repo *MarketPriceRepo) Prices(from time.Time) ([]domain.MarketPriceWeek, error) {
	rows, err := repo.db.Query(`
		SELECT product, week_start, week_end, price_eur, source
		FROM market_prices WHERE week_end >= $1
		ORDER BY product, week_start`, from)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.MarketPriceWeek{}
	for rows.Next() {
		var item domain.MarketPriceWeek
		if err := rows.Scan(&item.Product, &item.WeekStart, &item.WeekEnd, &item.PriceEUR, &item.Source); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (repo *MarketPriceRepo) MarketUpdatedAt() (*time.Time, error) {
	var latest sql.NullTime
	if err := repo.db.QueryRow(`SELECT MAX(fetched_at) FROM market_prices`).Scan(&latest); err != nil {
		return nil, err
	}
	if !latest.Valid {
		return nil, nil
	}
	return &latest.Time, nil
}

func (repo *MarketPriceRepo) SaveRate(rate domain.ExchangeRate) error {
	_, err := repo.db.Exec(`
		INSERT INTO exchange_rates (rate_date, eur_mdl) VALUES ($1, $2)
		ON CONFLICT (rate_date) DO UPDATE SET eur_mdl = EXCLUDED.eur_mdl, fetched_at = NOW()`,
		rate.Date, rate.EurMdl)
	return err
}

func (repo *MarketPriceRepo) MissingRateDates(from time.Time) ([]time.Time, error) {
	rows, err := repo.db.Query(`
		SELECT DISTINCT mp.week_end FROM market_prices mp
		WHERE mp.week_end >= $1
		  AND NOT EXISTS (SELECT 1 FROM exchange_rates er WHERE er.rate_date = mp.week_end)
		ORDER BY 1`, from)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	dates := []time.Time{}
	for rows.Next() {
		var date time.Time
		if err := rows.Scan(&date); err != nil {
			return nil, err
		}
		dates = append(dates, date)
	}
	return dates, rows.Err()
}

func scanRates(rows *sql.Rows) ([]domain.ExchangeRate, error) {
	defer rows.Close()
	rates := []domain.ExchangeRate{}
	for rows.Next() {
		var rate domain.ExchangeRate
		if err := rows.Scan(&rate.Date, &rate.EurMdl); err != nil {
			return nil, err
		}
		rate.Day = rate.Date.Format("2006-01-02")
		rates = append(rates, rate)
	}
	return rates, rows.Err()
}

func (repo *MarketPriceRepo) Rates(from time.Time) ([]domain.ExchangeRate, error) {
	// și cursul de dinainte de `from`, pentru prima lună
	rows, err := repo.db.Query(`
		SELECT rate_date, eur_mdl FROM exchange_rates
		WHERE rate_date >= COALESCE((SELECT MAX(rate_date) FROM exchange_rates WHERE rate_date < $1), $1)
		ORDER BY rate_date`, from)
	if err != nil {
		return nil, err
	}
	return scanRates(rows)
}

func (repo *MarketPriceRepo) LatestRate() (*domain.ExchangeRate, error) {
	rows, err := repo.db.Query(`SELECT rate_date, eur_mdl FROM exchange_rates ORDER BY rate_date DESC LIMIT 1`)
	if err != nil {
		return nil, err
	}
	rates, err := scanRates(rows)
	if err != nil || len(rates) == 0 {
		return nil, err
	}
	return &rates[0], nil
}

// farmSalesCTE sunt vânzările cu preț care contează: nici anulate, nici anulări.
const farmSalesCTE = `
	WITH sales AS (
		SELECT sm.resource_id, sm.operation_date, -sm.quantity_delta AS quantity,
		       sm.document_unit_price AS price, sm.document_total AS total, sm.id
		FROM stock_movements sm
		WHERE sm.reason = 'sale' AND sm.quantity_delta < 0
		  AND sm.document_unit_price IS NOT NULL AND sm.document_total IS NOT NULL
		  AND sm.reversal_of_id IS NULL
		  AND NOT EXISTS (SELECT 1 FROM stock_movements rev WHERE rev.reversal_of_id = sm.id)
	)`

func (repo *MarketPriceRepo) SaleResources() ([]domain.SaleResourceRow, error) {
	rows, err := repo.db.Query(farmSalesCTE + `
		SELECT crop_id, crop_name, crop_code, resource_id, resource_name, unit, quantity, price
		FROM (
			SELECT 0 AS part, c.id AS crop_id, c.name AS crop_name, c.code AS crop_code,
			       r.id AS resource_id, r.name AS resource_name, COALESCE(r.unit, c.yield_unit) AS unit,
			       COALESCE(r.quantity, 0) AS quantity, COALESCE(r.price_per_unit, 0) AS price,
			       c.id AS sort_id, '' AS sort_name
			FROM crops c
			LEFT JOIN resources r ON r.id = c.harvest_resource_id
			UNION ALL
			SELECT 1, NULL, NULL, NULL, r.id, r.name, r.unit, r.quantity, r.price_per_unit, 0, LOWER(r.name)
			FROM resources r
			WHERE NOT EXISTS (SELECT 1 FROM crops c WHERE c.harvest_resource_id = r.id)
			  AND (r.category = 'harvest' OR EXISTS (SELECT 1 FROM sales s WHERE s.resource_id = r.id))
		) items
		ORDER BY part, sort_id, sort_name, resource_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.SaleResourceRow{}
	for rows.Next() {
		var item domain.SaleResourceRow
		if err := rows.Scan(&item.CropID, &item.CropName, &item.CropCode, &item.ResourceID, &item.ResourceName,
			&item.Unit, &item.StockQuantity, &item.AverageCost); err != nil {
			return nil, err
		}
		item.StockQuantity = roundQuantity(item.StockQuantity)
		item.AverageCost = roundMoney(item.AverageCost)
		items = append(items, item)
	}
	return items, rows.Err()
}

func (repo *MarketPriceRepo) FarmSaleMonths(from time.Time) ([]domain.FarmSaleMonthRow, error) {
	rows, err := repo.db.Query(farmSalesCTE+`
		SELECT resource_id, EXTRACT(YEAR FROM operation_date)::int, EXTRACT(MONTH FROM operation_date)::int,
		       SUM(total), SUM(quantity), COUNT(*)
		FROM sales WHERE operation_date >= $1
		GROUP BY 1, 2, 3
		ORDER BY 1, 2, 3`, from)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.FarmSaleMonthRow{}
	for rows.Next() {
		var item domain.FarmSaleMonthRow
		if err := rows.Scan(&item.ResourceID, &item.Year, &item.Month, &item.TotalLei, &item.Quantity, &item.Sales); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (repo *MarketPriceRepo) FarmLastSales() ([]domain.FarmLastSale, error) {
	rows, err := repo.db.Query(farmSalesCTE + `
		SELECT DISTINCT ON (resource_id) resource_id, operation_date, price
		FROM sales
		ORDER BY resource_id, operation_date DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.FarmLastSale{}
	for rows.Next() {
		var item domain.FarmLastSale
		if err := rows.Scan(&item.ResourceID, &item.Date, &item.PriceLei); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
