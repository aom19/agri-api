package handlers_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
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

// fakeRedis ține în memorie tokenurile revocate; `down` simulează un Redis căzut.
type fakeRedis struct {
	mu   sync.Mutex
	keys map[string]bool
	down bool
}

func (f *fakeRedis) DialHook(next redis.DialHook) redis.DialHook { return next }
func (f *fakeRedis) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return next
}
func (f *fakeRedis) ProcessHook(redis.ProcessHook) redis.ProcessHook {
	return func(_ context.Context, cmd redis.Cmder) error {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.down {
			err := errors.New("redis căzut")
			cmd.SetErr(err)
			return err
		}
		key, _ := cmd.Args()[1].(string)
		switch c := cmd.(type) {
		case *redis.IntCmd: // EXISTS
			if f.keys[key] {
				c.SetVal(1)
			}
		case *redis.StatusCmd: // SET
			f.keys[key] = true
		}
		return nil
	}
}

// wsServer pornește un server cu ruta de notificări; `left` primește un semnal de fiecare dată când
// serverul termină cu o conexiune.
func wsServer(t *testing.T) (url string, notif *usecase.NotificationService, left chan struct{}) {
	t.Helper()
	url, notif, left, _ = wsServerWithRedis(t)
	return url, notif, left
}

func wsServerWithRedis(t *testing.T) (url string, notif *usecase.NotificationService, left chan struct{}, store *fakeRedis) {
	t.Helper()
	jwtService := auth.NewJWTService("secret", time.Minute, time.Minute)
	store = &fakeRedis{keys: map[string]bool{}}
	client := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1"})
	client.AddHook(store)
	blacklist := auth.NewBlacklist(client)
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
	return "ws" + strings.TrimPrefix(server.URL, "http") + "/ws?token=" + token, notif, left, store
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

// T115: la închiderea sesiunilor unui cont, serverul îi închide toate conexiunile live, de pe toate
// dispozitivele, fără să le atingă pe ale altora.
func TestWebSocketHandler_ClosesRevokedAccount(t *testing.T) {
	url, notif, left := wsServer(t)
	phone, laptop := dialWS(t, url), dialWS(t, url)
	waitUntil(t, func() bool { return notif.SubscriberCount(5) == 2 })
	other := notif.Subscribe(6)

	notif.CloseConnections(5)
	for _, conn := range []*websocket.Conn{phone, laptop} {
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		if _, _, err := conn.ReadMessage(); !websocket.IsCloseError(err, websocket.ClosePolicyViolation) {
			t.Errorf("vreau închidere cu codul %d, am %v", websocket.ClosePolicyViolation, err)
		}
		waitLeft(t, left)
	}
	if notif.SubscriberCount(5) != 0 || notif.SubscriberCount(6) != 1 {
		t.Errorf("abonați: contul închis %d, celălalt %d", notif.SubscriberCount(5), notif.SubscriberCount(6))
	}
	notif.PushToSubscribers(6, domain.UserNotification{})
	select {
	case _, open := <-other.Ch:
		if !open {
			t.Error("conexiunea altui cont a fost închisă")
		}
	default:
		t.Error("celălalt cont nu mai primește notificări")
	}
}

// Un token revocat nu deschide o conexiune nouă; la fel dacă nu se poate verifica (Redis căzut).
func TestWebSocketHandler_RejectsRevokedToken(t *testing.T) {
	for name, revoke := range map[string]func(*testing.T, *fakeRedis, string){
		"revocat": func(t *testing.T, store *fakeRedis, url string) {
			claims, err := auth.NewJWTService("secret", time.Minute, time.Minute).Parse(url[strings.Index(url, "=")+1:])
			if err != nil {
				t.Fatal(err)
			}
			jti, _ := claims["jti"].(string)
			store.keys["blacklist:jti:"+jti] = true
		},
		"Redis căzut": func(_ *testing.T, store *fakeRedis, _ string) { store.down = true },
	} {
		t.Run(name, func(t *testing.T) {
			url, notif, left, store := wsServerWithRedis(t)
			revoke(t, store, url)
			_, resp, err := websocket.DefaultDialer.Dial(url, nil)
			if err == nil || resp == nil || resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("vreau 401, am %v (%v)", resp, err)
			}
			waitLeft(t, left)
			if n := notif.SubscriberCount(5); n != 0 {
				t.Errorf("au rămas %d abonați", n)
			}
		})
	}
}
