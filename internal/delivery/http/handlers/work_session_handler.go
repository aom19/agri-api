package handlers

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"agri-api/internal/usecase"

	"github.com/gin-gonic/gin"
)

// WorkSessionHandler expune zilele de lucru ale lucrărilor (T60).
type WorkSessionHandler struct {
	service *usecase.WorkSessionService
	audit   *usecase.AuditService
}

func NewWorkSessionHandler(service *usecase.WorkSessionService, audit *usecase.AuditService) *WorkSessionHandler {
	return &WorkSessionHandler{service: service, audit: audit}
}

type stopWorkRequest struct {
	ProgressPercent *int `json:"progress_percent"`
	// EndedAt: momentul real al apăsării, când telefonul a trimis-o după ce a revenit semnalul (T71).
	EndedAt *time.Time `json:"ended_at"`
}

type reviewSessionRequest struct {
	StartedAt time.Time `json:"started_at"`
	EndedAt   time.Time `json:"ended_at"`
}

// addSessionRequest: o zi de lucru trecută, cu progresul opțional (0–99%).
type addSessionRequest struct {
	StartedAt       time.Time `json:"started_at"`
	EndedAt         time.Time `json:"ended_at"`
	ProgressPercent *int      `json:"progress_percent"`
}

func respondWorkSessionError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, usecase.ErrInvalidWorkSession):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	case errors.Is(err, usecase.ErrWorkSessionNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
	case errors.Is(err, usecase.ErrFieldOperationNotFound), errors.Is(err, usecase.ErrFieldOperationNotMainCrew):
		c.JSON(fieldOperationErrorStatus(err), gin.H{"error": err.Error()})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Ziua de lucru nu a putut fi salvată"})
	}
}

// assignedUser este operatorul care face cererea; nil pentru manager și admin.
func assignedUser(c *gin.Context) (*int64, bool) {
	if !isOperatorRequest(c) {
		return nil, true
	}
	userID, ok := currentUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "missing or invalid token"})
		return nil, false
	}
	return &userID, true
}

// Stop închide ziua de lucru cu progresul lucrării („Opresc pentru azi”); lucrarea rămâne în lucru.
// @Summary      Opresc pentru azi
// @Tags         field-operations
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        id path int true "ID lucrare"
// @Param        payload body stopWorkRequest true "Cât e gata din lucrare (0–99%)"
// @Success      200 {object} dto.FieldOperationResponse
// @Failure      400 {object} object{error=string}
// @Failure      403 {object} object{error=string}
// @Router       /field-operations/{id}/stop [post]
func (h *WorkSessionHandler) Stop(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var req stopWorkRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.ProgressPercent == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Alege cât e gata din lucrare"})
		return
	}
	user, ok := assignedUser(c)
	if !ok {
		return
	}
	item, err := h.service.StopAt(id, *req.ProgressPercent, req.EndedAt, currentActorID(c), user)
	if err != nil {
		respondWorkSessionError(c, err)
		return
	}
	c.JSON(http.StatusOK, item)
	if h.audit != nil {
		h.audit.Log("field_operation", strconv.FormatInt(id, 10), "stop_for_today", currentActorID(c), map[string]interface{}{
			"progress_percent": *req.ProgressPercent,
		})
	}
}

// List întoarce zilele de lucru ale lucrării.
// @Summary      Zilele de lucru ale lucrării
// @Tags         field-operations
// @Produce      json
// @Security     BearerAuth
// @Param        id path int true "ID lucrare"
// @Success      200 {array} domain.WorkSession
// @Failure      404 {object} object{error=string}
// @Router       /field-operations/{id}/sessions [get]
func (h *WorkSessionHandler) List(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	user, ok := assignedUser(c)
	if !ok {
		return
	}
	sessions, err := h.service.List(id, user)
	if err != nil {
		respondWorkSessionError(c, err)
		return
	}
	c.JSON(http.StatusOK, sessions)
}

// Add adaugă o zi de lucru trecută (T72): managerul introduce zilele în urmă.
// @Summary      Adăugare zi de lucru trecută
// @Tags         field-operations
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        id path int true "ID lucrare"
// @Param        payload body addSessionRequest true "Începutul, sfârșitul și progresul"
// @Success      201 {object} domain.WorkSession
// @Failure      400 {object} object{error=string}
// @Failure      404 {object} object{error=string}
// @Router       /field-operations/{id}/sessions [post]
func (h *WorkSessionHandler) Add(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var req addSessionRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.StartedAt.IsZero() || req.EndedAt.IsZero() {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Completează începutul și sfârșitul"})
		return
	}
	session, err := h.service.AddDay(id, req.StartedAt, req.EndedAt, req.ProgressPercent, currentActorID(c))
	if err != nil {
		respondWorkSessionError(c, err)
		return
	}
	c.JSON(http.StatusCreated, session)
	if h.audit != nil {
		h.audit.Log("field_operation", strconv.FormatInt(id, 10), "session_added", currentActorID(c), map[string]interface{}{
			"session_id":       session.ID,
			"started_at":       req.StartedAt,
			"ended_at":         req.EndedAt,
			"progress_percent": req.ProgressPercent,
		})
	}
}

// Review corectează orele unei zile de lucru și o scoate din „de verificat”.
// @Summary      Corectare zi de lucru
// @Tags         field-operations
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        id path int true "ID lucrare"
// @Param        sessionId path int true "ID zi de lucru"
// @Param        payload body reviewSessionRequest true "Începutul și sfârșitul corecte"
// @Success      200 {object} domain.WorkSession
// @Failure      400 {object} object{error=string}
// @Failure      404 {object} object{error=string}
// @Router       /field-operations/{id}/sessions/{sessionId} [patch]
func (h *WorkSessionHandler) Review(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	sessionID, err := strconv.ParseInt(c.Param("sessionId"), 10, 64)
	if err != nil || sessionID <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid session id"})
		return
	}
	var req reviewSessionRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.StartedAt.IsZero() || req.EndedAt.IsZero() {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Completează începutul și sfârșitul"})
		return
	}
	session, err := h.service.Review(id, sessionID, req.StartedAt, req.EndedAt)
	if err != nil {
		respondWorkSessionError(c, err)
		return
	}
	c.JSON(http.StatusOK, session)
	if h.audit != nil {
		h.audit.Log("field_operation", strconv.FormatInt(id, 10), "session_reviewed", currentActorID(c), map[string]interface{}{
			"session_id": sessionID,
			"started_at": req.StartedAt,
			"ended_at":   req.EndedAt,
		})
	}
}
