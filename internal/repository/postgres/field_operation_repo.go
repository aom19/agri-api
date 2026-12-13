package postgres

import (
	"agri-api/internal/domain"
	"agri-api/internal/dto"
	"agri-api/internal/repository"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/lib/pq"
)

type FieldOperationRepo struct {
	db *sql.DB
}

func NewFieldOperationRepo(db *sql.DB) *FieldOperationRepo {
	return &FieldOperationRepo{db: db}
}

// fieldOperationTypeExpr este tipul efectiv al unei operațiuni (alias `fo`): al template-ului
// când are unul, altfel tipul propriu. Este singura sursă pentru tip, folosită și de rapoarte.
const fieldOperationTypeExpr = `COALESCE(
		(SELECT fot.operation_type FROM operation_templates fot WHERE fot.id = fo.operation_template_id),
		fo.operation_type
	)`

// fieldOperationTypeNameExpr este numele afișat al tipului efectiv.
var fieldOperationTypeNameExpr = operationTypeNameExpr(fieldOperationTypeExpr)

// operationTypeNameExpr traduce în SQL codul de tip dat în numele lui din domain.
func operationTypeNameExpr(typeExpr string) string {
	var sb strings.Builder
	sb.WriteString("CASE " + typeExpr)
	for _, t := range domain.OperationTypes {
		fmt.Fprintf(&sb, " WHEN '%s' THEN '%s'", t, strings.ReplaceAll(t.Label(), "'", "''"))
	}
	sb.WriteString(" ELSE " + typeExpr + " END")
	return sb.String()
}

// archivedAsInactive afișează o mașină sau un echipament șters (arhivat) ca inactiv: rămâne în
// istoricul lucrării, dar lucrarea nu mai poate porni cu el.
func archivedAsInactive(alias, column string) string {
	return fmt.Sprintf("CASE WHEN %[1]s.deleted_at IS NULL THEN %[1]s.%[2]s ELSE 'inactive' END", alias, column)
}

var fieldOperationBaseSelect = `
	SELECT
		fo.id,
		fo.field_id, f.name, f.geometry,
		` + fieldOperationTypeExpr + `, ` + fieldOperationTypeNameExpr + `,
		fo.operation_template_id, t.name,
		mc.machine_id, m.name, ` + archivedAsInactive("m", "asset_status") + `,
		mc.implement_id, imp.name, ` + archivedAsInactive("imp", "status") + `,
		mc.operator_id, ` + operatorNameExpr + `,
		` + supportCrewsJSONExpr + `,
		fo.planned_start_at,
		fo.planned_end_at,
		fo.area_planned_ha,
		fo.notes,
		fo.status,
		fo.field_crop_id, cr.name, se.name,
		fo.actual_start_at,
		fo.actual_end_at,
		fo.area_completed_ha,
		` + fuelUsedExpr + `,
		` + fuelProvisionalExpr + `,
		` + fuelNormExpr + `,
		` + refueledTodayExpr + `,
		fo.machine_hours,
		fo.completion_notes,
		` + savedOperationConflictsExpr + `,
		fo.created_at,
		fo.updated_at,
		fo.progress_percent,
		` + workScheduleColumns + `,
		` + workedSecondsExpr + `,
		(SELECT ws.started_at FROM field_operation_sessions ws WHERE ws.field_operation_id = fo.id AND ws.ended_at IS NULL),
		(SELECT COUNT(*) FROM field_operation_sessions ws WHERE ws.field_operation_id = fo.id AND ws.needs_review)
	` + fieldOperationFrom

// workScheduleColumns: ora de început a zilei (a fermei) și orele pe zi ale operatorului
// principal (ale lui sau ale fermei). Cere farm_settings fs și profilul oup.
const workScheduleColumns = `COALESCE(to_char(fs.work_day_start, 'HH24:MI'), '07:00'),
		COALESCE(oup.work_hours_per_day, fs.work_hours_per_day, 8)::float8`

// refueledTodayExpr: litrii alimentați azi (ziua fermei) utilajului principal, fără anulări;
// NULL fără utilaj sau la un utilaj electric, care nu se alimentează.
const refueledTodayExpr = `CASE WHEN mc.machine_id IS NULL OR m.fuel_type = 'electric' THEN NULL ELSE (
		SELECT COALESCE(SUM(mr.liters), 0)::float8 FROM machine_refuels mr
		WHERE mr.machine_id = mc.machine_id AND mr.cancelled_at IS NULL
		  AND mr.refueled_at >= (date_trunc('day', NOW() AT TIME ZONE 'Europe/Chisinau') AT TIME ZONE 'Europe/Chisinau')
	) END`

