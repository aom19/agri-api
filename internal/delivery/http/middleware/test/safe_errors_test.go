package middleware_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"agri-api/internal/delivery/http/middleware"

	"github.com/gin-gonic/gin"
)

// T84: erorile tehnice nu ajung în interfață.
func TestSafeErrors(t *testing.T) {
	var logged []string
	router := gin.New()
	router.Use(middleware.SafeErrors(func(_, _, original string) { logged = append(logged, original) }))
	respond := func(status int, body gin.H) gin.HandlerFunc {
		return func(c *gin.Context) { c.JSON(status, body) }
	}
	router.POST("/fields", respond(http.StatusBadRequest, gin.H{
		"error": `pq: duplicate key value violates unique constraint "idx_fields_cadastral_number_unique"`,
	}))
	router.POST("/other-dup", respond(http.StatusBadRequest, gin.H{
		"error": `creare: pq: duplicate key value violates unique constraint "x_unique"`,
	}))
	router.DELETE("/machines/1", respond(http.StatusBadRequest, gin.H{
		"error": `pq: update or delete on table "machines" violates foreign key constraint "fk" on table "field_operations"`,
	}))
	router.POST("/ops", respond(http.StatusBadRequest, gin.H{
		"error": `pq: insert or update on table "field_operations" violates foreign key constraint "fk"`,
	}))
	router.GET("/fields/x", respond(http.StatusBadRequest, gin.H{"error": `pq: invalid input syntax for type uuid: "x"`}))
	router.GET("/broken", respond(http.StatusInternalServerError, gin.H{"error": "pq: relation \"foo\" does not exist"}))
	router.GET("/no-rows", respond(http.StatusInternalServerError, gin.H{"error": "sql: no rows in result set"}))
	router.GET("/down", respond(http.StatusInternalServerError, gin.H{"error": "dial tcp 127.0.0.1:5432: connect: connection refused"}))
	router.POST("/bind", respond(http.StatusBadRequest, gin.H{
		"error": "json: cannot unmarshal string into Go struct field createFieldRequest.area_ha of type float64",
	}))
	router.POST("/validate", respond(http.StatusBadRequest, gin.H{"errors": gin.H{
		"error": "Key: 'createFieldRequest.Name' Error:Field validation for 'Name' failed on the 'required' tag",
	}}))
	router.POST("/clear", respond(http.StatusBadRequest, gin.H{"error": "numele terenului este obligatoriu"}))
	router.GET("/ok", respond(http.StatusOK, gin.H{"error": "pq: nu se atinge un răspuns reușit"}))
	router.GET("/text", func(c *gin.Context) { c.String(http.StatusInternalServerError, "pq: text simplu") })

	cases := []struct {
		method, path string
		status       int
		message      string
	}{
		{"POST", "/fields", http.StatusConflict, "Există deja un teren cu acest număr cadastral."},
		{"POST", "/other-dup", http.StatusConflict, middleware.MsgDuplicate},
		{"DELETE", "/machines/1", http.StatusConflict, middleware.MsgInUse},
		{"POST", "/ops", http.StatusUnprocessableEntity, middleware.MsgMissingRef},
		{"GET", "/fields/x", http.StatusBadRequest, middleware.MsgInvalidData},
		{"GET", "/broken", http.StatusInternalServerError, middleware.MsgUnexpected},
		{"GET", "/no-rows", http.StatusNotFound, middleware.MsgNotFound},
		{"GET", "/down", http.StatusServiceUnavailable, middleware.MsgUnavailable},
		{"POST", "/bind", http.StatusBadRequest, middleware.MsgInvalidData},
		{"POST", "/validate", http.StatusBadRequest, middleware.MsgInvalidData},
		{"POST", "/clear", http.StatusBadRequest, "numele terenului este obligatoriu"},
	}
	for _, tc := range cases {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			w := httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
			if w.Code != tc.status {
				t.Fatalf("status %d, vrut %d (%s)", w.Code, tc.status, w.Body.String())
			}
			var body map[string]string
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatalf("corp invalid: %s", w.Body.String())
			}
			if body["error"] != tc.message {
				t.Fatalf("mesaj %q, vrut %q", body["error"], tc.message)
			}
		})
	}
	if len(logged) != 10 {
		t.Fatalf("în log %d erori originale, vrut 10: %v", len(logged), logged)
	}

	// răspunsurile reușite și cele care nu sunt JSON trec neatinse
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("GET", "/ok", nil))
	if w.Code != http.StatusOK || w.Body.String() != `{"error":"pq: nu se atinge un răspuns reușit"}` {
		t.Fatalf("răspuns reușit modificat: %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("GET", "/text", nil))
	if w.Code != http.StatusInternalServerError || w.Body.String() != "pq: text simplu" {
		t.Fatalf("răspuns text modificat: %d %s", w.Code, w.Body.String())
	}
}
