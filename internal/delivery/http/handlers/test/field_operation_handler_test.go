package handlers_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"agri-api/internal/delivery/http/handlers"
	"agri-api/internal/delivery/http/middleware"
	"agri-api/internal/domain"
	"agri-api/internal/dto"
	"agri-api/internal/repository"
	"agri-api/internal/usecase"

	"github.com/gin-gonic/gin"
)

// fieldOpRepoFake ține lucrările în memorie; err, când e setat, e întors de toate citirile.
type fieldOpRepoFake struct {
	repository.FieldOperationRepository
	items      map[int64]*dto.FieldOperationResponse
	operatorOf map[int64]int64
	lastFilter repository.FieldOperationFilter
	err        error
	// findConflicts, când e setat, primește cererea de suprapuneri.
	findConflicts func(repository.FieldOperationConflictQuery)
}

func newFieldOpRepoFake() *fieldOpRepoFake {
	active := string(domain.AssetStatusActive)
	machine, operator := int64(4), int64(7)
	return &fieldOpRepoFake{
		items: map[int64]*dto.FieldOperationResponse{
			1: {ID: 1, FieldID: "f1", FieldName: "Lot 1", Status: "planned", MachineID: &machine, MachineStatus: &active, OperatorID: &operator},
			2: {ID: 2, FieldID: "f1", FieldName: "Lot 1", Status: "in_progress", OperatorID: &operator},
			3: {ID: 3, FieldID: "f1", FieldName: "Lot 1", Status: "completed"},
		},
		operatorOf: map[int64]int64{1: 7, 2: 7},
	}
}

func (r *fieldOpRepoFake) List(f repository.FieldOperationFilter, p *domain.PageRequest) ([]dto.FieldOperationResponse, int, error) {
	r.lastFilter = f
	if r.err != nil {
		return nil, 0, r.err
	}
	return []dto.FieldOperationResponse{*r.items[1]}, 1, nil
}
func (r *fieldOpRepoFake) CountByStatus(f repository.FieldOperationFilter) (map[string]int, error) {
	r.lastFilter = f
	if r.err != nil {
		return nil, r.err
	}
	return map[string]int{"planned": 2, "completed": 5}, nil
}
func (r *fieldOpRepoFake) GetByID(id int64) (*dto.FieldOperationResponse, error) {
	if r.err != nil {
		return nil, r.err
	}
	return r.items[id], nil
}
func (r *fieldOpRepoFake) GetByIDForAssignedUser(id, userID int64) (*dto.FieldOperationResponse, error) {
	if r.err != nil {
		return nil, r.err
	}
	if r.operatorOf[id] != userID {
		return nil, nil
	}
	return r.items[id], nil
}
func (r *fieldOpRepoFake) Create(op *domain.FieldOperation) error {
	op.ID = 9
	r.items[9] = &dto.FieldOperationResponse{
		ID: 9, FieldID: op.FieldID, FieldName: "Lot 1", OperationTypeName: "Semănat",
		Status: string(op.Status), OperatorID: op.OperatorID, PlannedStartAt: op.PlannedStartAt,
		SupportCrews: supportCrewResponses(op.SupportCrews),
	}
	return nil
}

// supportCrewResponses: echipajele de sprijin salvate, cu id-uri de la 100.
func supportCrewResponses(crews *[]domain.FieldOperationCrew) []dto.FieldOperationCrewResponse {
	result := []dto.FieldOperationCrewResponse{}
	if crews == nil {
		return result
	}
	for i, crew := range *crews {
		result = append(result, dto.FieldOperationCrewResponse{
			ID: int64(100 + i), Role: string(crew.Role), MachineID: crew.MachineID, OperatorID: crew.OperatorID,
		})
	}
	return result
}

