package handlers

import (
	"agri-api/internal/repository"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"agri-api/internal/domain"
	"agri-api/internal/usecase"

	"github.com/gin-gonic/gin"
)

type MachineHandler struct {
	service *usecase.MachineService
	audit   *usecase.AuditService
	notif   *usecase.NotificationService
}

func NewMachineHandler(service *usecase.MachineService, opts ...func(*MachineHandler)) *MachineHandler {
	h := &MachineHandler{service: service}
	for _, o := range opts {
		o(h)
	}
	return h
}

func WithMachineAudit(a *usecase.AuditService) func(*MachineHandler) {
	return func(h *MachineHandler) { h.audit = a }
}

func WithMachineNotif(n *usecase.NotificationService) func(*MachineHandler) {
	return func(h *MachineHandler) { h.notif = n }
}

type CreateMachineRequest struct {
	Name               string             `json:"name" binding:"required"`
	Code               string             `json:"code" binding:"required"`
	Type               domain.MachineType `json:"type" binding:"required"`
	Brand              string             `json:"brand"`
	Model              string             `json:"model"`
	Year               *int               `json:"year"`
	RegistrationNumber string             `json:"registration_number"`
	FuelType           *domain.FuelType   `json:"fuel_type"`
	// Status: lipsă = activă.
	Status       domain.AssetStatus `json:"status"`
	Notes        string             `json:"notes"`
	WorkingHours *float64           `json:"working_hours"`
	// HourlyRate: lei pe oră de lucru, fără motorină (T77); lipsă = fără cost de utilaj.
	HourlyRate *float64 `json:"hourly_rate" binding:"omitempty,gte=0,lte=10000"`
}
type UpdateMachineRequest struct {
	Name               string             `json:"name" binding:"required"`
	Code               string             `json:"code" binding:"required"`
	Type               domain.MachineType `json:"type" binding:"required"`
	Brand              string             `json:"brand"`
	Model              string             `json:"model"`
	Year               *int               `json:"year"`
	RegistrationNumber string             `json:"registration_number"`
	FuelType           *domain.FuelType   `json:"fuel_type"`
	Status             domain.AssetStatus `json:"status" binding:"required"`
	Notes              string             `json:"notes"`
	WorkingHours       *float64           `json:"working_hours"`
	// HourlyRate: lei pe oră de lucru, fără motorină (T77); lipsă = fără cost de utilaj.
	HourlyRate *float64 `json:"hourly_rate" binding:"omitempty,gte=0,lte=10000"`
}

// Create creează o mașină nouă
// @Summary      Creare mașină
// @Tags         machines
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        body body CreateMachineRequest true "Date mașină"
// @Success      201 {object} domain.Machine
// @Failure      400 {object} object{error=string}
// @Router       /machines [post]
func (h *MachineHandler) Create(c *gin.Context) {
	var req CreateMachineRequest

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	machine, err := h.service.CreateMachine(&domain.Machine{
		Name:               req.Name,
		Code:               req.Code,
		Type:               req.Type,
		Brand:              req.Brand,
		Model:              req.Model,
		Year:               req.Year,
		RegistrationNumber: req.RegistrationNumber,
		FuelType:           req.FuelType,
		Status:             req.Status,
		Notes:              req.Notes,
		HourlyRate:         req.HourlyRate,
	})
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, machine)
}

// GetAll returnează toate mașinile
// @Summary      Listare mașini
// @Tags         machines
// @Produce      json
// @Security     BearerAuth
// @Param        q query string false "Căutare text"
// @Param        page query int false "Pagina (de la 1); fără ea, lista întreagă ca tablou"
// @Param        page_size query int false "Rânduri pe pagină (implicit 25, maxim 200)"
// @Success      200 {object} object{items=[]domain.Machine,total=int,page=int,page_size=int} "Cu page: pagina; fără page: tabloul domain.Machine"
// @Failure      400 {object} object{error=string}
// @Router       /machines [get]
func (h *MachineHandler) GetAll(c *gin.Context) {
	filter, page, ok := listRequest(c)
	if !ok {
		return
	}
	machines, total, err := h.service.ListMachines(filter, page)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	respondList(c, machines, total, page)
}

