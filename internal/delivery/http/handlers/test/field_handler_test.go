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

type smallFieldRepo struct{ repository.FieldRepository }

func (smallFieldRepo) GetByID(id string) (*domain.Field, error) {
	return &domain.Field{ID: id, Name: "Lot"}, nil
}
func (smallFieldRepo) ExistingNames([]string, string) ([]string, error) { return nil, nil }
func (smallFieldRepo) Update(string, *domain.Field) error {
	return &repository.InUseError{Reason: "Terenul nu poate avea 5 ha."}
}

// T116: micșorarea refuzată ajunge în formular ca 409, cu motivul.
func TestFieldHandler_UpdateTooSmall(t *testing.T) {
	r := gin.New()
	r.PATCH("/fields/:id", handlers.NewFieldHandler(usecase.NewFieldService(smallFieldRepo{})).Update)
	rec := do(t, r, http.MethodPatch, "/fields/f1", `{"name":"Lot","area_ha":5,"geometry":null}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "Terenul nu poate avea 5 ha.") {
		t.Errorf("vreau 409 cu motivul, am %d %s", rec.Code, rec.Body)
	}
}
