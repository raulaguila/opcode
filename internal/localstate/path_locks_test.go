package localstate

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestPathLocksWaitersAndCancellation(t *testing.T) {
	var locks PathLocks
	release, err := locks.Acquire(t.Context(), "held")
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		unlock, err := locks.Acquire(ctx, "held")
		if err == nil {
			unlock()
		}
		done <- err
	}()
	require.Eventually(t, func() bool {
		locks.mu.Lock()
		defer locks.mu.Unlock()
		return locks.paths["held"].refs == 2
	}, time.Second, time.Millisecond)
	cancel()
	require.ErrorIs(t, <-done, context.Canceled)
	require.Equal(t, 1, locks.paths["held"].refs)
	for i := range 20000 {
		unlock, err := locks.Acquire(t.Context(), fmt.Sprint(i))
		require.NoError(t, err)
		unlock()
	}
	require.Len(t, locks.paths, 1)
	release()
	require.Empty(t, locks.paths)
}

func TestPathLockExclusion(t *testing.T) {
	var locks PathLocks
	var wg sync.WaitGroup
	value := 0
	for range 8 {
		wg.Go(func() {
			for range 500 {
				unlock, err := locks.Acquire(t.Context(), "same")
				if err != nil {
					t.Error(err)
					return
				}
				value++
				unlock()
			}
		})
	}
	wg.Wait()
	require.Equal(t, 4000, value)
	require.Empty(t, locks.paths)
}
