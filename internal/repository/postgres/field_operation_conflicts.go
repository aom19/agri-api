package postgres

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"agri-api/internal/dto"
	"agri-api/internal/repository"

	"github.com/lib/pq"
)

// Suprapunerile de resurse între lucrări. O lucrare planificată sau în lucru ține ocupați
// operatorii, mașinile și echipamentele din toate echipajele ei pe intervalul de mai jos; două
// lucrări care împart o resursă pe intervale suprapuse sunt în conflict. Regula e într-un singur
// loc, folosit de lista de lucrări (chip-ul din tabel), de verificarea din formular și de pornire.

// busyStartExpr este începutul intervalului ocupat: pornirea reală sau, înainte de ea, cea planificată.
func busyStartExpr(alias string) string {
	return fmt.Sprintf("COALESCE(%[1]s.actual_start_at, %[1]s.planned_start_at)", alias)
}

// busyEndExpr este sfârșitul intervalului ocupat: cel planificat (o oră, dacă lipsește). O lucrare
// în lucru ține resursele cel puțin până acum, chiar dacă și-a depășit sfârșitul planificat.
func busyEndExpr(alias string) string {
	planned := fmt.Sprintf("COALESCE(%[1]s.planned_end_at, %[2]s + INTERVAL '1 hour')", alias, busyStartExpr(alias))
	return fmt.Sprintf("CASE WHEN %[1]s.status = 'in_progress' THEN GREATEST(%[2]s, NOW()) ELSE %[2]s END", alias, planned)
}

// conflictTarget sunt expresiile SQL ale lucrării pentru care se caută conflicte: tablourile de
// operatori, mașini și echipamente din toate echipajele ei și intervalul, fie ale unei lucrări
// salvate, fie parametri din formular.
type conflictTarget struct {
	id, operatorIDs, machineIDs, implementIDs, start, end string
}

// otherOperationTypeNameExpr este numele tipului pentru cealaltă lucrare (alias o2).
var otherOperationTypeNameExpr = operationTypeNameExpr(strings.ReplaceAll(fieldOperationTypeExpr, "fo.", "o2."))

// sharedResourcesExpr sunt resursele lucrării o2 care se află și în țintă: tipul și numele lor.
func sharedResourcesExpr(t conflictTarget) string {
	return `
			SELECT 'operator' AS kind, 1 AS ord, ` + userNameExpr("su", "sup") + ` AS name
			FROM field_operation_crews s2
			JOIN users su ON su.id = s2.operator_id
			LEFT JOIN user_profiles sup ON sup.user_id = su.id
			WHERE s2.field_operation_id = o2.id AND s2.operator_id = ANY(` + t.operatorIDs + `)
			UNION ALL
			SELECT 'machine', 2, sm.name
			FROM field_operation_crews s2 JOIN machines sm ON sm.id = s2.machine_id
			WHERE s2.field_operation_id = o2.id AND s2.machine_id = ANY(` + t.machineIDs + `)
			UNION ALL
			SELECT 'implement', 3, si.name
			FROM field_operation_crews s2 JOIN implements si ON si.id = s2.implement_id
			WHERE s2.field_operation_id = o2.id AND s2.implement_id = ANY(` + t.implementIDs + `)`
}

// conflictsJSONExpr întoarce, ca tablou JSON, celelalte lucrări care împart o resursă cu ținta.
// Cu onlyInProgress, doar cele la care se lucrează acum (în lucru, cu ziua de lucru deschisă),
// indiferent de interval: ele blochează pornirea. O lucrare pe mai multe zile, oprită pentru azi,
// nu ține utilajele ocupate.
func conflictsJSONExpr(t conflictTarget, onlyInProgress bool) string {
	scope := "o2.status IN ('planned', 'in_progress')" +
		" AND " + busyStartExpr("o2") + " < " + t.end +
		" AND " + t.start + " < " + busyEndExpr("o2")
	if onlyInProgress {
		scope = "o2.status = 'in_progress' AND EXISTS (SELECT 1 FROM field_operation_sessions w2" +
			" WHERE w2.field_operation_id = o2.id AND w2.ended_at IS NULL)"
	}
	return `COALESCE((
		SELECT json_agg(json_build_object(
			'operation_id', o2.id,
			'field_name', f2.name,
			'operation_type_name', ` + otherOperationTypeNameExpr + `,
			'status', o2.status,
			'working', EXISTS (SELECT 1 FROM field_operation_sessions w3
				WHERE w3.field_operation_id = o2.id AND w3.ended_at IS NULL),
			'start_at', ` + busyStartExpr("o2") + `,
			'end_at', ` + busyEndExpr("o2") + `,
			'resources', shared.kinds,
			'shared', shared.items
		) ORDER BY ` + busyStartExpr("o2") + `, o2.id)
		FROM field_operations o2
		JOIN fields f2 ON f2.id = o2.field_id
		CROSS JOIN LATERAL (
			SELECT
				json_agg(json_build_object('kind', r.kind, 'name', r.name) ORDER BY r.ord, r.name) AS items,
				to_json(array_remove(ARRAY[
					CASE WHEN bool_or(r.kind = 'operator') THEN 'operator' END,
					CASE WHEN bool_or(r.kind = 'machine') THEN 'machine' END,
					CASE WHEN bool_or(r.kind = 'implement') THEN 'implement' END
				], NULL)) AS kinds
			FROM (` + sharedResourcesExpr(t) + `
			) r
		) shared
		WHERE o2.id <> ` + t.id + `
		  AND o2.deleted_at IS NULL
		  AND shared.items IS NOT NULL
		  AND ` + scope + `
	), '[]'::json)`
}

