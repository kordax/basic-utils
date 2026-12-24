/*
 * @kordax
 * Copyright (c) 2025.
 */

package uasync_test

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/kordax/basic-utils/v4/uasync"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestScheduledTask_ExecutesAfterDelay(t *testing.T) {
	ctx := context.Background()
	start := time.Now().Add(100 * time.Millisecond)

	called := make(chan struct{}, 1)
	task := uasync.NewScheduledTask(ctx, start, func(ctx context.Context) (*int, error) {
		val := 42
		called <- struct{}{}
		return &val, nil
	}, 0)

	task.Cancel()
	fut := task.Schedule()
	select {
	case <-called:
		// ok
	case <-time.After(300 * time.Millisecond):
		t.Fatal("task did not execute in expected time")
	}

	res, err := fut.Wait()
	require.NoError(t, err)
	require.NotNil(t, res)
	require.Equal(t, 42, *res)
}

func TestScheduledTask_CancelBeforeStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		called := false
		task := uasync.NewScheduledTask(context.Background(), time.Now().Add(time.Hour), func(context.Context) (*int, error) {
			called = true
			return nil, nil
		}, 0)

		fut := task.Schedule()
		synctest.Wait()
		task.Cancel()
		task.Cancel()
		_, err := fut.Wait()
		assert.ErrorIs(t, err, context.Canceled)
		assert.Nil(t, task.Schedule())

		synctest.Wait()
		assert.False(t, called)
	})
}

func TestScheduledTask_CancelDuringExecution(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		started := make(chan struct{})
		stopped := false
		task := uasync.NewScheduledTask(ctx, time.Now(), func(ctx context.Context) (*int, error) {
			close(started)
			<-ctx.Done()
			stopped = true
			return nil, ctx.Err()
		}, -1)

		fut := task.Schedule()
		<-started
		task.Cancel()
		_, err := fut.Wait()
		assert.ErrorIs(t, err, context.Canceled)
		synctest.Wait()
		assert.True(t, stopped)
		assert.NoError(t, ctx.Err())
	})
}

func TestScheduleTask_WithExistingTask(t *testing.T) {
	ctx := context.Background()
	at := uasync.NewAsyncTask(ctx, func(ctx context.Context) (*string, error) {
		s := "done"
		return &s, nil
	}, 0)

	start := time.Now().Add(100 * time.Millisecond)
	sched := uasync.AsScheduledTask(start, at)

	fut := sched.Schedule()

	val, err := fut.Wait()
	require.NoError(t, err)
	require.Equal(t, "done", *val)
}

func TestScheduledTask_AndExistingTaskShareCancellationResult(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		started := make(chan struct{})
		finish := make(chan struct{})
		at := uasync.NewAsyncTask(ctx, func(context.Context) (*int, error) {
			close(started)
			<-finish
			value := 42
			return &value, nil
		}, 0)

		fut := uasync.AsScheduledTask(time.Now(), at).Schedule()
		<-started
		cancel()
		_, err := at.Wait()
		assert.ErrorIs(t, err, context.Canceled)

		close(finish)
		synctest.Wait()
		result, err := fut.Wait()
		assert.Nil(t, result)
		assert.ErrorIs(t, err, context.Canceled)
	})
}

func TestScheduledTask_RetriesOnError(t *testing.T) {
	ctx := context.Background()
	start := time.Now().Add(50 * time.Millisecond)

	callCount := 0
	task := uasync.NewScheduledTask(ctx, start, func(ctx context.Context) (*int, error) {
		callCount++
		if callCount < 3 {
			return nil, errors.New("fail")
		}
		v := 7
		return &v, nil
	}, 3)

	fut := task.Schedule()
	val, err := fut.Wait()
	require.NoError(t, err)
	require.Equal(t, 7, *val)
	require.Equal(t, 3, callCount)
}
