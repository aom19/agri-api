package domain

import "time"

type NotificationType string

const (
	NotifAssetUnavailable   NotificationType = "asset_unavailable"
	NotifOperationStarted   NotificationType = "operation_started"
	NotifStockLow           NotificationType = "stock_low"
	NotifResourceIssue      NotificationType = "resource_issue"
	NotifOperationOverdue   NotificationType = "operation_overdue"
	NotifOperationCompleted NotificationType = "operation_completed"
	// NotifOperationAssigned îi spune operatorului că are o lucrare nouă (creată sau realocată lui).
	NotifOperationAssigned NotificationType = "operation_assigned"
	// NotifOperationUnassigned îi spune operatorului că o lucrare a fost dată altcuiva.
	NotifOperationUnassigned NotificationType = "operation_unassigned"
	// NotifOperationRescheduled îi spune operatorului că lucrarea lui a fost mutată pe altă zi (T78).
	NotifOperationRescheduled NotificationType = "operation_rescheduled"
	// NotifOperationDeleted îi spune operatorului că lucrarea lui a fost ștearsă (T110).
	NotifOperationDeleted NotificationType = "operation_deleted"
	// NotifWorkSessionAutoClosed: o zi de lucru uitată deschisă s-a închis singură (T60).
	NotifWorkSessionAutoClosed NotificationType = "work_session_auto_closed"
)

type Notification struct {
	ID         int64            `json:"id"`
	Type       NotificationType `json:"type"`
	Title      string           `json:"title"`
	Message    string           `json:"message"`
	EntityType string           `json:"entity_type,omitempty"`
	EntityID   string           `json:"entity_id,omitempty"`
	CreatedAt  time.Time        `json:"created_at"`
}

type UserNotification struct {
	ID             int64        `json:"id"`
	NotificationID int64        `json:"notification_id"`
	UserID         int64        `json:"user_id"`
	ReadAt         *time.Time   `json:"read_at,omitempty"`
	CreatedAt      time.Time    `json:"created_at"`
	Notification   Notification `json:"notification"`
}
