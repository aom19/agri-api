// Package market preia prețurile publice ale recoltei (Comisia Europeană) și cursul oficial BNM (T82).
package market

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"agri-api/internal/domain"
)

const (
	agrifoodBaseURL = "https://api.tech.ec.europa.eu/agrifood/api"
	userAgent       = "agri-app/1.0"
	dateLayout      = "02/01/2006"

	// AgrifoodSource este sursa salvată pe fiecare săptămână.
	AgrifoodSource = "Comisia Europeană (agrifood), România"
)

// cerealProducts: la cereale România raportează pe regiuni; luăm prețul la siloz al regiunilor
// (fără portul Constanța, care e preț FOB, și fără media națională, raportată doar uneori).
var cerealProducts = map[string]domain.MarketProduct{
	"Milling wheat": domain.MarketWheat,
	"Feed maize":    domain.MarketCorn,
	"Feed barley":   domain.MarketBarley,
}

// oilseedProducts: la oleaginoase România raportează media națională la siloz.
var oilseedProducts = map[string]domain.MarketProduct{
	"Rapeseed":       domain.MarketRapeseed,
	"Sunflower seed": domain.MarketSunflower,
	"Soya beans":     domain.MarketSoy,
}

// AgrifoodClient citește prețurile săptămânale din API-ul public al Comisiei Europene.
type AgrifoodClient struct {
	http    *http.Client
	baseURL string
	// pause este pauza dintre cereri; retryPause, așteptarea după un 429 (prea multe cereri).
	pause      time.Duration
	retryPause time.Duration
}

func NewAgrifoodClient() *AgrifoodClient {
	return &AgrifoodClient{
		http: &http.Client{Timeout: 60 * time.Second}, baseURL: agrifoodBaseURL,
		pause: time.Second, retryPause: 20 * time.Second,
	}
}

// WithBaseURL schimbă adresa API-ului, fără pauze (teste).
func (c *AgrifoodClient) WithBaseURL(baseURL string) *AgrifoodClient {
	c.baseURL = strings.TrimRight(baseURL, "/")
	c.pause = 0
	c.retryPause = 0
	return c
}

type cerealRow struct {
	BeginDate   string `json:"beginDate"`
	EndDate     string `json:"endDate"`
	Price       string `json:"price"`
	ProductName string `json:"productName"`
	MarketName  string `json:"marketName"`
	StageName   string `json:"stageName"`
}

type oilseedRow struct {
	BeginDate   string `json:"beginDate"`
	EndDate     string `json:"endDate"`
	Price       string `json:"price"`
	Product     string `json:"product"`
	Market      string `json:"market"`
	MarketStage string `json:"marketStage"`
}

// observation este un preț raportat (o regiune sau media națională) dintr-o săptămână.
type observation struct {
	product   domain.MarketProduct
	market    string
	weekStart time.Time
	weekEnd   time.Time
	price     float64
}

// feed este un set de date al API-ului. chunkMonths: cât de lung poate fi intervalul unei cereri
// (la oleaginoase intervalele lungi sunt respinse cu „SUSPENDED”).
type feed struct {
	path        string
	chunkMonths int
	products    map[string]domain.MarketProduct
	parse       func([]byte) ([]observation, error)
}

var feeds = []feed{
	{path: "cereal", chunkMonths: 12, products: cerealProducts, parse: parseCereals},
	{path: "oilseeds", chunkMonths: 3, products: oilseedProducts, parse: parseOilseeds},
}

var errTooManyRequests = errors.New("status 429")

// FetchWeeks întoarce prețurile săptămânale dintre `from` și `to` pentru produsele cerute.
// Cererile eșuate nu opresc restul: întoarce ce a reușit, împreună cu erorile.
func (c *AgrifoodClient) FetchWeeks(ctx context.Context, products []domain.MarketProduct, from, to time.Time) ([]domain.MarketPriceWeek, error) {
	wanted := map[domain.MarketProduct]bool{}
	for _, product := range products {
		wanted[product] = true
	}
	fetcher := &rangeFetcher{client: c}
	for _, feed := range feeds {
		used := false
		for _, product := range feed.products {
			used = used || wanted[product]
		}
		if used {
			fetcher.fetchChunks(ctx, feed, from, to, feed.chunkMonths)
		}
	}
	return aggregateWeeks(fetcher.observations, wanted), errors.Join(fetcher.errs...)
}

type rangeFetcher struct {
	client       *AgrifoodClient
	requests     int
	observations []observation
	errs         []error
}

func (f *rangeFetcher) fetchChunks(ctx context.Context, feed feed, from, to time.Time, months int) {
	for start := from; !start.After(to); start = start.AddDate(0, months, 0) {
		end := start.AddDate(0, months, -1)
		if end.After(to) {
			end = to
		}
		err := f.fetch(ctx, feed, start, end)
		switch {
		case err == nil:
		case ctx.Err() != nil:
			f.errs = append(f.errs, ctx.Err())
			return
		case months > 1:
			// intervalul lung a fost respins: îl reluăm lună cu lună
			f.fetchChunks(ctx, feed, start, end, 1)
		default:
			f.errs = append(f.errs, fmt.Errorf("%s %s–%s: %w", feed.path, start.Format(dateLayout), end.Format(dateLayout), err))
		}
	}
}

// chunkOverlap: API-ul întoarce doar săptămânile cuprinse în întregime în interval, așa că
// fiecare cerere începe cu o săptămână mai devreme (altfel lipsesc săptămânile de la granița lunilor).
const chunkOverlap = 6

