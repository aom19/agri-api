package postgres

import (
	"database/sql"
	"slices"

	"agri-api/internal/domain"
	"agri-api/internal/repository"

	"github.com/lib/pq"
)

// Resursele unei lucrări la care se lucrează acum sunt ale ei: aceeași mașină, același echipament
// sau operator nu pot fi pe două astfel de lucrări. Verificarea se face în tranzacția care
// schimbă lucrarea, cu resursele blocate până la final, deci două cereri simultane pentru aceeași
// resursă trec pe rând, iar a doua o vede pe prima.

// Clasele de blocare (pg_advisory_xact_lock) ale resurselor. Sunt blocări proprii acestei
// verificări, nu pe rândurile mașinilor: finalizarea le actualizează orele în altă ordine, iar cele
// două s-ar putea bloca reciproc.
const (
	lockOperator  = 135001
	lockMachine   = 135002
	lockImplement = 135003
)

// crewResourcesTx citește, în tranzacție, resursele din toate echipajele lucrării.
func crewResourcesTx(tx *sql.Tx, operationID int64) (repository.FieldOperationConflictQuery, error) {
	q := repository.FieldOperationConflictQuery{ExcludeID: operationID}
	err := tx.QueryRow(`SELECT `+crewMembersExpr("operator_id", "$1")+`, `+crewMembersExpr("machine_id", "$1")+`, `+crewMembersExpr("implement_id", "$1"),
		operationID).Scan(pq.Array(&q.OperatorIDs), pq.Array(&q.MachineIDs), pq.Array(&q.ImplementIDs))
	return q, err
}

// addedResources sunt resursele din next care nu erau deja în current.
func addedResources(next, current repository.FieldOperationConflictQuery) repository.FieldOperationConflictQuery {
	added := func(next, current []int64) []int64 {
		return slices.DeleteFunc(slices.Clone(next), func(id int64) bool { return slices.Contains(current, id) })
	}
	return repository.FieldOperationConflictQuery{
		ExcludeID:    next.ExcludeID,
		OperatorIDs:  added(next.OperatorIDs, current.OperatorIDs),
		MachineIDs:   added(next.MachineIDs, current.MachineIDs),
		ImplementIDs: added(next.ImplementIDs, current.ImplementIDs),
	}
}

// requireFreeResources blochează resursele date și refuză dacă una e pe altă lucrare la care se
// lucrează acum (ResourcesBusyError) sau dacă un utilaj nu e activ (ErrAssetsInactive).
func requireFreeResources(tx *sql.Tx, q repository.FieldOperationConflictQuery) error {
	if q.IsEmpty() {
		return nil
	}
	// mereu în aceeași ordine, ca două cereri cu mai multe resurse comune să nu se aștepte reciproc
	for _, group := range []struct {
		class int
		ids   []int64
	}{{lockOperator, q.OperatorIDs}, {lockMachine, q.MachineIDs}, {lockImplement, q.ImplementIDs}} {
		ids := slices.Clone(group.ids)
		slices.Sort(ids)
		for _, id := range ids {
			if _, err := tx.Exec(`SELECT pg_advisory_xact_lock($1::int, $2::int)`, group.class, id); err != nil {
				return err
			}
		}
	}
	var inactive bool
	if err := tx.QueryRow(`
		SELECT EXISTS (SELECT 1 FROM machines m WHERE m.id = ANY($1) AND `+archivedAsInactive("m", "asset_status")+` IS DISTINCT FROM $3)
		    OR EXISTS (SELECT 1 FROM implements i WHERE i.id = ANY($2) AND `+archivedAsInactive("i", "status")+` IS DISTINCT FROM $3)`,
		pq.Array(nonNil(q.MachineIDs)), pq.Array(nonNil(q.ImplementIDs)), string(domain.AssetStatusActive)).Scan(&inactive); err != nil {
		return err
	}
	if inactive {
		return repository.ErrAssetsInactive
	}
	busy, err := queryConflicts(tx, true, q)
	if err != nil {
		return err
	}
	if len(busy) > 0 {
		return &repository.ResourcesBusyError{Conflict: busy[0]}
	}
	return nil
}
