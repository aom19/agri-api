package handlers

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/usecase"

	"github.com/gin-gonic/gin"
)

type StockMovementHandler struct {
	service *usecase.StockMovementService
	audit   *usecase.AuditService
	notif   *usecase.NotificationService
}

func NewStockMovementHandler(service *usecase.StockMovementService, audit *usecase.AuditService, notif *usecase.NotificationService) *StockMovementHandler {
	return &StockMovementHandler{service: service, audit: audit, notif: notif}
}

type createStockMovementRequest struct {
	ResourceID int64 `json:"resource_id" binding:"required"`
	// Reason: purchase (achiziție), sale (vânzare), consumption (consum), harvest (recoltă),
	// inventory (inventar: Quantity e noul nivel).
	Reason   string  `json:"reason" binding:"required" enums:"purchase,sale,consumption,harvest,inventory"`
	Quantity float64 `json:"quantity"`
	// UnitPrice e prețul din document: de cumpărare sau de vânzare. Obligatoriu la achiziție și vânzare.
	UnitPrice *float64 `json:"unit_price"`
	// OperationDate e data din document (YYYY-MM-DD); implicit azi.
	OperationDate  string `json:"operation_date"`
	Counterparty   string `json:"counterparty"`
	DocumentNumber string `json:"document_number"`
	// FieldOperationID leagă un consum de o lucrare.
	FieldOperationID *int64 `json:"field_operation_id"`
	// FieldCropID leagă o recoltă de cultura pe teren care a produs-o (ex. paie după grâu).
	FieldCropID *int64 `json:"field_crop_id"`
	Notes       string `json:"notes"`
}

// createStockBatchRequest e un document cu mai multe produse: o factură de achiziție sau de vânzare.
type createStockBatchRequest struct {
	Reason         string                 `json:"reason" binding:"required" enums:"purchase,sale"`
	OperationDate  string                 `json:"operation_date"`
	Counterparty   string                 `json:"counterparty"`
	DocumentNumber string                 `json:"document_number"`
	Notes          string                 `json:"notes"`
	Lines          []createStockBatchLine `json:"lines" binding:"required,min=1,dive"`
}

type createStockBatchLine struct {
	ResourceID int64    `json:"resource_id" binding:"required"`
	Quantity   float64  `json:"quantity"`
	UnitPrice  *float64 `json:"unit_price"`
	Notes      string   `json:"notes"`
}

type reverseStockMovementRequest struct {
	Notes string `json:"notes"`
}

// stockMovementFilterFromQuery citește filtrele jurnalului din query string.
func stockMovementFilterFromQuery(c *gin.Context) (domain.StockMovementFilter, error) {
	filter := domain.StockMovementFilter{
		Category:     strings.TrimSpace(c.Query("category")),
		Counterparty: strings.TrimSpace(c.Query("counterparty")),
	}
	ids := []struct {
		name   string
		target *int64
	}{
		{"resource_id", &filter.ResourceID},
		{"field_operation_id", &filter.FieldOperationID},
		{"operator_id", &filter.OperatorID},
		{"machine_id", &filter.MachineID},
		{"actor_id", &filter.ActorID},
	}
	for _, param := range ids {
		value, err := optionalInt64Query(c.Query(param.name))
		if err != nil {
			return filter, fmt.Errorf("%s invalid", param.name)
		}
		*param.target = value
	}
	if raw := strings.TrimSpace(c.Query("resource_ids")); raw != "" {
		for _, part := range strings.Split(raw, ",") {
			id, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64)
			if err != nil || id <= 0 {
				return filter, errors.New("resource_ids invalid")
			}
			filter.ResourceIDs = append(filter.ResourceIDs, id)
		}
	}
	reasons, err := reasonsFromQuery(c.Query("reason"))
	if err != nil {
		return filter, err
	}
	filter.Reasons = reasons
	if filter.From, filter.To, err = periodFromQuery(c); err != nil {
		return filter, err
	}
	return filter, nil
}

