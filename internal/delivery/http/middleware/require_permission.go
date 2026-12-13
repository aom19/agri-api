package middleware

import (
	"agri-api/internal/domain"
	"agri-api/internal/repository"
	"math"
	"net/http"

	"github.com/gin-gonic/gin"
)

// DataScopeKey ține în context ce date vede rolul (domain.DataScope); îl pune RequirePermission.
const DataScopeKey = "data_scope"

// RequirePermission returnează un middleware care verifică în DB dacă rolul
// utilizatorului autentificat are permisiunea cerută.
// Trebuie aplicat după AuthMiddleware (depinde de "role_id" din context).
func RequirePermission(permRepo repository.PermissionRepository, permission string) gin.HandlerFunc {
	return func(c *gin.Context) {
		roleIDRaw, exists := c.Get("role_id")
		if !exists {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "missing or invalid token"})
			return
		}

		// JWT MapClaims stochează numerele ca float64
		roleIDFloat, ok := roleIDRaw.(float64)
		if !ok || roleIDFloat <= 0 || roleIDFloat > math.MaxInt64 {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "invalid role in token"})
			return
		}
		roleID := int64(roleIDFloat)

		access, err := permRepo.Access(roleID, permission)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"error": "authorization check failed"})
			return
		}
		if !access.Allowed {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "insufficient permissions"})
			return
		}

		// handler-ele limitează datele după rolul din baza de date, nu după cel din token
		c.Set(DataScopeKey, access.DataScope)
		c.Next()
	}
}

// RequireAllData refuză rolurile care văd doar lucrările lor, pe rutele care arată activitatea
// întregii ferme deși permisiunea lor e una de listă. Se pune după RequirePermission.
func RequireAllData() gin.HandlerFunc {
	return func(c *gin.Context) {
		if scope, _ := c.Get(DataScopeKey); scope != domain.DataScopeAll {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "insufficient permissions"})
			return
		}
		c.Next()
	}
}
