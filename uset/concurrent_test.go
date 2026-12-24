/*
 * @kordax
 * Copyright (c) 2024.
 */

package uset_test

import (
	"math"
	"runtime"
	"sync"
	"testing"

	"github.com/kordax/basic-utils/v4/uset"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConcurrentHashSet_Add(t *testing.T) {
	set := uset.NewConcurrentHashSet[int]()

	assert.True(t, set.Add(1))
	assert.True(t, set.Add(2))
	assert.False(t, set.Add(1)) // Adding duplicate

	assert.Equal(t, 2, set.Size())
}

func TestConcurrentHashSet_Contains(t *testing.T) {
	set := uset.NewConcurrentHashSet[int]()

	set.Add(1)
	set.Add(2)

	assert.True(t, set.Contains(1))
	assert.True(t, set.Contains(2))
	assert.False(t, set.Contains(3))
}

func TestConcurrentHashSet_Remove(t *testing.T) {
	set := uset.NewConcurrentHashSet[int]()

	set.Add(1)
	set.Add(2)

	assert.True(t, set.Remove(1))
	assert.False(t, set.Remove(1)) // Removing non-existent item
	assert.Equal(t, 1, set.Size())
	assert.False(t, set.Contains(1))
	assert.True(t, set.Contains(2))
}

func TestConcurrentHashSet_Size(t *testing.T) {
	set := uset.NewConcurrentHashSet[int]()

	set.Add(1)
	set.Add(2)
	set.Add(3)

	assert.Equal(t, 3, set.Size())
}

func TestConcurrentHashSet_Clear(t *testing.T) {
	set := uset.NewConcurrentHashSet[int]()

	set.Add(1)
	set.Add(2)
	set.Add(3)

	set.Clear()

	assert.Equal(t, 0, set.Size())
	assert.False(t, set.Contains(1))
	assert.False(t, set.Contains(2))
	assert.False(t, set.Contains(3))
}

func TestConcurrentHashSet_CustomHasher(t *testing.T) {
	hasher := func(value int) uint64 {
		return uint64(value) * 123456789
	}
	set := uset.NewCustomConcurrentHashSet[int](hasher)

	assert.True(t, set.Add(1))
	assert.True(t, set.Add(2))
	assert.False(t, set.Add(1)) // Adding duplicate

	assert.Equal(t, 2, set.Size())
	assert.True(t, set.Contains(1))
	assert.True(t, set.Contains(2))
	assert.False(t, set.Contains(3))

	assert.True(t, set.Remove(1))
	assert.False(t, set.Contains(1))
	assert.True(t, set.Contains(2))
	assert.Equal(t, 1, set.Size())
}

func TestConcurrentHashSet_ConcurrentAddAndContains(t *testing.T) {
	set := uset.NewConcurrentHashSet[int]()

	const numGoroutines = 100
	const numElements = 1000

	var wg sync.WaitGroup

	for i := 0; i < numGoroutines; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < numElements; j++ {
				set.Add(i*numElements + j)
			}
		}(i)
	}

	for i := 0; i < numGoroutines; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < numElements; j++ {
				set.Contains(i*numElements + j)
			}
		}(i)
	}

	wg.Wait()

	expectedSize := numGoroutines * numElements
	assert.Equal(t, expectedSize, set.Size(), "Expected size does not match actual size")
}

func TestConcurrentHashSet_ConcurrentAddAndRemove(t *testing.T) {
	set := uset.NewConcurrentHashSet[int]()

	const numGoroutines = 100
	const numElements = 1000

	var wg sync.WaitGroup

	for i := 0; i < numGoroutines; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < numElements; j++ {
				set.Add(i*numElements + j)
			}
		}(i)
	}

	wg.Wait()

	for i := 0; i < numGoroutines; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < numElements; j++ {
				set.Remove(i*numElements + j)
			}
		}(i)
	}

	wg.Wait()

	assert.Equal(t, 0, set.Size(), "Expected size after removal does not match actual size")
}

func TestConcurrentHashSet_ConcurrentAddAndClear(t *testing.T) {
	set := uset.NewConcurrentHashSet[int]()

	const numGoroutines = 100
	const numElements = 1000

	var wg sync.WaitGroup

	for i := 0; i < numGoroutines; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < numElements; j++ {
				set.Add(i*numElements + j)
			}
		}(i)
	}

	wg.Wait()

	for i := 0; i < numGoroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			set.Clear()
		}()
	}

	wg.Wait()

	assert.Equal(t, 0, set.Size(), "Expected size after clear does not match actual size")
}