// fieldOperationFrom sunt tabelele lucrării, comune listei și numărătorilor pe status. Utilajul,
// echipamentul și operatorul sunt ai echipajului principal.
const fieldOperationFrom = `
	FROM field_operations fo
	JOIN fields f              ON f.id  = fo.field_id
	LEFT JOIN operation_templates t ON t.id  = fo.operation_template_id` + mainCrewJoin + `
	LEFT JOIN machines m       ON m.id  = mc.machine_id
	LEFT JOIN implements imp   ON imp.id = mc.implement_id
	` + operatorJoin + `
	LEFT JOIN field_crops fc   ON fc.id = fo.field_crop_id
	LEFT JOIN crops cr         ON cr.id = fc.crop_id
	LEFT JOIN seasons se       ON se.id = fc.season_id
	LEFT JOIN farm_settings fs ON fs.id = 1
	WHERE fo.deleted_at IS NULL
`

func scanFieldOperationRow(row interface {
	Scan(dest ...interface{}) error
}) (*dto.FieldOperationResponse, error) {
	var r dto.FieldOperationResponse
	var fieldGeometry, conflicts, supportCrews []byte
	var dayStart string
	var workedSeconds float64
	if err := row.Scan(
		&r.ID,
		&r.FieldID, &r.FieldName, &fieldGeometry,
		&r.OperationType, &r.OperationTypeName,
		&r.OperationTemplateID, &r.OperationTemplate,
		&r.MachineID, &r.MachineName, &r.MachineStatus,
		&r.ImplementID, &r.ImplementName, &r.ImplementStatus,
		&r.OperatorID, &r.OperatorName,
		&supportCrews,
		&r.PlannedStartAt,
		&r.PlannedEndAt,
		&r.AreaPlannedHa,
		&r.Notes,
		&r.Status,
		&r.FieldCropID, &r.CropName, &r.SeasonName,
		&r.ActualStartAt,
		&r.ActualEndAt,
		&r.AreaCompletedHa,
		&r.FuelUsedL,
		&r.FuelProvisionalL,
		&r.FuelNormLPerHa,
		&r.RefueledTodayL,
		&r.MachineHours,
		&r.CompletionNotes,
		&conflicts,
		&r.CreatedAt,
		&r.UpdatedAt,
		&r.ProgressPercent,
		&dayStart, &r.WorkHoursPerDay,
		&workedSeconds,
		&r.OpenSessionStartedAt,
		&r.SessionsToReview,
	); err != nil {
		return nil, err
	}
	applyWorkSchedule(&r, domain.NewWorkSchedule(dayStart, r.WorkHoursPerDay), workedSeconds)
	r.FieldGeometry = fieldGeometry
	decoded, err := decodeConflicts(conflicts)
	if err != nil {
		return nil, err
	}
	r.Conflicts = decoded
	if r.SupportCrews, err = decodeSupportCrews(supportCrews); err != nil {
		return nil, err
	}
	if r.FuelUsedL != nil && r.AreaCompletedHa != nil && *r.AreaCompletedHa > 0 {
		perHa := math.Round(*r.FuelUsedL / *r.AreaCompletedHa * 100) / 100
		r.FuelLPerHa = &perHa
	}
	if r.ActualStartAt != nil && r.ActualEndAt != nil && r.ActualEndAt.After(*r.ActualStartAt) {
		minutes := int64(r.ActualEndAt.Sub(*r.ActualStartAt).Minutes())
		r.ActualDurationMin = &minutes
	}
	return &r, nil
}

// applyWorkSchedule completează timpul estimat, zilele planificate, orele lucrate și depășirea.
func applyWorkSchedule(r *dto.FieldOperationResponse, schedule domain.WorkSchedule, workedSeconds float64) {
	r.WorkedHours = math.Round(workedSeconds/36) / 100
	if r.PlannedStartAt == nil || r.PlannedEndAt == nil || !r.PlannedEndAt.After(*r.PlannedStartAt) {
		return
	}
	hours := schedule.PlannedHours(*r.PlannedStartAt, *r.PlannedEndAt)
	days := schedule.PlannedDays(*r.PlannedStartAt, *r.PlannedEndAt)
	r.PlannedWorkHours, r.PlannedWorkDays = &hours, &days
	r.MultiDay = schedule.IsMultiDay(*r.PlannedStartAt, *r.PlannedEndAt)
	if r.Status == string(domain.FieldOperationStatusInProgress) && r.WorkedHours > hours {
		r.OverdueHours = math.Round((r.WorkedHours-hours)*100) / 100
	}
}

func (repo *FieldOperationRepo) GetAll(filter repository.FieldOperationFilter) ([]dto.FieldOperationResponse, error) {
	items, _, err := repo.List(filter, nil)
	return items, err
}

