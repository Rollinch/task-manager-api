package web

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"task-manager-api/internal/auth"

	"github.com/stretchr/testify/require"
)

func TestRateLimiterAndRealIP(t *testing.T) {
	rl := NewRateLimiter(2, time.Hour)
	require.True(t, rl.Allow("u1"))
	require.True(t, rl.Allow("u1"))
	require.False(t, rl.Allow("u1"))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-Forwarded-For", "203.0.113.1")
	require.Equal(t, "203.0.113.1", RealIP(req))

	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "198.51.100.2:1234"
	require.Equal(t, "198.51.100.2", RealIP(req))
}

func TestAuthAndMetricsMiddleware(t *testing.T) {
	authSvc := auth.New("secret", time.Hour)
	token, err := authSvc.GenerateToken(7, "user@example.com")
	require.NoError(t, err)

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		uid, ok := UserIDFromContext(r.Context())
		require.True(t, ok)
		require.EqualValues(t, 7, uid)
		w.WriteHeader(http.StatusTeapot)
	})

	wrapped := MetricsMiddleware(AuthMiddleware(authSvc)(handler))
	req := httptest.NewRequest(http.MethodGet, "/api/v1/teams", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	wrapped.ServeHTTP(rec, req)
	require.Equal(t, http.StatusTeapot, rec.Code)

	badReq := httptest.NewRequest(http.MethodGet, "/api/v1/teams", nil)
	badRec := httptest.NewRecorder()
	AuthMiddleware(authSvc)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})).ServeHTTP(badRec, badReq)
	require.Equal(t, http.StatusUnauthorized, badRec.Code)

	rlim := NewRateLimiter(1, time.Hour)
	rateWrapped := RateLimitMiddleware(rlim)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	req1 := httptest.NewRequest(http.MethodGet, "/x", nil)
	req1 = req1.WithContext(WithUserID(req1.Context(), 42))
	rec1 := httptest.NewRecorder()
	rateWrapped.ServeHTTP(rec1, req1)
	require.Equal(t, http.StatusOK, rec1.Code)

	req2 := httptest.NewRequest(http.MethodGet, "/x", nil)
	req2 = req2.WithContext(WithUserID(req2.Context(), 42))
	rec2 := httptest.NewRecorder()
	rateWrapped.ServeHTTP(rec2, req2)
	require.Equal(t, http.StatusTooManyRequests, rec2.Code)
}
