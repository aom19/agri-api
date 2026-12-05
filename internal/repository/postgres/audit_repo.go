package postgres

import (
	"agri-api/internal/domain"
	"database/sql"
	"encoding/json"
	"fmt"
)

type AuditRepo struct {
	db *sql.DB
}

func NewAuditRepo(db *sql.DB) *AuditRepo {
	return &AuditRepo{db: db}
}

func (r *AuditRepo) Log(entry *domain.AuditEntry) error {
	var changesJSON []byte
	if entry.Changes != nil {
		var err error
		changesJSON, err = json.Marshal(entry.Changes)
		if err != nil {
			changesJSON = nil
		}
	}

	_, err := r.db.Exec(`
		INSERT INTO audit_log (entity_type, entity_id, action, actor_id, changes)
		VALUES ($1, $2, $3, $4, $5)`,
		entry.EntityType, entry.EntityID, entry.Action, entry.ActorID, changesJSON,
	)
	return err
}

var auditSelect = `
		SELECT
			al.id,
			al.entity_type,
			al.entity_id,
			COALESCE(
				m.name,
				i.name,
				f.name,
				-- tipurile de resurse nu mai există (T49); intrările vechi își păstrează numele din changes
				CASE WHEN al.entity_type = 'resource_type' THEN al.changes->>'name' END,
				r.name,
				sr.name,
				CASE WHEN ou.id IS NOT NULL THEN ` + operatorNameExpr + ` END,
				pl.name,
				NULLIF(BTRIM(CONCAT_WS(' ', eup.first_name, eup.last_name)), ''),
				eu.email,
				NULLIF(BTRIM(CONCAT_WS(' - ', ` + fieldOperationTypeNameExpr + `, fof.name)), '')
			) AS entity_name,
			al.action,
			al.actor_id,
			-- numele din profil sau, fără profil completat, e-mailul contului
			COALESCE(NULLIF(BTRIM(CONCAT_WS(' ', up.first_name, up.last_name)), ''), au.email) AS actor_name,
			al.changes,
			al.created_at
		FROM audit_log al
		LEFT JOIN users au ON au.id = al.actor_id
		LEFT JOIN user_profiles up ON up.user_id = al.actor_id
		LEFT JOIN machines m ON al.entity_type = 'machine' AND m.id::text = al.entity_id
		LEFT JOIN implements i ON al.entity_type = 'implement' AND i.id::text = al.entity_id
		LEFT JOIN fields f ON al.entity_type = 'field' AND f.id::text = al.entity_id
		LEFT JOIN resources r ON al.entity_type = 'resource' AND r.id::text = al.entity_id
		LEFT JOIN resources sr ON al.entity_type = 'stock' AND sr.id::text = al.entity_id
		LEFT JOIN users ou ON al.entity_type = 'operator' AND ou.id::text = al.entity_id
		LEFT JOIN user_profiles oup ON oup.user_id = ou.id
		LEFT JOIN operation_templates pl ON al.entity_type = 'operation_template' AND pl.id::text = al.entity_id
		LEFT JOIN users eu ON al.entity_type = 'user' AND eu.id::text = al.entity_id
		LEFT JOIN user_profiles eup ON eup.user_id = eu.id
		LEFT JOIN field_operations fo ON al.entity_type = 'field_operation' AND fo.id::text = al.entity_id
		LEFT JOIN fields fof ON fof.id = fo.field_id
		WHERE 1=1`

// GetAll întoarce cele mai recente `limit` intrări (dashboard), filtrate opțional după entitate.
func (r *AuditRepo) GetAll(limit int, entityType, entityID string) ([]domain.AuditEntry, error) {
	entries, _, err := r.List(domain.AuditFilter{EntityType: entityType, EntityID: entityID}, &domain.PageRequest{Page: 1, PageSize: limit})
	return entries, err
}

// List întoarce intrările jurnalului, cele mai noi primele, filtrate după tipul și id-ul entității;
// cu page, doar pagina cerută și totalul.
func (r *AuditRepo) List(filter domain.AuditFilter, page *domain.PageRequest) ([]domain.AuditEntry, int, error) {
	query := auditSelect
	var args []interface{}
	if filter.EntityType != "" {
		args = append(args, filter.EntityType)
		query += fmt.Sprintf(" AND al.entity_type = $%d", len(args))
	}
	if filter.EntityID != "" {
		args = append(args, filter.EntityID)
		query += fmt.Sprintf(" AND al.entity_id = $%d", len(args))
	}
	return listPage(r.db, query, args, "al.created_at DESC, al.id DESC", page, func(rows *sql.Rows) (domain.AuditEntry, error) {
		var e domain.AuditEntry
		var changesRaw []byte
		var entityName sql.NullString
		var actorName sql.NullString
		if err := rows.Scan(&e.ID, &e.EntityType, &e.EntityID, &entityName, &e.Action, &e.ActorID, &actorName, &changesRaw, &e.CreatedAt); err != nil {
			return e, err
		}
		if entityName.Valid {
			e.EntityName = &entityName.String
		}
		if actorName.Valid {
			e.ActorName = &actorName.String
		}
		if changesRaw != nil {
			_ = json.Unmarshal(changesRaw, &e.Changes)
		}
		return e, nil
	})
}
