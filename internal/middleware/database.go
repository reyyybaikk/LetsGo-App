package middleware

import (
	"net/http"

	"letsgo-backend-go/internal/httpx"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func RequireDatabase(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		if db == nil {
			httpx.WriteError(c, http.StatusServiceUnavailable, "database_unavailable", "Database sedang tidak tersedia.")
			c.Abort()
			return
		}
		c.Next()
	}
}
