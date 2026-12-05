package handlers

import (
	"agri-api/internal/domain"
	"agri-api/internal/dto"
	"agri-api/internal/repository"
	"agri-api/internal/usecase"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type FieldOperationHandler struct {
	service    *usecase.FieldOperationService
	audit      *usecase.AuditService
	notif      *usecase.NotificationService
	completion *usecase.FieldOperationCompletionService
}

func NewFieldOperationHandler(service *usecase.FieldOperationService, opts ...func(*FieldOperationHandler)) *FieldOperationHandler {
	h := &FieldOperationHandler{service: service}
	for _, o := range opts {
		o(h)
	}
	return h
}

func WithFieldOpAudit(a *usecase.AuditService) func(*FieldOperationHandler) {
	return func(h *FieldOperationHandler) { h.audit = a }
}

func WithFieldOpNotif(n *usecase.NotificationService) func(*FieldOperationHandler) {
	return func(h *FieldOperationHandler) { h.notif = n }
}

type createFieldOperationRequest struct {
	FieldID string `json:"field_id" binding:"required"`
	// Tipul propriu, obligatoriu doar fără template; cu template, tipul vine din el.
	OperationType       domain.OperationType        `json:"operation_type"`
	OperationTemplateID *int64                      `json:"operation_template_id"`
	MachineID           *int64                      `json:"machine_id"`
	ImplementID         *int64                      `json:"implement_id"`
	OperatorID          *int64                      `json:"operator_id"`
	PlannedStartAt      *time.Time                  `json:"planned_start_at"`
	PlannedEndAt        *time.Time                  `json:"planned_end_at"`
	AreaPlannedHa       *float64                    `json:"area_planned_ha"`
	Notes               string                      `json:"notes"`
	Status              domain.FieldOperationStatus `json:"status"`
	// Cultura pe teren. Lipsă: cultura deschisă a terenului. 0: explicit fără cultură.
	FieldCropID *int64 `json:"field_crop_id"`
}

type updateFieldOperationRequest = createFieldOperationRequest

func toDomainFieldOperation(req createFieldOperationRequest) *domain.FieldOperation {
	return &domain.FieldOperation{
		FieldID:             req.FieldID,
		OperationType:       req.OperationType,
		OperationTemplateID: req.OperationTemplateID,
		MachineID:           req.MachineID,
		ImplementID:         req.ImplementID,
		OperatorID:          req.OperatorID,
		PlannedStartAt:      req.PlannedStartAt,
		PlannedEndAt:        req.PlannedEndAt,
		AreaPlannedHa:       req.AreaPlannedHa,
		Notes:               req.Notes,
		Status:              req.Status,
		FieldCropID:         req.FieldCropID,
		FieldCropNone:       req.FieldCropID != nil && *req.FieldCropID == 0,
	}
}

func isOperatorRequest(c *gin.Context) bool {
	roleCode, _ := c.Get("role_code")
	return roleCode == "operator"
}

func currentUserID(c *gin.Context) (int64, bool) {
	userIDRaw, exists := c.Get("user_id")
	if !exists {
		return 0, false
	}
	switch value := userIDRaw.(type) {
	case string:
		userID, err := strconv.ParseInt(value, 10, 64)
		if err != nil || userID <= 0 {
			return 0, false
		}
		return userID, true
	case float64:
		if value <= 0 || value > math.MaxInt64 {
			return 0, false
		}
		return int64(value), true
	case int64:
		return value, value > 0
	case int:
		return int64(value), value > 0
	default:
		return 0, false
	}
}

func currentActorID(c *gin.Context) *int64 {
	userID, ok := currentUserID(c)
	if !ok {
		return nil
	}
	return &userID
}

// GetAll listează lucrările pe teren, cele mai recente primele.
// @Summary      Listare lucrări pe teren
// @Tags         field-operations
// @Produce      json
// @Security     BearerAuth
// @Param        status query string false "Status; mai multe separate prin virgulă (planned,in_progress)"
// @Param        field_id query string false "Teren"
// @Param        operation_type query string false "Tipul operațiunii"
// @Param        operation_group query string false "Grupa lucrării (de ex. harvesting = recoltat, cosit, greblat, balotat)"
// @Param        machine_id query int false "Mașină"
// @Param        operator_id query int false "Operator (ignorat pentru rolul operator: vede doar lucrările proprii)"
// @Param        q query string false "Căutare în teren, template, mașină, echipament, operator, cultură și note"
// @Param        planned_from query string false "Început planificat de la (RFC3339, inclusiv)"
// @Param        planned_to query string false "Început planificat până la (RFC3339, exclusiv)"
// @Param        sort query string false "recent (implicit), planned_asc, planned_desc, area_asc, area_desc, field_asc, field_desc"
// @Param        page query int false "Pagina (de la 1); fără ea, lista întreagă ca tablou"
// @Param        page_size query int false "Rânduri pe pagină (implicit 25, maxim 200)"
// @Success      200 {object} object{items=[]dto.FieldOperationResponse,total=int,page=int,page_size=int} "Cu page: pagina; fără page: tabloul dto.FieldOperationResponse"
// @Failure      400 {object} object{error=string}
// @Router       /field-operations [get]
func (h *FieldOperationHandler) GetAll(c *gin.Context) {
	page, err := pageRequest(c)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	filter, ok := scopedFieldOperationFilter(c)
	if !ok {
		return
	}
	items, total, err := h.service.List(filter, page)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	respondList(c, items, total, page)
}

// StatusCounts numără lucrările pe status, cu aceleași filtre ca lista (fără status).
// @Summary      Numărul lucrărilor pe status
// @Description  Pentru tab-urile listei: aceleași filtre ca GET /field-operations, statusul ignorat. Operatorul își numără doar lucrările proprii.
// @Tags         field-operations
// @Produce      json
// @Security     BearerAuth
// @Success      200 {object} object{total=int,planned=int,in_progress=int,completed=int,canceled=int}
// @Failure      400 {object} object{error=string}
// @Router       /field-operations/status-counts [get]
func (h *FieldOperationHandler) StatusCounts(c *gin.Context) {
	filter, ok := scopedFieldOperationFilter(c)
	if !ok {
		return
	}
	counts, err := h.service.CountByStatus(filter)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, counts)
}

