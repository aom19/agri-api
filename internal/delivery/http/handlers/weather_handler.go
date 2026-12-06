package handlers

import (
	"net/http"
	"strconv"

	"agri-api/internal/domain"
	"agri-api/internal/usecase"

	"github.com/gin-gonic/gin"
)

type WeatherHandler struct {
	service *usecase.WeatherService
	// farmLocation dă locația fermei din setări (T74); fără ea, se folosește Cantemir.
	farmLocation func() (usecase.WeatherLocation, error)
}

type CurrentWeatherResponse = domain.CurrentWeather

type WeatherHandlerOption func(*WeatherHandler)

// WithFarmLocation folosește locația din setările fermei când cererea nu are coordonate.
func WithFarmLocation(location func() (usecase.WeatherLocation, error)) WeatherHandlerOption {
	return func(h *WeatherHandler) { h.farmLocation = location }
}

func NewWeatherHandler(service *usecase.WeatherService, opts ...WeatherHandlerOption) *WeatherHandler {
	handler := &WeatherHandler{service: service}
	for _, opt := range opts {
		opt(handler)
	}
	return handler
}

// GetCurrent returneaza vremea curenta pentru locatia fermei (din setari) sau pentru coordonatele cerute.
// @Summary      Vreme curenta
// @Tags         weather
// @Produce      json
// @Security     BearerAuth
// @Param        lat query number false "Latitudine WGS84"
// @Param        lng query number false "Longitudine WGS84"
// @Param        location query string false "Numele locatiei afisat in raspuns"
// @Success      200 {object} CurrentWeatherResponse
// @Failure      400 {object} object{error=string}
// @Failure      502 {object} object{error=string}
// @Router       /weather/current [get]
func (h *WeatherHandler) GetCurrent(c *gin.Context) {
	latQuery := c.Query("lat")
	lngQuery := c.Query("lng")
	locationName := c.DefaultQuery("location", "Teren")

	if latQuery == "" && lngQuery == "" {
		weather, err := h.currentForFarm(c)
		if err != nil {
			c.JSON(http.StatusBadGateway, gin.H{"error": "Serviciul meteo este indisponibil"})
			return
		}

		c.JSON(http.StatusOK, weather)
		return
	}

	if latQuery == "" || lngQuery == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Parametrii lat si lng trebuie trimisi impreuna"})
		return
	}

	latitude, err := strconv.ParseFloat(latQuery, 64)
	if err != nil || latitude < -90 || latitude > 90 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Parametrul lat este invalid"})
		return
	}

	longitude, err := strconv.ParseFloat(lngQuery, 64)
	if err != nil || longitude < -180 || longitude > 180 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Parametrul lng este invalid"})
		return
	}

	weather, err := h.service.GetCurrentFor(c.Request.Context(), usecase.WeatherLocation{
		Latitude:  latitude,
		Longitude: longitude,
		Name:      locationName,
	})
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "Serviciul meteo este indisponibil"})
		return
	}

	c.JSON(http.StatusOK, weather)
}

func (h *WeatherHandler) currentForFarm(c *gin.Context) (domain.CurrentWeather, error) {
	if h.farmLocation == nil {
		return h.service.GetCurrent(c.Request.Context())
	}
	location, err := h.farmLocation()
	if err != nil {
		return h.service.GetCurrent(c.Request.Context())
	}
	return h.service.GetCurrentFor(c.Request.Context(), location)
}

// WeatherPlanningHandler servește prognoza pe zile și avertismentele de vreme pentru planificare (T80).
type WeatherPlanningHandler struct {
	service *usecase.WeatherWarningService
}

func NewWeatherPlanningHandler(service *usecase.WeatherWarningService) *WeatherPlanningHandler {
	return &WeatherPlanningHandler{service: service}
}

// GetForecast returneaza prognoza pe 16 zile pentru locatia fermei.
// @Summary      Prognoza meteo pe zile
// @Tags         weather
// @Produce      json
// @Security     BearerAuth
// @Success      200 {object} domain.WeatherForecast
// @Failure      502 {object} object{error=string}
// @Router       /weather/forecast [get]
func (h *WeatherPlanningHandler) GetForecast(c *gin.Context) {
	forecast, err := h.service.Forecast(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "Prognoza meteo este indisponibilă"})
		return
	}
	c.JSON(http.StatusOK, forecast)
}

// GetWarnings returneaza lucrarile planificate in zile in care prognoza depaseste pragurile template-ului.
// @Summary      Avertismente de vreme pe lucrari
// @Tags         weather
// @Produce      json
// @Security     BearerAuth
// @Success      200 {array} domain.FieldOperationWeatherWarning
// @Failure      502 {object} object{error=string}
// @Router       /weather/warnings [get]
func (h *WeatherPlanningHandler) GetWarnings(c *gin.Context) {
	warnings, err := h.service.Warnings(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "Prognoza meteo este indisponibilă"})
		return
	}
	c.JSON(http.StatusOK, warnings)
}
