package repository

import (
	"database/sql"
	"time"

	"agri-api/internal/domain"
)

// WorkSessionRepository păstrează zilele de lucru ale lucrărilor (T60). Deschiderea și închiderea
// la finalizare le face FieldOperationRepository, odată cu statusul lucrării.
type WorkSessionRepository interface {
	// LockOpen citește ziua de lucru deschisă a lucrării cu FOR UPDATE; nil dacă nu e niciuna.
	LockOpen(tx *sql.Tx, operationID int64) (*domain.WorkSession, error)
	// LockLast citește ultima zi de lucru a lucrării cu FOR UPDATE; nil dacă nu e niciuna.
	LockLast(tx *sql.Tx, operationID int64) (*domain.WorkSession, error)
	// Close închide ziua de lucru; cu progress nil, progresul ei rămâne cel de dinainte.
	Close(tx *sql.Tx, sessionID int64, endedAt time.Time, progress *int, endedBy *int64, auto bool) error
	// SetProgress pune progresul pe ziua de lucru dată, fără să-i schimbe orele.
	SetProgress(tx *sql.Tx, sessionID int64, progress int, endedBy *int64) error
	// SetOperationProgress pune progresul lucrării și suprafața realizată = procent × suprafața.
	SetOperationProgress(tx *sql.Tx, operationID int64, progress int) error
	List(operationID int64) ([]domain.WorkSession, error)
	GetByID(operationID, sessionID int64) (*domain.WorkSession, error)
	// ListOpen întoarce zilele de lucru deschise, cu programul operatorului principal.
	ListOpen() ([]domain.OpenWorkSession, error)
	// Review corectează orele unei zile de lucru închise și o scoate din „de verificat”.
	Review(sessionID int64, startedAt, endedAt time.Time) error
}