// fetch face o cerere (cu pauză între cereri și o reîncercare după 429) și reține prețurile.
func (f *rangeFetcher) fetch(ctx context.Context, feed feed, from, to time.Time) error {
	from = from.AddDate(0, 0, -chunkOverlap)
	for attempt := 0; ; attempt++ {
		pause := f.client.pause
		if attempt > 0 {
			pause = f.client.retryPause
		}
		if f.requests > 0 && pause > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(pause):
			}
		}
		f.requests++
		body, err := f.client.get(ctx, feed.path, from, to)
		if errors.Is(err, errTooManyRequests) && attempt == 0 {
			continue
		}
		if err != nil {
			return err
		}
		parsed, err := feed.parse(body)
		if err != nil {
			return err
		}
		f.observations = append(f.observations, parsed...)
		return nil
	}
}

func (c *AgrifoodClient) get(ctx context.Context, path string, from, to time.Time) ([]byte, error) {
	query := url.Values{}
	query.Set("memberStateCodes", "RO")
	query.Set("beginDate", from.Format(dateLayout))
	query.Set("endDate", to.Format(dateLayout))
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/"+path+"/prices?"+query.Encode(), nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", userAgent)
	request.Header.Set("Accept", "application/json")
	response, err := c.http.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	switch response.StatusCode {
	case http.StatusOK:
		return body, nil
	case http.StatusNotFound:
		// „No results found”: nicio săptămână raportată în interval
		return []byte("[]"), nil
	case http.StatusTooManyRequests:
		return nil, errTooManyRequests
	}
	return nil, fmt.Errorf("status %d", response.StatusCode)
}

// decodeRows citește lista de prețuri; un obiect în loc de listă este o eroare a API-ului
// (ex. „State : SUSPENDED” pentru intervale prea lungi).
func decodeRows(body []byte, rows any) error {
	trimmed := strings.TrimSpace(string(body))
	if !strings.HasPrefix(trimmed, "[") {
		if len(trimmed) > 200 {
			trimmed = trimmed[:200]
		}
		return fmt.Errorf("unexpected response: %s", trimmed)
	}
	return json.Unmarshal(body, rows)
}

func parseCereals(body []byte) ([]observation, error) {
	var rows []cerealRow
	if err := decodeRows(body, &rows); err != nil {
		return nil, err
	}
	var items []observation
	for _, row := range rows {
		product, ok := cerealProducts[row.ProductName]
		if !ok || !strings.HasPrefix(row.StageName, "Departure from silo") {
			continue
		}
		if item, ok := newObservation(product, row.MarketName, row.BeginDate, row.EndDate, row.Price); ok {
			items = append(items, item)
		}
	}
	return items, nil
}

func parseOilseeds(body []byte) ([]observation, error) {
	var rows []oilseedRow
	if err := decodeRows(body, &rows); err != nil {
		return nil, err
	}
	var items []observation
	for _, row := range rows {
		product, ok := oilseedProducts[row.Product]
		if !ok || row.Market != "National Average" {
			continue
		}
		if item, ok := newObservation(product, row.Market, row.BeginDate, row.EndDate, row.Price); ok {
			items = append(items, item)
		}
	}
	return items, nil
}

func newObservation(product domain.MarketProduct, market, begin, end, price string) (observation, bool) {
	weekStart, err := time.Parse(dateLayout, begin)
	if err != nil {
		return observation{}, false
	}
	weekEnd, err := time.Parse(dateLayout, end)
	if err != nil || weekEnd.Before(weekStart) {
		return observation{}, false
	}
	value, ok := ParseEuroPrice(price)
	if !ok {
		return observation{}, false
	}
	return observation{product: product, market: market, weekStart: weekStart, weekEnd: weekEnd, price: value}, true
}

// ParseEuroPrice citește prețurile API-ului: „€174,27” (cereale) sau „€525.39” (oleaginoase).
func ParseEuroPrice(raw string) (float64, bool) {
	value := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "€"))
	value = strings.ReplaceAll(value, " ", "")
	if strings.Contains(value, ",") {
		value = strings.ReplaceAll(value, ".", "")
		value = strings.ReplaceAll(value, ",", ".")
	}
	price, err := strconv.ParseFloat(value, 64)
	if err != nil || price <= 0 {
		return 0, false
	}
	return price, true
}

// aggregateWeeks face media prețurilor raportate în aceeași săptămână (regiunile la cereale).
func aggregateWeeks(observations []observation, wanted map[domain.MarketProduct]bool) []domain.MarketPriceWeek {
	type key struct {
		product   domain.MarketProduct
		weekStart time.Time
	}
	type bucket struct {
		weekEnd time.Time
		sum     float64
		count   int
	}
	buckets := map[key]*bucket{}
	var order []key
	// intervalele se suprapun, așa că același preț (produs, piață, săptămână) poate veni de două ori
	seen := map[observation]bool{}
	for _, item := range observations {
		if !wanted[item.product] || seen[item] {
			continue
		}
		seen[item] = true
		k := key{item.product, item.weekStart}
		b, ok := buckets[k]
		if !ok {
			b = &bucket{weekEnd: item.weekEnd}
			buckets[k] = b
			order = append(order, k)
		}
		b.sum += item.price
		b.count++
	}
	weeks := make([]domain.MarketPriceWeek, 0, len(order))
	for _, k := range order {
		b := buckets[k]
		weeks = append(weeks, domain.MarketPriceWeek{
			Product:   k.product,
			WeekStart: k.weekStart,
			WeekEnd:   b.weekEnd,
			PriceEUR:  float64(int64(b.sum/float64(b.count)*100+0.5)) / 100,
			Source:    AgrifoodSource,
		})
	}
	return weeks
}
