package uasync

import (
	"context"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/require"
)

func TestDeadlockRisk(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := NewFuture[int](context.Background())
		waited := make(chan error, 1)
		go func() {
			_, err := f.Wait()
			waited <- err
		}()

		synctest.Wait()
		require.True(t, f.mtx.TryLock(), "Wait must release the mutex while blocked")
		f.mtx.Unlock()

		require.True(t, f.Cancel())
		require.ErrorIs(t, <-waited, context.Canceled)
	})
}