// Update înlocuiește rândul, ca Postgres: ce a citit handler-ul înainte rămâne neschimbat.
func (r *fieldOpRepoFake) Update(id int64, op *domain.FieldOperation) error {
	updated := *r.items[id]
	updated.Status = string(op.Status)
	updated.OperatorID = op.OperatorID
	if op.SupportCrews != nil {
		updated.SupportCrews = supportCrewResponses(op.SupportCrews)
	}
	r.items[id] = &updated
	return nil
}
func (r *fieldOpRepoFake) MarkStarted(id int64, at time.Time, _ *int64) error {
	r.items[id].Status = "in_progress"
	r.items[id].OpenSessionStartedAt = &at
	return nil
}
func (r *fieldOpRepoFake) Delete(id int64) error {
	delete(r.items, id)
	return nil
}
func (r *fieldOpRepoFake) FieldAreaHa(string) (*float64, error) { return nil, nil }
func (r *fieldOpRepoFake) NonOperators([]int64) ([]string, error) { return nil, nil }
func (r *fieldOpRepoFake) ArchivedReferences(repository.FieldOperationReferences) ([]string, error) {
	return nil, nil
}
func (r *fieldOpRepoFake) FindConflicts(q repository.FieldOperationConflictQuery) ([]dto.FieldOperationConflict, error) {
	if r.findConflicts != nil {
		r.findConflicts(q)
	}
	return []dto.FieldOperationConflict{{OperationID: 2, Resources: []string{"machine"}}}, nil
}
func (r *fieldOpRepoFake) InProgressConflicts(repository.FieldOperationConflictQuery) ([]dto.FieldOperationConflict, error) {
	return nil, nil
}

func (r *fieldOpRepoFake) UpdateSchedule(id int64, start time.Time, end *time.Time) error {
	item := *r.items[id]
	item.PlannedStartAt, item.PlannedEndAt = &start, end
	r.items[id] = &item
	return nil
}

// asUser pune în context contul și rolul, ca AuthMiddleware.
func asUser(userID, role string) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Set("user_id", userID)
		c.Set("role_code", role)
		setScope(c, role)
	}
}

// setScope pune în context ce date vede rolul, ca RequirePermission.
func setScope(c *gin.Context, role string) {
	scope := domain.DataScopeAll
	if role == "operator" {
		scope = domain.DataScopeOwn
	}
	c.Set(middleware.DataScopeKey, scope)
}

func fieldOpRouter(repo *fieldOpRepoFake, mw gin.HandlerFunc) (*gin.Engine, *notificationRepoMock) {
	notifs := &notificationRepoMock{}
	completion := usecase.NewFieldOperationCompletionService(nil, repo, stockMovementRepoStub{})
	h := handlers.NewFieldOperationHandler(
		usecase.NewFieldOperationService(repo),
		handlers.WithFieldOpAudit(usecase.NewAuditService(&auditRepoMock{})),
		handlers.WithFieldOpNotif(usecase.NewNotificationService(notifs)),
		handlers.WithFieldOpCompletion(completion),
	)
	r := gin.New()
	r.Use(mw)
	r.GET("/ops", h.GetAll)
	r.GET("/ops/conflicts", h.Conflicts)
	r.GET("/ops/status-counts", h.StatusCounts)
	r.GET("/ops/:id", h.GetByID)
	r.POST("/ops", h.Create)
	r.PATCH("/ops/:id", h.Update)
	r.PATCH("/ops/:id/start", h.Start)
	r.PATCH("/ops/:id/schedule", h.Reschedule)
	r.PATCH("/ops/:id/complete", h.Complete)
	r.DELETE("/ops/:id", h.Delete)
	return r, notifs
}

