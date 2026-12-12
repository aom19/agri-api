package handlers_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"agri-api/internal/auth"
	"agri-api/internal/delivery/http/handlers"
	"agri-api/internal/domain"
	"agri-api/internal/usecase"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/redis/go-redis/v9"
)

// wsServer pornește un server cu ruta de notificări; `left` primește un semnal de fiecare dată când
// serverul termină cu o conexiune.
func wsServer(t *testing.T) (url string, notif *usecase.NotificationService, left chan struct{}) {
	t.Helper()
	jwtService := auth.NewJWTService("secret", time.Minute, time.Minute)
	// fără Redis, verificarea tokenurilor revocate nu blochează conectarea
	blacklist := auth.NewBlacklist(redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", MaxRetries: -1, DialTimeout: 200 * time.Millisecond}))
	notif = usecase.NewNotificationService(&notificationRepoMock{})
	h := handlers.NewWebSocketHandler(notif, jwtService, blacklist)

	left = make(chan struct{}, 10)
	r := gin.New()
	r.GET("/ws", func(c *gin.Context) {
		h.HandleNotifications(c)
		left <- struct{}{}
	})
	server := httptest.NewServer(r)
	t.Cleanup(server.Close)

	token, err := jwtService.GenerateAccess("5", 2, "operator", "Operator")
	if err != nil {
		t.Fatal(err)
	}
	return "ws" + strings.TrimPrefix(server.URL, "http") + "/ws?token=" + token, notif, left
}

func dialWS(t *testing.T, url string) *websocket.Conn {
	t.Helper()
	conn, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func waitLeft(t *testing.T, left <-chan struct{}) {
	t.Helper()
	select {
	case <-left:
	case <-time.After(2 * time.Second):
		t.Fatal("serverul ține conexiunea deschisă după ce clientul a plecat")
	}
}

// T111: serverul renunță la conexiune imediat ce clientul pleacă, nu la următoarea notificare.
func TestWebSocketHandler_ClosesWhenClientLeaves(t *testing.T) {
	leave := map[string]func(*websocket.Conn) error{
		"pagina închisă normal": func(conn *websocket.Conn) error {
			return conn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseGoingAway, ""))
		},
		"conexiune tăiată": func(conn *websocket.Conn) error { return conn.Close() },
	}
	for name, closeConn := range leave {
		t.Run(name, func(t *testing.T) {
			url, notif, left := wsServer(t)
			conn := dialWS(t, url)
			waitUntil(t, func() bool { return notif.SubscriberCount(5) == 1 })

			if err := closeConn(conn); err != nil {
				t.Fatal(err)
			}
			waitLeft(t, left)
			if n := notif.SubscriberCount(5); n != 0 {
				t.Errorf("au rămas %d abonați", n)
			}
		})
	}
}

// Notificările ajung în ordine pe conexiunea deschisă, iar plecarea unui dispozitiv nu-l atinge pe
// celălalt al aceluiași utilizator.
func TestWebSocketHandler_DeliversNotifications(t *testing.T) {
	url, notif, left := wsServer(t)
	phone, laptop := dialWS(t, url), dialWS(t, url)
	waitUntil(t, func() bool { return notif.SubscriberCount(5) == 2 })
	_ = phone.Close()
	waitLeft(t, left)

	for _, title := range []string{"prima", "a doua"} {
		notif.PushToSubscribers(5, domain.UserNotification{UserID: 5, Notification: domain.Notification{Title: title}})
	}
	_ = laptop.SetReadDeadline(time.Now().Add(2 * time.Second))
	for _, want := range []string{"prima", "a doua"} {
		_, data, err := laptop.ReadMessage()
		if err != nil {
			t.Fatal(err)
		}
		var got domain.UserNotification
		if err := json.Unmarshal(data, &got); err != nil || got.Notification.Title != want {
			t.Errorf("vreau „%s”, am %s (%v)", want, data, err)
		}
	}
}

func TestWebSocketHandler_RejectsBadToken(t *testing.T) {
	url, _, _ := wsServer(t)
	base := url[:strings.Index(url, "?")]
	for _, query := range []string{"", "?token=gresit"} {
		_, resp, err := websocket.DefaultDialer.Dial(base+query, nil)
		if err == nil || resp == nil || resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("token „%s”: vreau 401, am %v (%v)", query, resp, err)
		}
	}
}