func TestConcurrentHashSet_ConcurrentAddAndSize(t *testing.T) {
	set := uset.NewConcurrentHashSet[int]()

	const numGoroutines = 100
	const numElements = 1000

	var wg sync.WaitGroup
	for i := 0; i < numGoroutines; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < numElements; j++ {
				set.Add(i*numElements + j)
			}
		}(i)
	}

	for i := 0; i < numGoroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			set.Size()
		}()
	}

	wg.Wait()

	expectedSize := numGoroutines * numElements
	assert.Equal(t, expectedSize, set.Size(), "Expected size does not match actual size")
}

func TestConcurrentHashSet_Values(t *testing.T) {
	set := uset.NewConcurrentHashSet[int]()

	vals := set.Values()
	assert.Len(t, vals, 0)

	set.Add(1)
	set.Add(2)
	set.Add(3)

	vals = set.Values()
	assert.Len(t, vals, 3)
	assert.ElementsMatch(t, []int{1, 2, 3}, vals)
}

func TestConcurrentHashSet_WithHashAndShards(t *testing.T) {
	hasher := func(v int) uint64 {
		return uint64(v) * 17
	}

	set := uset.NewConcurrentHashSetWithHashAndShards(hasher, 8)

	assert.True(t, set.Add(10))
	assert.True(t, set.Add(20))
	assert.False(t, set.Add(10))

	assert.True(t, set.Contains(10))
	assert.True(t, set.Contains(20))
	assert.False(t, set.Contains(30))

	assert.Equal(t, 2, set.Size())
}

func TestConcurrentHashSet_WithInvalidShardCount(t *testing.T) {
	hasher := func(v int) uint64 {
		return uint64(v)
	}

	set := uset.NewConcurrentHashSetWithHashAndShards(hasher, 0)

	assert.True(t, set.Add(1))
	assert.True(t, set.Contains(1))
	assert.Equal(t, 1, set.Size())

	set.Clear()
	assert.Equal(t, 0, set.Size())
	assert.False(t, set.Contains(1))
}

func TestConcurrentHashSet_DefaultHashFollowsEquality(t *testing.T) {
	strings := uset.NewConcurrentHashSet[string]()
	require.True(t, strings.Add("key"))
	assert.True(t, strings.Contains("key"))
	assert.True(t, strings.Remove("key"))

	floats := uset.NewConcurrentHashSet[float64]()
	negativeZero := math.Copysign(0, -1)
	require.True(t, floats.Add(0))
	assert.True(t, floats.Contains(negativeZero))
	assert.False(t, floats.Add(negativeZero))
	assert.Equal(t, 1, floats.Size())
	assert.True(t, floats.Remove(negativeZero))
}

func TestConcurrentHashSet_SizeDuringCrossShardChanges(t *testing.T) {
	const lastKey = 31
	set := uset.NewConcurrentHashSetWithHashAndShards(func(v int) uint64 { return uint64(v) }, lastKey+1)
	set.Add(0)

	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		<-start
		for range 20000 {
			set.Remove(0)
			set.Add(lastKey)
			set.Remove(lastKey)
			set.Add(0)
		}
	})
	wg.Go(func() {
		<-start
		for range 20000 {
			if size := set.Size(); size > 1 {
				assert.LessOrEqual(t, size, 1)
				return
			}
		}
	})
	close(start)
	wg.Wait()
	assert.Equal(t, 1, set.Size())
}

func TestConcurrentHashSet_ClearAcrossShards(t *testing.T) {
	const lastKey = 1023
	set := uset.NewConcurrentHashSetWithHashAndShards(func(v int) uint64 { return uint64(v) }, lastKey+1)

	for range 100 {
		require.True(t, set.Add(0))
		require.True(t, set.Add(lastKey))
		done := make(chan struct{})
		go func() {
			set.Clear()
			close(done)
		}()
		for set.Contains(0) {
			runtime.Gosched()
		}
		lastKeyPresent := set.Contains(lastKey)
		<-done
		require.False(t, lastKeyPresent, "the first and last shards must be cleared together")
	}
}