// GetByID returnează o mașină după ID
// @Summary      Obținere mașină
// @Tags         machines
// @Produce      json
// @Security     BearerAuth
// @Param        id path int true "ID mașină"
// @Success      200 {object} domain.Machine
// @Failure      404 {object} object{error=string}
// @Router       /machines/{id} [get]
func (h *MachineHandler) GetByID(c *gin.Context) {
	id := c.Param("id")
	machineID, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid machine ID"})
		return
	}
	machine, err := h.service.GetMachineByID(machineID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if machine == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Machine not found"})
		return
	}
	c.JSON(http.StatusOK, machine)
}

// Update actualizează o mașină
// @Summary      Actualizare mașină
// @Tags         machines
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        id path int true "ID mașină"
// @Param        body body UpdateMachineRequest true "Date actualizare"
// @Success      200 {object} domain.Machine
// @Failure      400 {object} object{error=string}
// @Failure      404 {object} object{error=string}
// @Router       /machines/{id} [patch]
func (h *MachineHandler) Update(c *gin.Context) {
	id := c.Param("id")
	machineID, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid machine ID"})
		return
	}
	machine, err := h.service.GetMachineByID(machineID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if machine == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Machine not found"})
		return
	}

	var req UpdateMachineRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	updatedMachine, err := h.service.UpdateMachine(machineID, &domain.Machine{
		Name:               req.Name,
		Code:               req.Code,
		Type:               req.Type,
		Brand:              req.Brand,
		Model:              req.Model,
		Year:               req.Year,
		RegistrationNumber: req.RegistrationNumber,
		FuelType:           req.FuelType,
		Status:             req.Status,
		Notes:              req.Notes,
		HourlyRate:         req.HourlyRate,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update machine"})
		return
	}
	c.JSON(http.StatusOK, updatedMachine)

	if h.audit != nil {
		h.audit.Log("machine", id, "update", currentActorID(c), map[string]interface{}{
			"old_status": string(machine.Status),
			"status":     string(req.Status),
		})
	}
	if h.notif != nil && machine.Status != req.Status && req.Status != domain.AssetStatusActive {
		h.notif.Emit(
			domain.NotifAssetUnavailable,
			fmt.Sprintf("Mașină %s", req.Status),
			fmt.Sprintf("%s a trecut în %s", updatedMachine.Name, req.Status),
			"machine", id,
		)
	}
}

// Delete șterge o mașină
// @Summary      Ștergere mașină
// @Tags         machines
// @Produce      json
// @Security     BearerAuth
// @Param        id path int true "ID mașină"
// @Success      200 {object} object{message=string}
// @Failure      409 {object} object{error=string} "folosită în lucrări planificate sau în lucru"
// @Failure      500 {object} object{error=string}
// @Router       /machines/{id} [delete]
func (h *MachineHandler) Delete(c *gin.Context) {
	id := c.Param("id")
	machineID, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid machine ID"})
		return
	}
	// citită înainte: după ștergere nu mai apare în listă
	machine, readErr := h.service.GetMachineByID(machineID)
	err = h.service.DeleteMachine(machineID)
	if err != nil {
		var inUse *repository.InUseError
		if errors.As(err, &inUse) {
			c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete machine"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Machine deleted successfully"})

	// o mașină inexistentă sau deja ștearsă primește tot 200, dar nu s-a șters nimic (T114)
	if h.audit == nil || (readErr == nil && machine == nil) {
		return
	}
	var details map[string]interface{}
	if machine != nil {
		details = map[string]interface{}{"name": machine.Name, "code": machine.Code}
	}
	h.audit.Log("machine", auditID(machineID), "delete", currentActorID(c), details)
}
