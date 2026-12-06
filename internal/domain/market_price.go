package domain

import "time"

// T82: prețurile de vânzare ale recoltei. Piața vine din surse publice (prețul săptămânal în euro
// pe tonă și cursul BNM), vânzările fermei din documentele ei, în lei.

// MarketProduct este produsul de piață, cu același cod ca al culturii (crops.code).
type MarketProduct string

const (
	MarketWheat     MarketProduct = "wheat"
	MarketCorn      MarketProduct = "corn"
	MarketBarley    MarketProduct = "barley"
	MarketRapeseed  MarketProduct = "rapeseed"
	MarketSunflower MarketProduct = "sunflower"
	MarketSoy       MarketProduct = "soy"
)

// MarketProductLabels sunt numele produselor de piață, așa cum apar sub grafic.
var MarketProductLabels = map[MarketProduct]string{
	MarketWheat:     "grâu panificabil",
	MarketCorn:      "porumb furajer",
	MarketBarley:    "orz furajer",
	MarketRapeseed:  "rapiță",
	MarketSunflower: "floarea-soarelui",
	MarketSoy:       "soia",
}

// MarketPriceWeek este prețul unei săptămâni pe piața de referință, în euro pe tonă.
type MarketPriceWeek struct {
	Product   MarketProduct
	WeekStart time.Time
	WeekEnd   time.Time
	PriceEUR  float64
	Source    string
}

// ExchangeRate este cursul oficial BNM al unei zile: lei moldovenești pentru un euro.
type ExchangeRate struct {
	Date   time.Time `json:"-"`
	Day    string    `json:"date"`
	EurMdl float64   `json:"eur_mdl"`
}

// SaleResourceRow este un rând din lista de vânzare: o cultură din catalog (cu resursa ei de
// recoltă, dacă e legată) sau o resursă vândută care nu ține de o cultură (ex. paie).
type SaleResourceRow struct {
	CropID        *int64
	CropName      *string
	CropCode      *string
	ResourceID    *int64
	ResourceName  *string
	Unit          string
	StockQuantity float64
	AverageCost   float64
}

// FarmSaleMonthRow sunt vânzările unei resurse într-o lună: totalul în lei și cantitatea.
type FarmSaleMonthRow struct {
	ResourceID int64
	Year       int
	Month      int
	TotalLei   float64
	Quantity   float64
	Sales      int
}

// FarmLastSale este ultima vânzare a unei resurse.
type FarmLastSale struct {
	ResourceID int64
	Date       time.Time
	PriceLei   float64
}

// ─── Răspunsul API-ului ──────────────────────────────────────────────────────

// SalePriceMonth este o lună din grafic: media pieței și prețul mediu obținut de fermă (ponderat
// cu cantitatea), în ambele monede; null când nu există date.
type SalePriceMonth struct {
	Year         int      `json:"year"`
	Month        int      `json:"month"`
	MarketEUR    *float64 `json:"market_eur"`
	MarketLei    *float64 `json:"market_lei"`
	FarmEUR      *float64 `json:"farm_eur"`
	FarmLei      *float64 `json:"farm_lei"`
	FarmQuantity float64  `json:"farm_quantity"`
}

type SalePriceResource struct {
	// Key identifică rândul: „crop-3” sau „resource-12”.
	Key string `json:"key"`
	// Name este numele culturii sau, fără cultură, al resursei.
	Name   string `json:"name"`
	CropID *int64 `json:"crop_id"`
	// ResourceID lipsește când cultura nu are încă o resursă de recoltă (doar prețul pieței).
	ResourceID    *int64  `json:"resource_id"`
	ResourceName  *string `json:"resource_name"`
	Unit          string  `json:"unit"`
	StockQuantity float64 `json:"stock_quantity"`
	// AverageCost este prețul mediu din stoc, în lei pe unitate.
	AverageCost float64 `json:"average_cost"`
	// MarketProduct lipsește când produsul nu are un preț public de piață (ex. lucernă, paie).
	MarketProduct *MarketProduct `json:"market_product"`
	MarketLabel   *string        `json:"market_label"`
	// Ultima săptămână de piață și ultima vânzare a fermei.
	LastMarketEUR   *float64         `json:"last_market_eur"`
	LastMarketLei   *float64         `json:"last_market_lei"`
	LastMarketWeek  *string          `json:"last_market_week"`
	LastFarmLei     *float64         `json:"last_farm_lei"`
	LastFarmEUR     *float64         `json:"last_farm_eur"`
	LastFarmSaleDay *string          `json:"last_farm_sale_date"`
	Months          []SalePriceMonth `json:"months"`
}

type SalePriceHistory struct {
	// Years sunt anul trecut și anul curent, în ordine.
	Years     []int               `json:"years"`
	Resources []SalePriceResource `json:"resources"`
	// LatestRate este ultimul curs BNM salvat; MarketUpdatedAt, ultima preluare a prețurilor.
	LatestRate      *ExchangeRate `json:"latest_rate"`
	MarketSource    string        `json:"market_source"`
	MarketUpdatedAt *time.Time    `json:"market_updated_at"`
}