// List întoarce lucrările filtrate, cele mai recente primele; cu page, doar pagina cerută și totalul.
// fieldOperationOrderBy: ordonarea listei; implicit cele mai recente primele. id-ul la final
// păstrează ordinea stabilă între pagini.
var fieldOperationOrderBy = map[repository.FieldOperationSort]string{
	repository.FieldOperationSortRecent:      "COALESCE(fo.planned_start_at, fo.created_at) DESC, fo.id DESC",
	repository.FieldOperationSortPlannedAsc:  "fo.planned_start_at ASC NULLS LAST, fo.id ASC",
	repository.FieldOperationSortPlannedDesc: "fo.planned_start_at DESC NULLS LAST, fo.id DESC",
	repository.FieldOperationSortAreaAsc:     "fo.area_planned_ha ASC NULLS LAST, fo.id ASC",
	repository.FieldOperationSortAreaDesc:    "fo.area_planned_ha DESC NULLS LAST, fo.id DESC",
	repository.FieldOperationSortFieldAsc:    "f.name ASC, fo.planned_start_at DESC NULLS LAST, fo.id DESC",
	repository.FieldOperationSortFieldDesc:   "f.name DESC, fo.planned_start_at DESC NULLS LAST, fo.id DESC",
}

// fieldOperationWhere sunt condițiile filtrului (fiecare începe cu AND), cu parametrii lor.
// Cu withStatus false, statusurile sunt ignorate: numărătorile pe status le folosesc pe celelalte.
func fieldOperationWhere(filter repository.FieldOperationFilter, withStatus bool) (string, []interface{}) {
	var where strings.Builder
	var args []interface{}
	add := func(clause string, value interface{}) {
		args = append(args, value)
		fmt.Fprintf(&where, clause, len(args))
	}
	if withStatus && filter.Status != "" {
		add(" AND fo.status = $%d", filter.Status)
	}
	if withStatus && len(filter.Statuses) > 0 {
		add(" AND fo.status = ANY($%d)", pq.Array(filter.Statuses))
	}
	if strings.TrimSpace(filter.FieldID) != "" {
		add(" AND fo.field_id = $%d", filter.FieldID)
	}
	if filter.OperationType != "" {
		add(" AND "+fieldOperationTypeExpr+" = $%d", filter.OperationType)
	}
	if filter.OperationGroup != "" {
		types := domain.OperationGroup(filter.OperationGroup).Types()
		codes := make([]string, len(types))
		for i, t := range types {
			codes[i] = string(t)
		}
		add(" AND "+fieldOperationTypeExpr+" = ANY($%d)", pq.Array(codes))
	}
	// utilajul și operatorul se caută în toate echipajele lucrării
	if filter.MachineID != "" {
		add(" AND "+inAnyCrewExpr("machine_id", "$%d::bigint"), filter.MachineID)
	}
	if filter.OperatorID != "" {
		add(" AND "+inAnyCrewExpr("operator_id", "$%d::bigint"), filter.OperatorID)
	}
	if filter.AssignedUserID > 0 {
		add(" AND "+inAnyCrewExpr("operator_id", "$%d"), filter.AssignedUserID)
	}
	if filter.PlannedFrom != nil {
		add(" AND fo.planned_start_at >= $%d", *filter.PlannedFrom)
	}
	if filter.PlannedTo != nil {
		add(" AND fo.planned_start_at < $%d", *filter.PlannedTo)
	}
	if filter.ActiveFrom != nil {
		add(" AND GREATEST(fo.planned_end_at, fo.planned_start_at) >= $%d", *filter.ActiveFrom)
	}
	if filter.ActiveTo != nil {
		add(" AND fo.planned_start_at < $%d", *filter.ActiveTo)
	}
	where.WriteString(textSearchClause(filter.Search, &args,
		"f.name", "t.name", "m.name", "imp.name", operatorNameExpr, supportCrewNamesExpr, "cr.name", "fo.notes"))
	return where.String(), args
}

// List întoarce lucrările filtrate, ordonate după filter.Sort; cu page, doar pagina cerută și totalul.
func (repo *FieldOperationRepo) List(filter repository.FieldOperationFilter, page *domain.PageRequest) ([]dto.FieldOperationResponse, int, error) {
	where, args := fieldOperationWhere(filter, true)
	orderBy, ok := fieldOperationOrderBy[filter.Sort]
	if !ok {
		orderBy = fieldOperationOrderBy[repository.FieldOperationSortRecent]
	}
	return listPage(repo.db, fieldOperationBaseSelect+where, args, orderBy, page,
		func(rows *sql.Rows) (dto.FieldOperationResponse, error) {
			item, err := scanFieldOperationRow(rows)
			if err != nil {
				return dto.FieldOperationResponse{}, err
			}
			return *item, nil
		})
}

