package middleware

import (
	"math"
	"net/http"
	"strconv"
	"sync"
	"time"

	"letsgo-backend-go/internal/httpx"

	"github.com/gin-gonic/gin"
)

type rateLimitEntry struct {
	windowStarted time.Time
	attempts      int
}

// LoginRateLimiter is an in-process fixed-window limiter. Production must keep
// one API replica or replace this with a shared store before horizontal scale.
type LoginRateLimiter struct {
	mu          sync.Mutex
	entries     map[string]rateLimitEntry
	limit       int
	window      time.Duration
	maxEntries  int
	nextCleanup time.Time
}

func NewLoginRateLimiter(limit int, window time.Duration, maxEntries int) *LoginRateLimiter {
	if limit < 1 {
		limit = 1
	}
	if window <= 0 {
		window = time.Minute
	}
	if maxEntries < 1 {
		maxEntries = 10000
	}
	return &LoginRateLimiter{
		entries:    make(map[string]rateLimitEntry),
		limit:      limit,
		window:     window,
		maxEntries: maxEntries,
	}
}

func (l *LoginRateLimiter) Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		now := time.Now()
		key := c.ClientIP()
		if key == "" {
			key = "unknown"
		}

		l.mu.Lock()
		if !now.Before(l.nextCleanup) {
			for ip, entry := range l.entries {
				if now.Sub(entry.windowStarted) >= l.window {
					delete(l.entries, ip)
				}
			}
			l.nextCleanup = now.Add(l.window)
		}

		entry, exists := l.entries[key]
		if !exists {
			if len(l.entries) >= l.maxEntries {
				l.mu.Unlock()
				c.Header("Retry-After", strconv.Itoa(int(math.Ceil(l.window.Seconds()))))
				httpx.WriteError(c, http.StatusTooManyRequests, "login_rate_limited", "Terlalu banyak percobaan login. Coba lagi nanti.")
				c.Abort()
				return
			}
			entry = rateLimitEntry{windowStarted: now}
		} else if now.Sub(entry.windowStarted) >= l.window {
			entry = rateLimitEntry{windowStarted: now}
		}

		if entry.attempts >= l.limit {
			retryAfter := int(math.Ceil(l.window.Seconds() - now.Sub(entry.windowStarted).Seconds()))
			if retryAfter < 1 {
				retryAfter = 1
			}
			l.entries[key] = entry
			l.mu.Unlock()
			c.Header("Retry-After", strconv.Itoa(retryAfter))
			httpx.WriteError(c, http.StatusTooManyRequests, "login_rate_limited", "Terlalu banyak percobaan login. Coba lagi nanti.")
			c.Abort()
			return
		}

		entry.attempts++
		l.entries[key] = entry
		l.mu.Unlock()
		c.Next()

		if c.Writer.Status() != http.StatusUnauthorized {
			l.mu.Lock()
			entry, exists := l.entries[key]
			if exists && entry.attempts > 0 {
				entry.attempts--
				if entry.attempts == 0 {
					delete(l.entries, key)
				} else {
					l.entries[key] = entry
				}
			}
			l.mu.Unlock()
		}
	}
}
