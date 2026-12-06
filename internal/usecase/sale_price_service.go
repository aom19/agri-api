package usecase

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/repository"
)

// MarketSourceLabel apare sub grafic, ca sursă a prețurilor de piață.
const MarketSourceLabel = "Comisia Europeană, prețuri săptămânale în România (la siloz); curs oficial BNM"

// SalePriceService construiește graficul prețurilor de vânzare: piața (euro și lei) și
// vânzările fermei, lună cu lună, pentru anul trecut și anul curent (T82).
type SalePriceService struct {
	repo  repository.MarketPriceRepository
	clock func() time.Time
}

func NewSalePriceService(repo repository.MarketPriceRepository) *SalePriceService {
	return &SalePriceService{repo: repo, clock: time.Now}
}

func (s *SalePriceService) WithClock(clock func() time.Time) *SalePriceService {
	s.clock = clock
	return s
}

// marketUnitFactor transformă prețul pe tonă în prețul pe unitatea resursei; false când
// unitatea nu e de masă și prețul de piață nu se poate compara.
func marketUnitFactor(unit string) (float64, bool) {
	switch strings.ToLower(strings.TrimSpace(unit)) {
	case "t", "tona", "tonă", "tone":
		return 1, true
	case "kg":
		return 0.001, true
	case "q", "chintal", "chintale":
		return 0.1, true
	}
	return 0, false
}

// rateTable caută cursul în vigoare la o dată (ultimul curs de până atunci, altfel primul de după).
type rateTable []domain.ExchangeRate

func (rates rateTable) on(date time.Time) (float64, bool) {
	if len(rates) == 0 {
		return 0, false
	}
	index := sort.Search(len(rates), func(i int) bool { return rates[i].Date.After(date) })
	if index == 0 {
		return rates[0].EurMdl, true
	}
	return rates[index-1].EurMdl, true
}

// monthAverage este media cursurilor din lună; fără cursuri în lună, cursul de la sfârșitul ei.
func (rates rateTable) monthAverage(year, month int) (float64, bool) {
	sum, count := 0.0, 0
	for _, rate := range rates {
		if rate.Date.Year() == year && int(rate.Date.Month()) == month {
			sum += rate.EurMdl
			count++
		}
	}
	if count > 0 {
		return sum / float64(count), true
	}
	return rates.on(time.Date(year, time.Month(month)+1, 0, 0, 0, 0, 0, time.UTC))
}

type monthKey struct {
	year  int
	month int
}

type marketMonth struct {
	eurSum   float64
	eurCount int
	leiSum   float64
	leiCount int
}