// CountByStatus numără lucrările filtrului pe fiecare status (statusurile din filtru sunt ignorate).
func (repo *FieldOperationRepo) CountByStatus(filter repository.FieldOperationFilter) (map[string]int, error) {
	where, args := fieldOperationWhere(filter, false)
	rows, err := repo.db.Query("SELECT fo.status, COUNT(*)"+fieldOperationFrom+where+" GROUP BY fo.status", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := map[string]int{}
	for rows.Next() {
		var status string
		var count int
		if err := rows.Scan(&status, &count); err != nil {
			return nil, err
		}
		counts[status] = count
	}
	return counts, rows.Err()
}

func (repo *FieldOperationRepo) GetByID(id int64) (*dto.FieldOperationResponse, error) {
	query := fieldOperationBaseSelect + " AND fo.id = $1"
	row := repo.db.QueryRow(query, id)
	item, err := scanFieldOperationRow(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return item, nil
}

func (repo *FieldOperationRepo) GetByIDForAssignedUser(id int64, userID int64) (*dto.FieldOperationResponse, error) {
	query := fieldOperationBaseSelect + " AND fo.id = $1 AND " + inAnyCrewExpr("operator_id", "$2")
	row := repo.db.QueryRow(query, id, userID)
	item, err := scanFieldOperationRow(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return item, nil
}

// Create salvează lucrarea și echipajele ei într-o singură tranzacție.
// Create salvează lucrarea și echipajele ei într-o singură tranzacție.
func (repo *FieldOperationRepo) Create(op *domain.FieldOperation) error {
	tx, err := repo.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := insertFieldOperation(tx, op); err != nil {
		return err
	}
	return tx.Commit()
}

// CreateMany salvează lucrările și echipajele lor într-o singură tranzacție: toate sau niciuna (T58).
func (repo *FieldOperationRepo) CreateMany(ops []*domain.FieldOperation) error {
	tx, err := repo.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for i, op := range ops {
		if err := insertFieldOperation(tx, op); err != nil {
			return &repository.BatchItemError{Index: i, Err: err}
		}
	}
	return tx.Commit()
}

func insertFieldOperation(tx *sql.Tx, op *domain.FieldOperation) error {
	query := `
		INSERT INTO field_operations (
			field_id, operation_type, operation_template_id,
			planned_start_at, planned_end_at, area_planned_ha,
			notes, status, field_crop_id
		) VALUES ($1, NULLIF($2, ''), $3, $4, $5, COALESCE($6, (` + fieldAreaExpr + `)), $7, $8,
			CASE WHEN $10 THEN NULL ELSE COALESCE($9, (` + openFieldCropExpr + `)) END)
		RETURNING id, created_at, updated_at
	`
	if err := tx.QueryRow(query,
		op.FieldID,
		op.OperationType,
		op.OperationTemplateID,
		op.PlannedStartAt,
		op.PlannedEndAt,
		op.AreaPlannedHa,
		op.Notes,
		op.Status,
		op.FieldCropID,
		op.FieldCropNone,
	).Scan(&op.ID, &op.CreatedAt, &op.UpdatedAt); err != nil {
		return err
	}
	return writeCrews(tx, op.ID, op)
}

// fieldAreaExpr este suprafața terenului ($1): o lucrare nouă fără suprafață planificată o
// primește pe a terenului (T94), altfel estimarea și consumul din stoc la finalizare ar fi 0.
const fieldAreaExpr = `SELECT f.area_ha FROM fields f WHERE f.id = $1`

// openFieldCropExpr este cultura deschisă a terenului ($1): cel mult una, prin indexul unic
// parțial. Lucrarea se leagă de ea când nu primește explicit o cultură.
const openFieldCropExpr = `SELECT fc.id FROM field_crops fc WHERE fc.field_id = $1 AND fc.status = 'open'`

// Update salvează lucrarea și echipajele ei într-o singură tranzacție.
func (repo *FieldOperationRepo) Update(id int64, op *domain.FieldOperation) error {
	query := `
		UPDATE field_operations SET
			field_id              = $1,
			operation_type        = NULLIF($2, ''),
			operation_template_id = $3,
			planned_start_at      = $4,
			planned_end_at        = $5,
			area_planned_ha       = $6,
			notes                 = $7,
			status                = $8::text,
			field_crop_id         = CASE
				WHEN $11 THEN NULL
				-- fără cultură explicită: păstrează legătura dacă terenul nu s-a schimbat,
				-- altfel cultura deschisă a noului teren
				ELSE COALESCE($10, CASE WHEN field_id = $1 THEN field_crop_id END, (` + openFieldCropExpr + `))
			END,
			overdue_notified_at   = CASE
				WHEN planned_end_at IS DISTINCT FROM $5 THEN NULL
				ELSE overdue_notified_at
			END,
			updated_at            = NOW()
		WHERE id = $9 AND deleted_at IS NULL
		  -- o lucrare pornită, finalizată sau anulată între timp nu e adusă înapoi la statusul din
		  -- formular; una în lucru rămâne în lucru, una planificată rămâne așa sau e anulată (T133)
		  AND status = CASE WHEN $8::text = 'in_progress' THEN 'in_progress' ELSE 'planned' END
	`
	tx, err := repo.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.Exec(query,
		op.FieldID,
		op.OperationType,
		op.OperationTemplateID,
		op.PlannedStartAt,
		op.PlannedEndAt,
		op.AreaPlannedHa,
		op.Notes,
		op.Status,
		id,
		op.FieldCropID,
		op.FieldCropNone,
	)
	if err := requireSameStatus(res, err); err != nil {
		return err
	}
	before, err := crewResourcesTx(tx, id)
	if err != nil {
		return err
	}
	if err := writeCrews(tx, id, op); err != nil {
		return err
	}
	// o lucrare oprită pentru azi nu ține resursele ocupate; le verifică pornirea următoare
	var working bool
	if err := tx.QueryRow(`SELECT EXISTS (SELECT 1 FROM field_operation_sessions WHERE field_operation_id = $1 AND ended_at IS NULL)`, id).Scan(&working); err != nil {
		return err
	}
	if working {
		after, err := crewResourcesTx(tx, id)
		if err != nil {
			return err
		}
		if err := requireFreeResources(tx, addedResources(after, before)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (repo *FieldOperationRepo) UpdateNotes(id int64, from, to domain.FieldOperationStatus, notes string) error {
	return requireSameStatus(repo.db.Exec(`
		UPDATE field_operations SET notes = $1, status = $2, updated_at = NOW()
		WHERE id = $3 AND deleted_at IS NULL AND status = $4`, notes, to, id, from))
}

// requireSameStatus: actualizarea condiționată de status trebuie să fi găsit lucrarea.
func requireSameStatus(res sql.Result, err error) error {
	if err := requireActiveRow(res, err); err != nil {
		if errors.Is(err, repository.ErrFieldOperationNotActive) {
			return repository.ErrFieldOperationStatusChanged
		}
		return err
	}
	return nil
}

func (repo *FieldOperationRepo) UpdateStatus(id int64, status domain.FieldOperationStatus) error {
	query := `
		UPDATE field_operations SET
			status     = $1,
			updated_at = NOW()
		WHERE id = $2 AND deleted_at IS NULL
	`
	_, err := repo.db.Exec(query, status, id)
	return err
}

// Delete șterge (soft) doar o lucrare planificată sau anulată, fără mișcări de stoc (T98). Condiția
// e în aceeași actualizare: o finalizare care ajunge în paralel blochează rândul, iar ștergerea
// vede apoi statusul nou și nu mai șterge nimic.
func (repo *FieldOperationRepo) Delete(id int64) error {
	res, err := repo.db.Exec(`
		UPDATE field_operations SET deleted_at = NOW()
		WHERE id = $1 AND deleted_at IS NULL AND status IN ($2, $3)
		  AND NOT EXISTS (SELECT 1 FROM stock_movements WHERE field_operation_id = $1)`,
		id, domain.FieldOperationStatusPlanned, domain.FieldOperationStatusCanceled)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return repository.ErrFieldOperationNotDeletable
	}
	return nil
}

// GetOverdueInProgress returnează lucrările în lucru ale căror ore lucrate (zilele de lucru, T60)
// depășesc timpul estimat din planificare și care nu au fost încă notificate. Noaptea dintre
// zile nu contează: depășirea vine din ore lucrate, nu de pe ceas.
func (repo *FieldOperationRepo) GetOverdueInProgress(now time.Time) ([]dto.OverdueFieldOperation, error) {
	query := `
		SELECT
			fo.id,
			f.name,
			` + fieldOperationTypeNameExpr + `,
			mc.operator_id,
			` + operatorNameExpr + `,
			ARRAY(
				SELECT c.operator_id FROM field_operation_crews c
				JOIN users cu ON cu.id = c.operator_id AND cu.deleted_at IS NULL
				WHERE c.field_operation_id = fo.id
				ORDER BY c.position, c.id
			),
			fo.planned_start_at,
			fo.planned_end_at,
			` + workScheduleColumns + `,
			` + workedSecondsSQL("$2::timestamptz") + `
		FROM field_operations fo
		JOIN fields f           ON f.id  = fo.field_id
		` + mainCrewJoin + operatorJoin + `
		LEFT JOIN farm_settings fs ON fs.id = 1
		WHERE fo.deleted_at IS NULL
		  AND fo.status = $1
		  AND fo.planned_start_at IS NOT NULL
		  AND fo.planned_end_at > fo.planned_start_at
		  AND fo.overdue_notified_at IS NULL
		ORDER BY fo.planned_end_at ASC, fo.id ASC
	`
	rows, err := repo.db.Query(query, domain.FieldOperationStatusInProgress, now)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	result := make([]dto.OverdueFieldOperation, 0)
	for rows.Next() {
		var item dto.OverdueFieldOperation
		var dayStart string
		var hoursPerDay, workedSeconds float64
		if err := rows.Scan(
			&item.ID,
			&item.FieldName,
			&item.OperationTypeName,
			&item.OperatorID,
			&item.OperatorName,
			pq.Array(&item.OperatorUserIDs),
			&item.PlannedStartAt,
			&item.PlannedEndAt,
			&dayStart, &hoursPerDay,
			&workedSeconds,
		); err != nil {
			return nil, err
		}
		schedule := domain.NewWorkSchedule(dayStart, hoursPerDay)
		item.PlannedWorkHours = schedule.PlannedHours(*item.PlannedStartAt, item.PlannedEndAt)
		item.WorkedHours = math.Round(workedSeconds/36) / 100
		if item.WorkedHours > item.PlannedWorkHours {
			result = append(result, item)
		}
	}
	return result, rows.Err()
}

// MarkOverdueNotified reține momentul în care s-a trimis notificarea de depășire.
func (repo *FieldOperationRepo) MarkOverdueNotified(id int64, at time.Time) error {
	_, err := repo.db.Exec(`
		UPDATE field_operations SET
			overdue_notified_at = $1
		WHERE id = $2 AND deleted_at IS NULL
	`, at, id)
	return err
}

// MarkStarted trece lucrarea în lucru, păstrează momentul primei porniri și deschide ziua de
// lucru (T60); dacă una e deja deschisă, nu deschide alta. Resursele lucrării rămân blocate până la
// final: din două porniri simultane cu aceeași mașină, a doua o vede pe prima și e refuzată (T135).
func (repo *FieldOperationRepo) MarkStarted(id int64, at time.Time, by *int64) error {
	tx, err := repo.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	// doar o lucrare încă activă: o pornire care ajunge după finalizare n-o readuce în lucru (T96)
	res, err := tx.Exec(`
		UPDATE field_operations SET
			status          = $1,
			actual_start_at = COALESCE(actual_start_at, $2),
			updated_at      = NOW()
		WHERE id = $3 AND deleted_at IS NULL AND status IN ($4, $1)
	`, domain.FieldOperationStatusInProgress, at, id, domain.FieldOperationStatusPlanned)
	if err := requireActiveRow(res, err); err != nil {
		return err
	}
	// echipajele se citesc după blocarea lucrării: o editare simultană nu le mai poate schimba (T135)
	resources, err := crewResourcesTx(tx, id)
	if err != nil {
		return err
	}
	if err := requireFreeResources(tx, resources); err != nil {
		return err
	}
	if _, err := tx.Exec(`
		INSERT INTO field_operation_sessions (field_operation_id, started_at, started_by)
		-- o pornire trimisă mai târziu de pe telefon (T71) nu poate începe înainte de ziua anterioară
		VALUES ($1, GREATEST($2::timestamptz, COALESCE(
			(SELECT MAX(ended_at) FROM field_operation_sessions WHERE field_operation_id = $1), $2::timestamptz)), $3)
		ON CONFLICT (field_operation_id) WHERE ended_at IS NULL DO NOTHING
	`, id, at, by); err != nil {
		return err
	}
	return tx.Commit()
}

// Complete înregistrează datele reale ale finalizării. Dacă operațiunea nu a fost pornită
// explicit, momentul pornirii devine începutul planificat (sau momentul finalizării).
func (repo *FieldOperationRepo) Complete(tx *sql.Tx, id int64, completion domain.FieldOperationCompletion, at time.Time) error {
	query := `
		UPDATE field_operations SET
			status            = $1,
			actual_start_at   = COALESCE(actual_start_at, planned_start_at, $2),
			actual_end_at     = $2,
			-- „Am terminat” = toată suprafața planificată (T63); progresul zilnic nu mai contează
			area_completed_ha = COALESCE($3, area_planned_ha, area_completed_ha),
			machine_hours     = COALESCE($4, machine_hours),
			completion_notes  = $5,
			progress_percent  = 100,
			updated_at        = NOW()
		WHERE id = $6 AND deleted_at IS NULL AND status IN ($7, $8)
	`
	// condiția pe status e verificarea care contează (T96): Postgres blochează rândul, iar a doua
	// finalizare simultană așteaptă commit-ul primei și apoi nu mai găsește lucrarea activă
	res, err := tx.Exec(query,
		domain.FieldOperationStatusCompleted,
		at,
		completion.AreaCompletedHa,
		completion.MachineHours,
		completion.Notes,
		id,
		domain.FieldOperationStatusPlanned,
		domain.FieldOperationStatusInProgress,
	)
	if err := requireActiveRow(res, err); err != nil {
		return err
	}
	return closeSessionsOnCompletion(tx, id, at)
}

// requireActiveRow întoarce ErrFieldOperationNotActive când actualizarea n-a găsit lucrarea activă.
func requireActiveRow(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return repository.ErrFieldOperationNotActive
	}
	return nil
}

// closeSessionsOnCompletion închide ziua de lucru deschisă la 100%. O lucrare finalizată fără
// nicio zi de lucru (n-a fost pornită) primește una, de la pornirea reală la finalizare.
func closeSessionsOnCompletion(tx *sql.Tx, id int64, at time.Time) error {
	if _, err := tx.Exec(`
		UPDATE field_operation_sessions SET
			ended_at = GREATEST($2, started_at), progress_percent = 100, updated_at = NOW()
		WHERE field_operation_id = $1 AND ended_at IS NULL
	`, id, at); err != nil {
		return err
	}
	_, err := tx.Exec(`
		INSERT INTO field_operation_sessions (field_operation_id, started_at, ended_at, progress_percent)
		SELECT fo.id, LEAST(fo.actual_start_at, $2), $2, 100
		FROM field_operations fo
		WHERE fo.id = $1 AND fo.actual_start_at IS NOT NULL
		  AND NOT EXISTS (SELECT 1 FROM field_operation_sessions ws WHERE ws.field_operation_id = fo.id)
	`, id, at)
	return err
}

func (repo *FieldOperationRepo) GetAssetCompatibility(templateID int64, machineID, implementID *int64) (*domain.AssetCompatibility, error) {
	var c domain.AssetCompatibility
	err := repo.db.QueryRow(`
		SELECT
			ARRAY(SELECT machine_type FROM template_machine_types WHERE template_id = $1 ORDER BY machine_type),
			ARRAY(SELECT implement_type FROM template_implement_types WHERE template_id = $1 ORDER BY implement_type),
			COALESCE((SELECT type FROM machines WHERE id = $2), ''),
			COALESCE((SELECT type FROM implements WHERE id = $3), '')`,
		templateID, machineID, implementID,
	).Scan(pq.Array(&c.TemplateMachineTypes), pq.Array(&c.TemplateImplementTypes), &c.MachineType, &c.ImplementType)
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (repo *FieldOperationRepo) ArchivedReferences(refs repository.FieldOperationReferences) ([]string, error) {
	rows, err := repo.db.Query(`
		SELECT 'terenul' FROM fields WHERE id::text = $1 AND deleted_at IS NOT NULL
		UNION ALL SELECT 'template-ul' FROM operation_templates WHERE id = $2 AND deleted_at IS NOT NULL
		UNION ALL (SELECT 'mașina ' || name FROM machines WHERE id = ANY($3) AND deleted_at IS NOT NULL ORDER BY name)
		UNION ALL (SELECT 'echipamentul ' || name FROM implements WHERE id = ANY($4) AND deleted_at IS NOT NULL ORDER BY name)
		UNION ALL (SELECT 'operatorul ' || `+userNameExpr("u", "up")+`
			FROM users u LEFT JOIN user_profiles up ON up.user_id = u.id
			WHERE u.id = ANY($5) AND u.deleted_at IS NOT NULL ORDER BY 1)`,
		refs.FieldID, refs.TemplateID, pq.Array(refs.MachineIDs), pq.Array(refs.ImplementIDs), pq.Array(refs.OperatorIDs))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var archived []string
	for rows.Next() {
		var label string
		if err := rows.Scan(&label); err != nil {
			return nil, err
		}
		archived = append(archived, label)
	}
	return archived, rows.Err()
}

// NonOperators: în echipaje intră doar conturile care lucrează pe teren: rolul lor vede doar lucrările proprii (T101, T148).
func (repo *FieldOperationRepo) NonOperators(ids []int64) ([]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := repo.db.Query(`
		SELECT CASE WHEN u.id IS NULL THEN 'utilizatorul #' || x.id ELSE `+userNameExpr("u", "up")+` END
		FROM unnest($1::bigint[]) AS x(id)
		LEFT JOIN users u ON u.id = x.id
		LEFT JOIN roles r ON r.id = u.role_id
		LEFT JOIN user_profiles up ON up.user_id = u.id
		WHERE r.data_scope IS DISTINCT FROM 'own'
		ORDER BY 1`, pq.Array(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, rows.Err()
}

// FieldAreaHa: limita suprafeței unei lucrări (T105).
func (repo *FieldOperationRepo) FieldAreaHa(fieldID string) (*float64, error) {
	var area sql.NullFloat64
	err := repo.db.QueryRow(`SELECT area_ha FROM fields WHERE id::text = $1`, fieldID).Scan(&area)
	if err == sql.ErrNoRows || (err == nil && !area.Valid) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &area.Float64, nil
}

func (repo *FieldOperationRepo) GetTemplateOperationType(templateID int64) (domain.OperationType, error) {
	var t domain.OperationType
	err := repo.db.QueryRow(`SELECT operation_type FROM operation_templates WHERE id = $1`, templateID).Scan(&t)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return t, err
}

func (repo *FieldOperationRepo) GetTemplateResources(templateID int64) ([]domain.TemplateResourceUsage, error) {
	rows, err := repo.db.Query(`
		SELECT tr.resource_id, r.name, r.category, r.unit, tr.quantity_per_unit, r.price_per_unit
		FROM template_resources tr
		JOIN resources r ON r.id = tr.resource_id
		WHERE tr.template_id = $1
		ORDER BY r.name`, templateID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []domain.TemplateResourceUsage{}
	for rows.Next() {
		var item domain.TemplateResourceUsage
		if err := rows.Scan(&item.ResourceID, &item.ResourceName, &item.Category, &item.Unit, &item.QuantityPerUnit, &item.PricePerUnit); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (repo *FieldOperationRepo) LastWorkEnd(id int64) (*time.Time, error) {
	var end sql.NullTime
	err := repo.db.QueryRow(`
		SELECT MAX(ended_at) FROM field_operation_sessions
		WHERE field_operation_id = $1
		HAVING COUNT(*) FILTER (WHERE ended_at IS NULL) = 0`, id).Scan(&end)
	if err == sql.ErrNoRows || !end.Valid {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &end.Time, nil
}

func (repo *FieldOperationRepo) WorkedHoursSinceMeter(tx *sql.Tx, id, machineID int64) (float64, error) {
	// utilajul rămâne blocat până la finalul tranzacției: anularea simultană a unei alimentări îi
	// reface contorul fie înainte, fie după orele adăugate aici (T136)
	if _, err := tx.Exec(`SELECT 1 FROM machines WHERE id = $1 FOR UPDATE`, machineID); err != nil {
		return 0, err
	}
	var seconds float64
	err := tx.QueryRow(`
		WITH reading AS (
			SELECT COALESCE(MAX(refueled_at), '-infinity'::timestamptz) AS at FROM machine_refuels
			WHERE machine_id = $2 AND cancelled_at IS NULL AND hour_meter IS NOT NULL
		)
		SELECT COALESCE(SUM(LEAST(EXTRACT(EPOCH FROM ws.ended_at - GREATEST(ws.started_at, reading.at)), 86400)), 0)::float8
		FROM field_operation_sessions ws, reading
		WHERE ws.field_operation_id = $1 AND ws.ended_at > reading.at`, id, machineID).Scan(&seconds)
	return math.Round(seconds/36) / 100, err
}

func (repo *FieldOperationRepo) AddMachineHours(tx *sql.Tx, machineID int64, hours float64) error {
	_, err := tx.Exec(`
		UPDATE machines
		SET operating_hours = COALESCE(operating_hours, 0) + $1, updated_at = NOW()
		WHERE id = $2 AND deleted_at IS NULL`, hours, machineID)
	return err
}

// ListWeatherPlans întoarce lucrările planificate sau în lucru care au zile în [from, to) și un
// template cu cel puțin un prag de vreme (T80).
func (r *FieldOperationRepo) ListWeatherPlans(from, to time.Time) ([]domain.WeatherPlan, error) {
	rows, err := r.db.Query(`
		SELECT fo.id, fo.planned_start_at, fo.planned_end_at, t.weather_max_precipitation_mm,
		       t.weather_max_wind_kmh, t.weather_min_temperature_c, t.weather_max_temperature_c
		FROM field_operations fo
		JOIN operation_templates t ON t.id = fo.operation_template_id
		WHERE fo.deleted_at IS NULL
		  AND fo.status IN ('planned', 'in_progress')
		  AND fo.planned_start_at IS NOT NULL
		  AND fo.planned_start_at < $2
		  AND COALESCE(fo.planned_end_at, fo.planned_start_at) >= $1
		  AND (t.weather_max_precipitation_mm IS NOT NULL OR t.weather_max_wind_kmh IS NOT NULL
		       OR t.weather_min_temperature_c IS NOT NULL OR t.weather_max_temperature_c IS NOT NULL)
		ORDER BY fo.planned_start_at, fo.id`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var plans []domain.WeatherPlan
	for rows.Next() {
		var plan domain.WeatherPlan
		if err := rows.Scan(&plan.FieldOperationID, &plan.PlannedStartAt, &plan.PlannedEndAt,
			&plan.Limits.MaxPrecipitationMM, &plan.Limits.MaxWindKmh, &plan.Limits.MinTemperatureC,
			&plan.Limits.MaxTemperatureC); err != nil {
			return nil, err
		}
		plans = append(plans, plan)
	}
	return plans, rows.Err()
}

// UpdateSchedule mută intervalul planificat al lucrării (T78), fără să atingă echipajele sau
// restul datelor; un sfârșit nou repornește avertismentul de depășire.
func (repo *FieldOperationRepo) UpdateSchedule(id int64, start time.Time, end *time.Time) error {
	result, err := repo.db.Exec(`
		UPDATE field_operations
		SET planned_start_at = $2,
		    planned_end_at = $3,
		    overdue_notified_at = CASE WHEN planned_end_at IS DISTINCT FROM $3 THEN NULL ELSE overdue_notified_at END,
		    updated_at = NOW()
		WHERE id = $1 AND deleted_at IS NULL`, id, start, end)
	if err != nil {
		return err
	}
	if rows, _ := result.RowsAffected(); rows == 0 {
		return sql.ErrNoRows
	}
	return nil
}