// reasonsFromQuery citește motivele separate prin virgulă.
func reasonsFromQuery(raw string) ([]domain.StockMovementReason, error) {
	var reasons []domain.StockMovementReason
	if raw = strings.TrimSpace(raw); raw == "" {
		return nil, nil
	}
	for _, part := range strings.Split(raw, ",") {
		reason := domain.StockMovementReason(strings.TrimSpace(part))
		if !reason.IsValid() {
			return nil, errors.New("reason invalid")
		}
		reasons = append(reasons, reason)
	}
	return reasons, nil
}

// periodFromQuery citește from și to (inclusiv) și întoarce [from, to+1 zi).
func periodFromQuery(c *gin.Context) (*time.Time, *time.Time, error) {
	var from, to *time.Time
	if raw := c.Query("from"); raw != "" {
		parsed, err := time.ParseInLocation("2006-01-02", raw, time.UTC)
		if err != nil {
			return nil, nil, errors.New("from invalid (YYYY-MM-DD)")
		}
		from = &parsed
	}
	if raw := c.Query("to"); raw != "" {
		parsed, err := time.ParseInLocation("2006-01-02", raw, time.UTC)
		if err != nil {
			return nil, nil, errors.New("to invalid (YYYY-MM-DD)")
		}
		exclusive := parsed.AddDate(0, 0, 1)
		to = &exclusive
	}
	return from, to, nil
}

// List returnează jurnalul mișcărilor de stoc, cele mai recente primele.
// @Summary      Mișcări de stoc
// @Tags         stocks
// @Produce      json
// @Security     BearerAuth
// @Param        resource_id query int false "Filtru resursă"
// @Param        resource_ids query string false "Resurse, id-uri separate prin virgulă"
// @Param        field_operation_id query int false "Filtru operațiune pe teren"
// @Param        reason query string false "Motive, separate prin virgulă (purchase, sale, consumption, return, refuel, harvest, inventory)"
// @Param        category query string false "Categoria resursei"
// @Param        operator_id query int false "Operatorul lucrării de la care vine mișcarea"
// @Param        machine_id query int false "Utilajul lucrării de la care vine mișcarea"
// @Param        counterparty query string false "Furnizorul sau clientul (exact)"
// @Param        actor_id query int false "Cine a înregistrat mișcarea"
// @Param        from query string false "Data operațiunii de la (YYYY-MM-DD)"
// @Param        to query string false "Data operațiunii până la (YYYY-MM-DD, inclusiv)"
// @Param        limit query int false "Număr maxim (implicit 200, maxim 500)"
// @Param        page query int false "Pagina (de la 1); fără ea, ultimele `limit` mișcări ca tablou"
// @Param        page_size query int false "Rânduri pe pagină (implicit 25, maxim 200)"
// @Success      200 {object} object{items=[]domain.StockMovement,total=int,page=int,page_size=int} "Cu page: pagina; fără page: tabloul domain.StockMovement"
// @Failure      400 {object} object{error=string}
// @Failure      500 {object} object{error=string}
// @Router       /stock-movements [get]
func (h *StockMovementHandler) List(c *gin.Context) {
	page, err := pageRequest(c)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	filter, err := stockMovementFilterFromQuery(c)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if limit, err := optionalInt64Query(c.Query("limit")); err == nil && limit > 0 {
		filter.Limit = int(limit)
	}

	if page == nil {
		items, err := h.service.List(filter)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		respondList(c, items, len(items), nil)
		return
	}
	items, total, err := h.service.ListPage(filter, page)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	respondList(c, items, total, page)
}

// Summary adună mișcările care trec de filtre (aceleași ca la listă), pentru totalurile de sub tabel.
// @Summary      Totalurile mișcărilor de stoc
// @Tags         stocks
// @Produce      json
// @Security     BearerAuth
// @Param        resource_ids query string false "Resurse, id-uri separate prin virgulă"
// @Param        reason query string false "Motive, separate prin virgulă"
// @Param        category query string false "Categoria resursei"
// @Param        operator_id query int false "Operatorul lucrării"
// @Param        machine_id query int false "Utilajul lucrării"
// @Param        counterparty query string false "Furnizorul sau clientul"
// @Param        actor_id query int false "Cine a înregistrat mișcarea"
// @Param        from query string false "Data operațiunii de la (YYYY-MM-DD)"
// @Param        to query string false "Data operațiunii până la (YYYY-MM-DD, inclusiv)"
// @Success      200 {object} domain.StockMovementSummary
// @Failure      400 {object} object{error=string}
// @Router       /stock-movements/summary [get]
func (h *StockMovementHandler) Summary(c *gin.Context) {
	filter, err := stockMovementFilterFromQuery(c)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	summary, err := h.service.Summary(filter)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, summary)
}

