package handlers

import (
	"errors"
	"net/http"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/usecase"

	"github.com/gin-gonic/gin"
)

type RefuelHandler struct {
	service *usecase.RefuelService
	audit   *usecase.AuditService
	notif   *usecase.NotificationService
}

func NewRefuelHandler(service *usecase.RefuelService, audit *usecase.AuditService, notif *usecase.NotificationService) *RefuelHandler {
	return &RefuelHandler{service: service, audit: audit, notif: notif}
}

type createRefuelRequest struct {
	MachineID  int64      `json:"machine_id"`
	ResourceID int64      `json:"resource_id"`
	Liters     float64    `json:"liters"`
	RefueledAt *time.Time `json:"refueled_at"`
	HourMeter  *float64   `json:"hour_meter"`
	Notes      string     `json:"notes"`
}

// correctRefuelRequest: momentul corect al alimentării și citirea de bord (null = fără).
type correctRefuelRequest struct {
	RefueledAt *time.Time `json:"refueled_at" binding:"required"`
	HourMeter  *float64   `json:"hour_meter"`
}

func respondRefuelError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, usecase.ErrRefuelNotFound), errors.Is(err, usecase.ErrResourceNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
	case errors.Is(err, usecase.ErrInvalidRefuel), errors.Is(err, usecase.ErrInvalidStockMovement):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Alimentarea nu a putut fi salvată"})
	}
}

// refuelPeriodFromQuery citește from și to (inclusiv) ca zile din fusul orar al fermei.
func refuelPeriodFromQuery(c *gin.Context) (*time.Time, *time.Time, error) {
	location, err := time.LoadLocation("Europe/Chisinau")
	if err != nil {
		location = time.UTC
	}
	var from, to *time.Time
	if raw := c.Query("from"); raw != "" {
		parsed, err := time.ParseInLocation("2006-01-02", raw, location)
		if err != nil {
			return nil, nil, errors.New("from invalid (YYYY-MM-DD)")
		}
		from = &parsed
	}
	if raw := c.Query("to"); raw != "" {
		parsed, err := time.ParseInLocation("2006-01-02", raw, location)
		if err != nil {
			return nil, nil, errors.New("to invalid (YYYY-MM-DD)")
		}
		exclusive := parsed.AddDate(0, 0, 1)
		to = &exclusive
	}
	return from, to, nil
}

// List întoarce alimentările, cele mai recente primele, cu totalurile celor filtrate.
// @Summary      Alimentări pe utilaj
// @Tags         refuels
// @Produce      json
// @Security     BearerAuth
// @Param        machine_id query int false "Utilaj"
// @Param        resource_id query int false "Combustibil"
// @Param        from query string false "De la (YYYY-MM-DD)"
// @Param        to query string false "Până la, inclusiv (YYYY-MM-DD)"
// @Param        include_cancelled query bool false "Include alimentările anulate"
// @Param        page query int false "Pagina, de la 1"
// @Param        page_size query int false "Rânduri pe pagină"
// @Success      200 {object} domain.RefuelPage
// @Failure      400 {object} object{error=string}
// @Router       /refuels [get]
func (h *RefuelHandler) List(c *gin.Context) {
	page, err := pageRequest(c)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	filter := domain.RefuelFilter{IncludeCancelled: c.Query("include_cancelled") == "true"}
	if filter.MachineID, err = optionalInt64Query(c.Query("machine_id")); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "machine_id invalid"})
		return
	}
	if filter.ResourceID, err = optionalInt64Query(c.Query("resource_id")); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "resource_id invalid"})
		return
	}
	if filter.From, filter.To, err = refuelPeriodFromQuery(c); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	result, err := h.service.List(filter, page)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Alimentările nu au putut fi citite"})
		return
	}
	c.JSON(http.StatusOK, result)
}

// GetByID întoarce o alimentare.
// @Summary      Alimentare
// @Tags         refuels
// @Produce      json
// @Security     BearerAuth
// @Param        id path int true "ID alimentare"
// @Success      200 {object} domain.Refuel
// @Failure      404 {object} object{error=string}
// @Router       /refuels/{id} [get]
func (h *RefuelHandler) GetByID(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	refuel, err := h.service.GetByID(id)
	if err != nil {
		respondRefuelError(c, err)
		return
	}
	c.JSON(http.StatusOK, refuel)
}

// Create înregistrează o alimentare: combustibilul iese imediat din stoc, la prețul mediu.
// @Summary      Alimentare nouă
// @Tags         refuels
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        payload body createRefuelRequest true "Alimentarea"
// @Success      201 {object} domain.Refuel
// @Failure      400 {object} object{error=string}
// @Failure      404 {object} object{error=string}
// @Router       /refuels [post]
func (h *RefuelHandler) Create(c *gin.Context) {
	var req createRefuelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Date invalide"})
		return
	}
	result, err := h.service.Create(domain.RefuelInput{
		MachineID:  req.MachineID,
		ResourceID: req.ResourceID,
		Liters:     req.Liters,
		RefueledAt: req.RefueledAt,
		HourMeter:  req.HourMeter,
		Notes:      req.Notes,
		ActorID:    currentActorID(c),
	})
	if err != nil {
		respondRefuelError(c, err)
		return
	}
	c.JSON(http.StatusCreated, result.Refuel)
	h.after(c, result, "create")
}

// Correct mută alimentarea la momentul corect (T72); litrii lucrărilor se recalculează.
// @Summary      Corectare alimentare
// @Tags         refuels
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        id path int true "ID alimentare"
// @Param        payload body correctRefuelRequest true "Momentul și orele de pe bord"
// @Success      200 {object} domain.Refuel
// @Failure      400 {object} object{error=string}
// @Failure      404 {object} object{error=string}
// @Router       /refuels/{id} [patch]
func (h *RefuelHandler) Correct(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var req correctRefuelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Date invalide"})
		return
	}
	result, err := h.service.Correct(id, domain.RefuelCorrection{
		RefueledAt: *req.RefueledAt,
		HourMeter:  req.HourMeter,
		ActorID:    currentActorID(c),
	})
	if err != nil {
		respondRefuelError(c, err)
		return
	}
	c.JSON(http.StatusOK, result.Refuel)
	h.after(c, result, "correct")
}

// Cancel anulează o alimentare greșită; combustibilul se întoarce în stoc.
// @Summary      Anulare alimentare
// @Tags         refuels
// @Produce      json
// @Security     BearerAuth
// @Param        id path int true "ID alimentare"
// @Success      200 {object} domain.Refuel
// @Failure      400 {object} object{error=string}
// @Failure      404 {object} object{error=string}
// @Router       /refuels/{id}/cancel [post]
func (h *RefuelHandler) Cancel(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	result, err := h.service.Cancel(id, currentActorID(c))
	if err != nil {
		respondRefuelError(c, err)
		return
	}
	c.JSON(http.StatusOK, result.Refuel)
	h.after(c, result, "cancel")
}

func (h *RefuelHandler) after(c *gin.Context, result *usecase.RefuelResult, action string) {
	refuel := result.Refuel
	if h.audit != nil {
		h.audit.Log("refuel", auditID(refuel.ID), action, currentActorID(c), map[string]interface{}{
			"machine_id":  refuel.MachineID,
			"machine":     refuel.MachineName,
			"resource_id": refuel.ResourceID,
			"liters":      refuel.Liters,
			"refueled_at": refuel.RefueledAt,
			"hour_meter":  refuel.HourMeter,
		})
	}
	if result.Movement != nil {
		emitStockLow(h.notif, result.Movement)
	}
}