func TestFieldOperationHandler_ListFilters(t *testing.T) {
	repo := newFieldOpRepoFake()
	r, _ := fieldOpRouter(repo, asUser("1", "admin"))

	rec := do(t, r, http.MethodGet, "/ops?page=1&q=lot&status=planned,%20in_progress&operation_type=seeding&operation_group=harvesting&field_id=6f1c2b8e-4a1d-4d6e-9c2a-1b2c3d4e5f60&machine_id=4&operator_id=7&planned_from=2026-01-01T00:00:00Z&planned_to=2026-02-01T00:00:00Z&sort=planned_asc", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"total":1`) {
		t.Fatalf("listă: %d %s", rec.Code, rec.Body)
	}
	f := repo.lastFilter
	if f.Search != "lot" || len(f.Statuses) != 2 || f.Statuses[1] != "in_progress" || f.OperatorID != "7" || f.OperationGroup != "harvesting" ||
		f.PlannedFrom == nil || f.PlannedTo == nil || f.Sort != repository.FieldOperationSortPlannedAsc || f.AssignedUserID != 0 {
		t.Errorf("filtrele trebuie trecute la repository: %+v", f)
	}

	for _, query := range []string{
		"operation_type=x", "operation_group=x", "field_id=abc", "machine_id=x", "operator_id=x",
		"planned_from=2026-01-01", "planned_to=ieri", "sort=random", "page=0",
	} {
		if rec := do(t, r, http.MethodGet, "/ops?"+query, ""); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: vreau 400, am %d", query, rec.Code)
		}
	}

	repo.err = errors.New("db down")
	if rec := do(t, r, http.MethodGet, "/ops", ""); rec.Code != http.StatusInternalServerError {
		t.Errorf("eroarea repository-ului: %d", rec.Code)
	}
}

func TestFieldOperationHandler_OperatorSeesOnlyOwn(t *testing.T) {
	repo := newFieldOpRepoFake()
	r, _ := fieldOpRouter(repo, asUser("7", "operator"))

	if rec := do(t, r, http.MethodGet, "/ops?operator_id=5", ""); rec.Code != http.StatusOK {
		t.Fatalf("listă operator: %d", rec.Code)
	}
	if repo.lastFilter.OperatorID != "" || repo.lastFilter.AssignedUserID != 7 {
		t.Errorf("operatorul vede doar lucrările lui, indiferent de operator_id: %+v", repo.lastFilter)
	}
	if rec := do(t, r, http.MethodGet, "/ops/1", ""); rec.Code != http.StatusOK {
		t.Errorf("lucrarea proprie: %d", rec.Code)
	}
	if rec := do(t, r, http.MethodGet, "/ops/3", ""); rec.Code != http.StatusNotFound {
		t.Errorf("lucrarea altcuiva: %d", rec.Code)
	}

	noUser, _ := fieldOpRouter(repo, asUser("x", "operator"))
	for _, req := range [][2]string{{http.MethodGet, "/ops"}, {http.MethodGet, "/ops/1"}, {http.MethodPatch, "/ops/1/start"}, {http.MethodPatch, "/ops/2/complete"}} {
		if rec := do(t, noUser, req[0], req[1], "{}"); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s fără cont valid: %d", req[0], req[1], rec.Code)
		}
	}
}

func TestFieldOperationHandler_CRUD(t *testing.T) {
	repo := newFieldOpRepoFake()
	r, _ := fieldOpRouter(repo, asUser("1", "admin"))

	if rec := do(t, r, http.MethodGet, "/ops/1", ""); rec.Code != http.StatusOK {
		t.Errorf("detalii: %d", rec.Code)
	}
	for path, want := range map[string]int{"/ops/x": 400, "/ops/99": 404} {
		if rec := do(t, r, http.MethodGet, path, ""); rec.Code != want {
			t.Errorf("GET %s: vreau %d, am %d", path, want, rec.Code)
		}
	}

	if rec := do(t, r, http.MethodPost, "/ops", `{"field_id":"f1","operation_type":"seeding"}`); rec.Code != http.StatusCreated {
		t.Errorf("creare: %d %s", rec.Code, rec.Body)
	}
	if rec := do(t, r, http.MethodPost, "/ops", `{"field_id":"f1"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("creare fără tip: %d", rec.Code)
	}
	if rec := do(t, r, http.MethodPost, "/ops", `{`); rec.Code != http.StatusBadRequest {
		t.Errorf("creare cu JSON invalid: %d", rec.Code)
	}

	if rec := do(t, r, http.MethodPatch, "/ops/1", `{"field_id":"f1","operation_type":"seeding","status":"planned"}`); rec.Code != http.StatusOK {
		t.Errorf("editare: %d %s", rec.Code, rec.Body)
	}
	for path, body := range map[string]string{"/ops/x": `{}`, "/ops/1": `{`} {
		if rec := do(t, r, http.MethodPatch, path, body); rec.Code != http.StatusBadRequest {
			t.Errorf("editare %s %s: %d", path, body, rec.Code)
		}
	}
	if rec := do(t, r, http.MethodPatch, "/ops/99", `{"field_id":"f1","operation_type":"seeding"}`); rec.Code != http.StatusNotFound {
		t.Errorf("editare inexistentă: %d", rec.Code)
	}

	// T98: o lucrare pornită sau finalizată are consum și ore; nu se șterge
	for _, path := range []string{"/ops/2", "/ops/3"} {
		if rec := do(t, r, http.MethodDelete, path, ""); rec.Code != http.StatusConflict {
			t.Errorf("ștergerea lucrării %s pornite sau finalizate: %d", path, rec.Code)
		}
	}
	if rec := do(t, r, http.MethodDelete, "/ops/1", ""); rec.Code != http.StatusNoContent {
		t.Errorf("ștergere: %d", rec.Code)
	}
	for path, want := range map[string]int{"/ops/x": 400, "/ops/1": 404} {
		if rec := do(t, r, http.MethodDelete, path, ""); rec.Code != want {
			t.Errorf("DELETE %s: vreau %d, am %d", path, want, rec.Code)
		}
	}
	repo.err = errors.New("db down")
	if rec := do(t, r, http.MethodDelete, "/ops/1", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("ștergere cu eroare: %d", rec.Code)
	}
	if rec := do(t, r, http.MethodGet, "/ops/1", ""); rec.Code != http.StatusInternalServerError {
		t.Errorf("detalii cu eroare: %d", rec.Code)
	}
}

// T41: operatorul află când i se alocă o lucrare, la creare sau la realocare; cel care o pierde
// află și el. O editare care nu schimbă operatorul nu trimite nimic.
func TestFieldOperationHandler_NotifiesAssignedOperator(t *testing.T) {
	repo := newFieldOpRepoFake()
	r, notifs := fieldOpRouter(repo, asUser("1", "manager"))

	if rec := do(t, r, http.MethodPost, "/ops", `{"field_id":"f1","operation_type":"seeding","operator_id":5,"planned_start_at":"2026-12-05T07:00:00Z"}`); rec.Code != http.StatusCreated {
		t.Fatalf("creare: %d %s", rec.Code, rec.Body)
	}
	waitUntil(t, func() bool { return len(notifs.deliveries()) == 1 })
	if got := notifs.deliveries()[0]; got != (notificationDelivery{UserID: 5, Type: domain.NotifOperationAssigned}) {
		t.Errorf("la creare, operatorul 5 primește „lucrare nouă”: %+v", got)
	}

	// aceeași lucrare, același operator: nimic nou
	if rec := do(t, r, http.MethodPatch, "/ops/9", `{"field_id":"f1","operation_type":"seeding","operator_id":5}`); rec.Code != http.StatusOK {
		t.Fatalf("editare: %d %s", rec.Code, rec.Body)
	}
	// realocare de la 5 la 6
	if rec := do(t, r, http.MethodPatch, "/ops/9", `{"field_id":"f1","operation_type":"seeding","operator_id":6}`); rec.Code != http.StatusOK {
		t.Fatalf("realocare: %d %s", rec.Code, rec.Body)
	}
	waitUntil(t, func() bool { return len(notifs.deliveries()) == 3 })
	got := map[notificationDelivery]bool{}
	for _, d := range notifs.deliveries()[1:] {
		got[d] = true
	}
	if !got[notificationDelivery{UserID: 6, Type: domain.NotifOperationAssigned}] ||
		!got[notificationDelivery{UserID: 5, Type: domain.NotifOperationUnassigned}] {
		t.Errorf("la realocare: 6 primește lucrarea, 5 află că nu mai e a lui; am %+v", notifs.deliveries()[1:])
	}

	// lucrare fără operator: nimeni de anunțat
	if rec := do(t, r, http.MethodPost, "/ops", `{"field_id":"f1","operation_type":"seeding"}`); rec.Code != http.StatusCreated {
		t.Fatalf("creare fără operator: %d", rec.Code)
	}
	time.Sleep(50 * time.Millisecond)
	if n := len(notifs.deliveries()); n != 3 {
		t.Errorf("fără operator nu se trimite nimic, am %d livrări", n)
	}
}

func TestFieldOperationHandler_StartAndComplete(t *testing.T) {
	repo := newFieldOpRepoFake()
	r, notifs := fieldOpRouter(repo, asUser("1", "admin"))

	if rec := do(t, r, http.MethodPatch, "/ops/1/start", ""); rec.Code != http.StatusOK || repo.items[1].Status != "in_progress" {
		t.Fatalf("pornire: %d %s", rec.Code, rec.Body)
	}
	waitUntil(t, func() bool { return notifs.createdCount() == 1 })
	for path, want := range map[string]int{"/ops/x/start": 400, "/ops/99/start": 404, "/ops/3/start": 400} {
		if rec := do(t, r, http.MethodPatch, path, ""); rec.Code != want {
			t.Errorf("PATCH %s: vreau %d, am %d", path, want, rec.Code)
		}
	}

	operator, _ := fieldOpRouter(repo, asUser("7", "operator"))
	if rec := do(t, operator, http.MethodPatch, "/ops/2/start", ""); rec.Code != http.StatusOK {
		t.Errorf("operatorul își pornește lucrarea: %d", rec.Code)
	}
	if rec := do(t, operator, http.MethodPatch, "/ops/3/start", ""); rec.Code != http.StatusNotFound {
		t.Errorf("operatorul nu pornește lucrarea altcuiva: %d", rec.Code)
	}

	for path, want := range map[string]int{"/ops/x/complete": 400, "/ops/99/complete": 404, "/ops/3/complete": 400} {
		if rec := do(t, r, http.MethodPatch, path, `{}`); rec.Code != want {
			t.Errorf("PATCH %s: vreau %d, am %d", path, want, rec.Code)
		}
	}
	if rec := do(t, r, http.MethodPatch, "/ops/2/complete", `{`); rec.Code != http.StatusBadRequest {
		t.Errorf("finalizare cu JSON invalid: %d", rec.Code)
	}
	if rec := do(t, operator, http.MethodPatch, "/ops/3/complete", `{}`); rec.Code != http.StatusNotFound {
		t.Errorf("operatorul nu finalizează lucrarea altcuiva: %d", rec.Code)
	}
	repo.err = errors.New("db down")
	if rec := do(t, r, http.MethodPatch, "/ops/2/complete", `{}`); rec.Code != http.StatusInternalServerError {
		t.Errorf("finalizare cu eroare: %d", rec.Code)
	}

	unconfigured := gin.New()
	h := handlers.NewFieldOperationHandler(usecase.NewFieldOperationService(repo))
	unconfigured.PATCH("/ops/:id/complete", h.Complete)
	if rec := do(t, unconfigured, http.MethodPatch, "/ops/2/complete", `{}`); rec.Code != http.StatusNotImplemented {
		t.Errorf("fără serviciul de finalizare: %d", rec.Code)
	}
}

func TestFieldOperationHandler_Conflicts(t *testing.T) {
	r, _ := fieldOpRouter(newFieldOpRepoFake(), asUser("1", "admin"))

	rec := do(t, r, http.MethodGet, "/ops/conflicts?exclude_id=1&machine_id=4&planned_start_at=2026-05-01T08:00:00Z&planned_end_at=2026-05-01T12:00:00Z", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"resources":["machine"]`) {
		t.Fatalf("conflicte: %d %s", rec.Code, rec.Body)
	}
	for _, query := range []string{
		"exclude_id=x", "machine_id=0", "operator_id=abc", "planned_start_at=azi",
		"planned_start_at=2026-05-01T08:00:00Z&planned_end_at=mâine",
		"machine_id=4&planned_start_at=2026-05-01T08:00:00Z&planned_end_at=2026-04-01T08:00:00Z",
	} {
		if rec := do(t, r, http.MethodGet, "/ops/conflicts?"+query, ""); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: vreau 400, am %d", query, rec.Code)
		}
	}
}

func TestFieldOperationHandler_StatusCounts(t *testing.T) {
	repo := newFieldOpRepoFake()
	r, _ := fieldOpRouter(repo, asUser("7", "operator"))

	rec := do(t, r, http.MethodGet, "/ops/status-counts?q=lot&status=completed", "")
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, `"total":7`) || !strings.Contains(body, `"in_progress":0`) {
		t.Fatalf("numărători: %d %s", rec.Code, body)
	}
	if repo.lastFilter.Search != "lot" || repo.lastFilter.AssignedUserID != 7 {
		t.Errorf("aceleași filtre ca lista, restrânse la operator: %+v", repo.lastFilter)
	}
	if rec := do(t, r, http.MethodGet, "/ops/status-counts?sort=x", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("filtru invalid: %d", rec.Code)
	}
	repo.err = errors.New("db down")
	if rec := do(t, r, http.MethodGet, "/ops/status-counts", ""); rec.Code != http.StatusInternalServerError {
		t.Errorf("eroarea repository-ului: %d", rec.Code)
	}
	for _, sort := range []string{"recent", "planned_desc", "area_asc", "area_desc", "field_asc", "field_desc"} {
		repo.err = nil
		if rec := do(t, r, http.MethodGet, "/ops?sort="+sort, ""); rec.Code != http.StatusOK {
			t.Errorf("sort=%s: %d", sort, rec.Code)
		}
	}
}

// T55: lucrarea primește echipajele de sprijin; fiecare operator e anunțat cu rolul lui, iar la
// pornire află toți cei din echipaje (în afară de cine a pornit-o).
func TestFieldOperationHandler_SupportCrews(t *testing.T) {
	repo := newFieldOpRepoFake()
	r, notifs := fieldOpRouter(repo, asUser("1", "manager"))

	body := `{"field_id":"f1","operation_type":"harvesting","operator_id":5,"machine_id":4,
		"support_crews":[{"role":"transport","machine_id":6,"operator_id":6}]}`
	rec := do(t, r, http.MethodPost, "/ops", body)
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"support_crews":[{"id":100,"role":"transport"`) {
		t.Fatalf("creare cu transport: %d %s", rec.Code, rec.Body)
	}
	waitUntil(t, func() bool { return len(notifs.deliveries()) == 2 })
	got := map[notificationDelivery]bool{}
	for _, d := range notifs.deliveries() {
		got[d] = true
	}
	if !got[notificationDelivery{UserID: 5, Type: domain.NotifOperationAssigned}] || !got[notificationDelivery{UserID: 6, Type: domain.NotifOperationAssigned}] {
		t.Errorf("ambii operatori primesc lucrarea: %+v", notifs.deliveries())
	}

	// operatorul de transport e scos: află că lucrarea nu mai e a lui
	if rec := do(t, r, http.MethodPatch, "/ops/9", `{"field_id":"f1","operation_type":"harvesting","operator_id":5,"support_crews":[]}`); rec.Code != http.StatusOK {
		t.Fatalf("editare: %d %s", rec.Code, rec.Body)
	}
	waitUntil(t, func() bool { return len(notifs.deliveries()) == 3 })
	if last := notifs.deliveries()[2]; last != (notificationDelivery{UserID: 6, Type: domain.NotifOperationUnassigned}) {
		t.Errorf("6 e scos din lucrare: %+v", last)
	}

	for _, invalid := range []string{
		`{"field_id":"f1","operation_type":"harvesting","support_crews":[{"role":"main","machine_id":6}]}`,
		`{"field_id":"f1","operation_type":"harvesting","support_crews":[{"role":"transport"}]}`,
		`{"field_id":"f1","operation_type":"harvesting","machine_id":4,"support_crews":[{"role":"supply","machine_id":4}]}`,
	} {
		if rec := do(t, r, http.MethodPost, "/ops", invalid); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: vreau 400, am %d", invalid, rec.Code)
		}
	}
}

