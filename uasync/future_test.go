/*
 * @kordax
 * Copyright (c) 2023.
 */

package uasync

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFutureSimpleCompletion(t *testing.T) {
	f := NewFuture[int](context.Background())
	value := 42
	f.Complete(&value)

	result, err := f.Wait()
	if err != nil {
		t.Fatalf("Expected no error, got: %v", err)
	}
	if *result != value {
		t.Fatalf("Expected %d, got: %d", value, *result)
	}
}

func TestFutureCompletionWithNilResult(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	f := NewFuture[int](ctx)
	require.True(t, f.Complete(nil))

	result, err := f.Wait()
	require.NoError(t, err)
	require.Nil(t, result)
}

func TestFutureSimpleFailure(t *testing.T) {
	f := NewFuture[int](context.Background())
	expectedErr := errors.New("an error")
	f.Fail(expectedErr)

	_, err := f.Wait()
	if !errors.Is(err, expectedErr) {
		t.Fatalf("Expected error %v, got: %v", expectedErr, err)
	}
}

func TestFutureTimeoutBeforeCompletion(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
		defer cancel()
		f := NewFuture[int](ctx)

		value, err := f.Wait()
		assert.Nil(t, value)
		assert.ErrorIs(t, err, context.DeadlineExceeded)

		lateValue := 100
		assert.False(t, f.Complete(&lateValue))
		value, err = f.Wait()
		assert.Nil(t, value)
		assert.ErrorIs(t, err, context.DeadlineExceeded)
	})
}

func TestFutureTimeoutAfterCompletion(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f := NewFuture[int](ctx)
	val := 123
	require.True(t, f.Complete(&val))
	cancel()

	result, err := f.Wait()
	if err != nil {
		t.Fatalf("Expected no error, got: %v", err)
	}
	if *result != val {
		t.Fatalf("Expected %d, got: %d", val, *result)
	}
}

func TestFutureKeepsCompletionPublishedBeforeCancellationIsObserved(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f := NewFuture[int](ctx)
	cancel()

	value := 123
	require.True(t, f.Complete(&value))
	result, err := f.Wait()
	assert.Equal(t, &value, result)
	assert.NoError(t, err)
}

func TestFutureConcurrentCompletionAndFailure(t *testing.T) {
	f := NewFuture[int](context.Background())
	wg := &sync.WaitGroup{}
	wg.Add(2)

	go func() {
		defer wg.Done()
		val := 10
		f.Complete(&val)
	}()

	go func() {
		defer wg.Done()
		f.Fail(errors.New("an error"))
	}()

	wg.Wait()

	// Only one of the above goroutines should succeed, so either result will be non-nil, or error will be non-nil
	result, err := f.Wait()
	if result == nil && err == nil {
		t.Fatal("Expected either result or error, got neither")
	}
}

func TestFutureMultipleCompletions(t *testing.T) {
	f := NewFuture[int](context.Background())
	val1 := 1
	val2 := 2
	f.Complete(&val1)
	if f.Complete(&val2) {
		t.Fatal("Expected subsequent completion to be unsuccessful")
	}

	result, err := f.Wait()
	if err != nil {
		t.Fatalf("Expected no error, got: %v", err)
	}
	if *result != val1 {
		t.Fatalf("Expected %d, got: %d", val1, *result)
	}
}

func TestFutureConcurrency(t *testing.T) {
	f := NewFuture[int](context.Background())
	expected := 0

	// Spawn 1000 goroutines trying to complete/fail the future at the same time
	wg := &sync.WaitGroup{}
	for i := 0; i < 1000; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if i%2 == 0 {
				if f.Complete(&i) {
					expected = i
				}
			} else {
				if f.Fail(fmt.Errorf("error at iteration #%d", i)) {
					expected = -1
				}
			}
		}(i)
	}

	// Wait for all goroutines to finish
	wg.Wait()

	// Check if the result is consistent
	val, err := f.Wait()
	if val != nil && err != nil {
		t.Fatalf("Both value and error are set. Value: %v, Error: %v", val, err)
	}

	if expected == -1 {
		if !assert.Error(t, err) {
			t.Fatal("Fail call with error was expected on")
		}
	} else {
		if !assert.NotNil(t, val) {
			t.Fatal("Value expected, but nil received")
		}
		assert.Equal(t, expected, *val)
	}

	if val == nil && err == nil {
		t.Fatal("Neither value nor error is set")
	}
}

func TestFutureCompletionWakesAllWaiters(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := NewFuture[int](context.Background())
		const waiters = 8
		var waiting sync.WaitGroup
		value := 42
		for range waiters {
			waiting.Go(func() {
				result, err := f.Wait()
				assert.NoError(t, err)
				assert.Equal(t, &value, result)
			})
		}

		synctest.Wait()
		assert.True(t, f.Complete(&value))
		waiting.Wait()
	})
}

func TestCompletedFutureWaitDoesNotAllocate(t *testing.T) {
	f := NewFuture[int](context.Background())
	require.True(t, f.Complete(nil))
	assert.Zero(t, testing.AllocsPerRun(100, func() {
		_, _ = f.Wait()
	}))
}

func TestFutureCancelBeforeCompletion(t *testing.T) {
	f := NewFuture[int](context.Background())

	// Cancel the future before it can complete.
	canceled := f.Cancel()
	if !canceled {
		t.Fatal("Expected future to be canceled, but it wasn't")
	}
	val := 100
	assert.False(t, f.Complete(&val))

	// Check if the future returns the context.Canceled after being canceled.
	_, err := f.Wait()
	if err == nil {
		t.Fatal("Expected cancellation error, got none")
	}

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Expected context.Canceled, got: %v", err)
	}
}
