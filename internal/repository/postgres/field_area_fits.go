package postgres

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"agri-api/internal/domain"
	"agri-api/internal/repository"
)

// maxListedOperations: câte lucrări numește mesajul; restul se numără.
const maxListedOperations = 3

// checkFieldAreaFits refuză o suprafață nouă mai mică decât a unei lucrări planificate sau în lucru
// ori decât cea cultivată acum (T116). E reversul verificărilor de la salvarea lucrării (T105) și a
// culturii, cu aceleași toleranțe. Lucrările finalizate sau anulate și culturile închise sunt
// istoric și nu blochează.
func checkFieldAreaFits(tx *sql.Tx, fieldID string, area float64) error {
	rows, err := tx.Query(`
		SELECT `+fieldOperationTypeExpr+`,
		       to_char(fo.planned_start_at AT TIME ZONE '`+domain.FarmTimeZone+`', 'DD.MM.YYYY'),
		       fo.area_planned_ha
		FROM field_operations fo
		WHERE fo.field_id = $1 AND fo.deleted_at IS NULL AND fo.status IN `+activeOperationStatuses+`
		  AND fo.area_planned_ha > $2
		ORDER BY fo.planned_start_at, fo.id`, fieldID, area+domain.AreaToleranceHa)
	if err != nil {
		return err
	}
	defer rows.Close()
	var operations []string
	for rows.Next() {
		var operationType, day sql.NullString
		var planned float64
		if err := rows.Scan(&operationType, &day, &planned); err != nil {
			return err
		}
		operations = append(operations, fmt.Sprintf("%s din %s, %s ha",
			domain.OperationType(operationType.String).Label(), day.String, domain.FormatHa(planned)))
	}
	if err := rows.Err(); err != nil {
		return err
	}

	// terenul are cel mult o cultură deschisă
	var cropName string
	var planted float64
	err = tx.QueryRow(`
		SELECT c.name, fc.planted_area_ha
		FROM field_crops fc
		JOIN crops c ON c.id = fc.crop_id
		WHERE fc.field_id = $1 AND fc.status = 'open' AND fc.planted_area_ha > $2::float8 * 1.0001
		LIMIT 1`, fieldID, area).Scan(&cropName, &planted)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	crop := ""
	if err == nil {
		crop = fmt.Sprintf("cultura deschisă %s (%s ha)", cropName, domain.FormatHa(planted))
	}
	return fieldAreaTooSmall(area, operations, crop)
}

// fieldAreaTooSmall e eroarea care numește ce nu mai încape pe teren; nil dacă totul încape.
func fieldAreaTooSmall(area float64, operations []string, crop string) error {
	var parts []string
	if n := len(operations); n > 0 {
		listed := strings.Join(operations[:min(n, maxListedOperations)], "; ")
		if n > maxListedOperations {
			listed += fmt.Sprintf("; și încă %d", n-maxListedOperations)
		}
		parts = append(parts, fmt.Sprintf("%s (%s)", activeOperationsLabel(n), listed))
	}
	if crop != "" {
		parts = append(parts, crop)
	}
	if len(parts) == 0 {
		return nil
	}
	whose := "lor"
	if len(parts) == 1 && len(operations) <= 1 {
		whose = "ei"
	}
	return &repository.InUseError{Reason: fmt.Sprintf(
		"Terenul nu poate avea %s ha. Are pe o suprafață mai mare: %s. Micșorează întâi suprafața %s.",
		domain.FormatHa(area), strings.Join(parts, " și "), whose)}
}
