package auth

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestTokenRoundTrip(t *testing.T) {
	s := New("secret", time.Hour)
	token, err := s.GenerateToken(42, "user@example.com")
	require.NoError(t, err)

	claims, err := s.ParseToken(token)
	require.NoError(t, err)
	require.EqualValues(t, 42, claims.UserID)
	require.Equal(t, "user@example.com", claims.Email)
}

func TestParseTokenErrors(t *testing.T) {
	s := New("secret", time.Hour)
	_, err := s.ParseToken("not-a-token")
	require.Error(t, err)

	other := New("other-secret", time.Hour)
	token, err := other.GenerateToken(1, "user@example.com")
	require.NoError(t, err)
	_, err = s.ParseToken(token)
	require.Error(t, err)
}
