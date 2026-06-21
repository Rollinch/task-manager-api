package security

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestHashAndComparePassword(t *testing.T) {
	hash, err := HashPassword("Pass12345")
	require.NoError(t, err)
	require.NotEmpty(t, hash)

	require.NoError(t, ComparePassword(hash, "Pass12345"))
	require.Error(t, ComparePassword(hash, "wrong-password"))
}

func TestComparePasswordInvalidHash(t *testing.T) {
	require.Error(t, ComparePassword("not-a-bcrypt-hash", "Pass12345"))
}
