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

// wsTokenProtocol: tokenul vine în antetul Sec-WebSocket-Protocol („bearer, <token>”), singurul pe
// care browserul îl poate trimite la un WebSocket. În adresă ar ajunge în jurnalul serverului (T147).
const wsTokenProtocol = "bearer"

var upgrader = websocket.Upgrader{
	CheckOrigin:  func(r *http.Request) bool { return true },
	Subprotocols: []string{wsTokenProtocol},
}

const (
	// wsPingInterval ține conexiunea deschisă prin proxy-uri cât timp nu vin notificări.
	wsPingInterval = 30 * time.Second
	wsWriteTimeout = 10 * time.Second
	// wsCloseUnauthorized: tokenul e expirat sau revocat; pagina reînnoiește sesiunea sau se oprește.
	wsCloseUnauthorized = 4401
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

// wsToken ia tokenul din antetul conexiunii, ca să nu apară nici în jurnalul unei erori; gol când
// lipsește.
func wsToken(r *http.Request) string {
	if protocols := websocket.Subprotocols(r); len(protocols) == 2 && protocols[0] == wsTokenProtocol {
		r.Header.Set("Sec-WebSocket-Protocol", wsTokenProtocol)
		return protocols[1]
	}
	return ""
}

// rejectToken refuză un token expirat sau revocat. Pentru browser, un 401 la deschiderea conexiunii
// arată ca lipsa semnalului, așa că pagina ar reîncerca la nesfârșit cu același token: conexiunea se
// deschide și se închide imediat, cu un cod pe care pagina îl recunoaște (T147).
func rejectToken(c *gin.Context, reason string) {
	if !websocket.IsWebSocketUpgrade(c.Request) {
		c.JSON(http.StatusUnauthorized, gin.H{"error": reason})
		return
	}
	conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(wsCloseUnauthorized, reason), time.Now().Add(wsWriteTimeout))
}

func (h *WebSocketHandler) HandleNotifications(c *gin.Context) {
	token := wsToken(c.Request)
	if token == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "missing token"})
		return
	}

	claims, err := h.jwtService.Parse(token)
	if err != nil {
		rejectToken(c, "invalid token")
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
		revoked, err := h.blacklist.IsBlacklisted(c.Request.Context(), jti)
		if err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "token not verified"})
			return
		}
		if revoked {
			rejectToken(c, "token revoked")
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
