package breaker

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestBreakerTransitions(t *testing.T) {
	b := New(2, 20*time.Millisecond)

	require.Equal(t, StateClosed, b.StateValue())
	require.Error(t, b.Do(func() error { return errors.New("boom") }))
	require.Equal(t, StateClosed, b.StateValue())

	require.Error(t, b.Do(func() error { return errors.New("boom") }))
	require.Equal(t, StateOpen, b.StateValue())

	require.ErrorIs(t, b.Do(func() error { return nil }), ErrOpen)

	time.Sleep(25 * time.Millisecond)
	require.NoError(t, b.Do(func() error { return nil }))
	require.Equal(t, StateClosed, b.StateValue())
}
