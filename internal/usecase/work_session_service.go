package usecase

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/dto"
	"agri-api/internal/repository"
)

var (
	ErrInvalidWorkSession  = errors.New("invalid work session")
	ErrWorkSessionNotFound = errors.New("Ziua de lucru nu există")
)

// WorkSessionError explică de ce o zi de lucru nu poate fi oprită sau corectată.
type WorkSessionError struct{ Message string }

func (e *WorkSessionError) Error() string        { return e.Message }
func (e *WorkSessionError) Is(target error) bool { return target == ErrInvalidWorkSession }

// AutoCloseGrace: o zi de lucru uitată deschisă se închide la sfârșitul programului, dar abia la
// două ore după, ca operatorul care mai lucrează puțin peste program să apuce „Opresc pentru azi”.
const AutoCloseGrace = 2 * time.Hour

// WorkSessionService ține zilele de lucru ale lucrărilor (T60): „Opresc pentru azi” cu progresul,
// lista zilelor, corectarea orelor de către manager și închiderea zilelor uitate deschise.
type WorkSessionService struct {
	db       *sql.DB
	sessions repository.WorkSessionRepository
	ops      repository.FieldOperationRepository
	now      func() time.Time
}

func NewWorkSessionService(db *sql.DB, sessions repository.WorkSessionRepository, ops repository.FieldOperationRepository) *WorkSessionService {
	return &WorkSessionService{db: db, sessions: sessions, ops: ops, now: time.Now}
}

// WithClock înlocuiește ceasul (pentru teste).
func (s *WorkSessionService) WithClock(now func() time.Time) *WorkSessionService {
	s.now = now
	return s
}

// operation citește lucrarea; cu assignedUser, doar dacă operatorul e într-un echipaj al ei, iar
// cu mainOnly, doar dacă e în echipajul principal.
func (s *WorkSessionService) operation(id int64, assignedUser *int64, mainOnly bool) (*dto.FieldOperationResponse, error) {
	var op *dto.FieldOperationResponse
	var err error
	if assignedUser != nil {
		op, err = s.ops.GetByIDForAssignedUser(id, *assignedUser)
	} else {
		op, err = s.ops.GetByID(id)
	}
	if err != nil {
		return nil, err
	}
	if op == nil {
		return nil, ErrFieldOperationNotFound
	}
	if assignedUser != nil && mainOnly {
		if err := ensureMainOperator(op, *assignedUser); err != nil {
			return nil, err
		}
	}
	return op, nil
}

// Stop închide ziua de lucru cu progresul ales („Opresc pentru azi”). Lucrarea rămâne în lucru.
// Progresul nu scade și nu ajunge la 100%: lucrarea terminată se finalizează. Dacă ziua s-a închis
// deja singură, progresul se pune pe ea.
func (s *WorkSessionService) Stop(id int64, progress int, actorID *int64, assignedUser *int64) (*dto.FieldOperationResponse, error) {
	return s.StopAt(id, progress, nil, actorID, assignedUser)
}

// StopAt e Stop cu momentul real al apăsării, trimis de telefon după o pierdere a semnalului (T71).
// Dacă între timp ziua s-a închis singură la sfârșitul programului, primește ora reală și nu mai e
// „de verificat”.
func (s *WorkSessionService) StopAt(id int64, progress int, at *time.Time, actorID *int64, assignedUser *int64) (*dto.FieldOperationResponse, error) {
	endAt, err := pressTime(at, s.now())
	if err != nil {
		return nil, err
	}
	op, err := s.operation(id, assignedUser, true)
	if err != nil {
		return nil, err
	}
	if op.Status != string(domain.FieldOperationStatusInProgress) {
		return nil, &WorkSessionError{"Lucrarea nu este în lucru"}
	}
	if progress < 0 || progress >= 100 {
		return nil, &WorkSessionError{"Progresul trebuie să fie între 0 și 99%; pentru 100% folosește „Am terminat”"}
	}
	if progress < op.ProgressPercent {
		return nil, &WorkSessionError{fmt.Sprintf("Progresul nu poate scădea: lucrarea era deja la %d%%", op.ProgressPercent)}
	}

	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	open, err := s.sessions.LockOpen(tx, id)
	if err != nil {
		return nil, err
	}
	if open != nil {
		if err := s.sessions.Close(tx, open.ID, endAt, &progress, actorID, false); err != nil {
			return nil, err
		}
	} else {
		last, err := s.sessions.LockLast(tx, id)
		if err != nil {
			return nil, err
		}
		if last == nil {
			return nil, &WorkSessionError{"Lucrarea nu are nicio zi de lucru; apasă întâi „Încep lucrul”"}
		}
		if err := s.sessions.SetProgress(tx, last.ID, progress, actorID); err != nil {
			return nil, err
		}
		if at != nil && last.AutoClosed {
			if err := s.sessions.CorrectAutoClosedEnd(tx, last.ID, endAt); err != nil {
				return nil, err
			}
		}
	}
	if err := s.sessions.SetOperationProgress(tx, id, progress); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.ops.GetByID(id)
}

// List întoarce zilele de lucru ale lucrării, în ordine.
func (s *WorkSessionService) List(id int64, assignedUser *int64) ([]domain.WorkSession, error) {
	if _, err := s.operation(id, assignedUser, false); err != nil {
		return nil, err
	}
	return s.sessions.List(id)
}

