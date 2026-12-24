/*
 * @kordax
 * Copyright (c) 2023.
 */

package uqueue

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/kordax/basic-utils/v4/uopt"
)

type node[T any] struct {
	value atomic.Pointer[T]
	next  atomic.Pointer[node[T]]
}

// ConcurrentFIFOQueueImpl implementation that queues/dequeues items according to https://www.cs.rochester.edu/~scott/papers/1996_PODC_queues.pdf
type ConcurrentFIFOQueueImpl[T any] struct {
	head atomic.Pointer[node[T]]
	tail atomic.Pointer[node[T]]
	ch   chan struct{}
	l    atomic.Uint64
}

func NewConcurrentFIFOQueueImpl[T any]() *ConcurrentFIFOQueueImpl[T] {
	n := &node[T]{}
	q := &ConcurrentFIFOQueueImpl[T]{ch: make(chan struct{}, 1)}
	q.head.Store(n)
	q.tail.Store(n)

	return q
}

// Queue queues an item in the finite time. This operation is thread-safe yet is not "synchronized" by its nature.
// Implementation uses Michael-Scott CAS implementation.
func (q *ConcurrentFIFOQueueImpl[T]) Queue(t T) {
	newNode := &node[T]{}
	newNode.value.Store(&t)
	// Count the item before another goroutine can unlink it.
	q.l.Add(1)
	for {
		tail := load[T](&q.tail)
		next := load[T](&tail.next)
		if tail == load[T](&q.tail) {
			if next == nil {
				if cas[T](&tail.next, next, newNode) {
					break
				}
			} else {
				cas[T](&q.tail, tail, next)
			}
		}
	}

	q.notify()
}

// Fetch fetches item in the finite time.
func (q *ConcurrentFIFOQueueImpl[T]) Fetch() uopt.Opt[T] {
	return uopt.OfNullable(q.fetch())
}

func (q *ConcurrentFIFOQueueImpl[T]) fetch() *T {
	for {
		head := load[T](&q.head)
		tail := load[T](&q.tail)
		next := load[T](&head.next)
		if head == load[T](&q.head) {
			if head == tail {
				if next == nil {
					return nil
				}
				cas[T](&q.tail, tail, next)
			} else if cas[T](&q.head, head, next) {
				// The new sentinel must release the value even when the queue stays empty.
				value := next.value.Swap(nil)
				if q.l.Add(^uint64(0)) > 0 {
					q.notify()
				}
				return value
			}
		}
	}
}

// Poll items fetches item in the finite time.
func (q *ConcurrentFIFOQueueImpl[T]) Poll(timeout time.Duration) uopt.Opt[T] {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	return q.PollContext(ctx)
}

func (q *ConcurrentFIFOQueueImpl[T]) PollContext(ctx context.Context) uopt.Opt[T] {
	if ctx == nil {
		ctx = context.Background()
	}

	for {
		if result := q.Fetch(); result.Present() {
			return result
		}

		select {
		case <-ctx.Done():
			return uopt.Null[T]()
		case <-q.ch:
		}
	}
}

func (q *ConcurrentFIFOQueueImpl[T]) Peek() uopt.Opt[T] {
	for {
		head := load[T](&q.head)
		next := load[T](&head.next)
		if next == nil {
			return uopt.Null[T]()
		}
		if value := next.value.Load(); value != nil {
			return uopt.Of(*value)
		}
		// Another goroutine already consumed this node. Retry with the current head.
	}
}

func (q *ConcurrentFIFOQueueImpl[T]) Drain(limit ...int) []T {
	n := q.Len()
	if len(limit) > 0 {
		maxItems := limit[0]
		if maxItems >= 0 {
			n = min(n, uint64(maxItems))
		}
	}
	if n == 0 {
		return []T{}
	}

	result := make([]T, 0, n)
	for uint64(len(result)) < n {
		value := q.fetch()
		if value == nil {
			break
		}
		result = append(result, *value)
	}

	return result
}

func (q *ConcurrentFIFOQueueImpl[T]) Clear() {
	for q.fetch() != nil {
	}
}

func (q *ConcurrentFIFOQueueImpl[T]) Empty() bool {
	head := q.head.Load()
	return head == nil || head.next.Load() == nil
}

// Len returns the number of queued items. It can include enqueues and dequeues still in progress.
func (q *ConcurrentFIFOQueueImpl[T]) Len() uint64 {
	return q.l.Load()
}

func load[T any](ptr *atomic.Pointer[node[T]]) *node[T] {
	return ptr.Load()
}

func cas[T any](ptr *atomic.Pointer[node[T]], old, new *node[T]) bool {
	return ptr.CompareAndSwap(old, new)
}

func (q *ConcurrentFIFOQueueImpl[T]) notify() {
	select {
	case q.ch <- struct{}{}:
	default:
	}
}
