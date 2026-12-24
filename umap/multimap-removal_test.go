package umap_test

import (
	"hash/fnv"
	"math"
	"testing"

	"github.com/kordax/basic-utils/v4/umap"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMultiMapRemovePreservesEmptyKey(t *testing.T) {
	maps := map[string]umap.MultiMap[string, int]{
		"hash":        umap.NewHashMultiMap[string, int](),
		"reflective":  umap.NewReflectiveMultiMap[string, int](),
		"unique":      umap.NewUniqueMultiMap[string, int](),
		"unique hash": umap.NewUniqueHashMultiMap[string, int](fnv.New64()),
	}
	for name, m := range maps {
		t.Run(name, func(t *testing.T) {
			m.Set("key", 1, 2)
			require.Equal(t, 2, m.Remove("key", func(int) bool { return true }))
			values, ok := m.Get("key")
			assert.True(t, ok)
			assert.Empty(t, values)
			assert.Zero(t, cap(values))

			m.Append("key", 3)
			values, ok = m.Get("key")
			assert.True(t, ok)
			assert.Equal(t, []int{3}, values)
			assert.True(t, m.Clear("key"))
			_, ok = m.Get("key")
			assert.False(t, ok)
		})
	}
}

func TestMultiMapRemoveNonReflexiveValues(t *testing.T) {
	type point struct {
		id int
		x  float64
	}
	maps := map[string]umap.MultiMap[string, point]{
		"reflective":  umap.NewReflectiveMultiMap[string, point](),
		"unique":      umap.NewUniqueMultiMap[string, point](),
		"unique hash": umap.NewUniqueHashMultiMap[string, point](fnv.New64()),
	}
	for name, m := range maps {
		t.Run(name, func(t *testing.T) {
			m.Set("key", point{1, math.NaN()}, point{2, math.NaN()}, point{3, 0}, point{4, 0})
			require.Zero(t, m.Remove("key", func(point) bool { return false }))

			checked := make(map[int]int)
			removed := m.Remove("key", func(p point) bool {
				checked[p.id]++
				return p.id%2 == 1
			})
			assert.Equal(t, 2, removed)
			assert.Equal(t, map[int]int{1: 1, 2: 1, 3: 1, 4: 1}, checked)
			values, ok := m.Get("key")
			assert.True(t, ok)
			require.Len(t, values, 2)
			counts := make(map[int]int)
			for _, p := range values {
				counts[p.id]++
				if p.id == 2 {
					assert.True(t, math.IsNaN(p.x))
				}
			}
			assert.Equal(t, map[int]int{2: 1, 4: 1}, counts)
			assert.Equal(t, 2, m.Remove("key", func(point) bool { return true }))
			values, ok = m.Get("key")
			assert.True(t, ok)
			assert.Empty(t, values)
		})
	}
}
