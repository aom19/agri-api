package handlers

import (
	"agri-api/internal/auth"
	"agri-api/internal/domain"
	"agri-api/internal/usecase"
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

var upgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool { return true },
}

const (
	// wsPingInterval ține conexiunea deschisă prin proxy-uri cât timp nu vin notificări.
	wsPingInterval = 30 * time.Second
	wsWriteTimeout = 10 * time.Second
)

type WebSocketHandler struct {
	notifService *usecase.NotificationService
	jwtService   *auth.JWTService
	blacklist    *auth.Blacklist
}

func NewWebSocketHandler(notifService *usecase.NotificationService, jwtService *auth.JWTService, blacklist *auth.Blacklist) *WebSocketHandler {
	return &WebSocketHandler{
		notifService: notifService,
		jwtService:   jwtService,
		blacklist:    blacklist,
	}
}

func (h *WebSocketHandler) HandleNotifications(c *gin.Context) {
	token := c.Query("token")
	if token == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "missing token"})
		return
	}

	claims, err := h.jwtService.Parse(token)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid token"})
		return
	}

	userIDStr, _ := claims["user_id"].(string)
	userID, err := strconv.ParseInt(userIDStr, 10, 64)
	if err != nil || userID <= 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid user"})
		return
	}

	// Abonarea vine înaintea verificării: dacă sesiunea e revocată chiar acum, fie tokenul e deja în
	// blacklist, fie revocarea găsește abonarea și o închide (T115).
	sub := h.notifService.Subscribe(userID)
	defer h.notifService.Unsubscribe(sub)

	// ca AuthMiddleware: fără răspuns de la blacklist, conexiunea e refuzată
	if jti, _ := claims["jti"].(string); jti != "" {
		if revoked, err := h.blacklist.IsBlacklisted(c.Request.Context(), jti); err != nil || revoked {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "token revoked"})
			return
		}
	}

	conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	defer conn.Close()

	// Citirea se termină când clientul închide pagina sau cade conexiunea; atunci se oprește și
	// scrierea, fără să aștepte următoarea notificare (T111). Mesajele clientului nu se folosesc.
	left := make(chan struct{})
	go func() {
		defer close(left)
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}()

	writeNotifications(conn, sub.Ch, left)
}

// writeNotifications trimite notificările și verificarea periodică a conexiunii până când clientul
// pleacă. E singura care scrie mesaje pe conexiune: două scrieri în același timp ar strica-o.
func writeNotifications(conn *websocket.Conn, notifications <-chan domain.UserNotification, left <-chan struct{}) {
	ticker := time.NewTicker(wsPingInterval)
	defer ticker.Stop()

	write := func(messageType int, data []byte) error {
		// un client blocat nu ține scrierea la nesfârșit
		if err := conn.SetWriteDeadline(time.Now().Add(wsWriteTimeout)); err != nil {
			return err
		}
		return conn.WriteMessage(messageType, data)
	}

	for {
		select {
		case <-left:
			return
		case <-ticker.C:
			if err := write(websocket.PingMessage, nil); err != nil {
				return
			}
		case notification, open := <-notifications:
			if !open {
				// sesiunea contului a fost închisă pe server (T115)
				_ = write(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.ClosePolicyViolation, "session revoked"))
				return
			}
			data, err := json.Marshal(notification)
			if err != nil {
				continue
			}
			if err := write(websocket.TextMessage, data); err != nil {
				return
			}
		}
	}
}
