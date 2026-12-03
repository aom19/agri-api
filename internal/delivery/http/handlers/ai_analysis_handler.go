package handlers

import (
	"errors"
	"net/http"
	"strconv"

	"agri-api/internal/domain"
	"agri-api/internal/usecase"

	"github.com/gin-gonic/gin"
)

// AiAnalysisHandler servește analizele AI ale consumurilor și costurilor (T24).
type AiAnalysisHandler struct {
	service *usecase.AiAnalysisService
}

func NewAiAnalysisHandler(service *usecase.AiAnalysisService) *AiAnalysisHandler {
	return &AiAnalysisHandler{service: service}
}

type CreateAiAnalysisRequest struct {
	SeasonID     int64                 `json:"season_id" binding:"required"`
	AnalysisType domain.AiAnalysisType `json:"analysis_type" binding:"required"`
	// standard (Claude Sonnet 5.5) sau premium (Claude Opus 5.5)
	Tier domain.AiAnalysisTier `json:"tier" binding:"required"`
}

func respondAiAnalysis(c *gin.Context, status int, payload interface{}, err error) {
	switch {
	case err == nil:
		c.JSON(status, payload)
	case errors.Is(err, usecase.ErrAiInvalidRequest):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	case errors.Is(err, usecase.ErrAiSeasonNotFound), errors.Is(err, usecase.ErrAiAnalysisMissing):
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
	case errors.Is(err, usecase.ErrAiNoData), errors.Is(err, usecase.ErrAiRefused):
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
	case errors.Is(err, usecase.ErrAiRateLimited):
		c.JSON(http.StatusTooManyRequests, gin.H{"error": err.Error()})
	case errors.Is(err, usecase.ErrAiUnavailable):
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": err.Error()})
	case errors.Is(err, usecase.ErrAiIncomplete):
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
	}
}

// Create generează o analiză nouă (cerere plătită către model) și o salvează.
// @Summary      Generează o analiză AI
// @Description  Calculează consumurile și costurile sezonului, le trimite modelului ales prin nivel (standard / premium) și salvează răspunsul verificat.
// @Tags         ai-analyses
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        body body CreateAiAnalysisRequest true "Sezonul, tipul analizei și nivelul raportului"
// @Success      201 {object} domain.AiAnalysis
// @Failure      400 {object} object{error=string}
// @Failure      404 {object} object{error=string}
// @Failure      422 {object} object{error=string}
// @Failure      429 {object} object{error=string}
// @Failure      502 {object} object{error=string}
// @Failure      503 {object} object{error=string}
// @Router       /ai-analyses [post]
func (h *AiAnalysisHandler) Create(c *gin.Context) {
	var req CreateAiAnalysisRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "alege sezonul, tipul analizei și nivelul raportului"})
		return
	}
	var createdBy *int64
	if userID, ok := currentUserID(c); ok {
		createdBy = &userID
	}
	analysis, err := h.service.Generate(c.Request.Context(), req.SeasonID, req.AnalysisType, req.Tier, createdBy)
	respondAiAnalysis(c, http.StatusCreated, analysis, err)
}

// List întoarce analizele salvate (fără datele trimise modelului).
// @Summary      Analize AI salvate
// @Tags         ai-analyses
// @Produce      json
// @Security     BearerAuth
// @Param        season_id query int false "Doar analizele unui sezon"
// @Success      200 {array} domain.AiAnalysis
// @Failure      400 {object} object{error=string}
// @Router       /ai-analyses [get]
func (h *AiAnalysisHandler) List(c *gin.Context) {
	seasonID, err := optionalInt64Query(c.Query("season_id"))
	if err != nil || seasonID < 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "season_id invalid"})
		return
	}
	analyses, err := h.service.List(seasonID)
	respondAiAnalysis(c, http.StatusOK, analyses, err)
}

// Get întoarce o analiză salvată, cu datele trimise modelului.
// @Summary      O analiză AI salvată
// @Tags         ai-analyses
// @Produce      json
// @Security     BearerAuth
// @Param        id path int true "ID-ul analizei"
// @Success      200 {object} domain.AiAnalysis
// @Failure      404 {object} object{error=string}
// @Router       /ai-analyses/{id} [get]
func (h *AiAnalysisHandler) Get(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "id invalid"})
		return
	}
	analysis, err := h.service.Get(id)
	respondAiAnalysis(c, http.StatusOK, analysis, err)
}