// scopedFieldOperationFilter citește filtrele listei și, pentru operator, le restrânge la
// lucrările lui. La eroare a răspuns deja și întoarce false.
func scopedFieldOperationFilter(c *gin.Context) (repository.FieldOperationFilter, bool) {
	filter, err := fieldOperationListFilter(c)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return filter, false
	}
	if isOperatorRequest(c) {
		userID, ok := currentUserID(c)
		if !ok {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "missing or invalid token"})
			return filter, false
		}
		filter.OperatorID = ""
		filter.AssignedUserID = userID
	}
	return filter, true
}

// fieldOperationListFilter citește și validează filtrele listei de lucrări din query.
func fieldOperationListFilter(c *gin.Context) (repository.FieldOperationFilter, error) {
	filter := repository.FieldOperationFilter{
		FieldID:        c.Query("field_id"),
		OperationType:  c.Query("operation_type"),
		OperationGroup: c.Query("operation_group"),
		MachineID:      c.Query("machine_id"),
		OperatorID:     c.Query("operator_id"),
		Search:         c.Query("q"),
		Statuses:       splitStatuses(c.Query("status")),
	}
	if filter.OperationType != "" && !domain.OperationType(filter.OperationType).IsValid() {
		return filter, errors.New("operation_type invalid")
	}
	if filter.OperationGroup != "" && !domain.OperationGroup(filter.OperationGroup).IsValid() {
		return filter, errors.New("operation_group invalid")
	}
	if filter.FieldID != "" {
		if _, err := uuid.Parse(filter.FieldID); err != nil {
			return filter, errors.New("field_id invalid")
		}
	}
	for _, id := range []string{filter.MachineID, filter.OperatorID} {
		if _, err := optionalInt64Query(id); err != nil {
			return filter, errors.New("machine_id / operator_id invalid")
		}
	}
	var err error
	if filter.PlannedFrom, err = optionalRFC3339(c, "planned_from"); err != nil {
		return filter, err
	}
	if filter.PlannedTo, err = optionalRFC3339(c, "planned_to"); err != nil {
		return filter, err
	}
	sort := repository.FieldOperationSort(c.Query("sort"))
	if sort == "recent" {
		sort = repository.FieldOperationSortRecent
	}
	if !validFieldOperationSorts[sort] {
		return filter, errors.New("invalid sort")
	}
	filter.Sort = sort
	return filter, nil
}

