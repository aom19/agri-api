package handlers

import (
	"errors"
	"net/http"
	"strconv"

	"agri-api/internal/domain"
	"agri-api/internal/usecase"

	"github.com/gin-gonic/gin"
)

// OperationPackageHandler: pachetele de lucrări (T58).
type OperationPackageHandler struct {
	service *usecase.OperationPackageService
	audit   *usecase.AuditService
}

func NewOperationPackageHandler(service *usecase.OperationPackageService, audit *usecase.AuditService) *OperationPackageHandler {
	return &OperationPackageHandler{service: service, audit: audit}
}

type operationPackageStepRequest struct {
	TemplateID int64 `json:"template_id"`
	OffsetDays int   `json:"offset_days"`
}

type operationPackageRequest struct {
	Name        string                        `json:"name"`
	Description string                        `json:"description"`
	Steps       []operationPackageStepRequest `json:"steps"`
}

func (req operationPackageRequest) toDomain() *domain.OperationPackage {
	steps := make([]domain.OperationPackageStep, 0, len(req.Steps))
	for _, step := range req.Steps {
		steps = append(steps, domain.OperationPackageStep{TemplateID: step.TemplateID, OffsetDays: step.OffsetDays})
	}
	return &domain.OperationPackage{Name: req.Name, Description: req.Description, Steps: steps}
}

func respondOperationPackageError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, usecase.ErrOperationPackageNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
	case errors.Is(err, usecase.ErrOperationPackageInvalid):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	case errors.Is(err, usecase.ErrOperationPackageNameUsed):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Pachetul de lucrări nu a putut fi salvat"})
	}
}

func packageIDParam(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "id invalid"})
		return 0, false
	}
	return id, true
}

func (h *OperationPackageHandler) log(c *gin.Context, id int64, action string, details map[string]interface{}) {
	if h.audit != nil {
		h.audit.Log("operation_package", strconv.FormatInt(id, 10), action, currentActorID(c), details)
	}
}

// List întoarce pachetele de lucrări, după nume, cu lucrările în ordine.
// @Summary      Pachete de lucrări
// @Tags         operation-packages
// @Produce      json
// @Security     BearerAuth
// @Success      200 {array} domain.OperationPackage
// @Router       /operation-packages [get]
func (h *OperationPackageHandler) List(c *gin.Context) {
	items, err := h.service.List()
	if err != nil {
		respondOperationPackageError(c, err)
		return
	}
	c.JSON(http.StatusOK, items)
}

// Get întoarce un pachet de lucrări.
// @Summary      Pachet de lucrări
// @Tags         operation-packages
// @Produce      json
// @Security     BearerAuth
// @Param        id path int true "ID pachet"
// @Success      200 {object} domain.OperationPackage
// @Failure      404 {object} object{error=string}
// @Router       /operation-packages/{id} [get]
func (h *OperationPackageHandler) Get(c *gin.Context) {
	id, ok := packageIDParam(c)
	if !ok {
		return
	}
	item, err := h.service.Get(id)
	if err != nil {
		respondOperationPackageError(c, err)
		return
	}
	c.JSON(http.StatusOK, item)
}

// Create salvează un pachet nou.
// @Summary      Pachet de lucrări nou
// @Description  O listă ordonată de 1–12 template-uri, fiecare cu ziua de început față de prima lucrare (0–365, în ordine).
// @Tags         operation-packages
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        payload body operationPackageRequest true "Pachetul"
// @Success      201 {object} domain.OperationPackage
// @Failure      400 {object} object{error=string}
// @Failure      409 {object} object{error=string}
// @Router       /operation-packages [post]
func (h *OperationPackageHandler) Create(c *gin.Context) {
	var req operationPackageRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	item, err := h.service.Create(req.toDomain())
	if err != nil {
		respondOperationPackageError(c, err)
		return
	}
	c.JSON(http.StatusCreated, item)
	h.log(c, item.ID, "create", map[string]interface{}{"name": item.Name, "steps": len(item.Steps)})
}

// Update înlocuiește numele, descrierea și lucrările pachetului.
// @Summary      Modifică pachetul de lucrări
// @Tags         operation-packages
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        id path int true "ID pachet"
// @Param        payload body operationPackageRequest true "Pachetul"
// @Success      200 {object} domain.OperationPackage
// @Failure      400 {object} object{error=string}
// @Failure      404 {object} object{error=string}
// @Failure      409 {object} object{error=string}
// @Router       /operation-packages/{id} [patch]
func (h *OperationPackageHandler) Update(c *gin.Context) {
	id, ok := packageIDParam(c)
	if !ok {
		return
	}
	var req operationPackageRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	item, err := h.service.Update(id, req.toDomain())
	if err != nil {
		respondOperationPackageError(c, err)
		return
	}
	c.JSON(http.StatusOK, item)
	h.log(c, id, "update", map[string]interface{}{"name": item.Name, "steps": len(item.Steps)})
}

// Delete șterge pachetul; lucrările create din el rămân.
// @Summary      Șterge pachetul de lucrări
// @Tags         operation-packages
// @Security     BearerAuth
// @Param        id path int true "ID pachet"
// @Success      204
// @Failure      404 {object} object{error=string}
// @Router       /operation-packages/{id} [delete]
func (h *OperationPackageHandler) Delete(c *gin.Context) {
	id, ok := packageIDParam(c)
	if !ok {
		return
	}
	if err := h.service.Delete(id); err != nil {
		respondOperationPackageError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
	h.log(c, id, "delete", nil)
}
