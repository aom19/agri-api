package handlers

import (
	"agri-api/internal/domain"
	"agri-api/internal/usecase"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
)

type ResourceHandler struct {
	service *usecase.ResourceService
	audit   *usecase.AuditService
	notif   *usecase.NotificationService
}

func NewResourceHandler(service *usecase.ResourceService, opts ...func(*ResourceHandler)) *ResourceHandler {
	h := &ResourceHandler{service: service}
	for _, o := range opts {
		o(h)
	}
	return h
}

func WithResourceAudit(a *usecase.AuditService) func(*ResourceHandler) {
	return func(h *ResourceHandler) { h.audit = a }
}

func WithResourceNotif(n *usecase.NotificationService) func(*ResourceHandler) {
	return func(h *ResourceHandler) { h.notif = n }
}

// Cererile de creare și editare nu acceptă cantitatea și prețul: stocul se schimbă doar prin
// mișcări, iar prețul mediu se calculează din achiziții. Câmpurile pointer există ca să
// respingem explicit încercările de a le trimite.
type createResourceRequest struct {
	Name            string                  `json:"name" binding:"required"`
	Category        domain.ResourceCategory `json:"category" binding:"required"`
	Unit            string                  `json:"unit" binding:"required"`
	PricePerUnit    *float64                `json:"price_per_unit"`
	Quantity        *float64                `json:"quantity"`
	MinimumQuantity float64                 `json:"minimum_quantity" binding:"gte=0"`
	Notes           string                  `json:"notes"`
}

type updateResourceRequest struct {
	Name            string                  `json:"name" binding:"required"`
	Category        domain.ResourceCategory `json:"category" binding:"required"`
	Unit            string                  `json:"unit" binding:"required"`
	PricePerUnit    *float64                `json:"price_per_unit"`
	Quantity        *float64                `json:"quantity"`
	MinimumQuantity *float64                `json:"minimum_quantity" binding:"required,gte=0"`
	Notes           string                  `json:"notes"`
}

const (
	errResourceQuantityNotEditable = "cantitatea nu se editează direct: înregistrează o achiziție sau un inventar"
	errResourcePriceNotEditable    = "prețul nu se editează: prețul mediu se calculează din achiziții"
)

// rejectStockFields respinge cantitatea și prețul trimise pe resursă.
func rejectStockFields(c *gin.Context, quantity, price *float64) bool {
	switch {
	case quantity != nil:
		c.JSON(http.StatusBadRequest, gin.H{"error": errResourceQuantityNotEditable})
	case price != nil:
		c.JSON(http.StatusBadRequest, gin.H{"error": errResourcePriceNotEditable})
	default:
		return false
	}
	return true
}

// GetAllResources listează resursele; filtrarea se face în SQL.
// @Summary      Resurse
// @Tags         resources
// @Produce      json
// @Security     BearerAuth
// @Param        category query string false "Categoria resursei (fuel, fertilizer, pesticide, seed, water, harvest, other)"
// @Param        q query string false "Text căutat în nume, categorie sau unitate"
// @Param        below_minimum query bool false "Doar resursele cu stocul la sau sub minim (ordonate după cât de jos sunt)"
// @Param        page query int false "Pagina (de la 1); fără ea, lista întreagă ca tablou"
// @Param        page_size query int false "Rânduri pe pagină (implicit 25, maxim 200)"
// @Success      200 {object} object{items=[]domain.Resource,total=int,page=int,page_size=int} "Cu page: pagina; fără page: tabloul domain.Resource"
// @Failure      400 {object} object{error=string}
// @Router       /resources [get]
func (h *ResourceHandler) GetAllResources(c *gin.Context) {
	page, err := pageRequest(c)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	items, total, err := h.service.ListResourcesPage(resourceFilterFromQuery(c), page)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	respondList(c, items, total, page)
}

// GetResourceCategoryCounts numără resursele pe categorie (pentru butoanele de filtrare).
// @Summary      Resurse pe categorii
// @Tags         resources
// @Produce      json
// @Security     BearerAuth
// @Success      200 {object} domain.CategoryCounts
// @Router       /resources/category-counts [get]
func (h *ResourceHandler) GetResourceCategoryCounts(c *gin.Context) {
	counts, err := h.service.ResourceCategoryCounts()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, counts)
}