// T110: la ștergere, operatorii din toate echipajele află că lucrarea nu mai există; o ștergere
// refuzată nu anunță pe nimeni.
func TestFieldOperationHandler_NotifiesDeleted(t *testing.T) {
	repo := newFieldOpRepoFake()
	r, notifs := fieldOpRouter(repo, asUser("1", "manager"))
	body := `{"field_id":"f1","operation_type":"harvesting","operator_id":5,"machine_id":4,
		"support_crews":[{"role":"transport","machine_id":6,"operator_id":6}]}`
	if rec := do(t, r, http.MethodPost, "/ops", body); rec.Code != http.StatusCreated {
		t.Fatalf("creare: %d %s", rec.Code, rec.Body)
	}
	waitUntil(t, func() bool { return len(notifs.deliveries()) == 2 })

	// în lucru și inexistentă: refuzate, fără notificări
	for path, want := range map[string]int{"/ops/2": http.StatusConflict, "/ops/99": http.StatusNotFound} {
		if rec := do(t, r, http.MethodDelete, path, ""); rec.Code != want {
			t.Errorf("DELETE %s: vreau %d, am %d", path, want, rec.Code)
		}
	}
	if rec := do(t, r, http.MethodDelete, "/ops/9", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("ștergere: %d %s", rec.Code, rec.Body)
	}
	waitUntil(t, func() bool { return len(notifs.deliveries()) >= 4 })
	time.Sleep(50 * time.Millisecond)
	got := map[notificationDelivery]bool{}
	for _, d := range notifs.deliveries()[2:] {
		got[d] = true
	}
	if len(notifs.deliveries()) != 4 || !got[notificationDelivery{UserID: 5, Type: domain.NotifOperationDeleted}] ||
		!got[notificationDelivery{UserID: 6, Type: domain.NotifOperationDeleted}] {
		t.Errorf("ambii operatori află că lucrarea e ștearsă: %+v", notifs.deliveries()[2:])
	}
}