// FilterOptions întoarce furnizorii sau clienții și autorii folosiți deja.
// @Summary      Opțiunile filtrelor de mișcări
// @Tags         stocks
// @Produce      json
// @Security     BearerAuth
// @Param        reason query string false "Motive, separate prin virgulă (ex. purchase pentru furnizori)"
// @Success      200 {object} domain.StockMovementFilterOptions
// @Failure      400 {object} object{error=string}
// @Router       /stock-movements/filter-options [get]
func (h *StockMovementHandler) FilterOptions(c *gin.Context) {
	reasons, err := reasonsFromQuery(c.Query("reason"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	options, err := h.service.FilterOptions(reasons)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, options)
}

// History întoarce evoluția stocului și a prețului mediu al unei resurse, pentru grafice.
// @Summary      Evoluția stocului unei resurse
// @Tags         stocks
// @Produce      json
// @Security     BearerAuth
// @Param        id path int true "ID-ul resursei"
// @Param        from query string false "De la (YYYY-MM-DD)"
// @Param        to query string false "Până la (YYYY-MM-DD, inclusiv)"
// @Success      200 {object} domain.StockHistory
// @Failure      400 {object} object{error=string}
// @Router       /resources/{id}/history [get]
func (h *StockMovementHandler) History(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid resource id"})
		return
	}
	from, to, err := periodFromQuery(c)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	history, err := h.service.History(id, from, to)
	if err != nil {
		respondStockMovementError(c, err)
		return
	}
	c.JSON(http.StatusOK, history)
}

// Create înregistrează o mișcare manuală de stoc: achiziție, vânzare, consum, recoltă sau inventar.
// Achiziția recalculează prețul mediu ponderat al resursei; ieșirile se evaluează la prețul mediu.
// @Summary      Înregistrare mișcare de stoc
// @Tags         stocks
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        payload body createStockMovementRequest true "Mișcarea de stoc"
// @Success      201 {object} domain.StockMovement
// @Failure      400 {object} object{error=string}
// @Failure      404 {object} object{error=string}
// @Failure      500 {object} object{error=string}
// @Router       /stock-movements [post]
func (h *StockMovementHandler) Create(c *gin.Context) {
	var req createStockMovementRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	result, err := h.service.Create(domain.StockMovementInput{
		ResourceID:       req.ResourceID,
		Reason:           domain.StockMovementReason(req.Reason),
		FieldOperationID: req.FieldOperationID,
		FieldCropID:      req.FieldCropID,
		Quantity:         req.Quantity,
		UnitPrice:        req.UnitPrice,
		OperationDate:    req.OperationDate,
		Counterparty:     req.Counterparty,
		DocumentNumber:   req.DocumentNumber,
		Notes:            req.Notes,
		ActorID:          currentActorID(c),
	})
	if err != nil {
		respondStockMovementError(c, err)
		return
	}
	c.JSON(http.StatusCreated, result.Movement)
	h.afterMovement(c, result, "movement")
}