var validFieldOperationSorts = map[repository.FieldOperationSort]bool{
	repository.FieldOperationSortRecent:      true,
	repository.FieldOperationSortPlannedAsc:  true,
	repository.FieldOperationSortPlannedDesc: true,
	repository.FieldOperationSortAreaAsc:     true,
	repository.FieldOperationSortAreaDesc:    true,
	repository.FieldOperationSortFieldAsc:    true,
	repository.FieldOperationSortFieldDesc:   true,
}

func splitStatuses(raw string) []string {
	var statuses []string
	for _, status := range strings.Split(raw, ",") {
		if status = strings.TrimSpace(status); status != "" {
			statuses = append(statuses, status)
		}
	}
	return statuses
}

func optionalRFC3339(c *gin.Context, name string) (*time.Time, error) {
	raw := strings.TrimSpace(c.Query(name))
	if raw == "" {
		return nil, nil
	}
	parsed, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return nil, errors.New(name + " must be RFC3339")
	}
	return &parsed, nil
}

// fieldOperationErrorStatus: 404 pentru lucrarea inexistentă, 409 când resursele sunt pe altă
// lucrare în lucru, altfel 400 (validare).
func fieldOperationErrorStatus(err error) int {
	switch {
	case errors.Is(err, usecase.ErrFieldOperationNotFound):
		return http.StatusNotFound
	case errors.Is(err, usecase.ErrFieldOperationResourceBusy):
		return http.StatusConflict
	default:
		return http.StatusBadRequest
	}
}

// optionalIDQuery citește un id opțional din query (gol = nil).
func optionalIDQuery(c *gin.Context, name string) (*int64, error) {
	raw := strings.TrimSpace(c.Query(name))
	if raw == "" {
		return nil, nil
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return nil, fmt.Errorf("%s invalid", name)
	}
	return &id, nil
}

// Conflicts godoc
// @Summary      Suprapuneri de resurse pentru o lucrare
// @Description  Lucrările planificate sau în lucru care folosesc același operator, aceeași mașină sau același echipament într-un interval suprapus. Avertisment pentru formular; salvarea nu e blocată.
// @Tags         field-operations
// @Produce      json
// @Security     BearerAuth
// @Param        exclude_id query int false "Lucrarea editată (nu intră în rezultat)"
// @Param        operator_id query int false "Operator"
// @Param        machine_id query int false "Mașină"
// @Param        implement_id query int false "Echipament"
// @Param        planned_start_at query string true "Începutul planificat (RFC3339)"
// @Param        planned_end_at query string false "Sfârșitul planificat (RFC3339; lipsă = o oră)"
// @Success      200 {array} dto.FieldOperationConflict
// @Failure      400 {object} object{error=string}
// @Failure      500 {object} object{error=string}
// @Router       /field-operations/conflicts [get]
func (h *FieldOperationHandler) Conflicts(c *gin.Context) {
	var query repository.FieldOperationConflictQuery
	var err error
	if excluded, err := optionalIDQuery(c, "exclude_id"); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	} else if excluded != nil {
		query.ExcludeID = *excluded
	}
	for name, target := range map[string]**int64{"operator_id": &query.OperatorID, "machine_id": &query.MachineID, "implement_id": &query.ImplementID} {
		if *target, err = optionalIDQuery(c, name); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
	}
	if raw := strings.TrimSpace(c.Query("planned_start_at")); raw != "" {
		if query.StartAt, err = time.Parse(time.RFC3339, raw); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "planned_start_at invalid"})
			return
		}
	}
	if raw := strings.TrimSpace(c.Query("planned_end_at")); raw != "" {
		end, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "planned_end_at invalid"})
			return
		}
		query.EndAt = &end
	}
	conflicts, err := h.service.FindConflicts(query)
	if err != nil {
		if errors.Is(err, usecase.ErrFieldOperationBadDates) {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, conflicts)
}

