package email

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"task-manager-api/internal/breaker"
)

func TestClientSendInviteSuccess(t *testing.T) {
	var got InvitePayload
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPost, r.Method)
		require.Equal(t, "/send", r.URL.Path)
		require.Equal(t, "application/json", r.Header.Get("Content-Type"))
		require.NoError(t, json.NewDecoder(r.Body).Decode(&got))
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := New(srv.URL, time.Second)
	require.NoError(t, c.SendInvite(context.Background(), InvitePayload{
		Email:   "user@example.com",
		TeamID:  1,
		Token:   "abc",
		Subject: "Team invitation",
		Body:    "hello",
	}))
	require.Equal(t, "user@example.com", got.Email)
	require.Equal(t, uint64(1), got.TeamID)
	require.Equal(t, breaker.StateClosed, c.BreakerState())
}

func TestClientSendInviteBreakerOpens(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	c := New(srv.URL, time.Second)
	payload := InvitePayload{Email: "user@example.com", TeamID: 1, Token: "abc"}
	for i := 0; i < 3; i++ {
		require.Error(t, c.SendInvite(context.Background(), payload))
	}
	require.Equal(t, breaker.StateOpen, c.BreakerState())
	callsBefore := atomic.LoadInt32(&calls)
	err := c.SendInvite(context.Background(), payload)
	require.ErrorIs(t, err, breaker.ErrOpen)
	require.Equal(t, callsBefore, atomic.LoadInt32(&calls))
}
