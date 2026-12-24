/*
 * @kordax
 * Copyright (c) 2023.
 */

package uasync

import (
	"context"
	"fmt"
)

// AsyncTask represents an asynchronous task that can be executed in the background.
// It provides mechanisms to start, wait for completion, and cancel the task.
// Additionally, it allows for retrying the task a specified number of times in case of failure.
type AsyncTask[R any] struct {
	fn      func(ctx context.Context) (*R, error) // The function that represents the async task.
	retries int                                   // Number of times to retry the task on failure. Value less than 0 means retry forever.

	f   *FutureImpl[R]
	ctx context.Context
}

// NewAsyncTask creates a new instance of AsyncTask.
func NewAsyncTask[R any](ctx context.Context, fn func(ctx context.Context) (*R, error), retries int) *AsyncTask[R] {
	future := NewFuture[R](ctx)
	return &AsyncTask[R]{ctx: future.ctx, fn: fn, retries: retries, f: future}
}

// ExecuteAsync starts a new execution of the task in a separate goroutine.
// If the task fails, it will be retried up to the specified number of times.
// All executions share a single result.
func (t *AsyncTask[R]) ExecuteAsync() {
	go t.execute(t.ctx)
}

func (t *AsyncTask[R]) execute(ctx context.Context) {
	r, err := tryTask(ctx, t.fn, 0, t.retries)
	if err != nil {
		t.f.Fail(err)
		return
	}
	t.f.Complete(r)
}

// Wait allows the caller to wait for the task to complete or fail.
// If the task has already completed or failed, it returns the result or error immediately.
func (t *AsyncTask[R]) Wait() (*R, error) {
	return t.f.Wait()
}

// tryTask tries to execute a task function up to a maximum number of times.
// If max < 0, it retries forever. Context cancellation is respected.
func tryTask[R any](ctx context.Context, fn func(ctx context.Context) (*R, error), try int, max int) (*R, error) {
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
			r, err := fn(ctx)
			if err == nil {
				return r, nil
			}

			if max >= 0 && try >= max {
				return nil, fmt.Errorf("attempt %d has failed: %w", try, err)
			}
			try++
		}
	}
}
