package usecase

import (
	"context"
	"sort"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/repository"
)

// MarketPriceSource dă prețurile săptămânale de piață (în euro pe tonă).
type MarketPriceSource interface {
	FetchWeeks(ctx context.Context, products []domain.MarketProduct, from, to time.Time) ([]domain.MarketPriceWeek, error)
}

// ExchangeRateSource dă cursul oficial euro → lei moldovenești al unei zile.
type ExchangeRateSource interface {
	EURRate(ctx context.Context, date time.Time) (float64, error)
}

// MarketProducts sunt produsele urmărite, în ordinea din API.
var MarketProducts = []domain.MarketProduct{
	domain.MarketWheat, domain.MarketCorn, domain.MarketBarley,
	domain.MarketRapeseed, domain.MarketSunflower, domain.MarketSoy,
}

// marketRecheckDays: săptămânile recente se cer din nou (API-ul poate corecta sau completa).
const marketRecheckDays = 21

// marketGapDays: o pauză mai lungă între două săptămâni salvate poate fi o cerere eșuată
// (sau o perioadă fără tranzacții); se verifică o dată la pornire.
const marketGapDays = 35

// MarketPriceSync preia periodic prețurile de piață și cursul BNM și le salvează (T82).
type MarketPriceSync struct {
	repo     repository.MarketPriceRepository
	prices   MarketPriceSource
	rates    ExchangeRateSource
	log      OverdueMonitorLogger
	interval time.Duration
	clock    func() time.Time
	// checked ține minte produsele al căror istoric a fost cerut cu succes de la pornire: după
	// aceea se cer doar ultimele săptămâni.
	checked map[domain.MarketProduct]bool
}

func NewMarketPriceSync(
	repo repository.MarketPriceRepository,
	prices MarketPriceSource,
	rates ExchangeRateSource,
	log OverdueMonitorLogger,
	interval time.Duration,
) *MarketPriceSync {
	if interval <= 0 {
		interval = 12 * time.Hour
	}
	return &MarketPriceSync{
		repo: repo, prices: prices, rates: rates, log: log, interval: interval,
		clock: time.Now, checked: map[domain.MarketProduct]bool{},
	}
}

func (s *MarketPriceSync) WithClock(clock func() time.Time) *MarketPriceSync {
	s.clock = clock
	return s
}

func (s *MarketPriceSync) Start(ctx context.Context) {
	s.log.Infof("Market price sync started (interval %s)", s.interval)
	s.runSafely(ctx)
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			s.log.Infof("Market price sync stopped")
			return
		case <-ticker.C:
			s.runSafely(ctx)
		}
	}
}

func (s *MarketPriceSync) runSafely(ctx context.Context) {
	result, err := s.RunOnce(ctx)
	if err != nil {
		s.log.Errorf("Market price sync: %v", err)
	}
	if result.Weeks > 0 || result.Rates > 0 {
		s.log.Infof("Market price sync: %d week price(s), %d exchange rate(s) saved", result.Weeks, result.Rates)
	}
}

type MarketSyncResult struct {
	Weeks int
	Rates int
}

// historyStart este începutul anului trecut: graficul arată anul trecut și anul curent.
func historyStart(now time.Time) time.Time {
	return time.Date(now.Year()-1, time.January, 1, 0, 0, 0, 0, time.UTC)
}

// RunOnce aduce săptămânile lipsă (tot istoricul la prima rulare, apoi doar ultimele
// săptămâni) și cursul pentru fiecare săptămână fără curs, plus cursul de azi.
// Erorile parțiale nu opresc salvarea a ceea ce a reușit.
func (s *MarketPriceSync) RunOnce(ctx context.Context) (MarketSyncResult, error) {
	now := s.clock().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	start := historyStart(now)
	result := MarketSyncResult{}

	saved, err := s.repo.Prices(start)
	if err != nil {
		return result, err
	}
	weekStarts := map[domain.MarketProduct][]time.Time{}
	for _, week := range saved {
		weekStarts[week.Product] = append(weekStarts[week.Product], week.WeekStart)
	}

	// produsele grupate după data de la care trebuie cerute
	groups := map[time.Time][]domain.MarketProduct{}
	for _, product := range MarketProducts {
		from := s.fetchFrom(weekStarts[product], s.checked[product], start, today)
		groups[from] = append(groups[from], product)
	}
	froms := make([]time.Time, 0, len(groups))
	for from := range groups {
		froms = append(froms, from)
	}
	sort.Slice(froms, func(i, j int) bool { return froms[i].Before(froms[j]) })

	var firstErr error
	for _, from := range froms {
		weeks, err := s.prices.FetchWeeks(ctx, groups[from], from, today)
		if err != nil {
			s.log.Errorf("Market prices fetch from %s: %v", from.Format("2006-01-02"), err)
			if firstErr == nil {
				firstErr = err
			}
		} else {
			for _, product := range groups[from] {
				s.checked[product] = true
			}
		}
		if err := s.repo.SavePrices(weeks); err != nil {
			return result, err
		}
		result.Weeks += len(weeks)
	}

	missing, err := s.repo.MissingRateDates(start)
	if err != nil {
		return result, err
	}
	for _, date := range append(missing, today) {
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		rate, err := s.rates.EURRate(ctx, date)
		if err != nil {
			s.log.Errorf("Exchange rate for %s: %v", date.Format("2006-01-02"), err)
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if err := s.repo.SaveRate(domain.ExchangeRate{Date: date, EurMdl: rate}); err != nil {
			return result, err
		}
		result.Rates++
	}
	return result, firstErr
}

// fetchFrom alege de unde se cer prețurile unui produs: fără date, tot istoricul; la prima
// verificare, de la primul gol din istoric; apoi doar ultimele săptămâni.
func (s *MarketPriceSync) fetchFrom(weekStarts []time.Time, checked bool, start, today time.Time) time.Time {
	recent := today.AddDate(0, 0, -2*marketRecheckDays)
	if len(weekStarts) == 0 {
		if checked {
			return recent
		}
		return start
	}
	sort.Slice(weekStarts, func(i, j int) bool { return weekStarts[i].Before(weekStarts[j]) })
	latest := weekStarts[len(weekStarts)-1]
	from := latest.AddDate(0, 0, -marketRecheckDays)
	if !checked {
		previous := start
		for _, weekStart := range weekStarts {
			if weekStart.Sub(previous) > marketGapDays*24*time.Hour {
				from = previous
				break
			}
			previous = weekStart
		}
	}
	if from.Before(start) {
		from = start
	}
	return from
}
