package handlers_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"agri-api/internal/delivery/http/handlers"
	"agri-api/internal/domain"
	"agri-api/internal/repository"
	"agri-api/internal/usecase"

	"github.com/gin-gonic/gin"
)

func newMachineRouter(repo *machineRepoMock, audit *auditRepoMock, notif *notificationRepoMock) *gin.Engine {
	handler := handlers.NewMachineHandler(
		usecase.NewMachineService(repo),
		handlers.WithMachineAudit(usecase.NewAuditService(audit)),
		handlers.WithMachineNotif(usecase.NewNotificationService(notif)),
	)
	router := gin.New()
	router.Use(withUser("7"))
	router.GET("/machines", handler.GetAll)
	router.GET("/machines/:id", handler.GetByID)
	router.POST("/machines", handler.Create)
	router.PATCH("/machines/:id", handler.Update)
	router.DELETE("/machines/:id", handler.Delete)
	return router
}

func TestMachineHandler_CreateAndRead(t *testing.T) {
	repo := &machineRepoMock{
		create: func(m *domain.Machine) error { m.ID = 5; return nil },
		getAll: func() ([]domain.Machine, error) { return []domain.Machine{{ID: 1}}, nil },
		getByID: func(id int64) (*domain.Machine, error) {
			if id == 1 {
				return &domain.Machine{ID: 1, Name: "T1"}, nil
			}
			return nil, nil
		},
	}
	router := newMachineRouter(repo, &auditRepoMock{}, &notificationRepoMock{})

	if rec := do(t, router, http.MethodPost, "/machines", `{"name":"T1"`); rec.Code != http.StatusBadRequest {
		t.Errorf("JSON invalid: %d", rec.Code)
	}
	if rec := do(t, router, http.MethodPost, "/machines", `{"name":"T1","code":"TR-1","type":"barca"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("tip invalid: %d", rec.Code)
	}
	rec := do(t, router, http.MethodPost, "/machines", `{"name":"T1","code":"TR-1","type":"tractor","year":2020}`)
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"id":5`) {
		t.Errorf("creare: %d %s", rec.Code, rec.Body.String())
	}

	if rec := do(t, router, http.MethodGet, "/machines", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"id":1`) {
		t.Errorf("listare: %d %s", rec.Code, rec.Body.String())
	}
	if rec := do(t, router, http.MethodGet, "/machines/abc", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("id invalid: %d", rec.Code)
	}
	if rec := do(t, router, http.MethodGet, "/machines/9", ""); rec.Code != http.StatusNotFound {
		t.Errorf("inexistent: %d", rec.Code)
	}
	if rec := do(t, router, http.MethodGet, "/machines/1", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"name":"T1"`) {
		t.Errorf("citire: %d %s", rec.Code, rec.Body.String())
	}

	repo.getAll = func() ([]domain.Machine, error) { return nil, errors.New("db down") }
	repo.getByID = func(int64) (*domain.Machine, error) { return nil, errors.New("db down") }
	if rec := do(t, router, http.MethodGet, "/machines", ""); rec.Code != http.StatusInternalServerError {
		t.Errorf("eroare listare: %d", rec.Code)
	}
	if rec := do(t, router, http.MethodGet, "/machines/1", ""); rec.Code != http.StatusInternalServerError {
		t.Errorf("eroare citire: %d", rec.Code)
	}
}

