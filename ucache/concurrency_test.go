package ucache

import (
	"math"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/kordax/basic-utils/v4/uconst"
	"github.com/kordax/basic-utils/v4/uopt"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTreeMultiCacheCleanupKeepsFreshDescendants(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tree := NewInMemoryTreeMultiCache[IntCompositeKey, Int64Value](uopt.Of(time.Second))
		managed := NewManagedMultiCache(tree, time.Hour)
		defer managed.Stop()

		parent, child := NewIntCompositeKey(1), NewIntCompositeKey(1, 2)
		old, fresh := NewInt64Value(10), NewInt64Value(20)
		managed.Put(parent, old)
		time.Sleep(2 * time.Second)
		managed.Put(child, fresh)
		managed.ForceCleanup()

		assert.Equal(t, []Int64Value{fresh}, managed.Get(parent))
		assert.Equal(t, []Int64Value{fresh}, managed.Get(child))
		assert.Equal(t, []IntCompositeKey{child}, tree.Keys())
		assert.Equal(t, []IntCompositeKey{child}, managed.Changes())
		assert.False(t, managed.Outdated(uopt.Of(child)))
	})
}

func TestTreeMultiCacheMissAndDropReleaseBranches(t *testing.T) {
	tree := &InMemoryTreeMultiCache[IntCompositeKey, Int64Value]{}
	parent, child := NewIntCompositeKey(1), NewIntCompositeKey(1, 2)
	require.Empty(t, tree.Get(child))
	assert.Nil(t, tree.root.children)

	tree.Put(child, NewInt64Value(10))
	tree.Put(parent, NewInt64Value(20))
	changes := tree.Changes()
	require.Len(t, changes, 2)
	changes[0] = NewIntCompositeKey(3)
	assert.Equal(t, []IntCompositeKey{child, parent}, tree.Changes())

	tree.DropKey(child)
	require.Empty(t, tree.Get(child))
	assert.Equal(t, []Int64Value{NewInt64Value(20)}, tree.Get(parent))
	assert.Nil(t, tree.root.children[1].children)

	tree.Put(child, NewInt64Value(10))
	tree.DropKey(parent)
	assert.Empty(t, tree.Keys())
	assert.Empty(t, tree.Changes())
	assert.Nil(t, tree.root.children)
}

type cacheWithSeparateExpiryCheck struct {
	BaseCache[int, int]
	checked chan struct{}
	resume  chan struct{}
}

func (c cacheWithSeparateExpiryCheck) Outdated(key uopt.Opt[int]) bool {
	expired := c.BaseCache.Outdated(key)
	close(c.checked)
	<-c.resume
	return expired
}

func TestManagedCacheSerializesFallbackCleanupAndWrite(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		backend := cacheWithSeparateExpiryCheck{
			BaseCache: NewInMemoryComparableMapCache[int, int](uopt.Of(time.Second)),
			checked:   make(chan struct{}),
			resume:    make(chan struct{}),
		}
		managed := NewManagedCache[int, int](backend, time.Hour)
		defer managed.Stop()
		managed.Set(1, 10)
		time.Sleep(2 * time.Second)

		var pending sync.WaitGroup
		pending.Go(managed.ForceCleanup)
		<-backend.checked
		acquired := managed.cleanup.fallbackMtx.TryLock()
		if acquired {
			managed.cleanup.fallbackMtx.Unlock()
		}
		assert.False(t, acquired, "expiry check and removal must share the fallback lock")
		pending.Go(func() { managed.Set(1, 20) })
		close(backend.resume)
		pending.Wait()

		value, ok := managed.GetValue(1)
		assert.True(t, ok)
		assert.Equal(t, 20, value)
	})
}

type collidingCacheKey int

func (k collidingCacheKey) Key() int64 { return 1 }

func (k collidingCacheKey) String() string { return "collision" }

func (k collidingCacheKey) Equals(other uconst.Comparable) bool {
	return k == other
}

