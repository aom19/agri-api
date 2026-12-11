package usecase

import (
	"errors"
	"fmt"
	"strings"

	"agri-api/internal/repository"
)

// ErrFieldOperationAreaTooLarge: o lucrare nu acoperă mai mult decât terenul ei (T105). Altfel,
// la finalizare, consumul din stoc s-ar calcula pe o suprafață care nu există.
var ErrFieldOperationAreaTooLarge = errors.New("suprafața lucrării nu poate depăși suprafața terenului")

// areaTolerance acoperă rotunjirile (suprafața terenului vine din poligon, cu multe zecimale).
const areaTolerance = 0.005

// checkAreaWithinField refuză o suprafață mai mare decât terenul; un teren fără suprafață nu
// are limită.
func checkAreaWithinField(repo repository.FieldOperationRepository, fieldID string, area float64, kind string) error {
	limit, err := repo.FieldAreaHa(fieldID)
	if err != nil || limit == nil || area <= *limit+areaTolerance {
		return err
	}
	return fmt.Errorf("%w: suprafața %s (%s ha) e mai mare decât terenul (%s ha)",
		ErrFieldOperationAreaTooLarge, kind, formatHa(area), formatHa(*limit))
}

// formatHa scrie hectarele cu virgulă și cel mult două zecimale („5,25”, „500”).
func formatHa(value float64) string {
	text := strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.2f", value), "0"), ".")
	return strings.Replace(text, ".", ",", 1)
}
