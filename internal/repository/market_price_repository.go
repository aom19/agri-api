package repository

import (
	"time"

	"agri-api/internal/domain"
)

// MarketPriceRepository ține prețurile de piață și cursurile preluate (T82) și citește vânzările
// fermei pentru graficul prețurilor.
type MarketPriceRepository interface {
	// SavePrices adaugă sau actualizează săptămânile (cheia: produs + începutul săptămânii).
	SavePrices(prices []domain.MarketPriceWeek) error
	Prices(from time.Time) ([]domain.MarketPriceWeek, error)
	// MarketUpdatedAt este momentul ultimei preluări; nil fără date.
	MarketUpdatedAt() (*time.Time, error)

	SaveRate(rate domain.ExchangeRate) error
	// MissingRateDates sunt sfârșiturile de săptămână de la `from` încoace fără curs salvat.
	MissingRateDates(from time.Time) ([]time.Time, error)
	Rates(from time.Time) ([]domain.ExchangeRate, error)
	LatestRate() (*domain.ExchangeRate, error)

	// SaleResources sunt catalogul de culturi (cu resursa de recoltă, dacă e legată), apoi
	// resursele de recoltă fără cultură și orice altă resursă vândută deja.
	SaleResources() ([]domain.SaleResourceRow, error)
	// FarmSaleMonths sunt vânzările pe luni de la `from`, fără cele anulate.
	FarmSaleMonths(from time.Time) ([]domain.FarmSaleMonthRow, error)
	FarmLastSales() ([]domain.FarmLastSale, error)
}
