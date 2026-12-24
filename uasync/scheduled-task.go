/*
 * @kordax
 * Copyright (c) 2025.
 */

package uasync

import (
	"context"
	"sync"
	"time"
)

// ScheduledTask wraps an AsyncTask and schedules it for execution at a specific time.
type ScheduledTask[R any] struct {
	task    *AsyncTask[R]
	startAt time.Time

	started bool
	cancel  context.CancelFunc
	mtx     sync.Mutex
}

// NewScheduledTask creates a new ScheduledTask that will start the given async function at `startAt`.
func NewScheduledTask[R any](ctx context.Context, startAt time.Time, fn func(ctx context.Context) (*R, error), retries int) *ScheduledTask[R] {
	return AsScheduledTask(startAt, NewAsyncTask(ctx, fn, retries))
}

// AsScheduledTask creates a new ScheduledTask from existing task.
func AsScheduledTask[R any](startAt time.Time, task *AsyncTask[R]) *ScheduledTask[R] {
	return &ScheduledTask[R]{
		task:    task,
		startAt: startAt,
	}
}

// Schedule schedules the task to run at the predefined time.
// Returns the Future so callers can wait for the result, or nil if the task was already scheduled.
func (s *ScheduledTask[R]) Schedule() Future[R] {
	s.mtx.Lock()
	defer s.mtx.Unlock()

	if s.started {
		return nil
	}

	ctx, cancel := context.WithCancel(s.task.ctx)
	s.cancel = cancel
	s.started = true
	go func() {
		defer func() {
			cancel()
			s.mtx.Lock()
			s.cancel = nil
			s.mtx.Unlock()
		}()

		if delay := time.Until(s.startAt); delay > 0 {
			timer := time.NewTimer(delay)
			select {
			case <-timer.C:
			case <-ctx.Done():
				timer.Stop()
				return
			}
		}
		s.mtx.Lock()
		canceled := ctx.Err() != nil
		s.mtx.Unlock()
		if canceled {
			return
		}
		s.task.execute(ctx)
	}()

	return s.task.f
}

// Cancel stops a pending scheduled start and cancels the context of a running task.
// It has no effect before Schedule.
func (s *ScheduledTask[R]) Cancel() {
	s.mtx.Lock()
	defer s.mtx.Unlock()

	if s.cancel == nil {
		return
	}

	s.task.f.Cancel()
	s.cancel()
}