// CreateBatch înregistrează un document cu mai multe produse într-o singură tranzacție.
// @Summary      Document cu mai multe produse
// @Description  Achiziție sau vânzare cu mai multe linii; data, partenerul și numărul documentului sunt comune. Ori intră toate liniile, ori niciuna.
// @Tags         stocks
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        payload body createStockBatchRequest true "Documentul"
// @Success      201 {object} object{items=[]domain.StockMovement}
// @Failure      400 {object} object{error=string}
// @Failure      404 {object} object{error=string}
// @Router       /stock-movements/batch [post]
func (h *StockMovementHandler) CreateBatch(c *gin.Context) {
	var req createStockBatchRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	lines := make([]domain.StockMovementBatchLine, len(req.Lines))
	for i, line := range req.Lines {
		lines[i] = domain.StockMovementBatchLine{
			ResourceID: line.ResourceID,
			Quantity:   line.Quantity,
			UnitPrice:  line.UnitPrice,
			Notes:      line.Notes,
		}
	}
	results, err := h.service.CreateBatch(domain.StockMovementBatchInput{
		Reason:         domain.StockMovementReason(req.Reason),
		OperationDate:  req.OperationDate,
		Counterparty:   req.Counterparty,
		DocumentNumber: req.DocumentNumber,
		Notes:          req.Notes,
		ActorID:        currentActorID(c),
		Lines:          lines,
	})
	if err != nil {
		respondStockMovementError(c, err)
		return
	}
	items := make([]*domain.StockMovement, len(results))
	for i, result := range results {
		items[i] = result.Movement
	}
	c.JSON(http.StatusCreated, gin.H{"items": items})
	for _, result := range results {
		h.afterMovement(c, result, "movement")
	}
}

// Reverse anulează o achiziție sau o vânzare printr-o mișcare inversă.
// @Summary      Anulare achiziție sau vânzare
// @Description  Creează mișcarea inversă, cu aceleași date de document; originalul rămâne neschimbat. O mișcare se anulează o singură dată.
// @Tags         stocks
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        id path int true "ID-ul mișcării anulate"
// @Param        payload body reverseStockMovementRequest false "Motivul anulării"
// @Success      201 {object} domain.StockMovement
// @Failure      400 {object} object{error=string}
// @Failure      404 {object} object{error=string}
// @Failure      500 {object} object{error=string}
// @Router       /stock-movements/{id}/reverse [post]
func (h *StockMovementHandler) Reverse(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "id invalid"})
		return
	}
	var req reverseStockMovementRequest
	if c.Request.ContentLength > 0 {
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
	}
	result, err := h.service.Reverse(id, req.Notes, currentActorID(c))
	if err != nil {
		respondStockMovementError(c, err)
		return
	}
	c.JSON(http.StatusCreated, result.Movement)
	h.afterMovement(c, result, "reverse")
}

func respondStockMovementError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, usecase.ErrResourceNotFound), errors.Is(err, usecase.ErrStockMovementNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
	case errors.Is(err, usecase.ErrInvalidStockMovement):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
	}
}

// afterMovement scrie în jurnal mișcarea și anunță stocul ajuns sub minim.
func (h *StockMovementHandler) afterMovement(c *gin.Context, result *usecase.StockMovementResult, action string) {
	movement := result.Movement
	if h.audit != nil {
		changes := map[string]interface{}{
			"movement_type":      string(movement.MovementType),
			"reason":             string(movement.Reason),
			"quantity_delta":     movement.QuantityDelta,
			"resulting_quantity": movement.ResultingQuantity,
			"notes":              movement.Notes,
		}
		if movement.DocumentUnitPrice != nil {
			changes["document_unit_price"] = *movement.DocumentUnitPrice
		}
		if movement.ResultingAveragePrice != nil {
			changes["average_price"] = *movement.ResultingAveragePrice
		}
		if movement.ReversalOfID != nil {
			changes["reversal_of_id"] = *movement.ReversalOfID
		}
		h.audit.Log("stock", auditID(movement.ResourceID), action, currentActorID(c), changes)
	}
	emitStockLow(h.notif, result)
}

// emitStockLow anunță adminul și managerul când o ieșire aduce stocul la minim sau sub el.
func emitStockLow(notif *usecase.NotificationService, result *usecase.StockMovementResult) {
	movement := result.Movement
	if notif == nil || !result.BelowMinimum || movement.MovementType == domain.StockMovementIn {
		return
	}
	notif.Emit(
		domain.NotifStockLow,
		"Stoc scăzut",
		fmt.Sprintf("Stocul „%s” a atins nivelul minim (%.2f / %.2f) după o mișcare de stoc", movement.ResourceName, movement.ResultingQuantity, result.Minimum),
		"stock", strconv.FormatInt(movement.ResourceID, 10),
	)
}
