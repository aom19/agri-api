package handlers

import (
	"net/http"

	"agri-api/internal/usecase"

	"github.com/gin-gonic/gin"
)

// SalePriceHandler servește graficul prețurilor de vânzare (T82).
type SalePriceHandler struct {
	service *usecase.SalePriceService
}

func NewSalePriceHandler(service *usecase.SalePriceService) *SalePriceHandler {
	return &SalePriceHandler{service: service}
}

// PriceHistory întoarce resursele care se vând, cu prețul pieței și al fermei pe luni.
// @Summary      Prețurile de vânzare pe luni
// @Description  Pentru recoltă și orice resursă vândută: stocul, costul mediu, prețul pieței (Comisia Europeană, România, în euro și în lei la cursul BNM) și prețul mediu obținut de fermă, lună cu lună, pentru anul trecut și anul curent.
// @Tags         sales
// @Produce      json
// @Security     BearerAuth
// @Success      200 {object} domain.SalePriceHistory
// @Failure      500 {object} object{error=string}
// @Router       /sales/price-history [get]
func (h *SalePriceHandler) PriceHistory(c *gin.Context) {
	history, err := h.service.History()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, history)
}
