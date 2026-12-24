package ucache_test

import (
	"testing"
	"time"

	"github.com/kordax/basic-utils/v4/ucache"
	"github.com/kordax/basic-utils/v4/uopt"
	"github.com/stretchr/testify/assert"
)

func TestManagedCache_DelegatesChangesAndKeys(t *testing.T) {
	cache := ucache.NewInMemoryHashMapCache[ucache.IntKey, string](uopt.Null[time.Duration]())
	managedCache := ucache.NewManagedCache(cache, time.Hour)
	defer managedCache.Stop()

	key := ucache.IntKey(7)
	managedCache.Set(key, "value")

	assert.Equal(t, []ucache.IntKey{key}, managedCache.Changes())
	assert.Equal(t, []ucache.IntKey{key}, managedCache.Keys())
	assert.False(t, managedCache.Outdated(uopt.Of(key)))
}

func TestManagedMultiCache_DelegatesPutChangesAndOutdated(t *testing.T) {
	cache := ucache.NewInMemoryTreeMultiCache[ucache.StrCompositeKey, DummyComparable](uopt.Null[time.Duration]())
	managedCache := ucache.NewManagedMultiCache(cache, time.Hour)
	defer managedCache.Stop()

	key := ucache.NewStrCompositeKey("section", "item")
	value := DummyComparable{Val: 1}
	managedCache.Put(key, value)

	assert.Equal(t, []DummyComparable{value}, managedCache.Get(key))
	assert.Equal(t, []ucache.StrCompositeKey{key}, managedCache.Changes())
	assert.False(t, managedCache.Outdated(uopt.Of(key)))
}

func TestHashMapMultiCache_KeysReturnsStoredCompositeKeys(t *testing.T) {
	cache := ucache.NewDefaultHashMapMultiCache[ucache.StrCompositeKey, DummyComparable](uopt.Null[time.Duration]())
	first := ucache.NewStrCompositeKey("group", "first")
	second := ucache.NewStrCompositeKey("group", "second")

	cache.Put(first, DummyComparable{Val: 1})
	cache.PutQuietly(second, DummyComparable{Val: 2})

	assert.ElementsMatch(t, []ucache.StrCompositeKey{first, second}, cache.Keys())
}

func TestSha256HashMapMultiCache_Outdated(t *testing.T) {
	key := ucache.NewStrCompositeKey("key")

	withoutTTL := ucache.NewSha256HashMapMultiCache[ucache.StrCompositeKey, ucache.StringValue](uopt.Null[time.Duration]())
	assert.False(t, withoutTTL.Outdated(uopt.Null[ucache.StrCompositeKey]()))
	assert.False(t, withoutTTL.Outdated(uopt.Of(key)))

	fresh := ucache.NewSha256HashMapMultiCache[ucache.StrCompositeKey, ucache.StringValue](uopt.Of(time.Hour))
	fresh.Put(key, ucache.NewStringValue("value"))
	assert.False(t, fresh.Outdated(uopt.Null[ucache.StrCompositeKey]()))
	assert.False(t, fresh.Outdated(uopt.Of(key)))

	expired := ucache.NewSha256HashMapMultiCache[ucache.StrCompositeKey, ucache.StringValue](uopt.Of(-time.Nanosecond))
	assert.True(t, expired.Outdated(uopt.Null[ucache.StrCompositeKey]()))
	assert.True(t, expired.Outdated(uopt.Of(key)))
	expired.Put(key, ucache.NewStringValue("value"))
	assert.True(t, expired.Outdated(uopt.Of(key)))
}

func TestScalarKeyStrings(t *testing.T) {
	assert.Equal(t, "-7", ucache.IntKey(-7).String())
	assert.Equal(t, "42", ucache.UIntKey(42).String())
}

func TestBufferedComparableMapCache_TTLDelegates(t *testing.T) {
	cache := ucache.NewInMemoryBufferedComparableMapCache[string, int](uopt.Null[time.Duration]())
	defer cache.CloseBuffered()

	cache.Set("expired", 42)
	cache.Wait()
	cache.SetTTL(uopt.Of(time.Nanosecond))
	time.Sleep(time.Millisecond)

	assert.True(t, cache.Outdated(uopt.Of("expired")))
	assert.Equal(t, 1, cache.RemoveOutdated())
	value, ok := cache.Get("expired")
	assert.False(t, ok)
	assert.Nil(t, value)
}
