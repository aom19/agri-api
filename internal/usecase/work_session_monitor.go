package usecase

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"agri-api/internal/domain"
)

// WorkSessionMonitor închide periodic zilele de lucru uitate deschise (T60): la sfârșitul
// programului operatorului, marcate „de verificat”. Managerii și operatorul primesc o notificare.
type WorkSessionMonitor struct {
	service  *WorkSessionService
	notif    *NotificationService
	audit    *AuditService
	log      OverdueMonitorLogger
	interval time.Duration
}

func NewWorkSessionMonitor(service *WorkSessionService, notif *NotificationService, audit *AuditService,
	log OverdueMonitorLogger, interval time.Duration) *WorkSessionMonitor {
	if interval <= 0 {
		interval = time.Minute
	}
	return &WorkSessionMonitor{service: service, notif: notif, audit: audit, log: log, interval: interval}
}

// Start rulează o verificare imediat și apoi la fiecare interval, până când ctx este anulat.
func (m *WorkSessionMonitor) Start(ctx context.Context) {
	m.log.Infof("Work session monitor started (interval %s)", m.interval)
	m.RunOnce()
	ticker := time.NewTicker(m.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			m.log.Infof("Work session monitor stopped")
			return
		case <-ticker.C:
			m.RunOnce()
		}
	}
}

// RunOnce închide zilele uitate și întoarce câte a închis.
func (m *WorkSessionMonitor) RunOnce() int {
	closed, err := m.service.AutoClose()
	if err != nil {
		m.log.Errorf("Work session auto-close failed: %v", err)
	}
	for _, session := range closed {
		closedAt := session.CloseAt()
		entityID := strconv.FormatInt(session.FieldOperationID, 10)
		if m.notif != nil {
			var recipients []int64
			if session.OperatorID != nil {
				recipients = append(recipients, *session.OperatorID)
			}
			message := fmt.Sprintf(
				"Ziua de lucru pe lucrarea #%d a rămas deschisă și s-a închis singură la %s. Verifică orele.",
				session.FieldOperationID, closedAt.In(session.Schedule.Location).Format("15:04"))
			if err := m.notif.EmitToAudience(domain.NotifWorkSessionAutoClosed, "Zi de lucru închisă automat",
				message, "field_operation", entityID, recipients...); err != nil {
				m.log.Errorf("Work session #%d: notification failed: %v", session.ID, err)
			}
		}
		if m.audit != nil {
			m.audit.Log("field_operation", entityID, "session_auto_closed", nil, map[string]interface{}{
				"session_id": session.ID,
				"started_at": session.StartedAt,
				"ended_at":   closedAt,
			})
		}
	}
	if len(closed) > 0 {
		m.log.Infof("Work session monitor: %d session(s) auto-closed", len(closed))
	}
	return len(closed)
}