func TestMachineHandler_UpdateAndDelete(t *testing.T) {
	existing := domain.Machine{ID: 1, Name: "T1", Code: "TR-1", Type: domain.MachineTypeTractor, Status: domain.AssetStatusActive}
	// ca în DB reală, fiecare citire întoarce o copie (handler-ul și serviciul nu partajează pointer-ul)
	repo := &machineRepoMock{getByID: func(id int64) (*domain.Machine, error) {
		if id == 1 {
			copy := existing
			return &copy, nil
		}
		return nil, nil
	}}
	audit := &auditRepoMock{}
	notif := &notificationRepoMock{}
	router := newMachineRouter(repo, audit, notif)
	valid := `{"name":"T1","code":"TR-1","type":"tractor","status":"maintenance"}`

	if rec := do(t, router, http.MethodPatch, "/machines/abc", valid); rec.Code != http.StatusBadRequest {
		t.Errorf("id invalid: %d", rec.Code)
	}
	if rec := do(t, router, http.MethodPatch, "/machines/9", valid); rec.Code != http.StatusNotFound {
		t.Errorf("inexistent: %d", rec.Code)
	}
	if rec := do(t, router, http.MethodPatch, "/machines/1", `{"name":"T1"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("payload incomplet: %d", rec.Code)
	}
	if rec := do(t, router, http.MethodPatch, "/machines/1", `{"name":"T1","code":"TR-1","type":"tractor","status":"pierdut"}`); rec.Code != http.StatusInternalServerError {
		t.Errorf("status invalid: %d", rec.Code)
	}

	// trecerea în mentenanță: audit + notificare
	rec := do(t, router, http.MethodPatch, "/machines/1", valid)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"maintenance"`) {
		t.Errorf("actualizare: %d %s", rec.Code, rec.Body.String())
	}
	waitUntil(t, func() bool { return audit.count() == 1 && notif.createdCount() == 1 })
	if *audit.entries[0].ActorID != 7 || audit.entries[0].Changes["status"] != "maintenance" || audit.entries[0].Changes["old_status"] != "active" {
		t.Errorf("intrare de audit greșită: %+v", audit.entries[0])
	}

	if rec := do(t, router, http.MethodDelete, "/machines/abc", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("ștergere id invalid: %d", rec.Code)
	}
	if rec := do(t, router, http.MethodDelete, "/machines/1", ""); rec.Code != http.StatusOK {
		t.Errorf("ștergere: %d", rec.Code)
	}
	repo.delete = func(int64) error { return errors.New("db down") }
	if rec := do(t, router, http.MethodDelete, "/machines/1", ""); rec.Code != http.StatusInternalServerError {
		t.Errorf("eroare ștergere: %d", rec.Code)
	}
	repo.getByID = func(int64) (*domain.Machine, error) { return nil, errors.New("db down") }
	if rec := do(t, router, http.MethodPatch, "/machines/1", valid); rec.Code != http.StatusInternalServerError {
		t.Errorf("eroare citire la actualizare: %d", rec.Code)
	}
}

// T114: ștergerea ajunge în audit cu autorul și numele; una refuzată sau fără efect nu scrie nimic.
func TestMachineHandler_DeleteIsAudited(t *testing.T) {
	machines := map[int64]*domain.Machine{
		1: {ID: 1, Name: "Tractor 1", Code: "TR-1"},
		2: {ID: 2, Name: "Tractor 2", Code: "TR-2"},
	}
	repo := &machineRepoMock{
		getByID: func(id int64) (*domain.Machine, error) {
			if id == 3 {
				return nil, errors.New("citire eșuată")
			}
			return machines[id], nil
		},
		delete: func(id int64) error {
			if id == 2 {
				return &repository.InUseError{}
			}
			delete(machines, id)
			return nil
		},
	}
	audit := &auditRepoMock{}
	router := newMachineRouter(repo, audit, &notificationRepoMock{})

	// folosită în lucrări, apoi inexistentă
	if rec := do(t, router, http.MethodDelete, "/machines/2", ""); rec.Code != http.StatusConflict {
		t.Errorf("mașină folosită: %d", rec.Code)
	}
	if rec := do(t, router, http.MethodDelete, "/machines/9", ""); rec.Code != http.StatusOK {
		t.Errorf("mașină inexistentă: %d", rec.Code)
	}
	time.Sleep(50 * time.Millisecond) // scrierea în audit e în fundal
	if audit.count() != 0 {
		t.Fatalf("nimic șters, dar auditul are: %+v", audit.entries)
	}

	// a doua cerere pentru aceeași mașină nu mai șterge nimic
	for range 2 {
		if rec := do(t, router, http.MethodDelete, "/machines/1", ""); rec.Code != http.StatusOK {
			t.Fatalf("ștergere: %d %s", rec.Code, rec.Body)
		}
	}
	waitUntil(t, func() bool { return audit.count() >= 1 })
	time.Sleep(50 * time.Millisecond)
	if audit.count() != 1 {
		t.Fatalf("vreau o singură intrare: %+v", audit.entries)
	}
	entry := audit.entries[0]
	if entry.EntityType != "machine" || entry.EntityID != "1" || entry.Action != "delete" || entry.ActorID == nil || *entry.ActorID != 7 ||
		entry.Changes["name"] != "Tractor 1" || entry.Changes["code"] != "TR-1" {
		t.Errorf("intrare de audit greșită: %+v", entry)
	}

	// citirea eșuată nu ascunde ștergerea
	if rec := do(t, router, http.MethodDelete, "/machines/3", ""); rec.Code != http.StatusOK {
		t.Fatalf("ștergere fără citire: %d", rec.Code)
	}
	waitUntil(t, func() bool { return audit.count() == 2 })
}