// resourceFilterFromQuery citește criteriile de listare din query string.
func resourceFilterFromQuery(c *gin.Context) domain.ResourceFilter {
	return domain.ResourceFilter{
		Category:     c.Query("category"),
		Query:        c.Query("q"),
		BelowMinimum: c.Query("below_minimum") == "true",
	}
}

// GetStockSummary dă cifrele paginii Stocuri: valoarea stocului la prețul mediu, câte resurse
// sunt sub minim, valoarea materialelor date la lucrări în curs și achizițiile lunii curente.
// @Summary      Rezumatul stocurilor
// @Tags         resources
// @Produce      json
// @Security     BearerAuth
// @Success      200 {object} domain.StockSummary
// @Router       /resources/summary [get]
func (h *ResourceHandler) GetStockSummary(c *gin.Context) {
	summary, err := h.service.StockSummary()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, summary)
}

func (h *ResourceHandler) GetResourceByID(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid resource id"})
		return
	}

	item, err := h.service.GetResourceByID(id)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if item == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "resource not found"})
		return
	}

	c.JSON(http.StatusOK, item)
}

func (h *ResourceHandler) CreateResource(c *gin.Context) {
	var req createResourceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if rejectStockFields(c, req.Quantity, req.PricePerUnit) {
		return
	}

	created, err := h.service.CreateResource(&domain.Resource{
		Name:            req.Name,
		Category:        req.Category,
		Unit:            req.Unit,
		MinimumQuantity: req.MinimumQuantity,
		Notes:           req.Notes,
	})
	if err != nil {
		writeResourceError(c, err)
		return
	}

	c.JSON(http.StatusCreated, created)
	auditAndNotify(c, h.audit, h.notif, "resource", auditID(created.ID), "create", "Resursă creată", created.Name, map[string]interface{}{
		"name":             created.Name,
		"category":         created.Category,
		"unit":             created.Unit,
		"minimum_quantity": created.MinimumQuantity,
	})
}

// writeResourceError răspunde la o resursă nesalvată; la un nume ocupat spune și câmpul, ca
// formularul să arate mesajul lângă el (T143).
func writeResourceError(c *gin.Context, err error) {
	var nameTaken *usecase.ResourceNameTakenError
	switch {
	case errors.As(err, &nameTaken):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "field": "name"})
	case errors.Is(err, usecase.ErrResourceNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
	case errors.Is(err, usecase.ErrResourceLocked):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	}
}

func (h *ResourceHandler) UpdateResource(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid resource id"})
		return
	}

	var req updateResourceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if rejectStockFields(c, req.Quantity, req.PricePerUnit) {
		return
	}

	old, _ := h.service.GetResourceByID(id)
	updated, err := h.service.UpdateResource(id, &domain.Resource{
		Name:            req.Name,
		Category:        req.Category,
		Unit:            req.Unit,
		MinimumQuantity: *req.MinimumQuantity,
		Notes:           req.Notes,
	})
	if err != nil {
		writeResourceError(c, err)
		return
	}

	c.JSON(http.StatusOK, updated)
	auditAndNotify(c, h.audit, h.notif, "resource", auditID(updated.ID), "update", "Resursă actualizată", updated.Name, map[string]interface{}{
		"name":             updated.Name,
		"category":         updated.Category,
		"unit":             updated.Unit,
		"minimum_quantity": updated.MinimumQuantity,
	})
	// un prag minim nou poate pune stocul existent sub minim
	minimumRaised := old != nil && updated.MinimumQuantity > old.MinimumQuantity
	if h.notif != nil && minimumRaised && updated.Quantity <= updated.MinimumQuantity {
		h.notif.Emit(
			domain.NotifStockLow,
			"Stoc scăzut",
			fmt.Sprintf("Stocul „%s” a atins nivelul minim (%.2f / %.2f)", updated.Name, updated.Quantity, updated.MinimumQuantity),
			"stock", strconv.FormatInt(updated.ID, 10),
		)
	}
}

func (h *ResourceHandler) DeleteResource(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid resource id"})
		return
	}

	item, _ := h.service.GetResourceByID(id)
	if err := h.service.DeleteResource(id); err != nil {
		if errors.Is(err, usecase.ErrResourceNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	c.Status(http.StatusNoContent)
	name := "resursă"
	if item != nil {
		name = item.Name
	}
	auditAndNotify(c, h.audit, h.notif, "resource", auditID(id), "delete", "Resursă ștearsă", name, nil)
}
