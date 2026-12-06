package postgres

import (
	"database/sql"
	"math"
	"time"

	"agri-api/internal/domain"
)

type WorkSessionRepo struct {
	db *sql.DB
}

func NewWorkSessionRepo(db *sql.DB) *WorkSessionRepo {
	return &WorkSessionRepo{db: db}
}

const workSessionLockColumns = `id, field_operation_id, started_at, ended_at, progress_percent, auto_closed, needs_review`

func scanLockedSession(row *sql.Row) (*domain.WorkSession, error) {
	var session domain.WorkSession
	var endedAt sql.NullTime
	var progress sql.NullInt64
	err := row.Scan(&session.ID, &session.FieldOperationID, &session.StartedAt, &endedAt, &progress,
		&session.AutoClosed, &session.NeedsReview)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if endedAt.Valid {
		session.EndedAt = &endedAt.Time
	}
	if progress.Valid {
		value := int(progress.Int64)
		session.ProgressPercent = &value
	}
	return &session, nil
}

func (repo *WorkSessionRepo) LockOpen(tx *sql.Tx, operationID int64) (*domain.WorkSession, error) {
	return scanLockedSession(tx.QueryRow(`SELECT `+workSessionLockColumns+`
		FROM field_operation_sessions WHERE field_operation_id = $1 AND ended_at IS NULL
		FOR UPDATE`, operationID))
}

func (repo *WorkSessionRepo) LockLast(tx *sql.Tx, operationID int64) (*domain.WorkSession, error) {
	return scanLockedSession(tx.QueryRow(`SELECT `+workSessionLockColumns+`
		FROM field_operation_sessions WHERE field_operation_id = $1
		ORDER BY started_at DESC, id DESC LIMIT 1
		FOR UPDATE`, operationID))
}

func (repo *WorkSessionRepo) Close(tx *sql.Tx, sessionID int64, endedAt time.Time, progress *int, endedBy *int64, auto bool) error {
	_, err := tx.Exec(`
		UPDATE field_operation_sessions SET
			ended_at         = GREATEST($2, started_at),
			progress_percent = COALESCE($3, progress_percent),
			ended_by         = $4,
			auto_closed      = $5,
			needs_review     = $5,
			updated_at       = NOW()
		WHERE id = $1 AND ended_at IS NULL`,
		sessionID, endedAt, progress, endedBy, auto)
	return err
}

func (repo *WorkSessionRepo) CorrectAutoClosedEnd(tx *sql.Tx, sessionID int64, endedAt time.Time) error {
	_, err := tx.Exec(`
		UPDATE field_operation_sessions SET
			ended_at = GREATEST($2, started_at), auto_closed = FALSE, needs_review = FALSE, updated_at = NOW()
		WHERE id = $1 AND auto_closed`, sessionID, endedAt)
	return err
}

func (repo *WorkSessionRepo) SetProgress(tx *sql.Tx, sessionID int64, progress int, endedBy *int64) error {
	_, err := tx.Exec(`
		UPDATE field_operation_sessions SET
			progress_percent = $2, ended_by = COALESCE(ended_by, $3), updated_at = NOW()
		WHERE id = $1`, sessionID, progress, endedBy)
	return err
}

func (repo *WorkSessionRepo) SetOperationProgress(tx *sql.Tx, operationID int64, progress int) error {
	_, err := tx.Exec(`
		UPDATE field_operations SET
			progress_percent  = $2::smallint,
			area_completed_ha = CASE WHEN area_planned_ha IS NULL THEN area_completed_ha
			                         ELSE ROUND((area_planned_ha * $2::int / 100.0)::numeric, 2) END,
			updated_at        = NOW()
		WHERE id = $1 AND deleted_at IS NULL`, operationID, progress)
	return err
}

var workSessionSelect = `
	SELECT ws.id, ws.field_operation_id, ws.started_at, ws.ended_at,
		EXTRACT(EPOCH FROM COALESCE(ws.ended_at, NOW()) - ws.started_at)::float8,
		ws.progress_percent, ws.auto_closed, ws.needs_review,
		` + userNameExprNullable("su", "sp") + `,
		` + userNameExprNullable("eu", "ep") + `
	FROM field_operation_sessions ws
	LEFT JOIN users su         ON su.id = ws.started_by
	LEFT JOIN user_profiles sp ON sp.user_id = ws.started_by
	LEFT JOIN users eu         ON eu.id = ws.ended_by
	LEFT JOIN user_profiles ep ON ep.user_id = ws.ended_by`

// userNameExprNullable este numele contului sau NULL fără cont.
func userNameExprNullable(user, profile string) string {
	return "CASE WHEN " + user + ".id IS NULL THEN NULL ELSE " + userNameExpr(user, profile) + " END"
}

func scanWorkSession(row interface{ Scan(...interface{}) error }) (domain.WorkSession, error) {
	var session domain.WorkSession
	var endedAt sql.NullTime
	var progress sql.NullInt64
	var seconds float64
	var startedBy, endedBy sql.NullString
	err := row.Scan(&session.ID, &session.FieldOperationID, &session.StartedAt, &endedAt, &seconds,
		&progress, &session.AutoClosed, &session.NeedsReview, &startedBy, &endedBy)
	if err != nil {
		return session, err
	}
	if endedAt.Valid {
		session.EndedAt = &endedAt.Time
	}
	if progress.Valid {
		value := int(progress.Int64)
		session.ProgressPercent = &value
	}
	session.Hours = math.Round(seconds/36) / 100
	session.StartedByName = nullStringPtr(startedBy)
	session.EndedByName = nullStringPtr(endedBy)
	return session, nil
}