// savedOperationConflictsExpr sunt conflictele unei lucrări din listă (alias fo); lucrările
// finalizate, anulate sau fără dată nu au.
var savedOperationConflictsExpr = `CASE WHEN fo.status IN ('planned', 'in_progress') AND ` + busyStartExpr("fo") + ` IS NOT NULL THEN ` +
	conflictsJSONExpr(conflictTarget{
		id:           "fo.id",
		operatorIDs:  crewMembersExpr("operator_id", "fo.id"),
		machineIDs:   crewMembersExpr("machine_id", "fo.id"),
		implementIDs: crewMembersExpr("implement_id", "fo.id"),
		start:        busyStartExpr("fo"),
		end:          busyEndExpr("fo"),
	}, false) + ` ELSE '[]'::json END`

// queryConflictTarget: lucrarea vine din parametri ($1 id exclus, $2–$4 tablourile de resurse,
// $5–$6 intervalul).
var queryConflictTarget = conflictTarget{
	id:           "$1::bigint",
	operatorIDs:  "$2::bigint[]",
	machineIDs:   "$3::bigint[]",
	implementIDs: "$4::bigint[]",
	start:        "$5::timestamptz",
	end:          "COALESCE($6::timestamptz, $5::timestamptz + INTERVAL '1 hour')",
}

// nonNil: un tablou gol în loc de nil, ca ANY să primească '{}' și nu NULL.
func nonNil(ids []int64) []int64 {
	if ids == nil {
		return []int64{}
	}
	return ids
}

func decodeConflicts(raw []byte) ([]dto.FieldOperationConflict, error) {
	conflicts := make([]dto.FieldOperationConflict, 0)
	if len(raw) == 0 {
		return conflicts, nil
	}
	if err := json.Unmarshal(raw, &conflicts); err != nil {
		return nil, fmt.Errorf("conflicte lucrare: %w", err)
	}
	return conflicts, nil
}

// rowQuerier: baza sau o tranzacție.
type rowQuerier interface {
	QueryRow(query string, args ...interface{}) *sql.Row
}

func queryConflicts(db rowQuerier, onlyInProgress bool, q repository.FieldOperationConflictQuery) ([]dto.FieldOperationConflict, error) {
	args := []interface{}{q.ExcludeID, pq.Array(nonNil(q.OperatorIDs)), pq.Array(nonNil(q.MachineIDs)), pq.Array(nonNil(q.ImplementIDs))}
	if !onlyInProgress {
		// intervalul ($5, $6) contează doar pentru suprapunere; la pornire nu apare în interogare
		args = append(args, q.StartAt, q.EndAt)
	}
	var raw []byte
	err := db.QueryRow("SELECT "+conflictsJSONExpr(queryConflictTarget, onlyInProgress), args...).Scan(&raw)
	if err != nil {
		return nil, err
	}
	return decodeConflicts(raw)
}

func (repo *FieldOperationRepo) FindConflicts(q repository.FieldOperationConflictQuery) ([]dto.FieldOperationConflict, error) {
	return queryConflicts(repo.db, false, q)
}

func (repo *FieldOperationRepo) InProgressConflicts(q repository.FieldOperationConflictQuery) ([]dto.FieldOperationConflict, error) {
	return queryConflicts(repo.db, true, q)
}
