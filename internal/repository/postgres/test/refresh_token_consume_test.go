package postgres_test

import (
	"sync"
	"testing"
	"time"

	"agri-api/internal/auth"
)

// T95: un refresh token se folosește o singură dată. Din mai multe cereri simultane cu același
// token exact una reușește; celelalte sunt refuzate, deci nu se pot deschide sesiuni paralele.
func TestConsumeRefreshTokenOnceUnderConcurrency(t *testing.T) {
	db := requireDB(t)
	repo := auth.NewRepo(db)
	userID := insertOperator(t, db, "Sesiune Paralela")

	if err := repo.StoreRefreshToken(userID, "rt-paralel", "jti-1", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}

	const requests = 8
	var wg sync.WaitGroup
	results := make(chan error, requests)
	start := make(chan struct{})
	for range requests {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			gotUser, jti, err := repo.ConsumeRefreshToken("rt-paralel")
			if err == nil && (gotUser != userID || jti != "jti-1") {
				t.Errorf("token consumat pentru %d / %q", gotUser, jti)
			}
			results <- err
		}()
	}
	close(start)
	wg.Wait()
	close(results)

	succeeded := 0
	for err := range results {
		if err == nil {
			succeeded++
		}
	}
	if succeeded != 1 {
		t.Errorf("aștept exact o reîmprospătare reușită din %d simultane, am %d", requests, succeeded)
	}
	if _, _, err := repo.ConsumeRefreshToken("rt-paralel"); err == nil {
		t.Error("token-ul folosit nu mai poate fi folosit")
	}

	// expirat sau revocat: refuzat
	if err := repo.StoreRefreshToken(userID, "rt-expirat", "jti-2", time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := repo.ConsumeRefreshToken("rt-expirat"); err == nil {
		t.Error("token-ul expirat trebuie refuzat")
	}
}
