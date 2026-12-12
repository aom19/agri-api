package handlers_test

import (
	"net/http"
	"strings"
	"testing"

	"agri-api/internal/delivery/http/handlers"
	"agri-api/internal/domain"
	"agri-api/internal/repository"
	"agri-api/internal/usecase"

	"github.com/gin-gonic/gin"
)

type closedCropRepo struct{ repository.CropRepository }

func (closedCropRepo) GetFieldCropByID(id int64) (*domain.FieldCrop, error) {
	planted := 5.0
	return &domain.FieldCrop{ID: id, FieldID: "f1", PlantedAreaHa: &planted, Status: domain.FieldCropStatusClosed}, nil
}
func (closedCropRepo) GetOpenFieldCrop(string) (*domain.FieldCrop, error) { return nil, nil }

type shrunkFieldRepo struct{ repository.FieldRepository }

func (shrunkFieldRepo) GetByID(id string) (*domain.Field, error) {
	area := 4.0
	return &domain.Field{ID: id, AreaHa: &area}, nil
}

// T120: redeschiderea unei culturi care nu mai încape pe teren e 409, cu ambele suprafețe.
func TestCropHandler_ReopenTooLarge(t *testing.T) {
	svc := usecase.NewCropService(closedCropRepo{}, shrunkFieldRepo{}, nil, nil)
	r := gin.New()
	r.POST("/field-crops/:id/reopen", handlers.NewCropHandler(svc, nil).ReopenFieldCrop)
	rec := do(t, r, http.MethodPost, "/field-crops/8/reopen", "")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "cultura nu poate fi redeschisă: suprafața cultivată (5 ha) depășește suprafața terenului (4 ha)") {
		t.Errorf("vreau 409 cu motivul, am %d %s", rec.Code, rec.Body)
	}
}
