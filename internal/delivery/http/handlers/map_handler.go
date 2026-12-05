package handlers

import (
	"errors"
	"net/http"

	"agri-api/internal/usecase"

	"github.com/gin-gonic/gin"
)

// MapHandler servește harta terenurilor (/map): GeoJSON colorat după cultură sau după lucrări.
type MapHandler struct {
	service *usecase.MapService
}

func NewMapHandler(service *usecase.MapService) *MapHandler {
	return &MapHandler{service: service}
}

func respondMap(c *gin.Context, payload interface{}, err error) {
	switch {
	case err == nil:
		c.JSON(http.StatusOK, payload)
	case errors.Is(err, usecase.ErrMapSeasonNotFound), errors.Is(err, usecase.ErrMapFieldNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
	}
}

// GetCrops întoarce terenurile colorate după cultura curentă din sezon.
// @Summary      Harta culturilor
// @Description  GeoJSON FeatureCollection: câte un feature pe teren, cu cultura curentă din sezon, culoarea ei și ultima lucrare. `summary` e legenda.
// @Tags         map
// @Produce      json
// @Security     BearerAuth
// @Param        season_id query int false "Sezon (implicit cel activ sau cel mai recent)"
// @Success      200 {object} domain.MapCropsResponse
// @Failure      400 {object} object{error=string}
// @Failure      404 {object} object{error=string}
// @Router       /map/crops [get]
func (h *MapHandler) GetCrops(c *gin.Context) {
	seasonID, err := optionalInt64Query(c.Query("season_id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "season_id invalid"})
		return
	}
	response, err := h.service.GetCrops(seasonID)
	respondMap(c, response, err)
}

// GetWorks întoarce terenurile colorate după etapa în care se află acum.
// @Summary      Harta lucrărilor
// @Description  GeoJSON FeatureCollection: etapa fiecărui teren = tipul operațiunii în desfășurare sau, altfel, al ultimei finalizate, plus următoarea lucrare planificată. `summary` e legenda, pe tipuri de operațiune.
// @Tags         map
// @Produce      json
// @Security     BearerAuth
// @Success      200 {object} domain.MapWorksResponse
// @Router       /map/works [get]
func (h *MapHandler) GetWorks(c *gin.Context) {
	response, err := h.service.GetWorks()
	respondMap(c, response, err)
}

// GetFieldWorks întoarce ultimele lucrări ale unui teren, cu resursele consumate și costul.
// @Summary      Ultimele lucrări ale unui teren (hartă)
// @Tags         map
// @Produce      json
// @Security     BearerAuth
// @Param        id path string true "ID-ul terenului"
// @Param        limit query int false "Câte lucrări (implicit 10, maxim 50)"
// @Success      200 {object} domain.MapFieldWorksResponse
// @Failure      400 {object} object{error=string}
// @Failure      404 {object} object{error=string}
// @Router       /map/fields/{id}/works [get]
func (h *MapHandler) GetFieldWorks(c *gin.Context) {
	limit, err := optionalInt64Query(c.Query("limit"))
	if err != nil || limit < 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "limit invalid"})
		return
	}
	response, err := h.service.GetFieldWorks(c.Param("id"), int(limit))
	respondMap(c, response, err)
}
