/*
 * @kordax
 * Copyright (c) 2023.
 */

package uqueue

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConcurrentFIFOQueueRaceConditions(t *testing.T) {
	q := NewConcurrentFIFOQueueImpl[int]()
	const n = 1000

	var wg sync.WaitGroup
	for i := range n {
		q.Queue(i)
	}

	// Concurrently fetch numbers.
	results := make(chan int, n)
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := range n {
			if v := q.Fetch(); v.Present() {
				results <- v.OrElse(-i)
			}
		}
		close(results)
	}()

	// Wait for both goroutines to finish.
	wg.Wait()

	// Verify the results.
	seen := make(map[int]bool)
	for r := range results {
		if seen[r] {
			t.Fatalf("Duplicate value fetched: %v", r)
		}
		seen[r] = true
	}
	if len(seen) != n {
		t.Fatalf("Expected %v unique numbers, got %v", n, len(seen))
	}
}

func TestConcurrentFIFOQueueConcurrentPolls(t *testing.T) {
	q := NewConcurrentFIFOQueueImpl[int]()
	const n = 1000

	var wg sync.WaitGroup
	for i := range n {
		q.Queue(i)
		time.Sleep(time.Microsecond) // Simulate some workload.
	}

	// Concurrently poll numbers.
	results := make(chan int, n)
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if v := q.Poll(1 * time.Minute); v.Present() {
				results <- v.OrElse(0)
			}
		}()
	}

	// Wait for both goroutines to finish.
	wg.Wait()
	close(results)

	// Verify the results.
	seen := make(map[int]bool)
	for r := range results {
		if seen[r] {
			t.Fatalf("Duplicate value fetched: %v", r)
		}
		seen[r] = true
	}
	if len(seen) != n {
		t.Fatalf("Expected %v unique numbers, got %v", n, len(seen))
	}
}

func TestConcurrentFIFOQueueImpl_Len(t *testing.T) {
	q := NewConcurrentFIFOQueueImpl[int]()
	const n = 1000
	const n2 = 2347

	for i := range n {
		q.Queue(i)
	}
	assert.EqualValues(t, n, q.Len())

	for i := range n2 {
		q.Queue(i)
	}
	assert.EqualValues(t, n+n2, q.Len())

	for i := 0; i < n+n2; i++ {
		assert.True(t, q.Poll(time.Second*5).Present())
	}

	assert.EqualValues(t, 0, q.Len())
	assert.False(t, q.Fetch().Present())
}

func TestConcurrentFIFOQueuePollWaitsForQueuedItem(t *testing.T) {
	q := NewConcurrentFIFOQueueImpl[int]()
	result := make(chan int, 1)

	go func() {
		result <- q.Poll(time.Second).OrElse(-1)
	}()

	time.Sleep(10 * time.Millisecond)
	q.Queue(42)

	require.Eventually(t, func() bool {
		return len(result) == 1
	}, time.Second, time.Millisecond)
	assert.Equal(t, 42, <-result)
	assert.EqualValues(t, 0, q.Len())
}

func TestConcurrentFIFOQueueMixedOperations(t *testing.T) {
	const workers, count = 4, 10000
	q := NewConcurrentFIFOQueueImpl[int]()
	start := make(chan struct{})
	var wrapped, invalidPeek, invalidFetch atomic.Bool
	seen := make([]atomic.Int32, workers*count)
	record := func(item int) {
		if item <= 0 || item > len(seen) {
			invalidFetch.Store(true)
			return
		}
		seen[item-1].Add(1)
	}
	var wg sync.WaitGroup
	for worker := range workers {
		wg.Go(func() {
			<-start
			for i := 1; i <= count; i++ {
				q.Queue(worker*count + i)
			}
		})
		wg.Go(func() {
			<-start
			for range count {
				if item := q.Fetch(); item.Present() {
					record(item.Def())
				}
				if q.Len() > workers*count {
					wrapped.Store(true)
				}
				for _, item := range q.Drain(1) {
					record(item)
				}
				if item := q.Peek(); item.Present() && item.Def() == 0 {
					invalidPeek.Store(true)
				}
			}
		})
	}
	close(start)
	wg.Wait()
	for _, item := range q.Drain() {
		record(item)
	}

	assert.False(t, wrapped.Load(), "length exceeded total number of enqueues")
	assert.False(t, invalidPeek.Load(), "peek returned a cleared payload")
	assert.False(t, invalidFetch.Load(), "fetch or drain returned an invalid payload")
	for i := range seen {
		require.EqualValues(t, 1, seen[i].Load(), "item %d", i+1)
	}
	assert.True(t, q.Empty())
	assert.Zero(t, q.Len())
}

func TestConcurrentFIFOQueueClearedSentinel(t *testing.T) {
	q := NewConcurrentFIFOQueueImpl[*int]()
	q.Queue(new(int))
	q.Clear()

	head := q.head.Load()
	require.Same(t, head, q.tail.Load())
	assert.Nil(t, head.value.Load())

	q.Queue(nil)
	item := q.Fetch()
	require.True(t, item.Present())
	assert.Nil(t, item.Def())
}