// T117: tariful trimis se întoarce salvat, la creare și la editare; peste 10.000 lei e refuzat, ca în formular.
func TestMachineHandler_HourlyRate(t *testing.T) {
	var saved domain.Machine
	repo := &machineRepoMock{
		create:  func(m *domain.Machine) error { m.ID = 1; saved = *m; return nil },
		update:  func(_ int64, m *domain.Machine) error { saved = *m; return nil },
		getByID: func(int64) (*domain.Machine, error) { current := saved; return &current, nil },
	}
	router := newMachineRouter(repo, &auditRepoMock{}, &notificationRepoMock{})
	body := func(rate string) string {
		return `{"name":"T1","code":"TR-1","type":"tractor","status":"active","hourly_rate":` + rate + `}`
	}

	if rec := do(t, router, http.MethodPost, "/machines", body("330.5")); rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"hourly_rate":330.5`) {
		t.Errorf("creare: %d %s", rec.Code, rec.Body)
	}
	if rec := do(t, router, http.MethodPatch, "/machines/1", body("400")); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"hourly_rate":400`) {
		t.Errorf("editare: %d %s", rec.Code, rec.Body)
	}
	for _, rate := range []string{"-1", "10000.5"} {
		if rec := do(t, router, http.MethodPost, "/machines", body(rate)); rec.Code != http.StatusBadRequest {
			t.Errorf("creare cu %s: %d", rate, rec.Code)
		}
		if rec := do(t, router, http.MethodPatch, "/machines/1", body(rate)); rec.Code != http.StatusBadRequest {
			t.Errorf("editare cu %s: %d", rate, rec.Code)
		}
	}
	if saved.HourlyRate == nil || *saved.HourlyRate != 400 {
		t.Errorf("tariful refuzat nu schimbă nimic: %v", saved.HourlyRate)
	}
	if rec := do(t, router, http.MethodPatch, "/machines/1", body("null")); rec.Code != http.StatusOK || saved.HourlyRate != nil {
		t.Errorf("golire: %d, tarif %v", rec.Code, saved.HourlyRate)
	}
}

// T117: statusul ales la adăugare se păstrează; fără el, mașina e activă.
func TestMachineHandler_CreateWithStatus(t *testing.T) {
	router := newMachineRouter(&machineRepoMock{}, &auditRepoMock{}, &notificationRepoMock{})
	for status, want := range map[string]string{`"maintenance"`: "maintenance", `"inactive"`: "inactive", `""`: "active"} {
		rec := do(t, router, http.MethodPost, "/machines", `{"name":"T1","code":"TR-1","type":"tractor","status":`+status+`}`)
		if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"status":"`+want+`"`) {
			t.Errorf("status %s: %d %s", status, rec.Code, rec.Body)
		}
	}
	if rec := do(t, router, http.MethodPost, "/machines", `{"name":"T1","code":"TR-1","type":"tractor","status":"pierdut"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("status invalid: %d", rec.Code)
	}
}
