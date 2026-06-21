package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestServiceHelpers(t *testing.T) {
	require.Equal(t, "fallback", defaultStr("", "fallback"))
	require.Equal(t, "value", defaultStr("value", "fallback"))

	require.True(t, validTaskStatus("todo"))
	require.True(t, validTaskStatus("in_progress"))
	require.True(t, validTaskStatus("done"))
	require.False(t, validTaskStatus("invalid"))

	require.True(t, validTaskPriority("low"))
	require.True(t, validTaskPriority("medium"))
	require.True(t, validTaskPriority("high"))
	require.True(t, validTaskPriority("critical"))
	require.False(t, validTaskPriority("invalid"))

	require.Equal(t, []string{"admin", "member", "owner"}, SortedRoles())
}
