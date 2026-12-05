package postgres

import (
	"agri-api/internal/domain"
	"agri-api/internal/dto"
	"agri-api/internal/repository"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/lib/pq"
)

// Echipajele unei lucrări (T55) stau în field_operation_crews: principalul (role = 'main') și
// cele de sprijin (transport, aprovizionare). Aici sunt expresiile SQL comune și scrierea lor.

// crewMembersExpr întoarce, ca tablou SQL, coloana dată (operator_id, machine_id, implement_id)
// din toate echipajele lucrării cu id-ul dat.
func crewMembersExpr(column, operationID string) string {
	return fmt.Sprintf(`ARRAY(SELECT cm.%[1]s FROM field_operation_crews cm WHERE cm.field_operation_id = %[2]s AND cm.%[1]s IS NOT NULL)`, column, operationID)
}

// inAnyCrewExpr: lucrarea (alias fo) are, în oricare echipaj, coloana dată egală cu parametrul.
func inAnyCrewExpr(column, placeholder string) string {
	return fmt.Sprintf(`EXISTS (SELECT 1 FROM field_operation_crews ac WHERE ac.field_operation_id = fo.id AND ac.%s = %s)`, column, placeholder)
}

// supportCrewsJSONExpr sunt echipajele de sprijin ale lucrării (alias fo), cu numele și starea
// resurselor, ca tablou JSON în ordinea lor.
var supportCrewsJSONExpr = `COALESCE((
		SELECT json_agg(json_build_object(
			'id', sc.id,
			'role', sc.role,
			'machine_id', sc.machine_id,
			'machine_name', scm.name,
			'machine_status', ` + archivedAsInactive("scm", "asset_status") + `,
			'implement_id', sc.implement_id,
			'implement_name', sci.name,
			'implement_status', ` + archivedAsInactive("sci", "status") + `,
			'operator_id', sc.operator_id,
			'operator_name', CASE WHEN sc.operator_id IS NOT NULL THEN ` + userNameExpr("scu", "scup") + ` END,
			'machine_hours', sc.machine_hours
		) ORDER BY sc.position, sc.id)
		FROM field_operation_crews sc
		LEFT JOIN machines scm        ON scm.id = sc.machine_id
		LEFT JOIN implements sci      ON sci.id = sc.implement_id
		LEFT JOIN users scu           ON scu.id = sc.operator_id
		LEFT JOIN user_profiles scup  ON scup.user_id = scu.id
		WHERE sc.field_operation_id = fo.id AND sc.role <> 'main'
	), '[]'::json)`

// supportCrewNamesExpr sunt numele din echipajele de sprijin, pentru căutarea în listă.
var supportCrewNamesExpr = `(
		SELECT string_agg(CONCAT_WS(' ', snm.name, sni.name, ` + userNameExpr("snu", "snup") + `), ' ')
		FROM field_operation_crews sn
		LEFT JOIN machines snm       ON snm.id = sn.machine_id
		LEFT JOIN implements sni     ON sni.id = sn.implement_id
		LEFT JOIN users snu          ON snu.id = sn.operator_id
		LEFT JOIN user_profiles snup ON snup.user_id = snu.id
		WHERE sn.field_operation_id = fo.id AND sn.role <> 'main'
	)`

func decodeSupportCrews(raw []byte) ([]dto.FieldOperationCrewResponse, error) {
	crews := make([]dto.FieldOperationCrewResponse, 0)
	if len(raw) == 0 {
		return crews, nil
	}
	if err := json.Unmarshal(raw, &crews); err != nil {
		return nil, fmt.Errorf("echipajele lucrării: %w", err)
	}
	return crews, nil
}

// writeCrews scrie echipajul principal al lucrării și, dacă op.SupportCrews nu e nil, pe cele de
// sprijin. Un echipaj de sprijin trimis cu id-ul lui își păstrează id-ul și orele corectate.
func writeCrews(tx *sql.Tx, operationID int64, op *domain.FieldOperation) error {
	if _, err := tx.Exec(`DELETE FROM field_operation_crews WHERE field_operation_id = $1 AND role = 'main'`, operationID); err != nil {
		return err
	}
	if op.SupportCrews != nil {
		if err := replaceSupportCrews(tx, operationID, *op.SupportCrews); err != nil {
			return err
		}
	}
	main := domain.FieldOperationCrew{MachineID: op.MachineID, ImplementID: op.ImplementID, OperatorID: op.OperatorID}
	if main.IsEmpty() {
		return nil
	}
	_, err := tx.Exec(`
		INSERT INTO field_operation_crews (field_operation_id, role, machine_id, implement_id, operator_id, position)
		VALUES ($1, 'main', $2, $3, $4, 0)`,
		operationID, main.MachineID, main.ImplementID, main.OperatorID)
	return crewWriteError(err)
}

func replaceSupportCrews(tx *sql.Tx, operationID int64, crews []domain.FieldOperationCrew) error {
	rows, err := tx.Query(`
		DELETE FROM field_operation_crews
		WHERE field_operation_id = $1 AND role <> 'main'
		RETURNING id, machine_hours`, operationID)
	if err != nil {
		return err
	}
	previousHours := map[int64]*float64{}
	for rows.Next() {
		var id int64
		var hours sql.NullFloat64
		if err := rows.Scan(&id, &hours); err != nil {
			_ = rows.Close()
			return err
		}
		previousHours[id] = nil
		if hours.Valid {
			value := hours.Float64
			previousHours[id] = &value
		}
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for index, crew := range crews {
		if crew.IsEmpty() {
			continue
		}
		hours, kept := previousHours[crew.ID]
		var err error
		if crew.ID > 0 && kept {
			_, err = tx.Exec(`
				INSERT INTO field_operation_crews (id, field_operation_id, role, machine_id, implement_id, operator_id, machine_hours, position)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
				crew.ID, operationID, crew.Role, crew.MachineID, crew.ImplementID, crew.OperatorID, hours, index+1)
		} else {
			_, err = tx.Exec(`
				INSERT INTO field_operation_crews (field_operation_id, role, machine_id, implement_id, operator_id, position)
				VALUES ($1, $2, $3, $4, $5, $6)`,
				operationID, crew.Role, crew.MachineID, crew.ImplementID, crew.OperatorID, index+1)
		}
		if err := crewWriteError(err); err != nil {
			return err
		}
	}
	return nil
}

// crewWriteError traduce încălcarea unicității (aceeași resursă de două ori) într-o eroare clară.
func crewWriteError(err error) error {
	var pqErr *pq.Error
	if errors.As(err, &pqErr) && pqErr.Code == "23505" {
		return repository.ErrCrewDuplicate
	}
	return err
}

// SetCrewHours reține orele corectate ale utilajului unui echipaj de sprijin, în tranzacția dată.
func (repo *FieldOperationRepo) SetCrewHours(tx *sql.Tx, operationID, crewID int64, hours float64) error {
	_, err := tx.Exec(`
		UPDATE field_operation_crews SET machine_hours = $1
		WHERE id = $2 AND field_operation_id = $3 AND role <> 'main'`, hours, crewID, operationID)
	return err
}
