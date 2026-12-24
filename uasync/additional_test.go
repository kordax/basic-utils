package uasync_test

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kordax/basic-utils/v4/uasync"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRetryStopsAfterAttemptsExhausted(t *testing.T) {
	var attempts atomic.Int32

	result, err := uasync.Retry[int](context.Background(), 3, 0, func(context.Context) (*int, error) {
		attempts.Add(1)
		return nil, errors.New("failure")
	})

	require.Error(t, err)
	require.Nil(t, result)
	require.EqualValues(t, 3, attempts.Load())
	require.ErrorContains(t, err, "retry attempts exhausted")
}

func TestRetryUsesNilContextDefaults(t *testing.T) {
	for _, tc := range []struct {
		name string
		ctx  context.Context
		want context.Context
	}{
		{name: "nil uses background", want: context.Background()},
		{name: "caller context is preserved", ctx: t.Context(), want: t.Context()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var called bool
			result, err := uasync.Retry[int](tc.ctx, 1, 0, func(ctx context.Context) (*int, error) {
				require.NotNil(t, ctx)
				assert.Equal(t, tc.want, ctx)
				called = true
				value := 42
				return &value, nil
			})

			require.NoError(t, err)
			require.NotNil(t, result)
			assert.True(t, called)
			assert.Equal(t, 42, *result)
		})
	}
}

func TestRetryCancelledDuringDelay(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var attempts atomic.Int32

	result, err := uasync.Retry[int](ctx, 5, time.Millisecond*20, func(context.Context) (*int, error) {
		if attempts.Add(1) == 1 {
			cancel()
		}

		return nil, fmt.Errorf("failure")
	})

	require.ErrorIs(t, err, context.Canceled)
	require.Nil(t, result)
	require.EqualValues(t, 1, attempts.Load())
}
