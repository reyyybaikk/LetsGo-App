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

type requestRateLimitEntry struct {
	windowStarted time.Time
	requests      int
}

type RequestRateLimiter struct {
	mu          sync.Mutex
	entries     map[string]requestRateLimitEntry
	limit       int
	window      time.Duration
	maxEntries  int
	nextCleanup time.Time
}

func NewRequestRateLimiter(limit int, window time.Duration, maxEntries int) *RequestRateLimiter {
	if limit < 1 {
		limit = 1
	}
	if window <= 0 {
		window = time.Minute
	}
	if maxEntries < 1 {
		maxEntries = 10000
	}
	return &RequestRateLimiter{
		entries:    make(map[string]requestRateLimitEntry),
		limit:      limit,
		window:     window,
		maxEntries: maxEntries,
	}
}

func (l *RequestRateLimiter) Middleware() gin.HandlerFunc {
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
				httpx.WriteError(c, http.StatusTooManyRequests, "request_rate_limited", "Terlalu banyak permintaan. Coba lagi nanti.")
				c.Abort()
				return
			}
			entry = requestRateLimitEntry{windowStarted: now}
		} else if now.Sub(entry.windowStarted) >= l.window {
			entry = requestRateLimitEntry{windowStarted: now}
		}
		if entry.requests >= l.limit {
			retryAfter := int(math.Ceil(l.window.Seconds() - now.Sub(entry.windowStarted).Seconds()))
			if retryAfter < 1 {
				retryAfter = 1
			}
			l.entries[key] = entry
			l.mu.Unlock()
			c.Header("Retry-After", strconv.Itoa(retryAfter))
			httpx.WriteError(c, http.StatusTooManyRequests, "request_rate_limited", "Terlalu banyak permintaan. Coba lagi nanti.")
			c.Abort()
			return
		}
		entry.requests++
		l.entries[key] = entry
		l.mu.Unlock()
		c.Next()
	}
}
