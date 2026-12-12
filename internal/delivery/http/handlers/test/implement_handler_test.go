package handlers_test

import (
	"net/http"
	"reflect"
	"strings"
	"testing"

	"agri-api/internal/delivery/http/handlers"
	"agri-api/internal/domain"
	"agri-api/internal/repository"
	"agri-api/internal/usecase"

	"github.com/gin-gonic/gin"
)

// implementRepoFake ține un singur echipament, cu id-ul 4.
type implementRepoFake struct {
	repository.ImplementRepository
	saved *domain.Implement
}

func (r *implementRepoFake) Create(x *domain.Implement) error {
	x.ID = 4
	copy := *x
	r.saved = &copy
	return nil
}
func (r *implementRepoFake) Update(id int64, x *domain.Implement) error {
	copy := *x
	copy.ID = id
	r.saved = &copy
	return nil
}
func (r *implementRepoFake) GetByID(int64) (*domain.Implement, error) { return r.saved, nil }

// T118: tot ce se completează în formular se salvează, la adăugare și la editare, iar adăugarea
// ajunge în audit; fără status, echipamentul e activ.
func TestImplementHandler_SavesAllFormFields(t *testing.T) {
	repo, audit := &implementRepoFake{}, &auditRepoMock{}
	h := handlers.NewImplementHandler(usecase.NewImplementService(repo), handlers.WithImplementAudit(usecase.NewAuditService(audit)))
	r := gin.New()
	r.Use(withUser("7"))
	r.POST("/implements", h.Create)
	r.PATCH("/implements/:id", h.Update)

	year, width, capacity := 2022, 3.5, 1200.0
	for _, step := range []struct {
		method, path string
		code         int
		status       domain.AssetStatus
	}{
		{http.MethodPost, "/implements", http.StatusCreated, domain.AssetStatusMaintenance},
		{http.MethodPatch, "/implements/4", http.StatusOK, domain.AssetStatusInactive},
	} {
		rec := do(t, r, step.method, step.path, `{"name":"Plug","code":"PL-1","type":"plow","brand":"Kuhn","model":"Master",
			"year":2022,"working_width":3.5,"capacity":1200,"status":"`+string(step.status)+`","notes":"brăzdare noi"}`)
		if rec.Code != step.code || !strings.Contains(rec.Body.String(), `"id":4`) {
			t.Fatalf("%s: %d %s", step.method, rec.Code, rec.Body)
		}
		want := &domain.Implement{ID: 4, Name: "Plug", Code: "PL-1", Type: domain.ImplementTypePlow, Brand: "Kuhn", Model: "Master",
			Year: &year, WorkingWidth: &width, Capacity: &capacity, Status: step.status, Notes: "brăzdare noi"}
		if !reflect.DeepEqual(repo.saved, want) {
			t.Errorf("%s: am %+v, vreau %+v", step.method, repo.saved, want)
		}
	}
	waitUntil(t, func() bool { return audit.count() == 2 })

	for body, want := range map[string]int{
		`{"name":"Plug","code":"PL-1","type":"plow"}`:                    http.StatusCreated,
		`{"name":"Plug","code":"PL-1","type":"plow","status":"pierdut"}`: http.StatusBadRequest,
		`{"name":"Plug","code":"PL-1","type":"barca"}`:                   http.StatusBadRequest,
	} {
		if rec := do(t, r, http.MethodPost, "/implements", body); rec.Code != want {
			t.Errorf("%s: vreau %d, am %d %s", body, want, rec.Code, rec.Body)
		}
	}
	if repo.saved.Status != domain.AssetStatusActive {
		t.Errorf("fără status, echipamentul e activ: %s", repo.saved.Status)
	}
}
