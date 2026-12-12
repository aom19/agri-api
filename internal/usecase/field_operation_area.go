package usecase

import (
	"errors"
	"fmt"

	"agri-api/internal/domain"
	"agri-api/internal/repository"
)

// ErrFieldOperationAreaTooLarge: o lucrare nu acoperă mai mult decât terenul ei (T105). Altfel,
// la finalizare, consumul din stoc s-ar calcula pe o suprafață care nu există.
var ErrFieldOperationAreaTooLarge = errors.New("suprafața lucrării nu poate depăși suprafața terenului")

// checkAreaWithinField refuză o suprafață mai mare decât terenul; un teren fără suprafață nu
// are limită.
func checkAreaWithinField(repo repository.FieldOperationRepository, fieldID string, area float64, kind string) error {
	limit, err := repo.FieldAreaHa(fieldID)
	if err != nil || limit == nil || area <= *limit+domain.AreaToleranceHa {
		return err
	}
	return fmt.Errorf("%w: suprafața %s (%s ha) e mai mare decât terenul (%s ha)",
		ErrFieldOperationAreaTooLarge, kind, domain.FormatHa(area), domain.FormatHa(*limit))
}