// Review corectează orele unei zile de lucru închise (de obicei una închisă singură) și o scoate
// din „de verificat”.
func (s *WorkSessionService) Review(id, sessionID int64, startedAt, endedAt time.Time) (*domain.WorkSession, error) {
	session, err := s.sessions.GetByID(id, sessionID)
	if err != nil {
		return nil, err
	}
	if session == nil {
		return nil, ErrWorkSessionNotFound
	}
	if session.EndedAt == nil {
		return nil, &WorkSessionError{"Ziua de lucru e încă deschisă; se închide din „Opresc pentru azi”"}
	}
	if err := s.checkInterval(startedAt, endedAt); err != nil {
		return nil, err
	}
	if err := s.checkOverlap(id, startedAt, endedAt, sessionID); err != nil {
		return nil, err
	}
	if err := s.sessions.Review(sessionID, startedAt, endedAt); err != nil {
		return nil, err
	}
	return s.sessions.GetByID(id, sessionID)
}

// checkInterval: sfârșitul după început, nu în viitor, cel mult 24 de ore.
func (s *WorkSessionService) checkInterval(startedAt, endedAt time.Time) error {
	if !endedAt.After(startedAt) {
		return &WorkSessionError{"Sfârșitul trebuie să fie după început"}
	}
	if endedAt.After(s.now().Add(5 * time.Minute)) {
		return &WorkSessionError{"Sfârșitul nu poate fi în viitor"}
	}
	if endedAt.Sub(startedAt) > 24*time.Hour {
		return &WorkSessionError{"O zi de lucru nu poate depăși 24 de ore"}
	}
	return nil
}

func (s *WorkSessionService) checkOverlap(id int64, startedAt, endedAt time.Time, excludeID int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	overlaps, err := s.sessions.Overlaps(tx, id, startedAt, endedAt, excludeID)
	if err != nil {
		return err
	}
	if overlaps {
		return &WorkSessionError{"Intervalul se suprapune cu altă zi de lucru a lucrării"}
	}
	return nil
}

// AddDay adaugă o zi de lucru trecută, deja încheiată (T72): operatorul a uitat să apese sau
// managerul introduce în urmă zilele unei lucrări. Lucrarea planificată trece în lucru. Progresul
// (opțional, 0–99%) nu poate fi mai mic decât într-o zi de dinainte, nici mai mare decât într-una
// de după; dacă e cel mai mare, devine progresul lucrării.
func (s *WorkSessionService) AddDay(id int64, startedAt, endedAt time.Time, progress *int, actorID *int64) (*domain.WorkSession, error) {
	op, err := s.ops.GetByID(id)
	if err != nil {
		return nil, err
	}
	if op == nil {
		return nil, ErrFieldOperationNotFound
	}
	if op.Status != string(domain.FieldOperationStatusPlanned) && op.Status != string(domain.FieldOperationStatusInProgress) {
		return nil, &WorkSessionError{"Zilele de lucru se adaugă doar la lucrările planificate sau în lucru"}
	}
	if err := s.checkInterval(startedAt, endedAt); err != nil {
		return nil, err
	}
	if progress != nil && (*progress < 0 || *progress >= 100) {
		return nil, &WorkSessionError{"Progresul trebuie să fie între 0 și 99%; pentru 100% finalizează lucrarea"}
	}

	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	overlaps, err := s.sessions.Overlaps(tx, id, startedAt, endedAt, 0)
	if err != nil {
		return nil, err
	}
	if overlaps {
		return nil, &WorkSessionError{"Intervalul se suprapune cu altă zi de lucru a lucrării"}
	}
	if progress != nil {
		before, after, err := s.sessions.ProgressAround(tx, id, startedAt)
		if err != nil {
			return nil, err
		}
		if before != nil && *progress < *before {
			return nil, &WorkSessionError{fmt.Sprintf("Progresul nu poate fi mai mic decât într-o zi de dinainte (%d%%)", *before)}
		}
		if after != nil && *progress > *after {
			return nil, &WorkSessionError{fmt.Sprintf("Progresul nu poate fi mai mare decât într-o zi de după (%d%%)", *after)}
		}
	}
	sessionID, err := s.sessions.AddClosed(tx, id, startedAt, endedAt, progress, actorID)
	if err != nil {
		return nil, err
	}
	if progress != nil && *progress > op.ProgressPercent {
		if err := s.sessions.SetOperationProgress(tx, id, *progress); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.sessions.GetByID(id, sessionID)
}

// AutoClose închide zilele de lucru uitate deschise după sfârșitul programului (plus AutoCloseGrace)
// și le marchează „de verificat”; ora de sfârșit este sfârșitul programului. Întoarce zilele închise.
func (s *WorkSessionService) AutoClose() ([]domain.OpenWorkSession, error) {
	open, err := s.sessions.ListOpen()
	if err != nil {
		return nil, err
	}
	now := s.now()
	closed := []domain.OpenWorkSession{}
	for _, session := range open {
		closeAt := session.CloseAt()
		if now.Before(closeAt.Add(AutoCloseGrace)) {
			continue
		}
		if err := s.closeAuto(session.ID, closeAt); err != nil {
			return closed, err
		}
		closed = append(closed, session)
	}
	return closed, nil
}

func (s *WorkSessionService) closeAuto(sessionID int64, at time.Time) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := s.sessions.Close(tx, sessionID, at, nil, nil, true); err != nil {
		return err
	}
	return tx.Commit()
}