// T114: ștergerea lucrării ajunge în audit cu autorul; una refuzată nu scrie nimic.
func TestFieldOperationHandler_DeleteIsAudited(t *testing.T) {
	repo := newFieldOpRepoFake()
	audit := &auditRepoMock{}
	h := handlers.NewFieldOperationHandler(usecase.NewFieldOperationService(repo),
		handlers.WithFieldOpAudit(usecase.NewAuditService(audit)))
	r := gin.New()
	r.Use(asUser("3", "manager"))
	r.POST("/ops", h.Create)
	r.DELETE("/ops/:id", h.Delete)

	body := `{"field_id":"f1","operation_type":"harvesting","planned_start_at":"2026-12-14T07:00:00Z"}`
	if rec := do(t, r, http.MethodPost, "/ops", body); rec.Code != http.StatusCreated {
		t.Fatalf("creare: %d %s", rec.Code, rec.Body)
	}
	waitUntil(t, func() bool { return audit.count() == 1 })

	for path, want := range map[string]int{"/ops/2": http.StatusConflict, "/ops/99": http.StatusNotFound} {
		if rec := do(t, r, http.MethodDelete, path, ""); rec.Code != want {
			t.Errorf("DELETE %s: vreau %d, am %d", path, want, rec.Code)
		}
	}
	time.Sleep(50 * time.Millisecond) // scrierea în audit e în fundal
	if audit.count() != 1 {
		t.Fatalf("ștergerile refuzate nu se scriu: %+v", audit.entries)
	}

	if rec := do(t, r, http.MethodDelete, "/ops/9", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("ștergere: %d %s", rec.Code, rec.Body)
	}
	waitUntil(t, func() bool { return audit.count() == 2 })
	entry := audit.entries[1]
	planned, _ := entry.Changes["planned_start_at"].(*time.Time)
	if entry.EntityType != "field_operation" || entry.EntityID != "9" || entry.Action != "delete" ||
		entry.ActorID == nil || *entry.ActorID != 3 || entry.Changes["status"] != "planned" ||
		planned == nil || !planned.Equal(time.Date(2026, 12, 14, 7, 0, 0, 0, time.UTC)) {
		t.Errorf("intrare de audit greșită: %+v", entry)
	}
}

