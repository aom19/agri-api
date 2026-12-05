package handlers_test

import (
	"net/http"
	"testing"

	"agri-api/internal/delivery/http/handlers"
	"agri-api/internal/domain"
	"agri-api/internal/repository"
	"agri-api/internal/usecase"

	"github.com/gin-gonic/gin"
)

type resourceRepoStub struct {
	repository.ResourceRepository
	resource domain.Resource
	updated  *domain.Resource
}

func (m *resourceRepoStub) GetByID(int64) (*domain.Resource, error) {
	resource := m.resource
	return &resource, nil
}
func (m *resourceRepoStub) Create(r *domain.Resource) error {
	r.ID = m.resource.ID
	return nil
}
func (m *resourceRepoStub) Update(_ int64, r *domain.Resource) error {
	saved := *r
	m.updated = &saved
	m.resource = saved
	return nil
}

// Cantitatea și prețul se modifică doar prin mișcări: PATCH pe resursă schimbă datele ei și
// pragul minim; cantitatea și prețul trimise sunt respinse explicit.
func TestResourceHandler_Update_StockOnlyThroughMovements(t *testing.T) {
	repo := &resourceRepoStub{resource: domain.Resource{ID: 1, Name: "Uree", Category: domain.ResourceCategoryFertilizer, Unit: "kg", PricePerUnit: 3, Quantity: 10, MinimumQuantity: 2}}
	notif := &notificationRepoMock{}
	r := gin.New()
	r.PATCH("/resources/:id", handlers.NewResourceHandler(
		usecase.NewResourceService(repo),
		handlers.WithResourceNotif(usecase.NewNotificationService(notif)),
	).UpdateResource)

	rejected := map[string]string{
		"cantitate":          `{"name":"Uree","category":"fertilizer","unit":"kg","quantity":50,"minimum_quantity":3}`,
		"preț":               `{"name":"Uree","category":"fertilizer","unit":"kg","price_per_unit":3,"minimum_quantity":3}`,
		"fără prag minim":    `{"name":"Uree","category":"fertilizer","unit":"kg"}`,
		"prag minim negativ": `{"name":"Uree","category":"fertilizer","unit":"kg","minimum_quantity":-1}`,
		"fără categorie":     `{"name":"Uree","unit":"kg","minimum_quantity":3}`,
		"categorie greșită":  `{"name":"Uree","category":"gaz","unit":"kg","minimum_quantity":3}`,
		"fără unitate":       `{"name":"Uree","category":"fertilizer","minimum_quantity":3}`,
		"unitate greșită":    `{"name":"Uree","category":"fertilizer","unit":"sac","minimum_quantity":3}`,
	}
	for name, body := range rejected {
		if rec := do(t, r, http.MethodPatch, "/resources/1", body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: mă așteptam la 400, nu %d: %s", name, rec.Code, rec.Body)
		}
	}
	if repo.updated != nil {
		t.Fatalf("cererile respinse nu trebuie să modifice resursa: %+v", repo.updated)
	}

	rec := do(t, r, http.MethodPatch, "/resources/1", `{"name":"Uree 46%","category":"fertilizer","unit":"kg","minimum_quantity":2}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("mă așteptam la 200, nu %d: %s", rec.Code, rec.Body)
	}
	if repo.updated == nil || repo.updated.Name != "Uree 46%" || repo.updated.Quantity != 10 || repo.updated.PricePerUnit != 3 {
		t.Errorf("cantitatea și prețul mediu trebuie să rămână neschimbate: %+v", repo.updated)
	}
	waitUntil(t, func() bool { return notif.createdCount() == 1 })

	// un prag minim ridicat peste stocul curent anunță stocul scăzut
	rec = do(t, r, http.MethodPatch, "/resources/1", `{"name":"Uree 46%","category":"fertilizer","unit":"kg","minimum_quantity":12}`)
	if rec.Code != http.StatusOK || repo.updated.MinimumQuantity != 12 {
		t.Fatalf("prag minim: %d %s", rec.Code, rec.Body)
	}
	waitUntil(t, func() bool { return notif.createdCount() == 3 })
}

// La creare, resursa nu primește nici stoc, nici preț: vin din achiziții.
func TestResourceHandler_Create_RejectsStockFields(t *testing.T) {
	repo := &resourceRepoStub{resource: domain.Resource{ID: 1, Name: "Uree", Category: domain.ResourceCategoryFertilizer, Unit: "kg"}}
	r := gin.New()
	r.POST("/resources", handlers.NewResourceHandler(usecase.NewResourceService(repo)).CreateResource)

	for name, body := range map[string]string{
		"cantitate": `{"name":"Uree","category":"fertilizer","unit":"kg","quantity":5}`,
		"preț":      `{"name":"Uree","category":"fertilizer","unit":"kg","price_per_unit":5}`,
	} {
		if rec := do(t, r, http.MethodPost, "/resources", body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: mă așteptam la 400, nu %d: %s", name, rec.Code, rec.Body)
		}
	}
	if rec := do(t, r, http.MethodPost, "/resources", `{"name":"Uree","category":"fertilizer","unit":"kg","minimum_quantity":3}`); rec.Code != http.StatusCreated {
		t.Errorf("mă așteptam la 201, nu %d: %s", rec.Code, rec.Body)
	}
}
