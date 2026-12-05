package handlers

import (
	"errors"
	"net/http"

	"agri-api/internal/domain"
	"agri-api/internal/usecase"

	"github.com/gin-gonic/gin"
)

type SettingsHandler struct {
	service *usecase.SettingsService
	weather *usecase.WeatherService
	audit   *usecase.AuditService
}

func NewSettingsHandler(service *usecase.SettingsService, weather *usecase.WeatherService, audit *usecase.AuditService) *SettingsHandler {
	return &SettingsHandler{service: service, weather: weather, audit: audit}
}

// Get întoarce setările fermei și locațiile efective pentru vreme și hartă.
// @Summary      Setările fermei
// @Tags         settings
// @Produce      json
// @Security     BearerAuth
// @Success      200 {object} domain.FarmSettings
// @Router       /settings [get]
func (h *SettingsHandler) Get(c *gin.Context) {
	settings, err := h.service.Get()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Setările nu au putut fi citite"})
		return
	}
	c.JSON(http.StatusOK, settings)
}

// Update înlocuiește setările fermei. Coordonatele lăsate goale înseamnă „centrul terenurilor”.
// @Summary      Modificare setări fermă
// @Tags         settings
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        body body domain.FarmSettingsInput true "Setări"
// @Success      200 {object} domain.FarmSettings
// @Failure      400 {object} object{error=string}
// @Router       /settings [put]
func (h *SettingsHandler) Update(c *gin.Context) {
	var input domain.FarmSettingsInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Date invalide"})
		return
	}
	settings, err := h.service.Update(input, currentActorID(c))
	if err != nil {
		if errors.Is(err, usecase.ErrInvalidSettings) {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Setările nu au putut fi salvate"})
		return
	}
	c.JSON(http.StatusOK, settings)
	if h.audit != nil {
		h.audit.Log("settings", "1", "update", currentActorID(c), map[string]interface{}{
			"farm_name":             settings.FarmName,
			"weather_location_name": settings.WeatherLocationName,
			"weather_latitude":      settings.WeatherLatitude,
			"weather_longitude":     settings.WeatherLongitude,
			"map_center_latitude":   settings.MapCenterLatitude,
			"map_center_longitude":  settings.MapCenterLongitude,
			"map_zoom":              settings.MapZoom,
			"work_day_start":        settings.WorkDayStart,
			"work_hours_per_day":    settings.WorkHoursPerDay,
		})
	}
}

// SearchPlaces caută o localitate după nume, ca să-i completeze coordonatele.
// @Summary      Căutare localitate
// @Tags         settings
// @Produce      json
// @Security     BearerAuth
// @Param        q query string true "Numele localității (minim 2 litere)"
// @Success      200 {array} domain.GeoPlace
// @Failure      400 {object} object{error=string}
// @Failure      502 {object} object{error=string}
// @Router       /settings/places [get]
func (h *SettingsHandler) SearchPlaces(c *gin.Context) {
	places, err := h.weather.SearchPlaces(c.Request.Context(), c.Query("q"))
	if err != nil {
		if errors.Is(err, usecase.ErrPlaceQueryTooShort) {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusBadGateway, gin.H{"error": "Căutarea localităților nu este disponibilă acum"})
		return
	}
	c.JSON(http.StatusOK, places)
}
