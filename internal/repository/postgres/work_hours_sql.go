package postgres

import (
	"strings"

	"agri-api/internal/domain"
)

// workDayHoursExpr: orele pe zi ale operatorului principal al lucrării (alias fo) sau ale fermei.
// Nu cere join-uri: folosit și de rapoarte, unde profilul operatorului nu e în FROM.
const workDayHoursExpr = `COALESCE((
		SELECT COALESCE(wup.work_hours_per_day, wfs.work_hours_per_day)
		FROM farm_settings wfs
		LEFT JOIN field_operation_crews wc ON wc.field_operation_id = fo.id AND wc.role = 'main'
		LEFT JOIN user_profiles wup ON wup.user_id = wc.operator_id
		WHERE wfs.id = 1
		LIMIT 1), 8)`

// workedSecondsSQL: secundele lucrate pe lucrare (alias fo), din zilele de lucru (T61, varianta A);
// ziua deschisă se socotește până la `now`. O „zi” mai lungă de 24 h nu e o zi de lucru reală
// (lucrări vechi, pornite și finalizate peste zile): se socotește zile × program (varianta C).
func workedSecondsSQL(now string) string {
	return strings.NewReplacer("{now}", now, "{tz}", domain.FarmTimeZone, "{hours}", workDayHoursExpr).Replace(`(
		SELECT COALESCE(SUM(CASE
			WHEN COALESCE(ws.ended_at, {now}) - ws.started_at > INTERVAL '24 hours'
				THEN ((COALESCE(ws.ended_at, {now}) AT TIME ZONE '{tz}')::date - (ws.started_at AT TIME ZONE '{tz}')::date + 1)
					* {hours} * 3600
			ELSE EXTRACT(EPOCH FROM COALESCE(ws.ended_at, {now}) - ws.started_at)
		END), 0)::float8
		FROM field_operation_sessions ws WHERE ws.field_operation_id = fo.id)`)
}

// workedSecondsExpr: secundele lucrate până acum.
var workedSecondsExpr = workedSecondsSQL("NOW()")

// operationHoursExpr: orele lucrării (alias fo) pentru rapoarte: din zilele de lucru; o lucrare
// veche, fără zile de lucru, păstrează orele de mașină tastate la finalizare.
var operationHoursExpr = `COALESCE(NULLIF(` + workedSecondsExpr + `, 0) / 3600.0, fo.machine_hours, 0)`

// machineHoursExpr: orele utilajului principal: cele tastate (date vechi) sau orele lucrării.
var machineHoursExpr = `COALESCE(fo.machine_hours, ` + workedSecondsExpr + ` / 3600.0)`