func (h *FieldOperationHandler) GetByID(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	var item interface{}
	if isOperatorRequest(c) {
		userID, ok := currentUserID(c)
		if !ok {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "missing or invalid token"})
			return
		}
		item, err = h.service.GetByIDForAssignedUser(id, userID)
	} else {
		item, err = h.service.GetByID(id)
	}
	if err != nil {
		if errors.Is(err, usecase.ErrFieldOperationNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, item)
}

func (h *FieldOperationHandler) Create(c *gin.Context) {
	var req createFieldOperationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	item, err := h.service.Create(toDomainFieldOperation(req))
	if err != nil {
		c.JSON(fieldOperationErrorStatus(err), gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, item)

	if h.audit != nil {
		h.audit.Log("field_operation", strconv.FormatInt(item.ID, 10), "create", currentActorID(c), map[string]interface{}{
			"status": string(item.Status),
		})
	}
	h.notifyAssignment(nil, item)
}

func (h *FieldOperationHandler) Update(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	var req updateFieldOperationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	oldItem, oldErr := h.service.GetByID(id)
	item, err := h.service.Update(id, toDomainFieldOperation(req))
	if err != nil {
		c.JSON(fieldOperationErrorStatus(err), gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, item)

	if h.audit != nil {
		changes := map[string]interface{}{"status": string(req.Status)}
		if oldErr == nil && oldItem != nil {
			changes["old_status"] = string(oldItem.Status)
		}
		h.audit.Log("field_operation", strconv.FormatInt(id, 10), "update", currentActorID(c), changes)
	}
	if oldErr == nil {
		h.notifyAssignment(oldItem, item)
	}
}

// notifyAssignment îi anunță pe operatori când lucrarea ajunge la ei: la creare, operatorul ales;
// la o realocare, și noul operator, și cel de dinainte (dacă lucrarea nu era deja încheiată).
// Fără schimbare de operator nu trimite nimic.
func (h *FieldOperationHandler) notifyAssignment(before, after *dto.FieldOperationResponse) {
	if h.notif == nil || after == nil {
		return
	}
	previous, current := assignedOperator(before), assignedOperator(after)
	if previous == current {
		return
	}
	entityID := strconv.FormatInt(after.ID, 10)
	label := fieldOperationLabel(after)
	if current > 0 {
		message := label
		if after.PlannedStartAt != nil {
			message += ", planificată pe " + formatLocalDateTime(*after.PlannedStartAt)
		}
		h.notif.EmitToUser(current, domain.NotifOperationAssigned, "Lucrare nouă alocată", message+".", "field_operation", entityID)
	}
	if previous > 0 && after.Status != string(domain.FieldOperationStatusCompleted) {
		h.notif.EmitToUser(previous, domain.NotifOperationUnassigned, "Lucrare realocată",
			label+" nu îți mai este alocată.", "field_operation", entityID)
	}
}

func assignedOperator(op *dto.FieldOperationResponse) int64 {
	if op == nil || op.OperatorID == nil {
		return 0
	}
	return *op.OperatorID
}

// fieldOperationLabel dă numele lucrării pentru mesaje: „Semănat - Lot 1” sau „Lucrarea #9”.
func fieldOperationLabel(op *dto.FieldOperationResponse) string {
	switch {
	case op.OperationTypeName != "" && op.FieldName != "":
		return op.OperationTypeName + " - " + op.FieldName
	case op.FieldName != "":
		return "Lucrarea de pe " + op.FieldName
	default:
		return fmt.Sprintf("Lucrarea #%d", op.ID)
	}
}

// formatLocalDateTime scrie ora în fusul fermei, ca în aplicație: 05.12.2026, 09:00.
func formatLocalDateTime(t time.Time) string {
	location, err := time.LoadLocation("Europe/Chisinau")
	if err != nil {
		location = time.UTC
	}
	return t.In(location).Format("02.01.2006, 15:04")
}

func (h *FieldOperationHandler) Start(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	oldItem, oldErr := h.service.GetByID(id)
	var item interface{}
	if isOperatorRequest(c) {
		userID, ok := currentUserID(c)
		if !ok {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "missing or invalid token"})
			return
		}
		item, err = h.service.StartForAssignedUser(id, userID)
	} else {
		item, err = h.service.Start(id)
	}
	if err != nil {
		c.JSON(fieldOperationErrorStatus(err), gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, item)

	if h.audit != nil {
		changes := map[string]interface{}{"status": string(domain.FieldOperationStatusInProgress)}
		if oldErr == nil && oldItem != nil {
			changes["old_status"] = string(oldItem.Status)
		}
		h.audit.Log("field_operation", strconv.FormatInt(id, 10), "start", currentActorID(c), changes)
	}
	if h.notif != nil {
		h.notif.Emit(
			domain.NotifOperationStarted,
			"Lucrare pornită",
			fmt.Sprintf("Lucrarea #%d a fost pornită", id),
			"field_operation", strconv.FormatInt(id, 10),
		)
	}
}

func (h *FieldOperationHandler) Delete(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	if err := h.service.Delete(id); err != nil {
		if errors.Is(err, usecase.ErrFieldOperationNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.Status(http.StatusNoContent)
}

// WithFieldOpCompletion injectează serviciul de finalizare (timpi reali și consumuri).
func WithFieldOpCompletion(s *usecase.FieldOperationCompletionService) func(*FieldOperationHandler) {
	return func(h *FieldOperationHandler) { h.completion = s }
}

type completeFieldOperationRequest struct {
	ActualEndAt         *time.Time                           `json:"actual_end_at"`
	AreaCompletedHa     *float64                             `json:"area_completed_ha"`
	FuelUsedL           *float64                             `json:"fuel_used_l"`
	FuelResourceID      *int64                               `json:"fuel_resource_id"`
	MachineHours        *float64                             `json:"machine_hours"`
	Notes               string                               `json:"notes"`
	Resources           []domain.FieldOperationResourceUsage `json:"resources"`
	ConsumeFromTemplate bool                                 `json:"consume_from_template"`
}

type completeFieldOperationResponse struct {
	Operation interface{}            `json:"operation"`
	Movements []domain.StockMovement `json:"movements"`
}

// ConsumptionEstimate întoarce consumul estimat la finalizare (normă × suprafață), calculat
// la fel ca la finalizarea cu consume_from_template, și resursele de combustibil disponibile.
// @Summary      Estimare consum la finalizare
// @Tags         field-operations
// @Produce      json
// @Security     BearerAuth
// @Param        id path int true "ID operațiune"
// @Param        area_ha query number false "Suprafața realizată (implicit cea planificată)"
// @Success      200 {object} domain.ConsumptionEstimate
// @Failure      400 {object} object{error=string}
// @Failure      404 {object} object{error=string}
// @Failure      500 {object} object{error=string}
// @Router       /field-operations/{id}/consumption-estimate [get]
func (h *FieldOperationHandler) ConsumptionEstimate(c *gin.Context) {
	if h.completion == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "finalizarea nu este configurată"})
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	var area *float64
	if raw := strings.TrimSpace(c.Query("area_ha")); raw != "" {
		value, err := strconv.ParseFloat(strings.Replace(raw, ",", ".", 1), 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "area_ha trebuie să fie un număr"})
			return
		}
		area = &value
	}

	var estimate *domain.ConsumptionEstimate
	if isOperatorRequest(c) {
		userID, ok := currentUserID(c)
		if !ok {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "missing or invalid token"})
			return
		}
		estimate, err = h.completion.EstimateForAssignedUser(id, userID, area)
	} else {
		estimate, err = h.completion.Estimate(id, area)
	}
	if err != nil {
		switch {
		case errors.Is(err, usecase.ErrFieldOperationNotFound):
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		case errors.Is(err, usecase.ErrFieldOperationNotCompletable):
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		}
		return
	}
	c.JSON(http.StatusOK, estimate)
}

