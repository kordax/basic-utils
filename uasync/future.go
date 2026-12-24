/*
 * @kordax
 * Copyright (c) 2023.
 */

package uasync

import (
	"context"
	"sync"
)

// Future is an interface that represents a value or an error that will be available in the future.
// It provides mechanisms to wait for the value, set the value or error, and cancel the operation.
type Future[T any] interface {
	Wait() (*T, error)
	Cancel() bool
	Complete(t *T) bool
	Fail(err error) bool
}

// FutureImpl is an implementation of the Future interface.
type FutureImpl[T any] struct {
	mtx  sync.Mutex
	done chan struct{} // Closed after the result is published.

	v   *T
	err error
	ctx context.Context
}

func NewFuture[T any](ctx context.Context) *FutureImpl[T] {
	if ctx == nil {
		ctx = context.Background()
	}
	return &FutureImpl[T]{
		done: make(chan struct{}),
		ctx:  ctx,
	}
}

// Wait returns the first settled result, including cancellation observed by a waiter.
func (f *FutureImpl[T]) Wait() (*T, error) {
	select {
	case <-f.done:
		return f.v, f.err
	default:
	}

	select {
	case <-f.done:
	case <-f.ctx.Done():
		f.finish(nil, f.ctx.Err())
	}

	return f.v, f.err
}

// Complete sets the value for the FutureImpl and marks it as completed.
// It returns false if a result was already settled.
func (f *FutureImpl[T]) Complete(t *T) bool {
	return f.finish(t, nil)
}

// Fail sets an error for the FutureImpl and marks it as completed.
// It returns false if a result was already settled.
func (f *FutureImpl[T]) Fail(err error) bool {
	return f.finish(nil, err)
}

func (f *FutureImpl[T]) finish(value *T, err error) bool {
	f.mtx.Lock()
	defer f.mtx.Unlock()

	select {
	case <-f.done:
		return false
	default:
	}

	f.v = value
	f.err = err
	close(f.done)
	return true
}

// Cancel attempts to cancel the FutureImpl.
// It sets an internal cancellation error and marks the FutureImpl as completed.
// It returns whether this call published the result.
func (f *FutureImpl[T]) Cancel() bool {
	return f.Fail(context.Canceled)
}
