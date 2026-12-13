package auth

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"
)

const loginAttemptsPrefix = "login:attempts:"

const (
	// MaxLoginAttempts: atâtea parole greșite la rând se acceptă înainte de pauză (T139).
	MaxLoginAttempts = 5
	// LoginPause: cât se oprește autentificarea pe cont după ele.
	LoginPause = 5 * time.Minute
	// loginAttemptsWindow: încercările greșite mai vechi de atât se uită.
	loginAttemptsWindow = 15 * time.Minute
)

// LoginLimiter numără în Redis încercările de autentificare ale fiecărui cont.
type LoginLimiter struct {
	rdb           *redis.Client
	max           int
	window, pause time.Duration
}

func NewLoginLimiter(rdb *redis.Client) *LoginLimiter {
	return NewLoginLimiterWith(rdb, MaxLoginAttempts, loginAttemptsWindow, LoginPause)
}

// NewLoginLimiterWith primește limitele explicit, pentru teste cu pauze scurte.
func NewLoginLimiterWith(rdb *redis.Client, max int, window, pause time.Duration) *LoginLimiter {
	return &LoginLimiter{rdb: rdb, max: max, window: window, pause: pause}
}

// attemptScript numără și pune expirarea într-un singur pas: o cheie nu poate rămâne fără expirare,
// iar cererile simultane primesc numere diferite. Încercările din pauză nu o prelungesc.
var attemptScript = redis.NewScript(`
local n = redis.call('INCR', KEYS[1])
local max, window, pause = tonumber(ARGV[1]), ARGV[2], ARGV[3]
if n > max then
	return redis.call('PTTL', KEYS[1])
end
if n == max then
	redis.call('PEXPIRE', KEYS[1], pause)
elseif n == 1 then
	redis.call('PEXPIRE', KEYS[1], window)
end
return 0`)

// Attempt înregistrează o încercare, înainte de verificarea parolei, și întoarce cât mai e de
// așteptat; 0 înseamnă că parola se poate verifica.
func (l *LoginLimiter) Attempt(ctx context.Context, key string) (time.Duration, error) {
	wait, err := attemptScript.Run(ctx, l.rdb, []string{loginAttemptsPrefix + key},
		l.max, l.window.Milliseconds(), l.pause.Milliseconds()).Int64()
	if err != nil {
		return 0, err
	}
	return time.Duration(max(wait, 0)) * time.Millisecond, nil
}

// Reset șterge numărătoarea, după o parolă corectă sau după resetarea ei.
func (l *LoginLimiter) Reset(ctx context.Context, key string) error {
	return l.rdb.Del(ctx, loginAttemptsPrefix+key).Err()
}