// Complete finalizează operațiunea cu datele reale și înregistrează consumul de resurse.
// @Summary      Finalizare operațiune pe teren
// @Tags         field-operations
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        id path int true "ID operațiune"
// @Param        payload body completeFieldOperationRequest true "Datele reale ale finalizării"
// @Success      200 {object} completeFieldOperationResponse
// @Failure      400 {object} object{error=string}
// @Failure      404 {object} object{error=string}
// @Failure      500 {object} object{error=string}
// @Router       /field-operations/{id}/complete [patch]
func (h *FieldOperationHandler) Complete(c *gin.Context) {
	if h.completion == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "finalizarea nu este configurată"})
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	var req completeFieldOperationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	completion := domain.FieldOperationCompletion{
		ActualEndAt:         req.ActualEndAt,
		AreaCompletedHa:     req.AreaCompletedHa,
		FuelUsedL:           req.FuelUsedL,
		FuelResourceID:      req.FuelResourceID,
		MachineHours:        req.MachineHours,
		Notes:               req.Notes,
		Resources:           req.Resources,
		ConsumeFromTemplate: req.ConsumeFromTemplate,
	}

	oldItem, oldErr := h.service.GetByID(id)
	actorID := currentActorID(c)
	var result *usecase.CompletionResult
	if isOperatorRequest(c) {
		userID, ok := currentUserID(c)
		if !ok {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "missing or invalid token"})
			return
		}
		result, err = h.completion.CompleteForAssignedUser(id, userID, completion, actorID)
	} else {
		result, err = h.completion.Complete(id, completion, actorID)
	}
	if err != nil {
		switch {
		case errors.Is(err, usecase.ErrFieldOperationNotFound):
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		case errors.Is(err, usecase.ErrFieldOperationNotCompletable), errors.Is(err, usecase.ErrInvalidStockMovement):
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		}
		return
	}
	c.JSON(http.StatusOK, completeFieldOperationResponse{Operation: result.Operation, Movements: result.Movements})

	if h.audit != nil {
		changes := map[string]interface{}{
			"status":            string(domain.FieldOperationStatusCompleted),
			"area_completed_ha": req.AreaCompletedHa,
			"fuel_used_l":       req.FuelUsedL,
			"machine_hours":     req.MachineHours,
			"movements":         len(result.Movements),
		}
		if oldErr == nil && oldItem != nil {
			changes["old_status"] = string(oldItem.Status)
		}
		h.audit.Log("field_operation", strconv.FormatInt(id, 10), "complete", actorID, changes)
	}
	if h.notif != nil {
		label := fmt.Sprintf("Lucrarea #%d", id)
		if result.Operation != nil {
			label = fmt.Sprintf("%s - %s", result.Operation.OperationTypeName, result.Operation.FieldName)
		}
		h.notif.Emit(
			domain.NotifOperationCompleted,
			"Lucrare finalizată",
			fmt.Sprintf("%s a fost finalizată (%d mișcări de stoc)", label, len(result.Movements)),
			"field_operation", strconv.FormatInt(id, 10),
		)
		for _, low := range result.LowStocks {
			h.notif.Emit(
				domain.NotifStockLow,
				"Stoc scăzut",
				fmt.Sprintf("Stocul „%s” a atins nivelul minim (%.2f / %.2f) după finalizarea lucrării #%d", low.ResourceName, low.Quantity, low.Minimum, id),
				"stock", strconv.FormatInt(low.ResourceID, 10),
			)
		}
	}
}
