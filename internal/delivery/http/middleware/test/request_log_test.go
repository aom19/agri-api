package middleware_test

import (
	"bytes"
	"net/http/httptest"
	"strings"
	"testing"

	"agri-api/internal/delivery/http/middleware"

	"github.com/gin-gonic/gin"
)

// T147: tokenurile din adresă nu ajung în jurnal; restul adresei rămâne, iar ruta primește tokenul.
func TestRequestLog_HidesTokens(t *testing.T) {
	var journal bytes.Buffer
	router := gin.New()
	router.Use(middleware.RequestLog(&journal))
	received := ""
	router.POST("/api/auth/reset-password/:token", func(c *gin.Context) { received = c.Param("token") })

	for _, target := range []string{
		"/api/auth/reset-password/secret1",
		"/ws/notifications?token=secret2&page=2",
		"/ws/notifications?page=3&token=secret3",
		"/api/fields?page=4&search=a%3Bb",
	} {
		router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", target, nil))
	}
	log := journal.String()
	if strings.Contains(log, "secret") || received != "secret1" {
		t.Errorf("token în jurnal sau pierdut (%q): %s", received, log)
	}
	for _, want := range []string{
		`"/api/auth/reset-password/ascuns"`,
		`"/ws/notifications?token=ascuns&page=2"`,
		`"/ws/notifications?page=3&token=ascuns"`,
		`"/api/fields?page=4&search=a%3Bb"`,
	} {
		if !strings.Contains(log, want) {
			t.Errorf("lipsește %s din jurnal: %s", want, log)
		}
	}
}
