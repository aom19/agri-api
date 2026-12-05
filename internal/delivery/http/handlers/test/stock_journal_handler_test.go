package handlers_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"agri-api/internal/delivery/http/handlers"
	"agri-api/internal/domain"
	"agri-api/internal/repository"
	"agri-api/internal/usecase"

	"github.com/gin-gonic/gin"
)

// stockJournalRepoStub reține filtrele primite de la handler.
type stockJournalRepoStub struct {
	repository.StockMovementRepository
	filter   domain.StockMovementFilter
	reasons  []domain.StockMovementReason
	from, to *time.Time
}

func (m *stockJournalRepoStub) ListPage(f domain.StockMovementFilter, _ *domain.PageRequest) ([]domain.StockMovement, int, error) {
	m.filter = f
	return []domain.StockMovement{}, 0, nil
}
func (m *stockJournalRepoStub) Summary(f domain.StockMovementFilter) (*domain.StockMovementSummary, error) {
	m.filter = f
	return &domain.StockMovementSummary{Count: 3, DocumentTotal: 1200}, nil
}
func (m *stockJournalRepoStub) FilterOptions(reasons []domain.StockMovementReason) (*domain.StockMovementFilterOptions, error) {
	m.reasons = reasons
	return &domain.StockMovementFilterOptions{Counterparties: []string{"Petrom"}, Actors: []domain.NamedOption{}}, nil
}
func (m *stockJournalRepoStub) History(_ int64, from, to *time.Time, _ int) (*domain.StockHistory, error) {
	m.from, m.to = from, to
	return &domain.StockHistory{Points: []domain.StockHistoryPoint{}}, nil
}

// T51–T53: jurnalul și totalurile citesc aceleași filtre din URL; datele „până la” sunt incluse.
func TestStockMovementHandler_JournalFilters(t *testing.T) {
	repo := &stockJournalRepoStub{}
	h := handlers.NewStockMovementHandler(usecase.NewStockMovementService(nil, repo), nil, nil)
	r := gin.New()
	r.GET("/stock-movements", h.List)
	r.GET("/stock-movements/summary", h.Summary)
	r.GET("/stock-movements/filter-options", h.FilterOptions)
	r.GET("/resources/:id/history", h.History)
	r.POST("/stock-movements/batch", h.CreateBatch)

	query := "?resource_ids=3,5&reason=purchase,sale&category=fuel&operator_id=7&machine_id=9&counterparty=Petrom&actor_id=2&from=2026-03-01&to=2026-03-31"
	for _, path := range []string{"/stock-movements" + query + "&page=1", "/stock-movements/summary" + query} {
		repo.filter = domain.StockMovementFilter{}
		rec := do(t, r, http.MethodGet, path, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
		}
		f := repo.filter
		if len(f.ResourceIDs) != 2 || f.ResourceIDs[1] != 5 || len(f.Reasons) != 2 || f.Category != "fuel" || f.OperatorID != 7 ||
			f.MachineID != 9 || f.Counterparty != "Petrom" || f.ActorID != 2 ||
			f.From.Format("2006-01-02") != "2026-03-01" || f.To.Format("2006-01-02") != "2026-04-01" {
			t.Errorf("%s: filtrul citit %+v", path, f)
		}
	}

	for _, path := range []string{
		"/stock-movements?resource_ids=3,x", "/stock-movements?reason=gift", "/stock-movements?operator_id=abc",
		"/stock-movements/summary?from=01.03.2026", "/stock-movements/filter-options?reason=gift",
		"/resources/0/history", "/resources/1/history?to=31-03",
	} {
		if rec := do(t, r, http.MethodGet, path, ""); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: mă așteptam la 400, nu %d", path, rec.Code)
		}
	}

	rec := do(t, r, http.MethodGet, "/stock-movements/filter-options?reason=purchase", "")
	var options domain.StockMovementFilterOptions
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &options) != nil || options.Counterparties[0] != "Petrom" ||
		len(repo.reasons) != 1 || repo.reasons[0] != domain.ReasonPurchase {
		t.Errorf("opțiunile filtrelor: %d %s", rec.Code, rec.Body)
	}

	rec = do(t, r, http.MethodGet, "/resources/4/history?from=2026-03-01&to=2026-03-31", "")
	if rec.Code != http.StatusOK || repo.to.Format("2006-01-02") != "2026-04-01" {
		t.Errorf("istoricul: %d %s", rec.Code, rec.Body)
	}
	if rec := do(t, r, http.MethodGet, "/resources/4/history?from=2026-04-01&to=2026-03-01", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("perioadă inversată: %d", rec.Code)
	}

	// documentul cu mai multe produse: fără linii sau cu alt motiv decât achiziție / vânzare e respins
	for name, body := range map[string]string{
		"fără linii": `{"reason":"purchase","lines":[]}`,
		"consum":     `{"reason":"consumption","lines":[{"resource_id":1,"quantity":2}]}`,
		"fără preț":  `{"reason":"sale","lines":[{"resource_id":1,"quantity":2}]}`,
	} {
		if rec := do(t, r, http.MethodPost, "/stock-movements/batch", body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: mă așteptam la 400, nu %d: %s", name, rec.Code, rec.Body)
		}
	}
}

type resourceSummaryStub struct {
	repository.ResourceRepository
	filter domain.ResourceFilter
}

func (m *resourceSummaryStub) ListPage(f domain.ResourceFilter, _ *domain.PageRequest) ([]domain.Resource, int, error) {
	m.filter = f
	return []domain.Resource{}, 0, nil
}
func (m *resourceSummaryStub) Summary() (*domain.StockSummary, error) {
	return &domain.StockSummary{TotalValue: 1500.5, BelowMinimumCount: 2}, nil
}

// T53: rezumatul paginii Stocuri și filtrul „doar sub minim”.
func TestResourceHandler_StockSummaryAndBelowMinimum(t *testing.T) {
	repo := &resourceSummaryStub{}
	h := handlers.NewResourceHandler(usecase.NewResourceService(repo))
	r := gin.New()
	r.GET("/resources", h.GetAllResources)
	r.GET("/resources/summary", h.GetStockSummary)

	rec := do(t, r, http.MethodGet, "/resources/summary", "")
	var summary domain.StockSummary
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &summary) != nil || summary.TotalValue != 1500.5 || summary.BelowMinimumCount != 2 {
		t.Errorf("rezumatul: %d %s", rec.Code, rec.Body)
	}
	if rec := do(t, r, http.MethodGet, "/resources?below_minimum=true&page=1", ""); rec.Code != http.StatusOK || !repo.filter.BelowMinimum {
		t.Errorf("filtrul sub minim: %d %+v", rec.Code, repo.filter)
	}
}