// Operatorul dintr-un echipaj de sprijin vede lucrarea, dar n-o pornește și n-o finalizează (403).
func TestFieldOperationHandler_SupportOperatorForbidden(t *testing.T) {
	repo := newFieldOpRepoFake()
	repo.operatorOf[1] = 8 // 8 e pe transport; principalul lucrării 1 e operatorul 7
	operator, _ := fieldOpRouter(repo, asUser("8", "operator"))

	if rec := do(t, operator, http.MethodGet, "/ops/1", ""); rec.Code != http.StatusOK {
		t.Errorf("operatorul de transport vede lucrarea: %d", rec.Code)
	}
	if rec := do(t, operator, http.MethodPatch, "/ops/1/start", ""); rec.Code != http.StatusForbidden {
		t.Errorf("pornire de pe transport: %d %s", rec.Code, rec.Body)
	}
	if rec := do(t, operator, http.MethodPatch, "/ops/1/complete", `{}`); rec.Code != http.StatusForbidden {
		t.Errorf("finalizare de pe transport: %d %s", rec.Code, rec.Body)
	}
}

// Suprapunerile din formular primesc resursele tuturor echipajelor: parametri repetați sau cu virgulă.
func TestFieldOperationHandler_ConflictsForAllCrews(t *testing.T) {
	repo := newFieldOpRepoFake()
	var asked repository.FieldOperationConflictQuery
	repo.findConflicts = func(q repository.FieldOperationConflictQuery) { asked = q }
	r, _ := fieldOpRouter(repo, asUser("1", "admin"))

	rec := do(t, r, http.MethodGet, "/ops/conflicts?machine_id=4,6&machine_id=7&operator_id=5&operator_id=6&planned_start_at=2026-05-01T08:00:00Z", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("conflicte: %d %s", rec.Code, rec.Body)
	}
	if len(asked.MachineIDs) != 3 || asked.MachineIDs[2] != 7 || len(asked.OperatorIDs) != 2 {
		t.Errorf("resursele cerute: %+v", asked)
	}
}

