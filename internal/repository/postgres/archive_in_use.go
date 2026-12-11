package postgres

import (
	"database/sql"
	"fmt"
	"strings"

	"agri-api/internal/repository"
)

// activeOperationStatuses: lucrările care încă se fac; cele finalizate sau anulate sunt istoric și
// nu opresc arhivarea (T99).
const activeOperationStatuses = `('planned', 'in_progress')`

// archiveUnlessInUse arhivează rândul doar dacă blockers nu găsește lucrări active (sau, la teren,
// culturi deschise). Rândul se blochează întâi: o lucrare care se salvează chiar atunci are cheie
// străină spre el, deci arhivarea o așteaptă și apoi o numără.
func archiveUnlessInUse(db *sql.DB, lockQuery, archiveQuery string, id interface{}, blockers func(tx *sql.Tx) error) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var exists int
	if err := tx.QueryRow(lockQuery, id).Scan(&exists); err != nil {
		if err == sql.ErrNoRows {
			return nil // deja arhivat sau inexistent: nimic de făcut, ca înainte
		}
		return err
	}
	if err := blockers(tx); err != nil {
		return err
	}
	if _, err := tx.Exec(archiveQuery, id); err != nil {
		return err
	}
	return tx.Commit()
}

// countActiveOperations numără lucrările planificate sau în lucru care folosesc resursa în orice
// echipaj (principal sau de sprijin).
func countActiveOperations(tx *sql.Tx, crewColumn string, id int64) (int, error) {
	var n int
	err := tx.QueryRow(`
		SELECT COUNT(DISTINCT fo.id)
		FROM field_operation_crews c
		JOIN field_operations fo ON fo.id = c.field_operation_id
		WHERE c.`+crewColumn+` = $1 AND fo.deleted_at IS NULL AND fo.status IN `+activeOperationStatuses, id).Scan(&n)
	return n, err
}

// inUseByOperations e eroarea pentru un utilaj sau echipament încă folosit în lucrări active.
func inUseByOperations(subject, alternative string, operations int) error {
	them := "Mută-le"
	if operations == 1 {
		them = "Mută-o"
	}
	return &repository.InUseError{Reason: fmt.Sprintf(
		"%s e folosit în %s. %s pe alt %s sau marchează-l inactiv.",
		subject, activeOperationsLabel(operations), them, alternative)}
}

// activeOperationsLabel: „1 lucrare planificată sau în lucru”, „2 lucrări …”, „20 de lucrări …”.
func activeOperationsLabel(n int) string {
	if n == 1 {
		return "1 lucrare planificată sau în lucru"
	}
	return countRo(n) + " lucrări planificate sau în lucru"
}

// countRo pune „de” după numerele care îl cer în română (20, 21, 100, 120…).
func countRo(n int) string {
	if rest := n % 100; n >= 20 && (rest == 0 || rest >= 20) {
		return fmt.Sprintf("%d de", n)
	}
	return fmt.Sprint(n)
}

// fieldInUse e eroarea pentru un teren cu lucrări active sau culturi deschise.
func fieldInUse(operations, openCrops int) error {
	var parts, steps []string
	if operations > 0 {
		parts = append(parts, activeOperationsLabel(operations))
		steps = append(steps, "finalizează sau anulează lucrările")
	}
	if openCrops > 0 {
		crops := "1 cultură deschisă"
		if openCrops != 1 {
			crops = countRo(openCrops) + " culturi deschise"
		}
		parts = append(parts, crops)
		steps = append(steps, "închide culturile")
	}
	return &repository.InUseError{Reason: fmt.Sprintf("Terenul are %s. Înainte de ștergere, %s.",
		strings.Join(parts, " și "), strings.Join(steps, " și "))}
}
