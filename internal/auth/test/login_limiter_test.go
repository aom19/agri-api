package auth_test

import (
	"context"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"

	"agri-api/internal/auth"
)

func requireRedis(t *testing.T) *redis.Client {
	t.Helper()
	addr := os.Getenv("TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("TEST_REDIS_ADDR nu e setat; rulează cu `make test-db`")
	}
	rdb := redis.NewClient(&redis.Options{Addr: addr, Password: os.Getenv("REDIS_PASSWORD"), DB: 15})
	t.Cleanup(func() { _ = rdb.Close() })
	return rdb
}

// T139: max încercări, apoi pauză; pauza nu se prelungește, iar după ea contul are din nou încercări.
func TestLoginLimiter_PausesAfterMaxAttempts(t *testing.T) {
	ctx := context.Background()
	limiter := auth.NewLoginLimiterWith(requireRedis(t), 3, time.Minute, 400*time.Millisecond)
	key := fmt.Sprintf("test:%d", time.Now().UnixNano())
	t.Cleanup(func() { _ = limiter.Reset(ctx, key) })
	attempt := func() time.Duration {
		t.Helper()
		wait, err := limiter.Attempt(ctx, key)
		if err != nil {
			t.Fatal(err)
		}
		return wait
	}

	for i := 0; i < 3; i++ {
		if wait := attempt(); wait != 0 {
			t.Fatalf("încercarea %d e permisă, nu %v", i+1, wait)
		}
	}
	first := attempt()
	if first <= 0 || first > 400*time.Millisecond {
		t.Fatalf("peste limită se așteaptă cel mult pauza: %v", first)
	}
	time.Sleep(100 * time.Millisecond)
	if again := attempt(); again >= first {
		t.Errorf("încercările din pauză nu o prelungesc: %v, apoi %v", first, again)
	}
	time.Sleep(400 * time.Millisecond)
	if wait := attempt(); wait != 0 {
		t.Errorf("după pauză se poate încerca din nou: %v", wait)
	}

	_ = attempt()
	if err := limiter.Reset(ctx, key); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if wait := attempt(); wait != 0 {
			t.Errorf("după resetare, numărătoarea începe de la zero: %v", wait)
		}
	}
}

func TestLoginLimiter_SimultaneousAttempts(t *testing.T) {
	ctx := context.Background()
	limiter := auth.NewLoginLimiterWith(requireRedis(t), 5, time.Minute, time.Minute)
	key := fmt.Sprintf("test:%d", time.Now().UnixNano())
	t.Cleanup(func() { _ = limiter.Reset(ctx, key) })

	var allowed atomic.Int32
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			if wait, err := limiter.Attempt(ctx, key); err == nil && wait == 0 {
				allowed.Add(1)
			}
		})
	}
	wg.Wait()
	if allowed.Load() != 5 {
		t.Errorf("din 50 de încercări simultane trec 5, nu %d", allowed.Load())
	}
}
