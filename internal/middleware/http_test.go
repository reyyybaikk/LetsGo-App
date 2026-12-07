package middleware

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"letsgo-backend-go/internal/config"

	"github.com/gin-gonic/gin"
)

func TestAuthMiddlewareReturnsRequestIdentifiedError(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(RequestID(), AuthMiddleware(&config.Config{JWTSecret: "test-secret-with-at-least-32-characters"}))
	router.GET("/protected", func(c *gin.Context) {
		c.Status(http.StatusOK)
	})

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/protected", nil))

	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusUnauthorized)
	}
	if recorder.Header().Get("X-Request-ID") == "" {
		t.Fatal("X-Request-ID header is empty")
	}
	var response map[string]interface{}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if response["success"] != false || response["request_id"] != recorder.Header().Get("X-Request-ID") {
		t.Fatalf("response does not match error contract: %#v", response)
	}
}

func TestLoginRateLimiterRejectsExcessRequests(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(RequestID())
	failed := false
	router.POST("/login", NewLoginRateLimiter(1, time.Minute, 10).Middleware(), func(c *gin.Context) {
		if failed {
			c.Status(http.StatusUnauthorized)
			return
		}
		c.Status(http.StatusNoContent)
	})

	for i, wantStatus := range []int{http.StatusNoContent, http.StatusUnauthorized, http.StatusTooManyRequests} {
		if i == 1 {
			failed = true
		}
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/login", nil))
		if recorder.Code != wantStatus {
			t.Fatalf("request %d status = %d, want %d", i+1, recorder.Code, wantStatus)
		}
		if i == 2 && recorder.Header().Get("Retry-After") == "" {
			t.Fatal("rate limited response has no Retry-After header")
		}
	}
}

func TestLoginRateLimiterDoesNotCountSuccessfulLogins(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/login", NewLoginRateLimiter(1, time.Minute, 10).Middleware(), func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})

	for i := 0; i < 2; i++ {
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/login", nil))
		if recorder.Code != http.StatusNoContent {
			t.Fatalf("successful request %d status = %d, want %d", i+1, recorder.Code, http.StatusNoContent)
		}
	}
}