func (repo *WorkSessionRepo) List(operationID int64) ([]domain.WorkSession, error) {
	rows, err := repo.db.Query(workSessionSelect+`
		WHERE ws.field_operation_id = $1
		ORDER BY ws.started_at, ws.id`, operationID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	sessions := []domain.WorkSession{}
	for rows.Next() {
		session, err := scanWorkSession(rows)
		if err != nil {
			return nil, err
		}
		sessions = append(sessions, session)
	}
	return sessions, rows.Err()
}

func (repo *WorkSessionRepo) GetByID(operationID, sessionID int64) (*domain.WorkSession, error) {
	session, err := scanWorkSession(repo.db.QueryRow(workSessionSelect+`
		WHERE ws.field_operation_id = $1 AND ws.id = $2`, operationID, sessionID))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &session, nil
}

func (repo *WorkSessionRepo) ListOpen() ([]domain.OpenWorkSession, error) {
	rows, err := repo.db.Query(`
		SELECT ws.id, ws.field_operation_id, ws.started_at, mc.operator_id, fo.planned_end_at,
			` + workScheduleColumns + `
		FROM field_operation_sessions ws
		JOIN field_operations fo ON fo.id = ws.field_operation_id AND fo.deleted_at IS NULL
		` + mainCrewJoin + operatorJoin + `
		LEFT JOIN farm_settings fs ON fs.id = 1
		WHERE ws.ended_at IS NULL
		ORDER BY ws.started_at, ws.id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	sessions := []domain.OpenWorkSession{}
	for rows.Next() {
		var session domain.OpenWorkSession
		var operatorID sql.NullInt64
		var plannedEnd sql.NullTime
		var dayStart string
		var hours float64
		if err := rows.Scan(&session.ID, &session.FieldOperationID, &session.StartedAt, &operatorID, &plannedEnd, &dayStart, &hours); err != nil {
			return nil, err
		}
		if operatorID.Valid {
			session.OperatorID = &operatorID.Int64
		}
		if plannedEnd.Valid {
			session.PlannedEnd = &plannedEnd.Time
		}
		session.Schedule = domain.NewWorkSchedule(dayStart, hours)
		sessions = append(sessions, session)
	}
	return sessions, rows.Err()
}

func (repo *WorkSessionRepo) Overlaps(tx *sql.Tx, operationID int64, startedAt, endedAt time.Time, excludeID int64) (bool, error) {
	var overlaps bool
	err := tx.QueryRow(`
		SELECT EXISTS (
			SELECT 1 FROM field_operation_sessions
			WHERE field_operation_id = $1 AND id <> $4
			  AND started_at < $3 AND COALESCE(ended_at, 'infinity'::timestamptz) > $2)`,
		operationID, startedAt, endedAt, excludeID).Scan(&overlaps)
	return overlaps, err
}

func (repo *WorkSessionRepo) ProgressAround(tx *sql.Tx, operationID int64, at time.Time) (*int, *int, error) {
	var before, after sql.NullInt64
	err := tx.QueryRow(`
		SELECT
			(SELECT MAX(progress_percent) FROM field_operation_sessions WHERE field_operation_id = $1 AND started_at < $2),
			(SELECT MIN(progress_percent) FROM field_operation_sessions WHERE field_operation_id = $1 AND started_at > $2)`,
		operationID, at).Scan(&before, &after)
	if err != nil {
		return nil, nil, err
	}
	return nullIntPtr(before), nullIntPtr(after), nil
}

func (repo *WorkSessionRepo) AddClosed(tx *sql.Tx, operationID int64, startedAt, endedAt time.Time, progress *int, by *int64) (int64, error) {
	var id int64
	if err := tx.QueryRow(`
		INSERT INTO field_operation_sessions (field_operation_id, started_at, ended_at, progress_percent, started_by, ended_by)
		VALUES ($1, $2, $3, $4, $5, $5)
		RETURNING id`, operationID, startedAt, endedAt, progress, by).Scan(&id); err != nil {
		return 0, err
	}
	_, err := tx.Exec(`
		UPDATE field_operations SET
			status          = CASE WHEN status = 'planned' THEN 'in_progress' ELSE status END,
			actual_start_at = LEAST(COALESCE(actual_start_at, $2), $2),
			updated_at      = NOW()
		WHERE id = $1 AND deleted_at IS NULL`, operationID, startedAt)
	return id, err
}

func (repo *WorkSessionRepo) Review(sessionID int64, startedAt, endedAt time.Time) error {
	_, err := repo.db.Exec(`
		UPDATE field_operation_sessions SET
			started_at = $2, ended_at = $3, needs_review = FALSE, updated_at = NOW()
		WHERE id = $1 AND ended_at IS NOT NULL`, sessionID, startedAt, endedAt)
	return err
}