// permissionsFake: rolul 1 = manager (drept pe stocuri și planificare), rolul 3 = operator.
type permissionsFake struct {
	repository.PermissionRepository
}

func (permissionsFake) HasPermission(roleID int64, permission string) (bool, error) {
	if roleID == 99 {
		return false, errors.New("db down")
	}
	return roleID == 1 || permission == "field_operations:execute", nil
}

// T63: finalizarea e un buton; ajustările cer drepturile managerului.
func TestFieldOperationHandler_CompletionAdjustmentsNeedRights(t *testing.T) {
	repo := newFieldOpRepoFake()
	completion := usecase.NewFieldOperationCompletionService(nil, repo, stockMovementRepoStub{})
	h := handlers.NewFieldOperationHandler(usecase.NewFieldOperationService(repo),
		handlers.WithFieldOpCompletion(completion), handlers.WithFieldOpPermissions(permissionsFake{}))
	router := func(roleID float64, role string) *gin.Engine {
		r := gin.New()
		r.Use(func(c *gin.Context) {
			c.Set("user_id", "7")
			c.Set("role_code", role)
			setScope(c, role)
			c.Set("role_id", roleID)
		})
		r.PATCH("/ops/:id/complete", h.Complete)
		return r
	}
	operator, manager := router(3, "operator"), router(1, "manager")

	for _, body := range []string{
		`{"resources":[{"resource_id":1,"quantity":2}]}`,
		`{"consume_from_template":false}`,
		`{"crew_hours":[{"crew_id":5,"machine_hours":2}]}`,
		`{"machine_hours":3}`,
	} {
		if rec := do(t, operator, http.MethodPatch, "/ops/2/complete", body); rec.Code != http.StatusForbidden {
			t.Errorf("operatorul nu ajustează %s: %d %s", body, rec.Code, rec.Body)
		}
	}
	if rec := do(t, router(99, "manager"), http.MethodPatch, "/ops/2/complete", `{"machine_hours":3}`); rec.Code != http.StatusInternalServerError {
		t.Errorf("eroare la verificarea drepturilor: %d", rec.Code)
	}

	// fără ajustări, sau cu drepturi, cererea trece de verificare (aici cade în repository)
	repo.err = errors.New("db down")
	for _, tc := range []struct {
		r    *gin.Engine
		body string
	}{{operator, `{}`}, {operator, `{"consume_from_template":true,"notes":"gata"}`}, {manager, `{"resources":[{"resource_id":1,"quantity":2}],"crew_hours":[]}`}} {
		if rec := do(t, tc.r, http.MethodPatch, "/ops/2/complete", tc.body); rec.Code != http.StatusInternalServerError {
			t.Errorf("%s: vreau să treacă de drepturi, am %d %s", tc.body, rec.Code, rec.Body)
		}
	}
}

