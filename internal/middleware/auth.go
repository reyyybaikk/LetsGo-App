package middleware

import (
	"net/http"
	"strings"

	"letsgo-backend-go/internal/config"
	"letsgo-backend-go/internal/httpx"
	"letsgo-backend-go/pkg/utils"

	"github.com/gin-gonic/gin"
)

func AuthMiddleware(cfg *config.Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := c.GetHeader("Authorization")
		if authHeader == "" {
			httpx.WriteError(c, http.StatusUnauthorized, "unauthorized", "Token otentikasi tidak ditemukan.")
			c.Abort()
			return
		}

		parts := strings.Fields(authHeader)
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			httpx.WriteError(c, http.StatusUnauthorized, "unauthorized", "Format token harus: Bearer <token>.")
			c.Abort()
			return
		}

		claims, err := utils.ValidateJWT(parts[1], cfg.JWTSecret)
		if err != nil {
			httpx.WriteError(c, http.StatusUnauthorized, "unauthorized", "Token tidak valid atau kedaluwarsa.")
			c.Abort()
			return
		}

		c.Set("user", claims)
		c.Next()
	}
}

func RequireRoles(roles ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		val, exists := c.Get("user")
		if !exists {
			httpx.WriteError(c, http.StatusUnauthorized, "unauthorized", "Sesi tidak valid.")
			c.Abort()
			return
		}

		claims, ok := val.(*utils.JWTClaims)
		if !ok || claims == nil {
			httpx.WriteError(c, http.StatusUnauthorized, "unauthorized", "Sesi tidak valid.")
			c.Abort()
			return
		}
		allowed := false
		for _, r := range roles {
			if claims.HasRole(r) {
				allowed = true
				break
			}
		}

		if !allowed {
			httpx.WriteError(c, http.StatusForbidden, "forbidden", "Akses ditolak: role tidak memiliki izin.")
			c.Abort()
			return
		}

		c.Next()
	}
}

// WarehouseScope forces non-global users to query only their assigned unit.
// Client-provided warehouse_id values cannot override this scope.
func WarehouseScope() gin.HandlerFunc {
	return func(c *gin.Context) {
		val, exists := c.Get("user")
		if !exists {
			httpx.WriteError(c, http.StatusUnauthorized, "unauthorized", "Sesi tidak valid.")
			c.Abort()
			return
		}
		claims, ok := val.(*utils.JWTClaims)
		if !ok || claims == nil {
			httpx.WriteError(c, http.StatusUnauthorized, "unauthorized", "Sesi tidak valid.")
			c.Abort()
			return
		}
		if IsGlobalRole(claims) {
			c.Next()
			return
		}
		if claims.WarehouseID == nil || *claims.WarehouseID == "" {
			httpx.WriteError(c, http.StatusForbidden, "warehouse_scope_missing", "User belum memiliki unit kerja.")
			c.Abort()
			return
		}
		query := c.Request.URL.Query()
		query.Set("warehouse_id", *claims.WarehouseID)
		c.Request.URL.RawQuery = query.Encode()
		c.Next()
	}
}

// IsGlobalRole mengembalikan true untuk role global atau akun dengan akses gudang global eksplisit.
// Manager yang ditugaskan ke unit tertentu (manager_unit) bukan global role.
func IsGlobalRole(claims *utils.JWTClaims) bool {
	if claims == nil {
		return false
	}
	if claims.GlobalWarehouseAccess {
		return true
	}
	role := strings.ToLower(claims.Role)
	if role == "admin" {
		return true
	}
	if role == "manager" && !claims.ManagerUnit {
		return true
	}
	return false
}