func (s *SalePriceService) History() (*domain.SalePriceHistory, error) {
	now := s.clock()
	start := historyStart(now)
	years := []int{now.Year() - 1, now.Year()}

	resources, err := s.repo.SaleResources()
	if err != nil {
		return nil, err
	}
	prices, err := s.repo.Prices(start)
	if err != nil {
		return nil, err
	}
	rateRows, err := s.repo.Rates(start)
	if err != nil {
		return nil, err
	}
	rates := rateTable(rateRows)
	farmMonths, err := s.repo.FarmSaleMonths(start)
	if err != nil {
		return nil, err
	}
	lastSales, err := s.repo.FarmLastSales()
	if err != nil {
		return nil, err
	}
	latestRate, err := s.repo.LatestRate()
	if err != nil {
		return nil, err
	}
	updatedAt, err := s.repo.MarketUpdatedAt()
	if err != nil {
		return nil, err
	}

	// piața pe luni (după luna în care se încheie săptămâna) și ultima săptămână a fiecărui produs
	market := map[domain.MarketProduct]map[monthKey]*marketMonth{}
	lastWeek := map[domain.MarketProduct]domain.MarketPriceWeek{}
	for _, week := range prices {
		months, ok := market[week.Product]
		if !ok {
			months = map[monthKey]*marketMonth{}
			market[week.Product] = months
		}
		key := monthKey{week.WeekEnd.Year(), int(week.WeekEnd.Month())}
		bucket, ok := months[key]
		if !ok {
			bucket = &marketMonth{}
			months[key] = bucket
		}
		bucket.eurSum += week.PriceEUR
		bucket.eurCount++
		if rate, ok := rates.on(week.WeekEnd); ok {
			bucket.leiSum += week.PriceEUR * rate
			bucket.leiCount++
		}
		if last, ok := lastWeek[week.Product]; !ok || week.WeekStart.After(last.WeekStart) {
			lastWeek[week.Product] = week
		}
	}

	farm := map[int64]map[monthKey]domain.FarmSaleMonthRow{}
	for _, row := range farmMonths {
		if farm[row.ResourceID] == nil {
			farm[row.ResourceID] = map[monthKey]domain.FarmSaleMonthRow{}
		}
		farm[row.ResourceID][monthKey{row.Year, row.Month}] = row
	}
	lastSaleByResource := map[int64]domain.FarmLastSale{}
	for _, sale := range lastSales {
		lastSaleByResource[sale.ResourceID] = sale
	}

	items := make([]domain.SalePriceResource, 0, len(resources))
	for _, resource := range resources {
		item := domain.SalePriceResource{
			CropID:        resource.CropID,
			ResourceID:    resource.ResourceID,
			ResourceName:  resource.ResourceName,
			Unit:          resource.Unit,
			StockQuantity: resource.StockQuantity,
			AverageCost:   resource.AverageCost,
		}
		var resourceID int64
		if resource.ResourceID != nil {
			resourceID = *resource.ResourceID
		}
		switch {
		case resource.CropID != nil:
			item.Key = fmt.Sprintf("crop-%d", *resource.CropID)
			item.Name = *resource.CropName
		default:
			item.Key = fmt.Sprintf("resource-%d", resourceID)
			if resource.ResourceName != nil {
				item.Name = *resource.ResourceName
			}
		}

		var productMonths map[monthKey]*marketMonth
		factor, unitOK := marketUnitFactor(resource.Unit)
		if resource.CropCode != nil && unitOK {
			product := domain.MarketProduct(*resource.CropCode)
			if label, ok := domain.MarketProductLabels[product]; ok {
				item.MarketProduct = &product
				item.MarketLabel = &label
				productMonths = market[product]
				if last, ok := lastWeek[product]; ok {
					item.LastMarketEUR = floatPtr(round2(last.PriceEUR * factor))
					if rate, ok := rates.on(last.WeekEnd); ok {
						item.LastMarketLei = floatPtr(round2(last.PriceEUR * factor * rate))
					}
					day := last.WeekEnd.Format("2006-01-02")
					item.LastMarketWeek = &day
				}
			}
		}

		if sale, ok := lastSaleByResource[resourceID]; ok && resource.ResourceID != nil {
			item.LastFarmLei = floatPtr(round2(sale.PriceLei))
			if rate, ok := rates.on(sale.Date); ok {
				item.LastFarmEUR = floatPtr(round2(sale.PriceLei / rate))
			}
			day := sale.Date.Format("2006-01-02")
			item.LastFarmSaleDay = &day
		}

		item.Months = make([]domain.SalePriceMonth, 0, 24)
		for _, year := range years {
			for month := 1; month <= 12; month++ {
				key := monthKey{year, month}
				point := domain.SalePriceMonth{Year: year, Month: month}
				if bucket, ok := productMonths[key]; ok {
					point.MarketEUR = floatPtr(round2(bucket.eurSum / float64(bucket.eurCount) * factor))
					if bucket.leiCount > 0 {
						point.MarketLei = floatPtr(round2(bucket.leiSum / float64(bucket.leiCount) * factor))
					}
				}
				if row, ok := farm[resourceID][key]; ok && row.Quantity > 0 && resource.ResourceID != nil {
					lei := row.TotalLei / row.Quantity
					point.FarmLei = floatPtr(round2(lei))
					point.FarmQuantity = roundQuantity(row.Quantity)
					if rate, ok := rates.monthAverage(year, month); ok {
						point.FarmEUR = floatPtr(round2(lei / rate))
					}
				}
				item.Months = append(item.Months, point)
			}
		}
		items = append(items, item)
	}

	return &domain.SalePriceHistory{
		Years:           years,
		Resources:       items,
		LatestRate:      latestRate,
		MarketSource:    MarketSourceLabel,
		MarketUpdatedAt: updatedAt,
	}, nil
}