func TestHashMapCacheCollisionRemovalClearsBackingSlices(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cache := NewInMemoryHashMapCache[collidingCacheKey, *int](uopt.Of(time.Second))
		expiringValue := new(int)
		cache.Set(1, new(int))
		cache.Set(2, new(int))
		cache.Set(3, expiringValue)
		cache.DropKey(1)
		time.Sleep(time.Second)
		cache.Set(2, new(int))
		time.Sleep(time.Nanosecond)

		require.Equal(t, 1, cache.RemoveOutdated())
		assert.Equal(t, []collidingCacheKey{2}, cache.Keys())
		assert.Equal(t, []collidingCacheKey{2}, cache.Changes())

		values, changes, updated := cache.values[1], cache.changes[1], cache.lastUpdatedKeys[1]
		for _, entry := range values[len(values):cap(values)] {
			assert.Nil(t, entry.value)
		}
		for _, key := range changes[len(changes):cap(changes)] {
			assert.Zero(t, key)
		}
		for _, entry := range updated[len(updated):cap(updated)] {
			assert.Zero(t, entry.key)
			assert.True(t, entry.updatedAt.IsZero())
		}
	})
}

func TestHashMapMultiCacheKeepsFreshCollisionsAndCopiesValues(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cache := NewInMemoryHashMapMultiCache[IntCompositeKey, Int64Value, int](func([]uconst.Unique) int { return 0 }, uopt.Of(time.Second))
		a, b := NewIntCompositeKey(1), NewIntCompositeKey(2)
		old, fresh := NewInt64Value(10), NewInt64Value(20)
		cache.Put(a, old)
		time.Sleep(2 * time.Second)
		cache.PutQuietly(b, fresh)
		assert.Equal(t, []Int64Value{old, fresh}, cache.Get(b))

		require.Equal(t, 1, cache.RemoveOutdated())
		assert.False(t, cache.Outdated(uopt.Of(b)))
		assert.Equal(t, []IntCompositeKey{b}, cache.Keys())
		assert.Empty(t, cache.Changes())

		got := cache.Get(b)
		require.Equal(t, []Int64Value{fresh}, got)
		got[0] = old
		assert.Equal(t, []Int64Value{fresh}, cache.Get(b))

		cache.Set(a, old)
		cache.DropKey(a)
		assert.Equal(t, []Int64Value{fresh}, cache.Get(b))
	})
}

func TestComparableCachesIgnoreNonReflexiveKeys(t *testing.T) {
	options := InMemoryComparableMapCacheOptions{TTL: uopt.Of(time.Second), BufferedMaxKeys: 1}
	direct := NewInMemoryComparableMapCacheWithOptions[float64, int](options)
	direct.Set(math.NaN(), 10)
	direct.SetQuietly(math.NaN(), 20)
	direct.SetTTL(uopt.Of(2 * time.Second))
	assert.Empty(t, direct.Keys())
	assert.Empty(t, direct.Changes())

	buffered := NewInMemoryBufferedComparableMapCacheWithOptions[float64, int](options)
	defer buffered.CloseBuffered()
	buffered.Set(math.NaN(), 10)
	buffered.SetQuietly(math.NaN(), 20)
	buffered.Set(1, 30)
	buffered.Wait()
	assert.Equal(t, []float64{1}, buffered.Keys())
	assert.Equal(t, []float64{1}, buffered.Changes())
}

func TestComparableCacheSnapshotsIncludeNilKey(t *testing.T) {
	cache := NewInMemoryComparableMapCache[any, int](uopt.NullDuration())
	cache.Set(nil, 1)
	assert.Equal(t, []any{nil}, cache.Keys())
	assert.Equal(t, []any{nil}, cache.Changes())
	cache.DropKey(nil)
	assert.Empty(t, cache.Keys())
	assert.Empty(t, cache.Changes())
}

func TestBufferedComparableCachePreservesChangeAndReleasesClosedQueue(t *testing.T) {
	cache := NewInMemoryBufferedComparableMapCacheWithOptions[int, int](InMemoryComparableMapCacheOptions{
		BufferedWorkers:   1,
		BufferedQueueSize: 2,
	})
	base := cache.cache
	// Keep both admissions pending until the worker starts.
	base.bufferQueue = make(chan bufferedComparableMapEntry[int, int], 2)
	cache.Set(1, 10)
	cache.SetQuietly(1, 20)
	base.bufferWorkersWG.Add(1)
	go base.bufferWorker(base.bufferQueue)

	var pending sync.WaitGroup
	pending.Go(cache.Wait)
	pending.Go(cache.CloseBuffered)
	pending.Go(cache.CloseBuffered)
	pending.Wait()

	value, ok := cache.GetValue(1)
	assert.True(t, ok)
	assert.Equal(t, 20, value)
	assert.Equal(t, []int{1}, cache.Changes())
	assert.Nil(t, base.bufferQueue)
	cache.Set(2, 30)
	assert.Equal(t, []int{1}, cache.Keys())
}
