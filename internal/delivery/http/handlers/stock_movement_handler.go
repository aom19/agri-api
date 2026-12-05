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

type reverseStockMovementRequest struct {
	Notes string `json:"notes"`
}

// List returnează istoricul mișcărilor de stoc.
// @Summary      Mișcări de stoc
// @Tags         stocks
// @Produce      json
// @Security     BearerAuth
// @Param        resource_id query int false "Filtru resursă"
// @Param        field_operation_id query int false "Filtru operațiune pe teren"
// @Param        reason query string false "Motive, separate prin virgulă (purchase, sale, consumption, return, refuel, harvest, inventory)"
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
	filter := domain.StockMovementFilter{}
	if filter.ResourceID, err = optionalInt64Query(c.Query("resource_id")); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "resource_id invalid"})
		return
	}
	if filter.FieldOperationID, err = optionalInt64Query(c.Query("field_operation_id")); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "field_operation_id invalid"})
		return
	}
	if raw := strings.TrimSpace(c.Query("reason")); raw != "" {
		for _, part := range strings.Split(raw, ",") {
			reason := domain.StockMovementReason(strings.TrimSpace(part))
			if !reason.IsValid() {
				c.JSON(http.StatusBadRequest, gin.H{"error": "reason invalid"})
				return
			}
			filter.Reasons = append(filter.Reasons, reason)
		}
	}
	if limit, err := optionalInt64Query(c.Query("limit")); err == nil && limit > 0 {
		filter.Limit = int(limit)
	}
	if raw := c.Query("from"); raw != "" {
		parsed, err := time.ParseInLocation("2006-01-02", raw, time.UTC)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "from invalid (YYYY-MM-DD)"})
			return
		}
		filter.From = &parsed
	}
	if raw := c.Query("to"); raw != "" {
		parsed, err := time.ParseInLocation("2006-01-02", raw, time.UTC)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "to invalid (YYYY-MM-DD)"})
			return
		}
		exclusive := parsed.AddDate(0, 0, 1)
		filter.To = &exclusive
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
	if h.notif != nil && result.BelowMinimum && movement.MovementType != domain.StockMovementIn {
		h.notif.Emit(
			domain.NotifStockLow,
			"Stoc scăzut",
			fmt.Sprintf("Stocul „%s” a atins nivelul minim (%.2f / %.2f) după o mișcare de stoc", movement.ResourceName, movement.ResultingQuantity, result.Minimum),
			"stock", strconv.FormatInt(movement.ResourceID, 10),
		)
	}
}
