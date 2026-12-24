/*
 * @kordax
 * Copyright (c) 2024.
 */

package uset_test

import (
	"sync"
	"testing"

	"github.com/kordax/basic-utils/v4/uset"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHashSet_Add(t *testing.T) {
	t.Parallel()

	set := uset.NewHashSet[int]()

	// Test adding unique elements
	assert.True(t, set.Add(1))
	assert.True(t, set.Add(2))
	assert.Equal(t, 2, set.Size())

	// Test adding duplicate elements
	assert.False(t, set.Add(1))
	assert.Equal(t, 2, set.Size())
}

func TestHashSet_Contains(t *testing.T) {
	t.Parallel()

	set := uset.NewHashSet[int]()
	set.Add(1)
	set.Add(2)

	// Test contains existing elements
	assert.True(t, set.Contains(1))
	assert.True(t, set.Contains(2))

	// Test contains non-existent element
	assert.False(t, set.Contains(3))
}

func TestHashSet_Remove(t *testing.T) {
	t.Parallel()

	set := uset.NewHashSet[int]()
	set.Add(1)
	set.Add(2)

	// Test removing existing elements
	assert.True(t, set.Remove(1))
	assert.Equal(t, 1, set.Size())

	// Test removing non-existent elements
	assert.False(t, set.Remove(1))
	assert.Equal(t, 1, set.Size())
}

func TestHashSet_Clear(t *testing.T) {
	t.Parallel()

	set := uset.NewHashSet[int]()
	set.Add(1)
	set.Add(2)

	// Test clear
	set.Clear()
	assert.Equal(t, 0, set.Size())
	assert.False(t, set.Contains(1))
	assert.False(t, set.Contains(2))
}

func TestHashSet_ShallowCopy(t *testing.T) {
	cases := map[string]*uset.HashSet[int]{
		"constructed": uset.NewHashSet[int](),
		"zero value":  {},
	}
	for name, base := range cases {
		t.Run(name, func(t *testing.T) {
			require.True(t, base.Add(0))
			copied := *base

			const count = 1000
			start := make(chan struct{})
			var wg sync.WaitGroup
			wg.Go(func() {
				<-start
				for i := range count {
					base.Add(i + 1)
				}
			})
			wg.Go(func() {
				<-start
				for range count {
					copied.Size()
				}
			})
			close(start)
			wg.Wait()
			assert.Equal(t, count+1, copied.Size())

			require.True(t, copied.Remove(0))
			assert.False(t, base.Contains(0))
			copied.Clear()
			assert.Zero(t, copied.Size())
			assert.Equal(t, count, base.Size())
			assert.True(t, copied.Add(0))
			assert.False(t, base.Contains(0))
		})
	}
}