// T78: mutarea din calendar schimbă doar intervalul; operatorul află doar când se schimbă ziua.
func TestFieldOperationHandler_Reschedule(t *testing.T) {
	repo := newFieldOpRepoFake()
	monday := time.Date(2026, 12, 7, 5, 0, 0, 0, time.UTC) // 07:00 la Chișinău
	repo.items[1].PlannedStartAt = &monday
	r, notifs := fieldOpRouter(repo, asUser("1", "manager"))

	// aceleași zi, alte ore: fără notificare
	if rec := do(t, r, http.MethodPatch, "/ops/1/schedule", `{"planned_start_at":"2026-12-07T06:00:00Z","planned_end_at":"2026-12-07T14:00:00Z"}`); rec.Code != http.StatusOK {
		t.Fatalf("mutare în aceeași zi: %d %s", rec.Code, rec.Body)
	}
	if !strings.Contains(do(t, r, http.MethodPatch, "/ops/1/schedule", `{"planned_start_at":"2026-12-09T06:00:00Z"}`).Body.String(), `"planned_start_at":"2026-12-09T06:00:00Z"`) {
		t.Error("răspunsul are intervalul nou")
	}
	waitUntil(t, func() bool { return len(notifs.deliveries()) == 1 })
	if got := notifs.deliveries()[0]; got != (notificationDelivery{UserID: 7, Type: domain.NotifOperationRescheduled}) {
		t.Errorf("operatorul află că lucrarea s-a mutat pe miercuri: %+v", got)
	}

	if rec := do(t, r, http.MethodPatch, "/ops/2/schedule", `{"planned_start_at":"2026-12-09T06:00:00Z"}`); rec.Code != http.StatusConflict {
		t.Errorf("lucrarea în lucru nu se mută: %d", rec.Code)
	}
	if rec := do(t, r, http.MethodPatch, "/ops/1/schedule", `{}`); rec.Code != http.StatusBadRequest {
		t.Errorf("fără interval: %d", rec.Code)
	}
}
