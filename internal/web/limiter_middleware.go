package web

import (
	"fmt"
	"net/http"
	"strconv"
	"time"
)

func RateLimitMiddleware(limiter *RateLimiter) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			uid, ok := UserIDFromContext(r.Context())
			key := "anon:" + RealIP(r)
			if ok {
				key = fmt.Sprintf("user:%d", uid)
			}
			if !limiter.Allow(key) {
				http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
				return
			}
			w.Header().Set("X-RateLimit-Policy", "100/min")
			w.Header().Set("X-RateLimit-Key", key)
			w.Header().Set("X-Now", strconv.FormatInt(time.Now().Unix(), 10))
			next.ServeHTTP(w, r)
		})
	}
}
